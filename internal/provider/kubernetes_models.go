package provider

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// API models of the v3 Kubernetes endpoints (/api/v3/kubernetes/...), shared by the resources and
// data sources.

// kubernetesClusterAPI is KubernetesCluster: what GET answers for a cluster.
type kubernetesClusterAPI struct {
	Id                       string                      `json:"id"`
	Name                     string                      `json:"name"`
	DeploymentName           string                      `json:"deployment_name"`
	Description              string                      `json:"description"`
	Customer                 string                      `json:"customer"`
	CustomerName             string                      `json:"customer_name"`
	Domain                   string                      `json:"domain"`
	Network                  *string                     `json:"network"`
	NetworkDetail            *kubernetesNetworkDetailAPI `json:"network_detail"`
	NewNetwork               *kubernetesNewNetworkAPI    `json:"new_network"`
	NetworkPlacement         *string                     `json:"network_placement"`
	LoadBalancerIpPool       *string                     `json:"load_balancer_ip_pool"`
	LoadBalancerPrefixLength *int64                      `json:"load_balancer_prefix_length"`
	LoadBalancerPool         *kubernetesLbPoolDetailAPI  `json:"load_balancer_pool"`
	Release                  *kubernetesReleaseAPI       `json:"release"`
	SupportStatus            string                      `json:"support_status"`
	VirtualDatacenters       []kubernetesPlacementAPI    `json:"virtual_datacenters"`
	ControlPlane             kubernetesControlPlaneAPI   `json:"control_plane"`
	NodePools                []kubernetesNodePoolAPI     `json:"node_pools"`
	WorkerNodes              int64                       `json:"worker_nodes"`
	ProxyEnabled             bool                        `json:"proxy_enabled"`
	ProxyUrl                 *string                     `json:"proxy_url"`
	Tags                     map[string]string           `json:"tags"`
	ManagedBy                *string                     `json:"managed_by"`
	UpdatePolicy             string                      `json:"update_policy"`
	CustomWindow             *kubernetesWindowAPI        `json:"custom_window"`
	NextMaintenanceAt        *string                     `json:"next_maintenance_at"`
	State                    string                      `json:"state"`
	ErrorMessage             string                      `json:"error_message"`
	UpgradeFailed            bool                        `json:"upgrade_failed"`
	KubernetesVersion        string                      `json:"kubernetes_version"`
	ApiEndpoint              string                      `json:"api_endpoint"`
	ApiAddress               *string                     `json:"api_address"`
}

type kubernetesNetworkDetailAPI struct {
	Id         string `json:"id"`
	Name       string `json:"name"`
	Vlanid     int64  `json:"vlanid"`
	Ipv4Prefix string `json:"ipv4_prefix"`
}

type kubernetesNewNetworkAPI struct {
	NetworkPool string `json:"network_pool"`
	Bitmask     int64  `json:"bitmask"`
}

type kubernetesLbPoolDetailAPI struct {
	Id     string `json:"id"`
	Name   string `json:"name"`
	Prefix string `json:"prefix"`
}

type kubernetesPlacementAPI struct {
	Id                string `json:"id"`
	Name              string `json:"name"`
	ControlPlaneNodes int64  `json:"control_plane_nodes"`
}

type kubernetesControlPlaneAPI struct {
	Nodes    int64 `json:"nodes"`
	Cpu      int64 `json:"cpu"`
	MemoryGb int64 `json:"memory_gb"`
	OsDiskGb int64 `json:"os_disk_gb"`
}

// kubernetesReleaseAPI is KubernetesRelease, ReleaseDetail and UpgradeTarget: a Talos +
// Kubernetes release and its Release Lifecycle State.
type kubernetesReleaseAPI struct {
	Id                string  `json:"id"`
	TalosVersion      string  `json:"talos_version"`
	KubernetesVersion string  `json:"kubernetes_version"`
	LifecycleState    string  `json:"lifecycle_state"`
	EndOfLifeDate     *string `json:"end_of_life_date"`
	RequiresForce     bool    `json:"requires_force"`
}

// kubernetesWindowAPI is MaintenanceWindow: the nth or last weekday of the month, a start time
// (HH:MM, Europe/Amsterdam) and a duration in hours.
type kubernetesWindowAPI struct {
	WeekOfMonth   string `json:"week_of_month"`
	Weekday       int64  `json:"weekday"`
	StartTime     string `json:"start_time"`
	DurationHours int64  `json:"duration_hours"`
}

