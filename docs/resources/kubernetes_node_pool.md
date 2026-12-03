---
page_title: "mcs_kubernetes_node_pool Resource - mcs"
subcategory: "Kubernetes"
description: |-
  Manages one worker node pool of an MCS Kubernetes cluster, outside the cluster's own node_pools.
---

# mcs_kubernetes_node_pool (Resource)

Manages one worker node pool of an MCS Kubernetes cluster, next to the pools the `mcs_kubernetes_cluster` resource manages in its `node_pools`, for example a pool another team manages. The pool spreads its workers round-robin over the cluster's virtual datacenters.

Adding the pool, resizing it and removing it each queue a job that runs the cluster's deploy pipeline; Terraform waits until the job has finished. MCS runs one change of a cluster at a time and refuses a change while another one runs (HTTP 409, with MCS's reason). The create request is sent exactly once. If the deploy fails after MCS added the pool, the pool is kept in state and marked tainted, so the next apply replaces it. MCS refuses to remove a cluster's last pool: destroy the cluster instead.

Give the pool a name that is not in the cluster's `node_pools`. Node pool writes do not adopt the cluster (`managed_by`); a pool of a cluster managed by Terraform can only be changed by Terraform.

## Example Usage

```hcl
data "mcs_kubernetes_cluster" "prod" {
  name = "prod"
}

# A pool a team manages on its own, next to the cluster's own node_pools.
resource "mcs_kubernetes_node_pool" "batch" {
  cluster     = data.mcs_kubernetes_cluster.prod.id
  name        = "batch"
  node_count  = 4
  cpu         = 8
  memory_gb   = 32
  nodestorage = 200
}

output "batch_spread" {
  value = mcs_kubernetes_node_pool.batch.virtual_datacenters
}
```

## Attributes

| Attribute     | Type   | Required | Description |
|---------------|--------|----------|-------------|
| `cluster`     | String | **Yes**  | UUID of the Kubernetes cluster. Changing it recreates the pool. |
| `name`        | String | **Yes**  | Pool name, unique within the cluster: a DNS label of at most 40 characters. Changing it recreates the pool. |
| `node_count`  | Number | **Yes**  | Workers in the pool (1–32767). Scaled in place. |
| `cpu`         | Number | **Yes**  | vCPUs per worker; one of `mcs_kubernetes_node_sizes.worker_cpu_choices`. Changed in place. |
| `memory_gb`   | Number | **Yes**  | Memory (GB) per worker; one of `mcs_kubernetes_node_sizes.worker_memory_gb_choices`. Changed in place. |
| `nodestorage` | Number | **Yes**  | Node storage (GB) per worker besides the OS disk: a multiple of the endpoints' `nodestorage_step`, at most their smallest `data_disk_max_size`. Changed in place. |
| `timeouts`    | Block  | No       | `create`, `update` and `delete` durations (e.g. `"90m"`). All default to 60 minutes. |

**Read-only attributes:**

| Attribute             | Type   | Description |
|-----------------------|--------|-------------|
| `id`                  | String | UUID of the node pool. |
| `os_disk_gb`          | Number | Size (GB) of each worker's OS disk. |
| `virtual_datacenters` | List   | How many of the pool's workers each virtual datacenter hosts, in placement order; each has `id`, `name` and `nodes`. |

## Import

```shell
terraform import mcs_kubernetes_node_pool.batch <node-pool-uuid>
```
