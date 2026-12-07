package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                   = &KubernetesClusterResource{}
	_ resource.ResourceWithImportState    = &KubernetesClusterResource{}
	_ resource.ResourceWithValidateConfig = &KubernetesClusterResource{}
	_ resource.ResourceWithModifyPlan     = &KubernetesClusterResource{}
)

const (
	kubernetesClusterCreateTimeout = 90 * time.Minute
	kubernetesClusterUpdateTimeout = 90 * time.Minute
	kubernetesClusterDeleteTimeout = 60 * time.Minute

	kubernetesPolicyPlatform = "platform_schedule"
	kubernetesPolicyCustom   = "custom_schedule"
	kubernetesPolicyManual   = "manual"

	kubernetesStateError   = "error"
	kubernetesStatePlanned = "planned"
)

// kubernetesNameRe is the DNS label MCS requires for cluster and Node Pool names.
var kubernetesNameRe = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

// kubernetesNamespaceRe is an optional Kubernetes namespace: empty or a DNS label.
var kubernetesNamespaceRe = regexp.MustCompile(`^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$`)

// kubernetesClockRe is a wall-clock time as MCS takes it: HH:MM.
var kubernetesClockRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

var kubernetesWeeksOfMonth = []string{"first", "second", "third", "fourth", "last"}

type KubernetesClusterResource struct {
	client *apiclient.Client
}

type KubernetesClusterResourceModel struct {
	Id                                types.String   `tfsdk:"id"`
	Name                              types.String   `tfsdk:"name"`
	Description                       types.String   `tfsdk:"description"`
	Domain                            types.String   `tfsdk:"domain"`
	NewNetwork                        types.Object   `tfsdk:"new_network"`
	VirtualDatacenters                types.List     `tfsdk:"virtual_datacenters"`
	NodePools                         types.List     `tfsdk:"node_pools"`
	Release                           types.String   `tfsdk:"release"`
	ForceUpgrade                      types.Bool     `tfsdk:"force_upgrade"`
	ProxyEnabled                      types.Bool     `tfsdk:"proxy_enabled"`
	Tags                              types.Map      `tfsdk:"tags"`
	LoadBalancerIpPool                types.String   `tfsdk:"load_balancer_ip_pool"`
	LoadBalancerPrefixLength          types.Int64    `tfsdk:"load_balancer_prefix_length"`
	UpdatePolicy                      types.String   `tfsdk:"update_policy"`
	CustomWindow                      types.Object   `tfsdk:"custom_window"`
	AcknowledgeCustomerManagedUpdates types.Bool     `tfsdk:"acknowledge_customer_managed_updates"`
	DryRun                            types.Bool     `tfsdk:"dry_run"`
	DeploymentName                    types.String   `tfsdk:"deployment_name"`
	Customer                          types.String   `tfsdk:"customer"`
	CustomerName                      types.String   `tfsdk:"customer_name"`
	Network                           types.String   `tfsdk:"network"`
	NetworkName                       types.String   `tfsdk:"network_name"`
	NetworkPrefix                     types.String   `tfsdk:"network_prefix"`
	LoadBalancerPool                  types.String   `tfsdk:"load_balancer_pool"`
	LoadBalancerPoolPrefix            types.String   `tfsdk:"load_balancer_pool_prefix"`
	KubernetesVersion                 types.String   `tfsdk:"kubernetes_version"`
	TalosVersion                      types.String   `tfsdk:"talos_version"`
	SupportStatus                     types.String   `tfsdk:"support_status"`
	ApiEndpoint                       types.String   `tfsdk:"api_endpoint"`
	ApiAddress                        types.String   `tfsdk:"api_address"`
	ProxyUrl                          types.String   `tfsdk:"proxy_url"`
	ControlPlaneNodes                 types.Int64    `tfsdk:"control_plane_nodes"`
	WorkerNodes                       types.Int64    `tfsdk:"worker_nodes"`
	NodePoolIds                       types.Map      `tfsdk:"node_pool_ids"`
	ManagedBy                         types.String   `tfsdk:"managed_by"`
	NextMaintenanceAt                 types.String   `tfsdk:"next_maintenance_at"`
	Timeouts                          timeouts.Value `tfsdk:"timeouts"`
}

// kubernetesNodePoolSpecModel is one element of node_pools.
type kubernetesNodePoolSpecModel struct {
	Name        types.String `tfsdk:"name"`
	NodeCount   types.Int64  `tfsdk:"node_count"`
	Cpu         types.Int64  `tfsdk:"cpu"`
	MemoryGb    types.Int64  `tfsdk:"memory_gb"`
	Nodestorage types.Int64  `tfsdk:"nodestorage"`
}

var kubernetesNodePoolSpecAttrTypes = map[string]attr.Type{
	"name": types.StringType, "node_count": types.Int64Type, "cpu": types.Int64Type,
	"memory_gb": types.Int64Type, "nodestorage": types.Int64Type,
}

var kubernetesNewNetworkAttrTypes = map[string]attr.Type{
	"network_pool": types.StringType, "bitmask": types.Int64Type,
}

// kubernetesClusterCreateAPI is KubernetesClusterCreate.
type kubernetesClusterCreateAPI struct {
	Name                              string                      `json:"name"`
	Description                       string                      `json:"description"`
	Domain                            string                      `json:"domain"`
	NewNetwork                        *kubernetesNewNetworkAPI    `json:"new_network"`
	VirtualDatacenters                []string                    `json:"virtual_datacenters"`
	NodePools                         []kubernetesNodePoolSpecAPI `json:"node_pools"`
	ProxyEnabled                      bool                        `json:"proxy_enabled"`
	Release                           *string                     `json:"release,omitempty"`
	Tags                              map[string]string           `json:"tags"`
	LoadBalancerIpPool                string                      `json:"load_balancer_ip_pool"`
	LoadBalancerPrefixLength          int64                       `json:"load_balancer_prefix_length"`
	UpdatePolicy                      string                      `json:"update_policy"`
	CustomWindow                      *kubernetesWindowAPI        `json:"custom_window,omitempty"`
	AcknowledgeCustomerManagedUpdates bool                        `json:"acknowledge_customer_managed_updates,omitempty"`
	DryRun                            bool                        `json:"dry_run,omitempty"`
}