// kubernetesNodePoolAPI is NodePool.
type kubernetesNodePoolAPI struct {
	Id                 string                     `json:"id"`
	Cluster            string                     `json:"cluster"`
	Name               string                     `json:"name"`
	NodeCount          int64                      `json:"node_count"`
	VirtualDatacenters []kubernetesWorkerShareAPI `json:"virtual_datacenters"`
	Cpu                int64                      `json:"cpu"`
	MemoryGb           int64                      `json:"memory_gb"`
	OsDiskGb           int64                      `json:"os_disk_gb"`
	Nodestorage        int64                      `json:"nodestorage"`
}

type kubernetesWorkerShareAPI struct {
	Id    string `json:"id"`
	Name  string `json:"name"`
	Nodes int64  `json:"nodes"`
}

// kubernetesNodePoolSpecAPI is NodePoolSpec: one pool in a cluster create.
type kubernetesNodePoolSpecAPI struct {
	Name        string `json:"name"`
	NodeCount   int64  `json:"node_count"`
	Cpu         int64  `json:"cpu"`
	MemoryGb    int64  `json:"memory_gb"`
	Nodestorage int64  `json:"nodestorage"`
}

// kubernetesNodePoolSizeAPI is PatchedNodePoolUpdate: what scales or resizes a pool.
type kubernetesNodePoolSizeAPI struct {
	NodeCount   int64 `json:"node_count"`
	Cpu         int64 `json:"cpu"`
	MemoryGb    int64 `json:"memory_gb"`
	Nodestorage int64 `json:"nodestorage"`
}

// Terraform object types.

var kubernetesWindowAttrTypes = map[string]attr.Type{
	"week_of_month":  types.StringType,
	"weekday":        types.Int64Type,
	"start_time":     types.StringType,
	"duration_hours": types.Int64Type,
}

func kubernetesWindowValue(w *kubernetesWindowAPI) types.Object {
	if w == nil {
		return types.ObjectNull(kubernetesWindowAttrTypes)
	}
	return types.ObjectValueMust(kubernetesWindowAttrTypes, map[string]attr.Value{
		"week_of_month":  types.StringValue(w.WeekOfMonth),
		"weekday":        types.Int64Value(w.Weekday),
		"start_time":     types.StringValue(normalizeClockTime(w.StartTime)),
		"duration_hours": types.Int64Value(w.DurationHours),
	})
}

func kubernetesWindowFromObject(o types.Object) *kubernetesWindowAPI {
	if !known(o) {
		return nil
	}
	a := o.Attributes()
	w := &kubernetesWindowAPI{}
	if v, ok := a["week_of_month"].(types.String); ok {
		w.WeekOfMonth = v.ValueString()
	}
	if v, ok := a["weekday"].(types.Int64); ok {
		w.Weekday = v.ValueInt64()
	}
	if v, ok := a["start_time"].(types.String); ok {
		w.StartTime = v.ValueString()
	}
	if v, ok := a["duration_hours"].(types.Int64); ok {
		w.DurationHours = v.ValueInt64()
	}
	return w
}

// normalizeClockTime drops the seconds MCS may add to a wall-clock time ("02:00:00" -> "02:00").
func normalizeClockTime(s string) string {
	if len(s) == len("15:04:05") && strings.HasSuffix(s, ":00") {
		return s[:5]
	}
	return s
}

var kubernetesWorkerShareAttrTypes = map[string]attr.Type{
	"id": types.StringType, "name": types.StringType, "nodes": types.Int64Type,
}

func kubernetesWorkerShares(shares []kubernetesWorkerShareAPI) types.List {
	elemType := types.ObjectType{AttrTypes: kubernetesWorkerShareAttrTypes}
	elems := make([]attr.Value, 0, len(shares))
	for _, s := range shares {
		elems = append(elems, types.ObjectValueMust(kubernetesWorkerShareAttrTypes, map[string]attr.Value{
			"id": types.StringValue(s.Id), "name": types.StringValue(s.Name), "nodes": types.Int64Value(s.Nodes),
		}))
	}
	return types.ListValueMust(elemType, elems)
}
