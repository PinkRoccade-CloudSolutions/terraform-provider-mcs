package provider

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &NetworkBgpPrefixResource{}
	_ resource.ResourceWithImportState    = &NetworkBgpPrefixResource{}
	_ resource.ResourceWithValidateConfig = &NetworkBgpPrefixResource{}
)

const bgpPrefixesPath = "/api/v3/networking/bgp-prefixes/"

const (
	bgpPrefixDirectionIn  = "in"
	bgpPrefixDirectionOut = "out"
)

// bgpPrefixChangeWarning heads the warnings of an applied BGP Prefix change.
const bgpPrefixChangeWarning = "BGP prefix change applied with a warning"

type NetworkBgpPrefixResource struct {
	client *apiclient.Client
}

type NetworkBgpPrefixResourceModel struct {
	Id               types.String   `tfsdk:"id"`
	Network          types.String   `tfsdk:"network"`
	Direction        types.String   `tfsdk:"direction"`
	Prefix           types.String   `tfsdk:"prefix"`
	LoadBalancerPool types.String   `tfsdk:"load_balancer_pool"`
	Le               types.Int64    `tfsdk:"le"`
	Description      types.String   `tfsdk:"description"`
	Timeouts         timeouts.Value `tfsdk:"timeouts"`
}

// bgpPrefixAPIModel is BgpPrefixV3: one prefix the Network's VDOM accepts from (in) or
// advertises to (out) its BGP peers.
type bgpPrefixAPIModel struct {
	Id               string  `json:"id"`
	Network          string  `json:"network"`
	Direction        string  `json:"direction"`
	Prefix           string  `json:"prefix"`
	Le               *int64  `json:"le"`
	Description      string  `json:"description"`
	LoadBalancerPool *string `json:"load_balancer_pool"`
}

// bgpPrefixCreateAPIModel is the POST body. Inbound rows take a pool or (staff only) a prefix;
// outbound rows take a prefix.
type bgpPrefixCreateAPIModel struct {
	Network          string  `json:"network"`
	Direction        string  `json:"direction"`
	Prefix           *string `json:"prefix,omitempty"`
	LoadBalancerPool *string `json:"load_balancer_pool,omitempty"`
	Le               *int64  `json:"le,omitempty"`
	Description      string  `json:"description"`
}

// bgpPrefixPatchAPIModel is the PATCH body: only le and description change in place. A null le
// removes it.
type bgpPrefixPatchAPIModel struct {
	Le          *int64 `json:"le"`
	Description string `json:"description"`
}

func NewNetworkBgpPrefixResource() resource.Resource {
	return &NetworkBgpPrefixResource{}
}

func bgpPrefixPath(id string) string {
	return bgpPrefixesPath + id + "/"
}

func (r *NetworkBgpPrefixResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network_bgp_prefix"
}

