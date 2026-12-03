package provider

import (
	"context"
	"fmt"
	"net/url"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Data sources of the v3 Kubernetes API.

// kubernetesDataSource is the shared Configure of the Kubernetes data sources.
type kubernetesDataSource struct {
	client *apiclient.Client
}

func (d *kubernetesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*apiclient.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *apiclient.Client, got %T", req.ProviderData))
		return
	}
	d.client = client
}

func dsFloat64(desc string) schema.Float64Attribute {
	return schema.Float64Attribute{Computed: true, Description: desc}
}

func dsStringList(desc string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: desc}
}

func dsInt64List(desc string) schema.ListAttribute {
	return schema.ListAttribute{Computed: true, ElementType: types.Int64Type, Description: desc}
}

func dsWindow(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Computed:    true,
		Description: desc,
		Attributes: map[string]schema.Attribute{
			"week_of_month":  dsString("`first`, `second`, `third`, `fourth` or `last`."),
			"weekday":        dsInt64("`0` = Monday .. `6` = Sunday."),
			"start_time":     dsString("Start time, `HH:MM` (Europe/Amsterdam)."),
			"duration_hours": dsInt64("Length in hours."),
		},
	}
}

func int64Slice(xs []int64) []types.Int64 {
	out := make([]types.Int64, 0, len(xs))
	for _, x := range xs {
		out = append(out, types.Int64Value(x))
	}
	return out
}