// replaceClusterWhenReplanning recreates the cluster when dry_run goes from false to true: a
// deployed cluster cannot be turned back into a planned one. The opposite direction deploys in place.
func replaceClusterWhenReplanning() planmodifier.Bool {
	const desc = "Setting this to true on a deployed cluster recreates it as a planned cluster."
	return boolplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.BoolRequest, resp *boolplanmodifier.RequiresReplaceIfFuncResponse) {
			resp.RequiresReplace = !req.StateValue.IsNull() && !req.StateValue.ValueBool() && req.PlanValue.ValueBool()
		}, desc, desc)
}

func NewKubernetesClusterResource() resource.Resource {
	return &KubernetesClusterResource{}
}

func (r *KubernetesClusterResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster"
}

func kubernetesNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthBetween(1, 40),
		stringvalidator.RegexMatches(kubernetesNameRe, "must be a DNS label: lowercase letters, digits and '-', starting and ending with a letter or digit"),
	}
}

// stableString is a read-only string kept from state until ModifyPlan says it changes.
func stableString(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:      true,
		Description:   desc,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func stableInt64(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{
		Computed:      true,
		Description:   desc,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

func kubernetesWindowSchema(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			"week_of_month": schema.StringAttribute{
				Required:    true,
				Description: "Week of the month: `first`, `second`, `third`, `fourth` or `last`.",
				Validators:  []validator.String{stringvalidator.OneOf(kubernetesWeeksOfMonth...)},
			},
			"weekday": schema.Int64Attribute{
				Required:    true,
				Description: "Day of the week: `0` = Monday .. `6` = Sunday.",
				Validators:  []validator.Int64{int64validator.Between(0, 6)},
			},
			"start_time": schema.StringAttribute{
				Required:    true,
				Description: "Start time, `HH:MM` wall clock in Europe/Amsterdam.",
				Validators:  []validator.String{stringvalidator.RegexMatches(kubernetesClockRe, "must be a time as HH:MM")},
			},
			"duration_hours": schema.Int64Attribute{
				Required:    true,
				Description: "Length of the window in hours (1-24).",
				Validators:  []validator.Int64{int64validator.Between(1, 24)},
			},
		},
	}
}

// managedByTerraform plans managed_by as "terraform": every write from the provider marks the
// cluster managed by Terraform (ADR-0044), and an imported cluster MCS still manages is adopted
// by the next apply.
type managedByTerraform struct{}

func (managedByTerraform) Description(context.Context) string {
	return "Plans the cluster as managed by Terraform."
}

func (m managedByTerraform) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (managedByTerraform) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	resp.PlanValue = types.StringValue(apiclient.ManagedByTerraform)
}

