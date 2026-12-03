package provider

import (
	"context"
	"fmt"
	"time"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &KubernetesNodePoolResource{}
	_ resource.ResourceWithImportState = &KubernetesNodePoolResource{}
	_ resource.ResourceWithModifyPlan  = &KubernetesNodePoolResource{}
)

const kubernetesNodePoolTimeout = 60 * time.Minute

type KubernetesNodePoolResource struct {
	client *apiclient.Client
}

type KubernetesNodePoolResourceModel struct {
	Id                 types.String   `tfsdk:"id"`
	Cluster            types.String   `tfsdk:"cluster"`
	Name               types.String   `tfsdk:"name"`
	NodeCount          types.Int64    `tfsdk:"node_count"`
	Cpu                types.Int64    `tfsdk:"cpu"`
	MemoryGb           types.Int64    `tfsdk:"memory_gb"`
	Nodestorage        types.Int64    `tfsdk:"nodestorage"`
	OsDiskGb           types.Int64    `tfsdk:"os_disk_gb"`
	VirtualDatacenters types.List     `tfsdk:"virtual_datacenters"`
	Timeouts           timeouts.Value `tfsdk:"timeouts"`
}

func NewKubernetesNodePoolResource() resource.Resource {
	return &KubernetesNodePoolResource{}
}

func (r *KubernetesNodePoolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_node_pool"
}

func kubernetesWorkerSharesSchema() schema.ListNestedAttribute {
	return schema.ListNestedAttribute{
		Computed:    true,
		Description: "How many of the pool's workers each of the cluster's virtual datacenters hosts, in placement order.",
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":    schema.StringAttribute{Computed: true, Description: "UUID of the virtual datacenter."},
			"name":  schema.StringAttribute{Computed: true, Description: "Name of the virtual datacenter."},
			"nodes": schema.Int64Attribute{Computed: true, Description: "Workers of the pool it hosts."},
		}},
	}
}

func (r *KubernetesNodePoolResource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manages one worker node pool of an MCS Kubernetes cluster, outside the cluster's own `node_pools`. " +
			"Every change runs the cluster's deploy pipeline; Terraform waits for it to finish.",
		Attributes: map[string]schema.Attribute{
			"id": stableString("UUID of the node pool."),
			"cluster": schema.StringAttribute{
				Required:      true,
				Description:   "UUID of the Kubernetes cluster (`mcs_kubernetes_cluster.x.id`). Changing it recreates the pool.",
				Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required: true,
				Description: "Pool name, unique within the cluster: a DNS label of at most 40 characters. It must not be " +
					"one of the cluster's `node_pools`. Changing it recreates the pool.",
				Validators:    kubernetesNameValidators(),
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"node_count": schema.Int64Attribute{
				Required:    true,
				Description: "Workers in the pool, spread round-robin over the cluster's virtual datacenters. Scaled in place.",
				Validators:  []validator.Int64{int64validator.Between(1, 32767)},
			},
			"cpu": schema.Int64Attribute{
				Required:    true,
				Description: "vCPUs per worker; one of `mcs_kubernetes_node_sizes.worker_cpu_choices`. Changed in place.",
				Validators:  []validator.Int64{int64validator.Between(1, 32767)},
			},
			"memory_gb": schema.Int64Attribute{
				Required:    true,
				Description: "Memory (GB) per worker; one of `mcs_kubernetes_node_sizes.worker_memory_gb_choices`. Changed in place.",
				Validators:  []validator.Int64{int64validator.Between(1, 32767)},
			},
			"nodestorage": schema.Int64Attribute{
				Required: true,
				Description: "Node storage (GB) per worker besides the OS disk: a multiple of the endpoints' " +
					"`nodestorage_step`, at most their smallest `data_disk_max_size`. Changed in place.",
				Validators: []validator.Int64{int64validator.Between(0, 2147483647)},
			},
			"os_disk_gb":          stableInt64("Size (GB) of each worker's OS disk."),
			"virtual_datacenters": kubernetesWorkerSharesSchema(),
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{Create: true, Update: true, Delete: true}),
		},
	}
}