func stringSlice(xs []string) []types.String {
	out := make([]types.String, 0, len(xs))
	for _, x := range xs {
		out = append(out, types.StringValue(x))
	}
	return out
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_cluster
// ---------------------------------------------------------------------------

type KubernetesClusterDataSource struct{ kubernetesDataSource }

type kubernetesClusterDSModel struct {
	Id                       types.String                 `tfsdk:"id"`
	Name                     types.String                 `tfsdk:"name"`
	Description              types.String                 `tfsdk:"description"`
	DeploymentName           types.String                 `tfsdk:"deployment_name"`
	Customer                 types.String                 `tfsdk:"customer"`
	CustomerName             types.String                 `tfsdk:"customer_name"`
	Domain                   types.String                 `tfsdk:"domain"`
	Network                  types.String                 `tfsdk:"network"`
	NetworkName              types.String                 `tfsdk:"network_name"`
	NetworkPrefix            types.String                 `tfsdk:"network_prefix"`
	NetworkPlacement         types.String                 `tfsdk:"network_placement"`
	VirtualDatacenters       []kubernetesPlacementDSModel `tfsdk:"virtual_datacenters"`
	NodePools                []kubernetesNodePoolDSModel  `tfsdk:"node_pools"`
	ControlPlaneNodes        types.Int64                  `tfsdk:"control_plane_nodes"`
	ControlPlaneCpu          types.Int64                  `tfsdk:"control_plane_cpu"`
	ControlPlaneMemoryGb     types.Int64                  `tfsdk:"control_plane_memory_gb"`
	WorkerNodes              types.Int64                  `tfsdk:"worker_nodes"`
	Release                  types.String                 `tfsdk:"release"`
	KubernetesVersion        types.String                 `tfsdk:"kubernetes_version"`
	TalosVersion             types.String                 `tfsdk:"talos_version"`
	SupportStatus            types.String                 `tfsdk:"support_status"`
	UpgradeFailed            types.Bool                   `tfsdk:"upgrade_failed"`
	LoadBalancerIpPool       types.String                 `tfsdk:"load_balancer_ip_pool"`
	LoadBalancerPrefixLength types.Int64                  `tfsdk:"load_balancer_prefix_length"`
	LoadBalancerPool         types.String                 `tfsdk:"load_balancer_pool"`
	LoadBalancerPoolPrefix   types.String                 `tfsdk:"load_balancer_pool_prefix"`
	ProxyEnabled             types.Bool                   `tfsdk:"proxy_enabled"`
	ProxyUrl                 types.String                 `tfsdk:"proxy_url"`
	Tags                     types.Map                    `tfsdk:"tags"`
	ManagedBy                types.String                 `tfsdk:"managed_by"`
	UpdatePolicy             types.String                 `tfsdk:"update_policy"`
	CustomWindow             types.Object                 `tfsdk:"custom_window"`
	NextMaintenanceAt        types.String                 `tfsdk:"next_maintenance_at"`
	ApiEndpoint              types.String                 `tfsdk:"api_endpoint"`
	ApiAddress               types.String                 `tfsdk:"api_address"`
}

type kubernetesPlacementDSModel struct {
	Id                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	ControlPlaneNodes types.Int64  `tfsdk:"control_plane_nodes"`
}

type kubernetesNodePoolDSModel struct {
	Id          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	NodeCount   types.Int64  `tfsdk:"node_count"`
	Cpu         types.Int64  `tfsdk:"cpu"`
	MemoryGb    types.Int64  `tfsdk:"memory_gb"`
	Nodestorage types.Int64  `tfsdk:"nodestorage"`
	OsDiskGb    types.Int64  `tfsdk:"os_disk_gb"`
}

func NewKubernetesClusterDataSource() datasource.DataSource {
	return &KubernetesClusterDataSource{}
}

func (d *KubernetesClusterDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_cluster"
}

func (d *KubernetesClusterDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up one MCS Kubernetes cluster by `id` or `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "UUID of the cluster. Exactly one of `id` and `name`.",
				Validators: []validator.String{stringvalidator.ExactlyOneOf(
					path.MatchRoot("id"), path.MatchRoot("name"))},
			},
			"name": schema.StringAttribute{
				Optional: true, Computed: true,
				Description: "Exact name of the cluster. Exactly one of `id` and `name`.",
			},
			"description":             dsString("What the cluster is for."),
			"deployment_name":         dsString("Globally unique `<customer slug>-<name>` the cluster is deployed as."),
			"customer":                dsString("UUID of the customer the cluster belongs to."),
			"customer_name":           dsString("Name of the customer."),
			"domain":                  dsString("UUID of the domain the cluster network belongs to."),
			"network":                 dsString("UUID of the cluster network."),
			"network_name":            dsString("Name of the cluster network."),
			"network_prefix":          dsString("IPv4 prefix of the cluster network."),
			"network_placement":       dsString("Placement the cluster network was created with: `standard` or `kubernetes`."),
			"control_plane_nodes":     dsInt64("Number of control plane nodes."),
			"control_plane_cpu":       dsInt64("vCPUs per control plane node."),
			"control_plane_memory_gb": dsInt64("Memory (GB) per control plane node."),
			"worker_nodes":            dsInt64("Number of workers over all node pools."),
			"virtual_datacenters": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Virtual datacenters the cluster spans, in placement order.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                  dsString("UUID of the virtual datacenter."),
					"name":                dsString("Name of the virtual datacenter."),
					"control_plane_nodes": dsInt64("Control plane nodes it hosts."),
				}},
			},
			"node_pools": schema.ListNestedAttribute{
				Computed:    true,
				Description: "Every worker node pool of the cluster.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          dsString("UUID of the pool."),
					"name":        dsString("Pool name."),
					"node_count":  dsInt64("Workers in the pool."),
					"cpu":         dsInt64("vCPUs per worker."),
					"memory_gb":   dsInt64("Memory (GB) per worker."),
					"nodestorage": dsInt64("Node storage (GB) per worker."),
					"os_disk_gb":  dsInt64("OS disk (GB) per worker."),
				}},
			},
			"release":                     dsString("UUID of the cluster's release."),
			"kubernetes_version":          dsString("Kubernetes version the cluster runs."),
			"talos_version":               dsString("Talos Linux version of the release."),
			"support_status":              dsString("`supported`, `upgrade_required`, `unsupported` or `unknown`."),
			"upgrade_failed":              dsBool("Whether the latest upgrade failed; only MCS staff can retry or upgrade it then."),
			"load_balancer_ip_pool":       dsString("UUID of the IP pool the load balancer pool is cut from."),
			"load_balancer_prefix_length": dsInt64("Prefix length of the load balancer pool."),
			"load_balancer_pool":          dsString("UUID of the cluster's load balancer pool."),
			"load_balancer_pool_prefix":   dsString("Prefix of the cluster's load balancer pool."),
			"proxy_enabled":               dsBool("Whether kubectl access through the MCS proxy is on."),
			"proxy_url":                   dsString("URL of the MCS kubectl proxy; null while it is off."),
			"tags":                        schema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Tags of the cluster."},
			"managed_by":                  dsString("`terraform` when only the Terraform provider may change the cluster; empty otherwise."),
			"update_policy":               dsString("`platform_schedule`, `custom_schedule` or `manual`."),
			"custom_window":               dsWindow("The custom maintenance window; null unless `custom_schedule`."),
			"next_maintenance_at":         dsString("When the maintenance window next opens; null with `manual`."),
			"api_endpoint":                dsString("URL of the cluster's Kubernetes API."),
			"api_address":                 dsString("Virtual IPv4 address of the cluster API."),
		},
	}
}

func (d *KubernetesClusterDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config kubernetesClusterDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var api kubernetesClusterAPI
	if id := config.Id.ValueString(); id != "" {
		if err := d.client.Get(ctx, kubernetesClusterPath(id), &api); err != nil {
			resp.Diagnostics.AddError("Error reading Kubernetes cluster", err.Error())
			return
		}
	} else {
		name := config.Name.ValueString()
		items, err := listAll[kubernetesClusterAPI](ctx, d.client, kubernetesClustersPath+"?name="+url.QueryEscape(name))
		if err != nil {
			resp.Diagnostics.AddError("Error listing Kubernetes clusters", err.Error())
			return
		}
		var found []kubernetesClusterAPI
		for _, c := range items {
			if c.Name == name {
				found = append(found, c)
			}
		}
		if len(found) != 1 {
			resp.Diagnostics.AddError("Kubernetes cluster not found",
				fmt.Sprintf("Expected one Kubernetes cluster named %q, found %d.", name, len(found)))
			return
		}
		api = found[0]
	}

	m := kubernetesClusterDSModel{
		Id: types.StringValue(api.Id), Name: types.StringValue(api.Name), Description: types.StringValue(api.Description),
		DeploymentName: types.StringValue(api.DeploymentName), Customer: types.StringValue(api.Customer),
		CustomerName: types.StringValue(api.CustomerName), Domain: types.StringValue(api.Domain),
		Network: strOrNull(api.Network), NetworkPlacement: strOrNull(api.NetworkPlacement),
		ControlPlaneNodes: types.Int64Value(api.ControlPlane.Nodes), ControlPlaneCpu: types.Int64Value(api.ControlPlane.Cpu),
		ControlPlaneMemoryGb: types.Int64Value(api.ControlPlane.MemoryGb), WorkerNodes: types.Int64Value(api.WorkerNodes),
		KubernetesVersion: types.StringValue(api.KubernetesVersion), SupportStatus: types.StringValue(api.SupportStatus),
		UpgradeFailed: types.BoolValue(api.UpgradeFailed), LoadBalancerIpPool: strOrNull(api.LoadBalancerIpPool),
		LoadBalancerPrefixLength: types.Int64PointerValue(api.LoadBalancerPrefixLength),
		ProxyEnabled:             types.BoolValue(api.ProxyEnabled), ProxyUrl: strOrNull(api.ProxyUrl),
		Tags: stringMap(api.Tags), ManagedBy: types.StringValue(derefString(api.ManagedBy)),
		UpdatePolicy: types.StringValue(api.UpdatePolicy), CustomWindow: kubernetesWindowValue(api.CustomWindow),
		NextMaintenanceAt: strOrNull(api.NextMaintenanceAt), ApiEndpoint: types.StringValue(api.ApiEndpoint),
		ApiAddress:         strOrNull(api.ApiAddress),
		VirtualDatacenters: []kubernetesPlacementDSModel{}, NodePools: []kubernetesNodePoolDSModel{},
		NetworkName: types.StringNull(), NetworkPrefix: types.StringNull(),
		Release: types.StringNull(), TalosVersion: types.StringNull(),
		LoadBalancerPool: types.StringNull(), LoadBalancerPoolPrefix: types.StringNull(),
	}
	if n := api.NetworkDetail; n != nil {
		m.NetworkName, m.NetworkPrefix = types.StringValue(n.Name), types.StringValue(n.Ipv4Prefix)
	}
	if rel := api.Release; rel != nil {
		m.Release, m.TalosVersion = types.StringValue(rel.Id), types.StringValue(rel.TalosVersion)
	}
	if p := api.LoadBalancerPool; p != nil {
		m.LoadBalancerPool, m.LoadBalancerPoolPrefix = types.StringValue(p.Id), types.StringValue(p.Prefix)
	}
	for _, v := range api.VirtualDatacenters {
		m.VirtualDatacenters = append(m.VirtualDatacenters, kubernetesPlacementDSModel{
			Id: types.StringValue(v.Id), Name: types.StringValue(v.Name), ControlPlaneNodes: types.Int64Value(v.ControlPlaneNodes),
		})
	}
	for _, p := range api.NodePools {
		m.NodePools = append(m.NodePools, kubernetesNodePoolDSModel{
			Id: types.StringValue(p.Id), Name: types.StringValue(p.Name), NodeCount: types.Int64Value(p.NodeCount),
			Cpu: types.Int64Value(p.Cpu), MemoryGb: types.Int64Value(p.MemoryGb),
			Nodestorage: types.Int64Value(p.Nodestorage), OsDiskGb: types.Int64Value(p.OsDiskGb),
		})
	}
	if api.Tags == nil {
		m.Tags = stringMap(map[string]string{})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_releases
// ---------------------------------------------------------------------------

type KubernetesReleasesDataSource struct{ kubernetesDataSource }

type kubernetesReleaseDSModel struct {
	Id                types.String `tfsdk:"id"`
	TalosVersion      types.String `tfsdk:"talos_version"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	LifecycleState    types.String `tfsdk:"lifecycle_state"`
	EndOfLifeDate     types.String `tfsdk:"end_of_life_date"`
}

type kubernetesReleasesDSModel struct {
	LifecycleState types.String               `tfsdk:"lifecycle_state"`
	Recommended    types.String               `tfsdk:"recommended"`
	Releases       []kubernetesReleaseDSModel `tfsdk:"releases"`
}

func NewKubernetesReleasesDataSource() datasource.DataSource {
	return &KubernetesReleasesDataSource{}
}

func (d *KubernetesReleasesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_releases"
}

func kubernetesReleaseAttrs() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":                 dsString("UUID of the release."),
		"talos_version":      dsString("Talos Linux version."),
		"kubernetes_version": dsString("Kubernetes version."),
		"lifecycle_state":    dsString("`available`, `recommended`, `deprecated` or `end_of_life`."),
		"end_of_life_date":   dsString("When support ends (`YYYY-MM-DD`); null when not set."),
	}
}