func (r *KubernetesClusterResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages an MCS Kubernetes cluster (Talos Linux): its own new network, control plane and worker node " +
			"pools across one or more virtual datacenters, its load balancer pool, kubectl proxy access and update policy. " +
			"Every change that touches infrastructure runs the deploy pipeline as a job; Terraform waits for it to finish. " +
			"MCS marks the cluster managed by Terraform, so changes from the MCS portal, the CLI or scripts are refused.",
		Attributes: map[string]schema.Attribute{
			"id": stableString("UUID of the cluster."),
			"name": schema.StringAttribute{
				Required: true,
				Description: "Cluster name, unique within the tenant: a DNS label of at most 40 characters. Changing it " +
					"recreates the cluster.",
				Validators:    kubernetesNameValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString(""),
				Description: "What the cluster is for (max 255 characters). Changed in place without a deploy.",
				Validators:  []validator.String{stringvalidator.LengthAtMost(255)},
			},
			"domain": schema.StringAttribute{
				Required:      true,
				Description:   "UUID of the domain (VDOM) the cluster network belongs to. Changing it recreates the cluster.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"new_network": schema.SingleNestedAttribute{
				Required: true,
				Description: "The network MCS creates for the cluster from a network pool. Changing it recreates the " +
					"cluster.",
				Attributes: map[string]schema.Attribute{
					"network_pool": schema.StringAttribute{
						Required:    true,
						Description: "UUID of the root network pool to allocate the cluster network from.",
						Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"bitmask": schema.Int64Attribute{
						Required:    true,
						Description: "Prefix length of the cluster network (24-29).",
						Validators:  []validator.Int64{int64validator.Between(24, 29)},
					},
				},
				PlanModifiers: []planmodifier.Object{objectplanmodifier.RequiresReplace()},
			},
			"virtual_datacenters": schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "UUIDs of the virtual datacenters the cluster spans (1-5), in order; control plane nodes and " +
					"workers are spread round-robin over them. They must belong to one customer, which the cluster then " +
					"belongs to. Changing them recreates the cluster.",
				Validators:    []validator.List{listvalidator.SizeBetween(1, 5), listvalidator.UniqueValues()},
				PlanModifiers: []planmodifier.List{listplanmodifier.RequiresReplace()},
			},
			"node_pools": schema.ListNestedAttribute{
				Required: true,
				Description: "Worker node pools this resource manages, identified by `name` (at least one). Adding, " +
					"resizing and removing pools runs the deploy for each change. Pools of the cluster managed by " +
					"`mcs_kubernetes_node_pool` are left alone.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required:    true,
							Description: "Pool name, unique within the cluster: a DNS label of at most 40 characters.",
							Validators:  kubernetesNameValidators(),
						},
						"node_count": schema.Int64Attribute{
							Required:    true,
							Description: "Workers in the pool, spread round-robin over the cluster's virtual datacenters.",
							Validators:  []validator.Int64{int64validator.Between(1, 32767)},
						},
						"cpu": schema.Int64Attribute{
							Required:    true,
							Description: "vCPUs per worker; one of `mcs_kubernetes_node_sizes.worker_cpu_choices`.",
							Validators:  []validator.Int64{int64validator.Between(1, 32767)},
						},
						"memory_gb": schema.Int64Attribute{
							Required:    true,
							Description: "Memory (GB) per worker; one of `mcs_kubernetes_node_sizes.worker_memory_gb_choices`.",
							Validators:  []validator.Int64{int64validator.Between(1, 32767)},
						},
						"nodestorage": schema.Int64Attribute{
							Required: true,
							Description: "Node storage (GB) per worker besides the OS disk: a multiple of the endpoints' " +
								"`nodestorage_step`, at most their smallest `data_disk_max_size` (see `mcs_kubernetes_vdc_capacity`).",
							Validators: []validator.Int64{int64validator.Between(0, 2147483647)},
						},
					},
				},
			},
			"release": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Description: "UUID of the Kubernetes release (`mcs_kubernetes_releases`). Unset on create: the recommended " +
					"release. Changing it upgrades the cluster (Upgrade now) to an allowed target (`mcs_kubernetes_upgrade_targets`). " +
					"With a platform or custom schedule MCS also upgrades the cluster itself; leave it unset then.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"force_upgrade": schema.BoolAttribute{
				Optional: true,
				Description: "MCS staff only: when `release` changes, force the upgrade to any newer release that is not " +
					"end of life, skipping the upgrade rules and the update policy.",
			},
			"proxy_enabled": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Default:     booldefault.StaticBool(false),
				Description: "Allow kubectl access through the MCS proxy with MCS-managed RBAC (`mcs_kubernetes_access_binding`). Changing it runs the deploy.",
			},
			"tags": schema.MapAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "String tags rendered in the cluster configuration. Changing them runs the deploy.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"load_balancer_ip_pool": schema.StringAttribute{
				Required: true,
				Description: "UUID of the IP pool of type `lbpools` the cluster's load balancer pool is cut from. Changing " +
					"it cuts a new load balancer pool, deletes the old one and runs the deploy.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"load_balancer_prefix_length": schema.Int64Attribute{
				Required: true,
				Description: "Prefix length of the load balancer pool (24-32), not larger than the IP pool. Changing it " +
					"cuts a new load balancer pool and runs the deploy.",
				Validators: []validator.Int64{int64validator.Between(24, 32)},
			},
			"update_policy": schema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(kubernetesPolicyPlatform),
				Description: "How the cluster is upgraded: `platform_schedule` (default: in the MCS-wide maintenance " +
					"window), `custom_schedule` (in `custom_window`) or `manual` (Customer-Managed Updates: you upgrade " +
					"with `release`). Changed in place without a deploy.",
				Validators: []validator.String{stringvalidator.OneOf(kubernetesPolicyPlatform, kubernetesPolicyCustom, kubernetesPolicyManual)},
			},
			"custom_window": kubernetesWindowSchema("The monthly maintenance window of a `custom_schedule`; required with it " +
				"and not allowed otherwise. It must fit the bounds of `mcs_kubernetes_lifecycle_settings`."),
			"acknowledge_customer_managed_updates": schema.BoolAttribute{
				Optional: true,
				Description: "Must be `true` with `update_policy = \"manual\"`: the customer accepts being responsible " +
					"for upgrading the cluster. Only sent to MCS.",
			},
			"deployment_name":           stableString("Globally unique `<customer slug>-<name>` the cluster is deployed as."),
			"customer":                  stableString("UUID of the customer the cluster belongs to (that of its virtual datacenters)."),
			"customer_name":             stableString("Name of the customer the cluster belongs to."),
			"network":                   stableString("UUID of the network MCS created for the cluster; null until the first deploy created it."),
			"network_name":              stableString("Name of the cluster network."),
			"network_prefix":            stableString("IPv4 prefix of the cluster network."),
			"load_balancer_pool":        stableString("UUID of the load balancer pool the deploy cut for the cluster."),
			"load_balancer_pool_prefix": stableString("Prefix of the cluster's load balancer pool, e.g. `203.0.113.16/28`."),
			"kubernetes_version":        stableString("Kubernetes version the cluster runs."),
			"talos_version":             stableString("Talos Linux version of the cluster's release."),
			"support_status":            stableString("`supported`, `upgrade_required` (the release is deprecated), `unsupported` (end of life) or `unknown`."),
			"api_endpoint":              stableString("URL of the cluster's Kubernetes API."),
			"api_address":               stableString("Virtual IPv4 address of the cluster API."),
			"proxy_url":                 stableString("URL of the MCS kubectl proxy for the cluster; null while the proxy is off."),
			"control_plane_nodes":       stableInt64("Number of control plane nodes."),
			"worker_nodes":              stableInt64("Number of workers over all node pools, including those of `mcs_kubernetes_node_pool`."),
			"node_pool_ids": schema.MapAttribute{
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "UUIDs of the node pools in `node_pools`, by name.",
				PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				Computed: true,
				Description: "`terraform`: only the MCS Terraform provider may change the cluster. A cluster imported " +
					"while MCS manages it (empty) is adopted by the next apply.",
				PlanModifiers: []planmodifier.String{managedByTerraform{}},
			},
			"next_maintenance_at": stableString("When the cluster's maintenance window next opens (Europe/Amsterdam); null with `manual`."),
			"dry_run": schema.BoolAttribute{
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
				Description: "Create the cluster in MCS and only check that its configuration renders: nothing is committed, " +
					"no pipeline runs and no infrastructure changes. The cluster is left `planned`, and changes to it are " +
					"again only checked. Set it to `false` afterwards to deploy the planned cluster in place; setting it to " +
					"`true` on a deployed cluster recreates it. A planned cluster cannot be upgraded.",
				PlanModifiers: []planmodifier.Bool{replaceClusterWhenReplanning()},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *KubernetesClusterResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig checks what MCS checks before queueing anything: the update policy and its
// window, the acknowledgement of Customer-Managed Updates, and unique pool names.
func (r *KubernetesClusterResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.UpdatePolicy.IsUnknown() && !config.CustomWindow.IsUnknown() {
		policy := config.UpdatePolicy.ValueString()
		if config.UpdatePolicy.IsNull() {
			policy = kubernetesPolicyPlatform
		}
		hasWindow := !config.CustomWindow.IsNull()
		switch {
		case policy == kubernetesPolicyCustom && !hasWindow:
			resp.Diagnostics.AddAttributeError(path.Root("custom_window"), "Missing custom_window",
				"`update_policy = \"custom_schedule\"` needs a `custom_window`.")
		case policy != kubernetesPolicyCustom && hasWindow:
			resp.Diagnostics.AddAttributeError(path.Root("custom_window"), "Invalid custom_window",
				"Only `update_policy = \"custom_schedule\"` has its own `custom_window`.")
		}
		if policy == kubernetesPolicyManual && !config.AcknowledgeCustomerManagedUpdates.IsUnknown() &&
			!config.AcknowledgeCustomerManagedUpdates.ValueBool() {
			resp.Diagnostics.AddAttributeError(path.Root("acknowledge_customer_managed_updates"), "Acknowledgement required",
				"`update_policy = \"manual\"` (Customer-Managed Updates) needs `acknowledge_customer_managed_updates = true`: "+
					"the customer becomes responsible for upgrading the cluster.")
		}
	}

	if known(config.NodePools) {
		var pools []kubernetesNodePoolSpecModel
		resp.Diagnostics.Append(config.NodePools.ElementsAs(ctx, &pools, false)...)
		seen := map[string]bool{}
		for i, p := range pools {
			if !known(p.Name) {
				continue
			}
			if seen[p.Name.ValueString()] {
				resp.Diagnostics.AddAttributeError(path.Root("node_pools").AtListIndex(i).AtName("name"), "Duplicate node pool",
					fmt.Sprintf("Node pool %q is listed more than once; pool names are unique within a cluster.", p.Name.ValueString()))
			}
			seen[p.Name.ValueString()] = true
		}
	}
}

// ModifyPlan marks the read-only attributes a planned change moves as unknown; the others keep
// their state value.
func (r *KubernetesClusterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !plan.Release.Equal(state.Release) {
		plan.KubernetesVersion = types.StringUnknown()
		plan.TalosVersion = types.StringUnknown()
		plan.SupportStatus = types.StringUnknown()
	}
	if !plan.LoadBalancerIpPool.Equal(state.LoadBalancerIpPool) || !plan.LoadBalancerPrefixLength.Equal(state.LoadBalancerPrefixLength) {
		plan.LoadBalancerPool = types.StringUnknown()
		plan.LoadBalancerPoolPrefix = types.StringUnknown()
	}
	if !plan.NodePools.Equal(state.NodePools) {
		plan.WorkerNodes = types.Int64Unknown()
		if !kubernetesPoolNamesEqual(ctx, plan.NodePools, state.NodePools) {
			plan.NodePoolIds = types.MapUnknown(types.StringType)
		}
	}
	if !plan.ProxyEnabled.Equal(state.ProxyEnabled) {
		plan.ProxyUrl = types.StringUnknown()
	}
	if !plan.UpdatePolicy.Equal(state.UpdatePolicy) || !plan.CustomWindow.Equal(state.CustomWindow) {
		plan.NextMaintenanceAt = types.StringUnknown()
	}
	if deploysPlanned(&plan, &state) {
		// The deploy pipeline reports these once it built the cluster.
		plan.KubernetesVersion = types.StringUnknown()
		plan.ApiEndpoint = types.StringUnknown()
		plan.ApiAddress = types.StringUnknown()
		plan.Network = types.StringUnknown()
		plan.NetworkName = types.StringUnknown()
		plan.NetworkPrefix = types.StringUnknown()
		plan.LoadBalancerPool = types.StringUnknown()
		plan.LoadBalancerPoolPrefix = types.StringUnknown()
	}
	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// deploysPlanned is whether the apply deploys a planned cluster: dry_run goes from true to false.
func deploysPlanned(plan, state *KubernetesClusterResourceModel) bool {
	return state.DryRun.ValueBool() && !plan.DryRun.IsUnknown() && !plan.DryRun.ValueBool()
}

func kubernetesPoolSpecs(ctx context.Context, l types.List, diags *diag.Diagnostics) []kubernetesNodePoolSpecModel {
	if !known(l) {
		return nil
	}
	var pools []kubernetesNodePoolSpecModel
	diags.Append(l.ElementsAs(ctx, &pools, false)...)
	return pools
}

func kubernetesPoolNamesEqual(ctx context.Context, a, b types.List) bool {
	var diags diag.Diagnostics
	pa, pb := kubernetesPoolSpecs(ctx, a, &diags), kubernetesPoolSpecs(ctx, b, &diags)
	if !known(a) || !known(b) || len(pa) != len(pb) {
		return false
	}
	names := map[string]bool{}
	for _, p := range pa {
		names[p.Name.ValueString()] = true
	}
	for _, p := range pb {
		if !names[p.Name.ValueString()] {
			return false
		}
	}
	return true
}

func kubernetesPoolSpecAPI(p kubernetesNodePoolSpecModel) kubernetesNodePoolSpecAPI {
	return kubernetesNodePoolSpecAPI{
		Name: p.Name.ValueString(), NodeCount: p.NodeCount.ValueInt64(), Cpu: p.Cpu.ValueInt64(),
		MemoryGb: p.MemoryGb.ValueInt64(), Nodestorage: p.Nodestorage.ValueInt64(),
	}
}

func kubernetesPoolSize(p kubernetesNodePoolSpecModel) kubernetesNodePoolSizeAPI {
	return kubernetesNodePoolSizeAPI{
		NodeCount: p.NodeCount.ValueInt64(), Cpu: p.Cpu.ValueInt64(),
		MemoryGb: p.MemoryGb.ValueInt64(), Nodestorage: p.Nodestorage.ValueInt64(),
	}
}

// kubernetesClusterFromAPI copies the API record into the model. node_pools holds the pools named
// in managed, in that order; nil managed (after an import) takes every pool of the cluster.
// The arguments MCS never returns (force_upgrade, acknowledge_customer_managed_updates) are left
// untouched.
func kubernetesClusterFromAPI(ctx context.Context, m *KubernetesClusterResourceModel, api *kubernetesClusterAPI, managed []string, diags *diag.Diagnostics) {
	m.Id = types.StringValue(api.Id)
	m.Name = types.StringValue(api.Name)
	m.Description = types.StringValue(api.Description)
	m.Domain = types.StringValue(api.Domain)
	if api.NewNetwork != nil {
		m.NewNetwork = types.ObjectValueMust(kubernetesNewNetworkAttrTypes, map[string]attr.Value{
			"network_pool": types.StringValue(api.NewNetwork.NetworkPool),
			"bitmask":      types.Int64Value(api.NewNetwork.Bitmask),
		})
	} else {
		m.NewNetwork = types.ObjectNull(kubernetesNewNetworkAttrTypes)
	}
	vdcs := make([]string, 0, len(api.VirtualDatacenters))
	for _, v := range api.VirtualDatacenters {
		vdcs = append(vdcs, v.Id)
	}
	m.VirtualDatacenters = stringList(vdcs)

	byName := map[string]kubernetesNodePoolAPI{}
	for _, p := range api.NodePools {
		byName[p.Name] = p
	}
	if managed == nil {
		for _, p := range api.NodePools {
			managed = append(managed, p.Name)
		}
	}
	specs := []kubernetesNodePoolSpecModel{}
	ids := map[string]string{}
	for _, name := range managed {
		p, ok := byName[name]
		if !ok {
			continue // removed outside Terraform: the next plan adds it again
		}
		specs = append(specs, kubernetesNodePoolSpecModel{
			Name: types.StringValue(p.Name), NodeCount: types.Int64Value(p.NodeCount), Cpu: types.Int64Value(p.Cpu),
			MemoryGb: types.Int64Value(p.MemoryGb), Nodestorage: types.Int64Value(p.Nodestorage),
		})
		ids[p.Name] = p.Id
	}
	pools, d := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: kubernetesNodePoolSpecAttrTypes}, specs)
	diags.Append(d...)
	m.NodePools = pools
	m.NodePoolIds = stringMap(ids)

	if api.Release != nil {
		m.Release = types.StringValue(api.Release.Id)
		m.TalosVersion = types.StringValue(api.Release.TalosVersion)
	} else {
		m.Release = types.StringNull()
		m.TalosVersion = types.StringNull()
	}
	m.ProxyEnabled = types.BoolValue(api.ProxyEnabled)
	tags := api.Tags
	if tags == nil {
		tags = map[string]string{}
	}
	m.Tags = stringMap(tags)
	m.LoadBalancerIpPool = strOrNull(api.LoadBalancerIpPool)
	m.LoadBalancerPrefixLength = types.Int64PointerValue(api.LoadBalancerPrefixLength)
	m.UpdatePolicy = types.StringValue(api.UpdatePolicy)
	m.CustomWindow = kubernetesWindowValue(api.CustomWindow)

	m.DeploymentName = types.StringValue(api.DeploymentName)
	m.Customer = types.StringValue(api.Customer)
	m.CustomerName = types.StringValue(api.CustomerName)
	m.Network = strOrNull(api.Network)
	if n := api.NetworkDetail; n != nil {
		m.NetworkName = types.StringValue(n.Name)
		m.NetworkPrefix = types.StringValue(n.Ipv4Prefix)
	} else {
		m.NetworkName = types.StringNull()
		m.NetworkPrefix = types.StringNull()
	}
	if p := api.LoadBalancerPool; p != nil {
		m.LoadBalancerPool = types.StringValue(p.Id)
		m.LoadBalancerPoolPrefix = types.StringValue(p.Prefix)
	} else {
		m.LoadBalancerPool = types.StringNull()
		m.LoadBalancerPoolPrefix = types.StringNull()
	}
	m.KubernetesVersion = types.StringValue(api.KubernetesVersion)
	m.SupportStatus = types.StringValue(api.SupportStatus)
	m.ApiEndpoint = types.StringValue(api.ApiEndpoint)
	m.ApiAddress = strOrNull(api.ApiAddress)
	m.ProxyUrl = strOrNull(api.ProxyUrl)
	m.ControlPlaneNodes = types.Int64Value(api.ControlPlane.Nodes)
	m.WorkerNodes = types.Int64Value(api.WorkerNodes)
	m.ManagedBy = types.StringValue(derefString(api.ManagedBy))
	m.NextMaintenanceAt = strOrNull(api.NextMaintenanceAt)
	// Kept as configured; only after an import is it not in state yet.
	if m.DryRun.IsNull() || m.DryRun.IsUnknown() {
		m.DryRun = types.BoolValue(api.State == kubernetesStatePlanned)
	}
}

