---
page_title: "mcs_kubernetes_node_sizes Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  The Kubernetes node sizing catalog: the worker sizes a node pool may use and the fixed control plane.
---

# mcs_kubernetes_node_sizes (Data Source)

The Kubernetes node sizing catalog: the vCPU and memory sizes a worker of a node pool may have, the most workers in one pool, and the fixed control plane of every cluster.

## Example Usage

```hcl
data "mcs_kubernetes_node_sizes" "catalog" {}

output "worker_cpu_choices" {
  value = data.mcs_kubernetes_node_sizes.catalog.worker_cpu_choices
}

output "worker_memory_gb_choices" {
  value = data.mcs_kubernetes_node_sizes.catalog.worker_memory_gb_choices
}
```

## Attributes

| Attribute                  | Type         | Mode     | Description |
|----------------------------|--------------|----------|-------------|
| `worker_cpu_choices`       | List(Number) | Computed | vCPU counts a worker may have. |
| `worker_memory_gb_choices` | List(Number) | Computed | Memory sizes (GB) a worker may have. |
| `max_nodes_per_pool`       | Number       | Computed | Most workers in one node pool. |
| `os_disk_gb`               | Number       | Computed | OS disk (GB) of every node. |
| `control_plane_nodes`      | Number       | Computed | Control plane nodes of a cluster. |
| `control_plane_cpu`        | Number       | Computed | vCPUs per control plane node. |
| `control_plane_memory_gb`  | Number       | Computed | Memory (GB) per control plane node. |