func (d *KubernetesReleasesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the Talos + Kubernetes releases, newest first. MCS staff see every release; others the ones " +
			"offered for new clusters (available, recommended) and the ones their clusters run.",
		Attributes: map[string]schema.Attribute{
			"lifecycle_state": schema.StringAttribute{
				Optional:    true,
				Description: "Only list releases in this state: `available`, `recommended`, `deprecated` or `end_of_life`.",
				Validators:  []validator.String{stringvalidator.OneOf(kubernetesReleaseStates...)},
			},
			"recommended": dsString("UUID of the recommended release, the default for a new cluster; null when there is none."),
			"releases": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The releases, newest version first.",
				NestedObject: schema.NestedAttributeObject{Attributes: kubernetesReleaseAttrs()},
			},
		},
	}
}

func kubernetesReleaseDS(r kubernetesReleaseAPI) kubernetesReleaseDSModel {
	return kubernetesReleaseDSModel{
		Id: types.StringValue(r.Id), TalosVersion: types.StringValue(r.TalosVersion),
		KubernetesVersion: types.StringValue(r.KubernetesVersion), LifecycleState: types.StringValue(r.LifecycleState),
		EndOfLifeDate: strOrNull(r.EndOfLifeDate),
	}
}

func (d *KubernetesReleasesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config kubernetesReleasesDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var releases []kubernetesReleaseAPI
	if err := d.client.Get(ctx, "/api/v3/kubernetes/releases/", &releases); err != nil {
		resp.Diagnostics.AddError("Error listing Kubernetes releases", err.Error())
		return
	}
	config.Recommended = types.StringNull()
	config.Releases = []kubernetesReleaseDSModel{}
	for _, r := range releases {
		if r.LifecycleState == "recommended" {
			config.Recommended = types.StringValue(r.Id)
		}
		if known(config.LifecycleState) && r.LifecycleState != config.LifecycleState.ValueString() {
			continue
		}
		config.Releases = append(config.Releases, kubernetesReleaseDS(r))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_upgrade_targets
// ---------------------------------------------------------------------------

type KubernetesUpgradeTargetsDataSource struct{ kubernetesDataSource }

type kubernetesUpgradeTargetDSModel struct {
	Id                types.String `tfsdk:"id"`
	TalosVersion      types.String `tfsdk:"talos_version"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	LifecycleState    types.String `tfsdk:"lifecycle_state"`
	EndOfLifeDate     types.String `tfsdk:"end_of_life_date"`
	RequiresForce     types.Bool   `tfsdk:"requires_force"`
}

type kubernetesUpgradeTargetsDSModel struct {
	Cluster types.String                     `tfsdk:"cluster"`
	Latest  types.String                     `tfsdk:"latest"`
	Targets []kubernetesUpgradeTargetDSModel `tfsdk:"targets"`
}

func NewKubernetesUpgradeTargetsDataSource() datasource.DataSource {
	return &KubernetesUpgradeTargetsDataSource{}
}

func (d *KubernetesUpgradeTargetsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_upgrade_targets"
}

func (d *KubernetesUpgradeTargetsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := kubernetesReleaseAttrs()
	attrs["requires_force"] = dsBool("Only a forced upgrade (MCS staff, `force_upgrade`) may pick this release.")
	resp.Schema = schema.Schema{
		Description: "Lists the releases a Kubernetes cluster may be upgraded to now, newest first: available or " +
			"recommended, newer, no minor version skipped. MCS staff also get the releases only a forced upgrade may pick.",
		Attributes: map[string]schema.Attribute{
			"cluster": schema.StringAttribute{
				Required:    true,
				Description: "UUID of the Kubernetes cluster.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"latest": dsString("UUID of the newest target that needs no force; null when there is none."),
			"targets": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The allowed target releases, newest first.",
				NestedObject: schema.NestedAttributeObject{Attributes: attrs},
			},
		},
	}
}

func (d *KubernetesUpgradeTargetsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config kubernetesUpgradeTargetsDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var targets []kubernetesReleaseAPI
	if err := d.client.Get(ctx, kubernetesClusterPath(config.Cluster.ValueString())+"upgrade-targets/", &targets); err != nil {
		resp.Diagnostics.AddError("Error listing Kubernetes upgrade targets", err.Error())
		return
	}
	config.Latest = types.StringNull()
	config.Targets = []kubernetesUpgradeTargetDSModel{}
	for _, t := range targets {
		if config.Latest.IsNull() && !t.RequiresForce {
			config.Latest = types.StringValue(t.Id)
		}
		r := kubernetesReleaseDS(t)
		config.Targets = append(config.Targets, kubernetesUpgradeTargetDSModel{
			Id: r.Id, TalosVersion: r.TalosVersion, KubernetesVersion: r.KubernetesVersion,
			LifecycleState: r.LifecycleState, EndOfLifeDate: r.EndOfLifeDate, RequiresForce: types.BoolValue(t.RequiresForce),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_node_sizes
// ---------------------------------------------------------------------------

type KubernetesNodeSizesDataSource struct{ kubernetesDataSource }

type kubernetesNodeSizesAPI struct {
	WorkerCpuChoices      []int64 `json:"worker_cpu_choices"`
	WorkerMemoryGbChoices []int64 `json:"worker_memory_gb_choices"`
	MaxNodesPerPool       int64   `json:"max_nodes_per_pool"`
	OsDiskGb              int64   `json:"os_disk_gb"`
	ControlPlaneNodes     int64   `json:"control_plane_nodes"`
	ControlPlaneCpu       int64   `json:"control_plane_cpu"`
	ControlPlaneMemoryGb  int64   `json:"control_plane_memory_gb"`
}

type kubernetesNodeSizesDSModel struct {
	WorkerCpuChoices      []types.Int64 `tfsdk:"worker_cpu_choices"`
	WorkerMemoryGbChoices []types.Int64 `tfsdk:"worker_memory_gb_choices"`
	MaxNodesPerPool       types.Int64   `tfsdk:"max_nodes_per_pool"`
	OsDiskGb              types.Int64   `tfsdk:"os_disk_gb"`
	ControlPlaneNodes     types.Int64   `tfsdk:"control_plane_nodes"`
	ControlPlaneCpu       types.Int64   `tfsdk:"control_plane_cpu"`
	ControlPlaneMemoryGb  types.Int64   `tfsdk:"control_plane_memory_gb"`
}

func NewKubernetesNodeSizesDataSource() datasource.DataSource {
	return &KubernetesNodeSizesDataSource{}
}

func (d *KubernetesNodeSizesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_node_sizes"
}

func (d *KubernetesNodeSizesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The Kubernetes node sizing catalog: the worker sizes a node pool may use and the fixed control plane.",
		Attributes: map[string]schema.Attribute{
			"worker_cpu_choices":       dsInt64List("vCPU counts a worker may have."),
			"worker_memory_gb_choices": dsInt64List("Memory sizes (GB) a worker may have."),
			"max_nodes_per_pool":       dsInt64("Most workers in one node pool."),
			"os_disk_gb":               dsInt64("OS disk (GB) of every node."),
			"control_plane_nodes":      dsInt64("Control plane nodes of a cluster."),
			"control_plane_cpu":        dsInt64("vCPUs per control plane node."),
			"control_plane_memory_gb":  dsInt64("Memory (GB) per control plane node."),
		},
	}
}

func (d *KubernetesNodeSizesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var api kubernetesNodeSizesAPI
	if err := d.client.Get(ctx, "/api/v3/kubernetes/node-sizes/", &api); err != nil {
		resp.Diagnostics.AddError("Error reading Kubernetes node sizes", err.Error())
		return
	}
	m := kubernetesNodeSizesDSModel{
		WorkerCpuChoices: int64Slice(api.WorkerCpuChoices), WorkerMemoryGbChoices: int64Slice(api.WorkerMemoryGbChoices),
		MaxNodesPerPool: types.Int64Value(api.MaxNodesPerPool), OsDiskGb: types.Int64Value(api.OsDiskGb),
		ControlPlaneNodes: types.Int64Value(api.ControlPlaneNodes), ControlPlaneCpu: types.Int64Value(api.ControlPlaneCpu),
		ControlPlaneMemoryGb: types.Int64Value(api.ControlPlaneMemoryGb),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_vdc_capacity
// ---------------------------------------------------------------------------

type KubernetesVdcCapacityDataSource struct{ kubernetesDataSource }

type kubernetesResourcesAPI struct {
	Cpu       int64   `json:"cpu"`
	MemoryGb  float64 `json:"memory_gb"`
	StorageGb int64   `json:"storage_gb"`
}

type kubernetesVdcCapacityAPI struct {
	Id               string                 `json:"id"`
	Name             string                 `json:"name"`
	Customer         string                 `json:"customer"`
	CustomerName     string                 `json:"customer_name"`
	CustomerSlug     string                 `json:"customer_slug"`
	Zone             string                 `json:"zone"`
	Eligible         bool                   `json:"eligible"`
	Reasons          []string               `json:"reasons"`
	StretchesNetwork bool                   `json:"stretches_network"`
	NodestorageStep  *int64                 `json:"nodestorage_step"`
	DataDiskMaxSize  *int64                 `json:"data_disk_max_size"`
	Quota            kubernetesResourcesAPI `json:"quota"`
	Free             kubernetesResourcesAPI `json:"free"`
}

type kubernetesVdcCapacityDSModel struct {
	Id               types.String   `tfsdk:"id"`
	Name             types.String   `tfsdk:"name"`
	Customer         types.String   `tfsdk:"customer"`
	CustomerName     types.String   `tfsdk:"customer_name"`
	CustomerSlug     types.String   `tfsdk:"customer_slug"`
	Zone             types.String   `tfsdk:"zone"`
	Eligible         types.Bool     `tfsdk:"eligible"`
	Reasons          []types.String `tfsdk:"reasons"`
	StretchesNetwork types.Bool     `tfsdk:"stretches_network"`
	NodestorageStep  types.Int64    `tfsdk:"nodestorage_step"`
	DataDiskMaxSize  types.Int64    `tfsdk:"data_disk_max_size"`
	QuotaCpu         types.Int64    `tfsdk:"quota_cpu"`
	QuotaMemoryGb    types.Float64  `tfsdk:"quota_memory_gb"`
	QuotaStorageGb   types.Int64    `tfsdk:"quota_storage_gb"`
	FreeCpu          types.Int64    `tfsdk:"free_cpu"`
	FreeMemoryGb     types.Float64  `tfsdk:"free_memory_gb"`
	FreeStorageGb    types.Int64    `tfsdk:"free_storage_gb"`
}

type kubernetesVdcCapacityListDSModel struct {
	Domain             types.String                   `tfsdk:"domain"`
	Customer           types.String                   `tfsdk:"customer"`
	Network            types.String                   `tfsdk:"network"`
	Cluster            types.String                   `tfsdk:"cluster"`
	VirtualDatacenters []kubernetesVdcCapacityDSModel `tfsdk:"virtual_datacenters"`
}

func NewKubernetesVdcCapacityDataSource() datasource.DataSource {
	return &KubernetesVdcCapacityDataSource{}
}

func (d *KubernetesVdcCapacityDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_vdc_capacity"
}

func (d *KubernetesVdcCapacityDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	filter := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Lists the virtual datacenters you can build Kubernetes clusters in, with their free capacity and " +
			"node storage limits. With `domain`, says per virtual datacenter whether a cluster in that domain can use it " +
			"and, if not, why; usable ones come first.",
		Attributes: map[string]schema.Attribute{
			"domain":   filter("UUID of the domain a new cluster would use: judge each virtual datacenter for it."),
			"customer": filter("UUID of a customer: only its virtual datacenters."),
			"network":  filter("UUID of an existing network to judge the virtual datacenters against."),
			"cluster":  filter("UUID of an existing cluster: judge the virtual datacenters for a node pool of it."),
			"virtual_datacenters": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The virtual datacenters.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":                 dsString("UUID of the virtual datacenter."),
					"name":               dsString("Name of the virtual datacenter."),
					"customer":           dsString("UUID of its customer."),
					"customer_name":      dsString("Name of its customer."),
					"customer_slug":      dsString("Slug of its customer; a cluster needs one for its deployment name."),
					"zone":               dsString("Network zone of the virtual datacenter."),
					"eligible":           dsBool("Whether a cluster in the requested domain can use it; always true without `domain`."),
					"reasons":            dsStringList("Why it cannot be used, e.g. `endpoint_not_configured` or `datacenter_not_in_zone`."),
					"stretches_network":  dsBool("Choosing it stretches a new network beyond the zone's default datacenters."),
					"nodestorage_step":   dsInt64("Node storage on its endpoint is a multiple of this (GB); null without endpoint settings."),
					"data_disk_max_size": dsInt64("Largest node storage (GB) on its endpoint; null without endpoint settings."),
					"quota_cpu":          dsInt64("vCPU quota."),
					"quota_memory_gb":    dsFloat64("Memory quota (GB)."),
					"quota_storage_gb":   dsInt64("Storage quota (GB)."),
					"free_cpu":           dsInt64("vCPUs still free."),
					"free_memory_gb":     dsFloat64("Memory still free (GB)."),
					"free_storage_gb":    dsInt64("Storage still free (GB)."),
				}},
			},
		},
	}
}

func (d *KubernetesVdcCapacityDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config kubernetesVdcCapacityListDSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	q := url.Values{}
	for k, v := range map[string]types.String{"domain": config.Domain, "customer": config.Customer, "network": config.Network, "cluster": config.Cluster} {
		if known(v) && v.ValueString() != "" {
			q.Set(k, v.ValueString())
		}
	}
	p := "/api/v3/kubernetes/vdc-capacity/"
	if len(q) > 0 {
		p += "?" + q.Encode()
	}
	var vdcs []kubernetesVdcCapacityAPI
	if err := d.client.Get(ctx, p, &vdcs); err != nil {
		resp.Diagnostics.AddError("Error listing Kubernetes VDC capacity", err.Error())
		return
	}
	config.VirtualDatacenters = []kubernetesVdcCapacityDSModel{}
	for _, v := range vdcs {
		config.VirtualDatacenters = append(config.VirtualDatacenters, kubernetesVdcCapacityDSModel{
			Id: types.StringValue(v.Id), Name: types.StringValue(v.Name), Customer: types.StringValue(v.Customer),
			CustomerName: types.StringValue(v.CustomerName), CustomerSlug: types.StringValue(v.CustomerSlug),
			Zone: types.StringValue(v.Zone), Eligible: types.BoolValue(v.Eligible), Reasons: stringSlice(v.Reasons),
			StretchesNetwork: types.BoolValue(v.StretchesNetwork), NodestorageStep: types.Int64PointerValue(v.NodestorageStep),
			DataDiskMaxSize: types.Int64PointerValue(v.DataDiskMaxSize),
			QuotaCpu:        types.Int64Value(v.Quota.Cpu), QuotaMemoryGb: types.Float64Value(v.Quota.MemoryGb),
			QuotaStorageGb: types.Int64Value(v.Quota.StorageGb), FreeCpu: types.Int64Value(v.Free.Cpu),
			FreeMemoryGb: types.Float64Value(v.Free.MemoryGb), FreeStorageGb: types.Int64Value(v.Free.StorageGb),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// ---------------------------------------------------------------------------
// mcs_kubernetes_lifecycle_settings
// ---------------------------------------------------------------------------

type KubernetesLifecycleSettingsDataSource struct{ kubernetesDataSource }

func NewKubernetesLifecycleSettingsDataSource() datasource.DataSource {
	return &KubernetesLifecycleSettingsDataSource{}
}

func (d *KubernetesLifecycleSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_lifecycle_settings"
}

func (d *KubernetesLifecycleSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the MCS-wide Kubernetes Lifecycle Settings: the Platform schedule's maintenance window and " +
			"the bounds a cluster's `custom_window` must fit.",
		Attributes: map[string]schema.Attribute{
			"id":                          dsString("Always `lifecycle-settings`."),
			"default_window":              dsWindow("The Platform schedule's monthly maintenance window."),
			"allowed_weekdays":            dsInt64List("Weekdays a custom window may fall on: `0` = Monday .. `6` = Sunday."),
			"earliest_start_time":         dsString("Earliest start of a custom window, `HH:MM`."),
			"latest_start_time":           dsString("Latest start of a custom window, `HH:MM`."),
			"max_duration_hours":          dsInt64("Longest custom window in hours."),
			"max_parallel_upgrades":       dsInt64("Clusters MCS upgrades at the same time."),
			"announcement_email_template": dsString("Email template of the upgrade announcement; null sends none."),
			"reminder_email_template":     dsString("Email template of the upgrade reminder; null sends none."),
			"deprecated_email_template":   dsString("Email template sent when a Customer-Managed cluster's release is deprecated."),
			"end_of_life_email_template":  dsString("Email template sent when a Customer-Managed cluster's release is end of life."),
			"announcement_lead_days":      dsInt64("Days before the window that the announcement is sent."),
			"reminder_lead_hours":         dsInt64("Hours before the window that the reminder is sent."),
			"timezone":                    dsString("Time zone of the windows."),
			"next_window_start":           dsString("When the default window next opens."),
		},
	}
}

func (d *KubernetesLifecycleSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	var api kubernetesLifecycleSettingsAPI
	if err := d.client.Get(ctx, kubernetesLifecycleSettingsPath, &api); err != nil {
		resp.Diagnostics.AddError("Error reading Kubernetes lifecycle settings", err.Error())
		return
	}
	var m KubernetesLifecycleSettingsModel
	kubernetesLifecycleSettingsFromAPI(ctx, &m, &api, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