// managedPoolNames lists the names in node_pools; nil when the list is not known (import).
func managedPoolNames(ctx context.Context, l types.List, diags *diag.Diagnostics) []string {
	if !known(l) {
		return nil
	}
	names := []string{}
	for _, p := range kubernetesPoolSpecs(ctx, l, diags) {
		names = append(names, p.Name.ValueString())
	}
	return names
}

func (r *KubernetesClusterResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	createTimeout, diags := plan.Timeouts.Create(ctx, kubernetesClusterCreateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	body := kubernetesClusterCreateAPI{
		Name:                     plan.Name.ValueString(),
		Description:              plan.Description.ValueString(),
		Domain:                   plan.Domain.ValueString(),
		ProxyEnabled:             plan.ProxyEnabled.ValueBool(),
		Release:                  stringPtr(plan.Release),
		Tags:                     mapToStrings(plan.Tags),
		LoadBalancerIpPool:       plan.LoadBalancerIpPool.ValueString(),
		LoadBalancerPrefixLength: plan.LoadBalancerPrefixLength.ValueInt64(),
		UpdatePolicy:             plan.UpdatePolicy.ValueString(),
		CustomWindow:             kubernetesWindowFromObject(plan.CustomWindow),
		AcknowledgeCustomerManagedUpdates: plan.UpdatePolicy.ValueString() == kubernetesPolicyManual &&
			plan.AcknowledgeCustomerManagedUpdates.ValueBool(),
		DryRun: plan.DryRun.ValueBool(),
	}
	if body.Tags == nil {
		body.Tags = map[string]string{}
	}
	if a := plan.NewNetwork.Attributes(); known(plan.NewNetwork) {
		body.NewNetwork = &kubernetesNewNetworkAPI{
			NetworkPool: a["network_pool"].(types.String).ValueString(),
			Bitmask:     a["bitmask"].(types.Int64).ValueInt64(),
		}
	}
	resp.Diagnostics.Append(plan.VirtualDatacenters.ElementsAs(ctx, &body.VirtualDatacenters, false)...)
	for _, p := range kubernetesPoolSpecs(ctx, plan.NodePools, &resp.Diagnostics) {
		body.NodePools = append(body.NodePools, kubernetesPoolSpecAPI(p))
	}
	if resp.Diagnostics.HasError() {
		return
	}
	managed := managedPoolNames(ctx, plan.NodePools, &resp.Diagnostics)

	// Sent once: a retried POST would be refused as a duplicate name after the first one queued
	// a deploy.
	var op kubernetesOperationAPIModel
	if err := r.client.PostOnce(waitCtx, kubernetesClustersPath, body, &op); err != nil {
		msg := fmt.Sprintf("The request failed and was not retried. If the error was a timeout or server error, check in "+
			"MCS whether the cluster was created before trying again.\n\n%s", kubernetesRefusal(err))
		resp.Diagnostics.AddError("Error creating Kubernetes cluster", msg)
		return
	}
	if op.Cluster == nil || op.Cluster.Id == "" {
		resp.Diagnostics.AddError("Error creating Kubernetes cluster",
			fmt.Sprintf("MCS accepted the cluster without returning it: %s", op.describe()))
		return
	}
	id := op.Cluster.Id

	final, waitErr := waitForKubernetesOperation(waitCtx, r.client, &op)
	var fresh kubernetesClusterAPI
	if err := r.client.Get(ctx, kubernetesClusterPath(id), &fresh); err != nil {
		if final.Cluster != nil && final.Cluster.Id == id {
			fresh = *final.Cluster
		} else {
			fresh = *op.Cluster
		}
		if waitErr == nil {
			waitErr = fmt.Errorf("reading the cluster after its deploy: %w", err)
		}
	}
	if waitErr == nil && fresh.State == kubernetesStateError {
		waitErr = fmt.Errorf("the deploy finished, but the cluster is in error: %s", fresh.ErrorMessage)
	}
	if waitErr == nil && plan.DryRun.ValueBool() && fresh.State == kubernetesStatePlanned && fresh.ErrorMessage != "" {
		waitErr = fmt.Errorf("the dry run found a problem: %s", fresh.ErrorMessage)
	}
	kubernetesClusterFromAPI(ctx, &plan, &fresh, managed, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if waitErr != nil {
		// The cluster exists in MCS: it stays in state, so Terraform marks it tainted and the next
		// apply destroys it and creates it again.
		resp.Diagnostics.AddError("Error creating Kubernetes cluster",
			fmt.Sprintf("Cluster %s was created but its deploy did not complete. It is saved as tainted and will be "+
				"replaced on the next apply.\n\n%s", id, waitErr))
	}
}

func (r *KubernetesClusterResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var api kubernetesClusterAPI
	if err := r.client.Get(ctx, kubernetesClusterPath(state.Id.ValueString()), &api); err != nil {
		if apiclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading Kubernetes cluster", err.Error())
		return
	}
	managed := managedPoolNames(ctx, state.NodePools, &resp.Diagnostics)
	kubernetesClusterFromAPI(ctx, &state, &api, managed, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// clusterPatch is the PATCH body for what changed between state and plan; nil when nothing did.
func clusterPatch(plan, state *KubernetesClusterResourceModel) map[string]interface{} {
	body := map[string]interface{}{}
	if !plan.Description.Equal(state.Description) {
		body["description"] = plan.Description.ValueString()
	}
	if !plan.ProxyEnabled.Equal(state.ProxyEnabled) {
		body["proxy_enabled"] = plan.ProxyEnabled.ValueBool()
	}
	if known(plan.Tags) && !plan.Tags.Equal(state.Tags) {
		body["tags"] = mapToStrings(plan.Tags)
		if body["tags"] == nil {
			body["tags"] = map[string]string{}
		}
	}
	if !plan.UpdatePolicy.Equal(state.UpdatePolicy) || !plan.CustomWindow.Equal(state.CustomWindow) {
		body["update_policy"] = plan.UpdatePolicy.ValueString()
		body["custom_window"] = kubernetesWindowFromObject(plan.CustomWindow)
		if plan.UpdatePolicy.ValueString() == kubernetesPolicyManual && plan.AcknowledgeCustomerManagedUpdates.ValueBool() {
			body["acknowledge_customer_managed_updates"] = true
		}
	}
	// MCS takes the pool choice as a pair.
	if !plan.LoadBalancerIpPool.Equal(state.LoadBalancerIpPool) || !plan.LoadBalancerPrefixLength.Equal(state.LoadBalancerPrefixLength) {
		body["load_balancer_ip_pool"] = plan.LoadBalancerIpPool.ValueString()
		body["load_balancer_prefix_length"] = plan.LoadBalancerPrefixLength.ValueInt64()
	}
	if state.ManagedBy.ValueString() != apiclient.ManagedByTerraform {
		// Adopt a cluster imported while MCS managed it (ADR-0044).
		body["managed_by"] = apiclient.ManagedByTerraform
	}
	if len(body) == 0 {
		return nil
	}
	return body
}

func (r *KubernetesClusterResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	updateTimeout, diags := plan.Timeouts.Update(ctx, kubernetesClusterUpdateTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	id := state.Id.ValueString()

	// What this apply manages from now on: the planned pools and, until a removal succeeded, the
	// state's, so a failure part-way keeps tracking every pool it may have touched.
	managed := managedPoolNames(ctx, plan.NodePools, &resp.Diagnostics)
	for _, n := range managedPoolNames(ctx, state.NodePools, &resp.Diagnostics) {
		if !containsString(managed, n) {
			managed = append(managed, n)
		}
	}
	fail := func(summary string, err error) {
		r.saveAfterFailure(ctx, id, &state, managed, resp)
		resp.Diagnostics.AddError(summary, err.Error())
	}

	// 1. The cluster itself: one PATCH, which runs the deploy when it changes the deployed
	// configuration (proxy, tags, load balancer pool).
	if body := clusterPatch(&plan, &state); body != nil {
		var raw json.RawMessage
		if err := r.client.Patch(waitCtx, kubernetesClusterPath(id), body, &raw); err != nil {
			fail("Error changing Kubernetes cluster", fmt.Errorf("%s", kubernetesRefusal(err)))
			return
		}
		if err := r.waitIfQueued(waitCtx, raw); err != nil {
			fail("Error changing Kubernetes cluster", err)
			return
		}
	}

	// 2. Node pools: add, then resize, then remove, so the cluster keeps at least one pool. Each
	// change runs the deploy; MCS refuses a second change while one runs.
	planPools := kubernetesPoolSpecs(ctx, plan.NodePools, &resp.Diagnostics)
	statePools := map[string]kubernetesNodePoolSpecModel{}
	for _, p := range kubernetesPoolSpecs(ctx, state.NodePools, &resp.Diagnostics) {
		statePools[p.Name.ValueString()] = p
	}
	poolIDs := mapToStrings(state.NodePoolIds)
	if resp.Diagnostics.HasError() {
		return
	}
	planned := map[string]bool{}
	for _, p := range planPools {
		name := p.Name.ValueString()
		planned[name] = true
		if _, ok := statePools[name]; ok {
			continue
		}
		body := struct {
			kubernetesNodePoolSpecAPI
			Cluster string `json:"cluster"`
		}{kubernetesPoolSpecAPI(p), id}
		if err := runKubernetesChange(waitCtx, r.client, "POST", kubernetesNodePoolsPath, body); err != nil {
			fail("Error adding Kubernetes node pool "+name, err)
			return
		}
	}
	for _, p := range planPools {
		name := p.Name.ValueString()
		old, ok := statePools[name]
		if !ok || (old.NodeCount.Equal(p.NodeCount) && old.Cpu.Equal(p.Cpu) && old.MemoryGb.Equal(p.MemoryGb) && old.Nodestorage.Equal(p.Nodestorage)) {
			continue
		}
		poolID, err := r.poolID(ctx, id, name, poolIDs)
		if err != nil {
			fail("Error resizing Kubernetes node pool "+name, err)
			return
		}
		if err := runKubernetesChange(waitCtx, r.client, "PATCH", kubernetesNodePoolPath(poolID), kubernetesPoolSize(p)); err != nil {
			fail("Error resizing Kubernetes node pool "+name, err)
			return
		}
	}
	for name := range statePools {
		if planned[name] {
			continue
		}
		poolID, err := r.poolID(ctx, id, name, poolIDs)
		if err != nil {
			fail("Error removing Kubernetes node pool "+name, err)
			return
		}
		if err := runKubernetesChange(waitCtx, r.client, "DELETE", kubernetesNodePoolPath(poolID), nil); err != nil {
			fail("Error removing Kubernetes node pool "+name, err)
			return
		}
	}
	managed = managedPoolNames(ctx, plan.NodePools, &resp.Diagnostics)

	// 3. Deploy the planned cluster, when dry_run went from true to false: after the changes
	// above, which were only checked while it was planned, so the deploy builds all of them.
	if deploysPlanned(&plan, &state) {
		if err := runKubernetesChange(waitCtx, r.client, "POST", kubernetesClusterPath(id)+"deploy/", nil); err != nil {
			fail("Error deploying planned Kubernetes cluster", err)
			return
		}
	}

	// 4. Upgrade now, when release changed.
	if known(plan.Release) && !plan.Release.Equal(state.Release) {
		body := map[string]interface{}{"to_release": plan.Release.ValueString()}
		if plan.ForceUpgrade.ValueBool() {
			body["force"] = true
		}
		var op kubernetesOperationAPIModel
		if err := r.client.PostOnce(waitCtx, kubernetesClusterPath(id)+"upgrades/", body, &op); err != nil {
			fail("Error upgrading Kubernetes cluster", fmt.Errorf("the upgrade request failed and was not retried.\n\n%s", kubernetesRefusal(err)))
			return
		}
		if _, err := waitForKubernetesOperation(waitCtx, r.client, &op); err != nil {
			fail("Error upgrading Kubernetes cluster", err)
			return
		}
	}

	var fresh kubernetesClusterAPI
	if err := r.client.Get(ctx, kubernetesClusterPath(id), &fresh); err != nil {
		fail("Error reading Kubernetes cluster after update", err)
		return
	}
	kubernetesClusterFromAPI(ctx, &plan, &fresh, managed, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if fresh.State == kubernetesStateError {
		resp.Diagnostics.AddError("Kubernetes cluster is in error", fresh.ErrorMessage)
	}
}

// runKubernetesChange sends one change that answers 202 with an operation, and waits for it.
// POST is sent once: a retry could queue a second change.
func runKubernetesChange(ctx context.Context, c *apiclient.Client, method, p string, body interface{}) error {
	var op kubernetesOperationAPIModel
	var err error
	switch method {
	case "POST":
		err = c.PostOnce(ctx, p, body, &op)
	case "PATCH":
		err = c.Patch(ctx, p, body, &op)
	case "DELETE":
		err = c.DeleteWithResult(ctx, p, &op)
	default:
		return fmt.Errorf("unsupported method %s", method)
	}
	if err != nil {
		return fmt.Errorf("%s", kubernetesRefusal(err))
	}
	_, err = waitForKubernetesOperation(ctx, c, &op)
	return err
}

// waitIfQueued waits for the deploy a cluster PATCH queued (202 with an operation); a 200 with
// the cluster changed nothing that needs a deploy.
func (r *KubernetesClusterResource) waitIfQueued(ctx context.Context, raw json.RawMessage) error {
	var probe struct {
		JobID *int64 `json:"job_id"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil || probe.JobID == nil {
		return nil
	}
	var op kubernetesOperationAPIModel
	if err := json.Unmarshal(raw, &op); err != nil {
		return fmt.Errorf("decoding the queued change: %w", err)
	}
	_, err := waitForKubernetesOperation(ctx, r.client, &op)
	return err
}

// poolID finds a managed pool's UUID: from state, or from MCS when state does not have it.
func (r *KubernetesClusterResource) poolID(ctx context.Context, clusterID, name string, known map[string]string) (string, error) {
	if id := known[name]; id != "" {
		return id, nil
	}
	var cluster kubernetesClusterAPI
	if err := r.client.Get(ctx, kubernetesClusterPath(clusterID), &cluster); err != nil {
		return "", err
	}
	for _, p := range cluster.NodePools {
		if p.Name == name {
			return p.Id, nil
		}
	}
	return "", fmt.Errorf("the cluster has no node pool %q", name)
}

// saveAfterFailure stores the cluster as MCS has it after a failed update, so state matches what
// was applied and the next plan shows what is left to do.
func (r *KubernetesClusterResource) saveAfterFailure(ctx context.Context, id string, state *KubernetesClusterResourceModel, managed []string, resp *resource.UpdateResponse) {
	var fresh kubernetesClusterAPI
	if err := r.client.Get(ctx, kubernetesClusterPath(id), &fresh); err != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
		return
	}
	saved := *state
	if saved.DryRun.ValueBool() && fresh.State != kubernetesStatePlanned {
		// Its deploy started: it is no longer planned, and the next apply must not deploy it again.
		saved.DryRun = types.BoolValue(false)
	}
	kubernetesClusterFromAPI(ctx, &saved, &fresh, managed, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &saved)...)
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func (r *KubernetesClusterResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KubernetesClusterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteTimeout, diags := state.Timeouts.Delete(ctx, kubernetesClusterDeleteTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	p := kubernetesClusterPath(state.Id.ValueString())
	var op kubernetesOperationAPIModel
	err := r.client.DeleteWithResult(waitCtx, p, &op)
	switch {
	case apiclient.IsNotFound(err):
		return
	case err != nil:
		resp.Diagnostics.AddError("Error deleting Kubernetes cluster", kubernetesRefusal(err))
		return
	}
	if _, err := waitForKubernetesOperation(waitCtx, r.client, &op); err != nil {
		resp.Diagnostics.AddError("Error deleting Kubernetes cluster", err.Error())
		return
	}
	if err := waitForGone(waitCtx, r.client, p, "Kubernetes cluster "+state.Id.ValueString()); err != nil {
		resp.Diagnostics.AddError("Error deleting Kubernetes cluster", err.Error())
	}
}

func (r *KubernetesClusterResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
