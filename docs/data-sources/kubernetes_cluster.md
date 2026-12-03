---
page_title: "mcs_kubernetes_cluster Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  Looks up one MCS Kubernetes cluster by id or name.
---

# mcs_kubernetes_cluster (Data Source)

Looks up one MCS Kubernetes cluster by `id` or `name`, with every node pool of the cluster.

## Example Usage

```hcl
data "mcs_kubernetes_cluster" "prod" {
  name = "prod"
}

output "prod_api_endpoint" {
  value = data.mcs_kubernetes_cluster.prod.api_endpoint
}

output "prod_node_pools" {
  value = { for p in data.mcs_kubernetes_cluster.prod.node_pools : p.name => p.node_count }
}
```

## Attributes

| Attribute                     | Type         | Mode     | Description |
|-------------------------------|--------------|----------|-------------|
| `id`                          | String       | Optional | UUID of the cluster. Exactly one of `id` and `name`. |
| `name`                        | String       | Optional | Exact name of the cluster. Exactly one of `id` and `name`. |
| `description`                 | String       | Computed | What the cluster is for. |
| `deployment_name`             | String       | Computed | Globally unique `<customer slug>-<name>` the cluster is deployed as. |
| `customer`                    | String       | Computed | UUID of the customer the cluster belongs to. |
| `customer_name`               | String       | Computed | Name of the customer. |
| `domain`                      | String       | Computed | UUID of the domain the cluster network belongs to. |
| `network`                     | String       | Computed | UUID of the cluster network. |
| `network_name`                | String       | Computed | Name of the cluster network. |
| `network_prefix`              | String       | Computed | IPv4 prefix of the cluster network. |
| `network_placement`           | String       | Computed | Placement the cluster network was created with: `standard` or `kubernetes`. |
| `virtual_datacenters`         | List         | Computed | Virtual datacenters the cluster spans, in placement order; each has `id`, `name` and `control_plane_nodes`. |
| `node_pools`                  | List         | Computed | Every worker node pool; each has `id`, `name`, `node_count`, `cpu`, `memory_gb`, `nodestorage` and `os_disk_gb`. |
| `control_plane_nodes`         | Number       | Computed | Number of control plane nodes. |
| `control_plane_cpu`           | Number       | Computed | vCPUs per control plane node. |
| `control_plane_memory_gb`     | Number       | Computed | Memory (GB) per control plane node. |
| `worker_nodes`                | Number       | Computed | Workers over all node pools. |
| `release`                     | String       | Computed | UUID of the cluster's release. |
| `kubernetes_version`          | String       | Computed | Kubernetes version the cluster runs. |
| `talos_version`               | String       | Computed | Talos Linux version of the release. |
| `support_status`              | String       | Computed | `supported`, `upgrade_required`, `unsupported` or `unknown`. |
| `upgrade_failed`              | Bool         | Computed | Whether the latest upgrade failed; only MCS staff can retry or upgrade the cluster then. |
| `load_balancer_ip_pool`       | String       | Computed | UUID of the IP pool the load balancer pool is cut from. |
| `load_balancer_prefix_length` | Number       | Computed | Prefix length of the load balancer pool. |
| `load_balancer_pool`          | String       | Computed | UUID of the cluster's load balancer pool. |
| `load_balancer_pool_prefix`   | String       | Computed | Prefix of the cluster's load balancer pool. |
| `proxy_enabled`               | Bool         | Computed | Whether kubectl access through the MCS proxy is on. |
| `proxy_url`                   | String       | Computed | URL of the MCS kubectl proxy; null while it is off. |
| `tags`                        | Map(String)  | Computed | Tags of the cluster. |
| `managed_by`                  | String       | Computed | `terraform` when only the Terraform provider may change the cluster; empty otherwise. |
| `update_policy`               | String       | Computed | `platform_schedule`, `custom_schedule` or `manual`. |
| `custom_window`               | Object       | Computed | The custom maintenance window (`week_of_month`, `weekday`, `start_time`, `duration_hours`); null unless `custom_schedule`. |
| `next_maintenance_at`         | String       | Computed | When the maintenance window next opens; null with `manual`. |
| `api_endpoint`                | String       | Computed | URL of the cluster's Kubernetes API. |
| `api_address`                 | String       | Computed | Virtual IPv4 address of the cluster API. |