func (r *NetworkBgpPrefixResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one BGP prefix of an MCS network with BGP peering on: a prefix the domain's FortiGate VDOM " +
			"accepts from the BGP peers on the network (`direction = \"in\"`), or advertises to them (`direction = \"out\"`). " +
			"Every change is queued as a job that configures the FortiGate; Terraform waits for it to finish.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "UUID of the BGP prefix.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"network": schema.StringAttribute{
				Required: true,
				Description: "UUID of the network, which must have BGP peering on. Refer to `mcs_network_bgp_peering.x.network` " +
					"so the prefix is created after peering is switched on and destroyed before it is switched off. " +
					"Changing it recreates the prefix.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"direction": schema.StringAttribute{
				Required: true,
				Description: "`in`: the VDOM accepts the prefix from the peers. `out`: the VDOM advertises it to them. " +
					"Changing it recreates the prefix.",
				Validators:    []validator.String{stringvalidator.OneOf(bgpPrefixDirectionIn, bgpPrefixDirectionOut)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"prefix": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "IPv4 prefix in CIDR notation with the host bits cleared, e.g. `203.0.113.16/28`. Required for " +
					"`out`. For `in`, set either this (MCS staff only) or `load_balancer_pool`; with a pool it is read from " +
					"the pool. Changing it recreates the prefix.",
				Validators: []validator.String{ipv4PrefixValidator{}},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"load_balancer_pool": schema.StringAttribute{
				Optional: true,
				Description: "UUID of a free load balancer pool of the network's customer (`mcs_loadbalancer_pool.x.id`) " +
					"whose prefix the VDOM accepts. Inbound only. MCS assigns the pool to this prefix until it is " +
					"destroyed. Changing it recreates the prefix.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"le": schema.Int64Attribute{
				Optional: true,
				Description: "Also match longer prefixes inside `prefix`, up to this length (FortiOS prefix-list `le`), " +
					"e.g. `28`. Between the prefix length + 1 and 32. Unset: for `in`, MCS matches up to `32` (any longer " +
					"prefix inside, and a /32 exactly); for `out`, only the exact prefix.",
				Validators: []validator.Int64{int64validator.Between(1, 32)},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "What the prefix is for (max 255 characters).",
				Validators:  []validator.String{stringvalidator.LengthAtMost(255)},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

// ipv4PrefixValidator accepts an IPv4 CIDR whose host bits are cleared, as MCS requires.
type ipv4PrefixValidator struct{}

func (ipv4PrefixValidator) Description(context.Context) string {
	return "value must be an IPv4 prefix in CIDR notation with the host bits cleared"
}

func (v ipv4PrefixValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (ipv4PrefixValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s := req.ConfigValue.ValueString()
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IPv4 prefix",
			fmt.Sprintf("%q is not an IPv4 prefix in CIDR notation, such as 203.0.113.16/28.", s))
		return
	}
	if p.Masked() != p {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IPv4 prefix",
			fmt.Sprintf("%q has host bits set; did you mean %s?", s, p.Masked()))
	}
}

// ValidateConfig checks what MCS checks before queueing anything: an inbound prefix names exactly
// one of `prefix` and `load_balancer_pool`, an outbound one a `prefix` and no pool, and `le` is
// longer than the prefix.
func (r *NetworkBgpPrefixResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config NetworkBgpPrefixResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// Unknown values (e.g. a pool not created yet) count as set.
	hasPrefix, hasPool := !config.Prefix.IsNull(), !config.LoadBalancerPool.IsNull()

	if known(config.Direction) {
		switch config.Direction.ValueString() {
		case bgpPrefixDirectionIn:
			if hasPrefix == hasPool {
				resp.Diagnostics.AddAttributeError(path.Root("load_balancer_pool"), "Invalid inbound BGP prefix",
					"An inbound BGP prefix (`direction = \"in\"`) needs exactly one of `load_balancer_pool` and `prefix`. "+
						"Use `load_balancer_pool`; only MCS staff may accept a free `prefix`.")
			}
		case bgpPrefixDirectionOut:
			if !hasPrefix {
				resp.Diagnostics.AddAttributeError(path.Root("prefix"), "Missing prefix",
					"An outbound BGP prefix (`direction = \"out\"`) needs `prefix`.")
			}
			if hasPool {
				resp.Diagnostics.AddAttributeError(path.Root("load_balancer_pool"), "Invalid outbound BGP prefix",
					"`load_balancer_pool` is only allowed with `direction = \"in\"`.")
			}
		}
	}

	if known(config.Le) && known(config.Prefix) {
		if p, err := netip.ParsePrefix(config.Prefix.ValueString()); err == nil && config.Le.ValueInt64() <= int64(p.Bits()) {
			resp.Diagnostics.AddAttributeError(path.Root("le"), "Invalid le",
				fmt.Sprintf("`le` must be longer than the prefix length of %s: between %d and 32.", p, p.Bits()+1))
		}
	}
}

func (r *NetworkBgpPrefixResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*apiclient.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *apiclient.Client, got: %T", req.ProviderData))
		return
	}
	r.client = client
}

func bgpPrefixFromAPI(m *NetworkBgpPrefixResourceModel, api *bgpPrefixAPIModel) {
	m.Id = types.StringValue(api.Id)
	m.Network = types.StringValue(api.Network)
	m.Direction = types.StringValue(api.Direction)
	m.Prefix = types.StringValue(api.Prefix)
	m.LoadBalancerPool = strOrNull(api.LoadBalancerPool)
	if api.Le != nil {
		m.Le = types.Int64Value(*api.Le)
	} else {
		m.Le = types.Int64Null()
	}
	m.Description = types.StringValue(api.Description)
}

// 409 codes MCS answers BGP Prefix writes with.
const (
	// bgpPeeringOffCode: the network's BGP peering is off.
	bgpPeeringOffCode = "bgp_peering_off"
	// bgpCapabilityMissingCode: the firewall's BGP driver cannot run what was asked, e.g. `le`.
	bgpCapabilityMissingCode = "bgp_capability_missing"
)

// bgpPrefixRefusal explains a 409: BGP peering is off on the network, or the network cannot be
// changed right now (no domain, not active, a deploy or teardown queued, no BGP driver).
func bgpPrefixRefusal(err error) string {
	reason := apiclient.Detail(err)
	if reason == "" {
		reason = err.Error()
	}
	switch apiclient.Code(err) {
	case bgpPeeringOffCode:
		return fmt.Sprintf("MCS refused the change: %s\n\nSwitch BGP peering on for the network first: set `network` "+
			"to `mcs_network_bgp_peering.<name>.network` so Terraform does that before it creates the prefix.", reason)
	case bgpCapabilityMissingCode:
		return fmt.Sprintf("MCS refused the change: %s\n\nThe network's firewall cannot run this setting (for "+
			"example `le`); leave it out.", reason)
	}
	return fmt.Sprintf("MCS refused the change: %s", reason)
}

func (r *NetworkBgpPrefixResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan NetworkBgpPrefixResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	createTimeout, diags := plan.Timeouts.Create(ctx, bgpPeeringDefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	body := bgpPrefixCreateAPIModel{
		Network:          plan.Network.ValueString(),
		Direction:        plan.Direction.ValueString(),
		Prefix:           stringPtr(plan.Prefix),
		LoadBalancerPool: stringPtr(plan.LoadBalancerPool),
		Le:               int64Ptr(plan.Le),
		Description:      plan.Description.ValueString(),
	}

	// Sent once: a retried POST would be refused as a duplicate prefix, or a pool already in use,
	// after the first one had been saved.
	var op networkOperationAPIModel
	if err := r.client.PostOnce(waitCtx, bgpPrefixesPath, body, &op); err != nil {
		msg := fmt.Sprintf("The request failed and was not retried. If the error was a timeout or server error, check in "+
			"MCS whether the BGP prefix was saved before trying again.\n\n%s", err)
		if apiclient.IsConflict(err) {
			msg = bgpPrefixRefusal(err)
		}
		resp.Diagnostics.AddError("Error creating network BGP prefix", msg)
		return
	}
	if op.BgpPrefix == nil || op.BgpPrefix.Id == "" {
		resp.Diagnostics.AddError("Error creating network BGP prefix",
			fmt.Sprintf("MCS accepted the change without returning the BGP prefix: %s", op.describe()))
		return
	}
	saved := *op.BgpPrefix

	final, rolledBack, err := applyNetworkChange(waitCtx, r.client, &op, bgpPrefixChangeWarning, &resp.Diagnostics)
	if err != nil {
		// MCS saved the row before queueing the job and keeps it when the job rolls back (the next
		// change applies it again). Keep it in state either way, so Terraform marks it tainted and
		// the next apply deletes it (freeing its pool) and creates it again, instead of leaving an
		// untracked row behind that blocks the prefix, the pool and switching peering off.
		bgpPrefixFromAPI(&plan, &saved)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		msg := networkChangeError(err, rolledBack)
		if rolledBack {
			msg = fmt.Sprintf("%s\n\nMCS keeps the BGP prefix %s; it is marked tainted, so the next apply replaces it.", err, saved.Id)
		}
		resp.Diagnostics.AddError("Error creating network BGP prefix", msg)
		return
	}

	r.readInto(ctx, saved.Id, &plan, "Error reading network BGP prefix after create", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		// The prefix exists; save what the operation returned so it is not lost.
		if final.BgpPrefix != nil && final.BgpPrefix.Id == saved.Id {
			saved = *final.BgpPrefix
		}
		bgpPrefixFromAPI(&plan, &saved)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NetworkBgpPrefixResource) readInto(ctx context.Context, id string, m *NetworkBgpPrefixResourceModel, summary string, diags *diag.Diagnostics) {
	var fresh bgpPrefixAPIModel
	if err := r.client.Get(ctx, bgpPrefixPath(id), &fresh); err != nil {
		diags.AddError(summary, err.Error())
		return
	}
	bgpPrefixFromAPI(m, &fresh)
}

func (r *NetworkBgpPrefixResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state NetworkBgpPrefixResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var api bgpPrefixAPIModel
	if err := r.client.Get(ctx, bgpPrefixPath(state.Id.ValueString()), &api); err != nil {
		if apiclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading network BGP prefix", err.Error())
		return
	}
	bgpPrefixFromAPI(&state, &api)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *NetworkBgpPrefixResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state NetworkBgpPrefixResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()

	// Only timeouts changed: nothing to send to MCS.
	if plan.Le.Equal(state.Le) && plan.Description.Equal(state.Description) {
		plan.Id, plan.Prefix = state.Id, state.Prefix
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	updateTimeout, diags := plan.Timeouts.Update(ctx, bgpPeeringDefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()

	body := bgpPrefixPatchAPIModel{Le: int64Ptr(plan.Le), Description: plan.Description.ValueString()}
	var op networkOperationAPIModel
	if err := r.client.Patch(waitCtx, bgpPrefixPath(id), body, &op); err != nil {
		msg := err.Error()
		if apiclient.IsConflict(err) {
			msg = bgpPrefixRefusal(err)
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		resp.Diagnostics.AddError("Error changing network BGP prefix", msg)
		return
	}
	if _, rolledBack, err := applyNetworkChange(waitCtx, r.client, &op, bgpPrefixChangeWarning, &resp.Diagnostics); err != nil {
		// MCS saved the change, but the FortiGate may not run it; keep the prior state so the next
		// plan shows the change again.
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		resp.Diagnostics.AddError("Error changing network BGP prefix", networkChangeError(err, rolledBack))
		return
	}

	r.readInto(ctx, id, &plan, "Error reading network BGP prefix after update", &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		// The change was applied; save the plan, which is fully known.
		plan.Id, plan.Prefix = state.Id, state.Prefix
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *NetworkBgpPrefixResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state NetworkBgpPrefixResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteTimeout, diags := state.Timeouts.Delete(ctx, bgpPeeringDefaultTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	var op networkOperationAPIModel
	err := r.client.DeleteWithResult(waitCtx, bgpPrefixPath(state.Id.ValueString()), &op)
	switch {
	case apiclient.IsNotFound(err):
		return
	case apiclient.IsConflict(err):
		resp.Diagnostics.AddError("Error deleting network BGP prefix", bgpPrefixRefusal(err))
		return
	case err != nil:
		resp.Diagnostics.AddError("Error deleting network BGP prefix", err.Error())
		return
	}
	if _, rolledBack, err := applyNetworkChange(waitCtx, r.client, &op, bgpPrefixChangeWarning, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Error deleting network BGP prefix", networkChangeError(err, rolledBack))
	}
}

func (r *NetworkBgpPrefixResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