func (r *KubernetesNodePoolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan keeps the workers' spread over the virtual datacenters unless node_count changes.
func (r *KubernetesNodePoolResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state KubernetesNodePoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.NodeCount.Equal(state.NodeCount) && plan.Cluster.Equal(state.Cluster) {
		plan.VirtualDatacenters = state.VirtualDatacenters
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
	}
}

func kubernetesNodePoolFromAPI(m *KubernetesNodePoolResourceModel, api *kubernetesNodePoolAPI) {
	m.Id = types.StringValue(api.Id)
	m.Cluster = types.StringValue(api.Cluster)
	m.Name = types.StringValue(api.Name)
	m.NodeCount = types.Int64Value(api.NodeCount)
	m.Cpu = types.Int64Value(api.Cpu)
	m.MemoryGb = types.Int64Value(api.MemoryGb)
	m.Nodestorage = types.Int64Value(api.Nodestorage)
	m.OsDiskGb = types.Int64Value(api.OsDiskGb)
	m.VirtualDatacenters = kubernetesWorkerShares(api.VirtualDatacenters)
}

func (r *KubernetesNodePoolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KubernetesNodePoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	createTimeout, diags := plan.Timeouts.Create(ctx, kubernetesNodePoolTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	body := struct {
		kubernetesNodePoolSpecAPI
		Cluster string `json:"cluster"`
	}{kubernetesNodePoolSpecAPI{
		Name: plan.Name.ValueString(), NodeCount: plan.NodeCount.ValueInt64(), Cpu: plan.Cpu.ValueInt64(),
		MemoryGb: plan.MemoryGb.ValueInt64(), Nodestorage: plan.Nodestorage.ValueInt64(),
	}, plan.Cluster.ValueString()}

	var op kubernetesOperationAPIModel
	if err := r.client.PostOnce(waitCtx, kubernetesNodePoolsPath, body, &op); err != nil {
		resp.Diagnostics.AddError("Error creating Kubernetes node pool",
			fmt.Sprintf("The request failed and was not retried. If the error was a timeout or server error, check in "+
				"MCS whether the pool was added before trying again.\n\n%s", kubernetesRefusal(err)))
		return
	}
	if op.NodePool == nil || op.NodePool.Id == "" {
		resp.Diagnostics.AddError("Error creating Kubernetes node pool",
			fmt.Sprintf("MCS accepted the pool without returning it: %s", op.describe()))
		return
	}
	saved := *op.NodePool

	_, waitErr := waitForKubernetesOperation(waitCtx, r.client, &op)
	var fresh kubernetesNodePoolAPI
	if err := r.client.Get(ctx, kubernetesNodePoolPath(saved.Id), &fresh); err != nil {
		fresh = saved
		if waitErr == nil {
			waitErr = fmt.Errorf("reading the node pool after its deploy: %w", err)
		}
	}
	kubernetesNodePoolFromAPI(&plan, &fresh)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	if waitErr != nil {
		// MCS saved the pool before queueing the deploy: keep it in state, so Terraform marks it
		// tainted and the next apply removes it and adds it again.
		resp.Diagnostics.AddError("Error creating Kubernetes node pool",
			fmt.Sprintf("Node pool %s was added but the deploy did not complete. It is saved as tainted and will be "+
				"replaced on the next apply.\n\n%s", saved.Id, waitErr))
	}
}

func (r *KubernetesNodePoolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KubernetesNodePoolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var api kubernetesNodePoolAPI
	if err := r.client.Get(ctx, kubernetesNodePoolPath(state.Id.ValueString()), &api); err != nil {
		if apiclient.IsNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading Kubernetes node pool", err.Error())
		return
	}
	kubernetesNodePoolFromAPI(&state, &api)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *KubernetesNodePoolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state KubernetesNodePoolResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.Id.ValueString()

	if !plan.NodeCount.Equal(state.NodeCount) || !plan.Cpu.Equal(state.Cpu) ||
		!plan.MemoryGb.Equal(state.MemoryGb) || !plan.Nodestorage.Equal(state.Nodestorage) {
		updateTimeout, diags := plan.Timeouts.Update(ctx, kubernetesNodePoolTimeout)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		waitCtx, cancel := context.WithTimeout(ctx, updateTimeout)
		defer cancel()
		body := kubernetesNodePoolSizeAPI{
			NodeCount: plan.NodeCount.ValueInt64(), Cpu: plan.Cpu.ValueInt64(),
			MemoryGb: plan.MemoryGb.ValueInt64(), Nodestorage: plan.Nodestorage.ValueInt64(),
		}
		if err := runKubernetesChange(waitCtx, r.client, "PATCH", kubernetesNodePoolPath(id), body); err != nil {
			// MCS saved the new size; read it back so state matches MCS.
			var fresh kubernetesNodePoolAPI
			if getErr := r.client.Get(ctx, kubernetesNodePoolPath(id), &fresh); getErr == nil {
				kubernetesNodePoolFromAPI(&state, &fresh)
			}
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			resp.Diagnostics.AddError("Error changing Kubernetes node pool", err.Error())
			return
		}
	}

	var fresh kubernetesNodePoolAPI
	if err := r.client.Get(ctx, kubernetesNodePoolPath(id), &fresh); err != nil {
		resp.Diagnostics.AddError("Error reading Kubernetes node pool after update", err.Error())
		return
	}
	kubernetesNodePoolFromAPI(&plan, &fresh)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesNodePoolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KubernetesNodePoolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	deleteTimeout, diags := state.Timeouts.Delete(ctx, kubernetesNodePoolTimeout)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	waitCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	p := kubernetesNodePoolPath(state.Id.ValueString())
	var op kubernetesOperationAPIModel
	err := r.client.DeleteWithResult(waitCtx, p, &op)
	switch {
	case apiclient.IsNotFound(err):
		return
	case err != nil:
		resp.Diagnostics.AddError("Error deleting Kubernetes node pool", kubernetesRefusal(err))
		return
	}
	if _, err := waitForKubernetesOperation(waitCtx, r.client, &op); err != nil {
		resp.Diagnostics.AddError("Error deleting Kubernetes node pool", err.Error())
	}
}

func (r *KubernetesNodePoolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
