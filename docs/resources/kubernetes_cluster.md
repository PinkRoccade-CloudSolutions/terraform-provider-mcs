---
page_title: "mcs_kubernetes_cluster Resource - mcs"
subcategory: "Kubernetes"
description: |-
  Manages an MCS Kubernetes cluster: its network, control plane, worker node pools, load balancer pool, kubectl proxy and update policy.
---

# mcs_kubernetes_cluster (Resource)

Manages an MCS Kubernetes cluster (Talos Linux). MCS creates a new network for the cluster from a network pool in the given domain, spreads the control plane and the workers round-robin over the virtual datacenters, cuts a load balancer pool from an `lbpools` IP pool and deploys it all with the Azure DevOps deploy pipeline.

**Jobs.** Creating the cluster, destroying it and every change that touches infrastructure (`proxy_enabled`, `tags`, the load balancer pool, node pools, `release`) queue a job that runs the deploy pipeline; Terraform waits until the job has finished. MCS runs one change of a cluster at a time, so Terraform applies them one after the other. A change while another one runs (for example a scheduled upgrade) is refused with HTTP 409 and MCS's reason; apply again once it has finished. `description`, `update_policy` and `custom_window` change in place without a deploy. The create request is sent exactly once (it is never retried automatically).

**Managed by Terraform.** The provider marks every request as coming from Terraform (`X-MCS-Managed-By: terraform`), so MCS records the cluster as managed by Terraform (`managed_by = "terraform"`) and refuses changes to it, its node pools, access bindings and upgrades from the MCS portal, the CLI or scripts. A cluster imported while MCS manages it shows `managed_by` changing to `terraform` in the next plan; that apply adopts it. To hand a cluster back to MCS, run `terraform state rm` and release it in the MCS portal.

**Node pools.** `node_pools` lists the worker pools this resource manages, identified by `name`; a cluster needs at least one. Adding a pool, resizing one (`node_count`, `cpu`, `memory_gb`, `nodestorage`) and removing one each run the deploy. Pools are added first and removed last, so the cluster keeps a pool throughout. Renaming a pool removes it and adds a new one. Pools managed with `mcs_kubernetes_node_pool` are not part of `node_pools`, so do not give them the same name. A pool removed outside Terraform is added again by the next apply. See `mcs_kubernetes_node_sizes` for the sizes a worker may have and `mcs_kubernetes_vdc_capacity` for the node storage limits and free capacity.

**Upgrades.** With `update_policy = "platform_schedule"` (the default) or `"custom_schedule"`, MCS upgrades the cluster itself in the maintenance window; leave `release` unset then, or Terraform would try to move it back after a scheduled upgrade. With `update_policy = "manual"` (Customer-Managed Updates; needs `acknowledge_customer_managed_updates = true`) you upgrade the cluster: change `release` to one of `mcs_kubernetes_upgrade_targets` and Terraform runs Upgrade now. MCS staff can set `force_upgrade = true` to upgrade past the upgrade rules.

**Dry run.** `dry_run = true` creates the cluster in MCS (its virtual datacenters, node pools and capacity) and only checks that its configuration renders: MCS commits nothing, runs no pipeline and changes no infrastructure, and keeps the cluster *planned*. Changes to a planned cluster are only checked too, and it cannot be upgraded. Change `dry_run` to `false` to deploy the planned cluster in place (the `update` timeout applies); other changes in the same apply are made first, so the deploy builds them all. If that deploy fails, the cluster is in error and `dry_run` is `false` in state. Changing `dry_run` from `false` to `true` destroys the deployed cluster and creates a new planned one. Destroying a planned cluster only removes it from MCS. A dry run needs no Azure DevOps integration in MCS.

**A failed create.** If the deploy fails after MCS created the cluster, the cluster is kept in state and marked tainted; the next apply destroys it and creates it again. A failed update keeps what MCS applied in state; the next plan shows what is left to do.

## Example Usage

```hcl
data "mcs_domain" "production" {
  name = "production"
}

data "mcs_networkpool" "k8s" {
  name = "Kubernetes Pool"
}

data "mcs_ippool" "lbpools" {
  name = "Loadbalancer Pool"
}

data "mcs_virtual_datacenter" "dc1" {
  name = "production-vdc-1"
}

data "mcs_virtual_datacenter" "dc2" {
  name = "production-vdc-2"
}

resource "mcs_kubernetes_cluster" "prod" {
  name        = "prod"
  description = "Production workloads"
  domain      = data.mcs_domain.production.uuid

  new_network = {
    network_pool = data.mcs_networkpool.k8s.id
    bitmask      = 26
  }

  # Control plane and workers are spread round-robin over these, in order.
  virtual_datacenters = [
    data.mcs_virtual_datacenter.dc1.id,
    data.mcs_virtual_datacenter.dc2.id,
  ]

  node_pools = [
    { name = "workers", node_count = 3, cpu = 4, memory_gb = 16, nodestorage = 100 },
    { name = "memory", node_count = 2, cpu = 8, memory_gb = 64, nodestorage = 200 },
  ]

  load_balancer_ip_pool       = data.mcs_ippool.lbpools.id
  load_balancer_prefix_length = 28
  proxy_enabled               = true

  # MCS upgrades the cluster in this window; leave `release` unset.
  update_policy = "custom_schedule"
  custom_window = {
    week_of_month  = "second"
    weekday        = 6
    start_time     = "03:00"
    duration_hours = 4
  }

  tags = {
    environment = "production"
  }

  timeouts {
    create = "2h"
  }
}

output "api_endpoint" {
  value = mcs_kubernetes_cluster.prod.api_endpoint
}

output "load_balancer_prefix" {
  value = mcs_kubernetes_cluster.prod.load_balancer_pool_prefix
}
```

## Attributes

| Attribute                     | Type         | Required | Description |
|-------------------------------|--------------|----------|-------------|
| `name`                        | String       | **Yes**  | Cluster name, unique within the tenant: a DNS label of at most 40 characters. Changing it recreates the cluster. |
| `domain`                      | String       | **Yes**  | UUID of the domain (VDOM) the cluster network belongs to, e.g. `data.mcs_domain.x.uuid`. Changing it recreates the cluster. |
| `new_network`                 | Object       | **Yes**  | The network MCS creates for the cluster: `network_pool` (UUID of the root network pool) and `bitmask` (prefix length, 24–29). Changing it recreates the cluster. |
| `virtual_datacenters`         | List(String) | **Yes**  | UUIDs of the virtual datacenters the cluster spans (1–5), in order. They must belong to one customer, which the cluster then belongs to. Changing them recreates the cluster. |
| `node_pools`                  | List(Object) | **Yes**  | Worker node pools this resource manages (at least one); see below. |
| `load_balancer_ip_pool`       | String       | **Yes**  | UUID of the IP pool of type `lbpools` the load balancer pool is cut from. Changing it cuts a new load balancer pool, deletes the old one and runs the deploy. |
| `load_balancer_prefix_length` | Number       | **Yes**  | Prefix length of the load balancer pool (24–32), not larger than the IP pool. Changing it cuts a new pool and runs the deploy. |
| `description`                 | String       | No       | What the cluster is for (max 255 characters). Defaults to `""`. Changed in place. |
| `release`                     | String       | No       | UUID of the Kubernetes release (`mcs_kubernetes_releases`). Unset on create: the recommended release. Changing it upgrades the cluster to an allowed target (`mcs_kubernetes_upgrade_targets`). Read from MCS when unset. |
| `force_upgrade`               | Bool         | No       | MCS staff only: when `release` changes, force the upgrade to any newer release that is not end of life. |
| `proxy_enabled`               | Bool         | No       | Allow kubectl access through the MCS proxy with MCS-managed RBAC (`mcs_kubernetes_access_binding`). Defaults to `false`. Changing it runs the deploy. |
| `tags`                        | Map(String)  | No       | Tags rendered in the cluster configuration. Changing them runs the deploy. Read from MCS when unset. |
| `update_policy`               | String       | No       | `platform_schedule` (default), `custom_schedule` or `manual`. Changed in place. |
| `custom_window`               | Object       | No       | Maintenance window of a `custom_schedule`; required with it and not allowed otherwise: `week_of_month` (`first`, `second`, `third`, `fourth` or `last`), `weekday` (`0` = Monday .. `6` = Sunday), `start_time` (`HH:MM`, Europe/Amsterdam) and `duration_hours` (1–24). It must fit the bounds of `mcs_kubernetes_lifecycle_settings`. |
| `acknowledge_customer_managed_updates` | Bool | No     | Must be `true` with `update_policy = "manual"`: the customer accepts being responsible for upgrading the cluster. |
| `dry_run`                     | Bool         | No       | Create the cluster in MCS and only check its configuration, without deploying it (default `false`). See *Dry run* above. |
| `timeouts`                    | Block        | No       | `create`, `update` and `delete` durations (e.g. `"2h"`). Create and update default to 90 minutes, delete to 60 minutes. |

**`node_pools` attributes:**

| Attribute     | Type   | Required | Description |
|---------------|--------|----------|-------------|
| `name`        | String | **Yes**  | Pool name, unique within the cluster: a DNS label of at most 40 characters. |
| `node_count`  | Number | **Yes**  | Workers in the pool (1–32767), spread round-robin over the virtual datacenters. |
| `cpu`         | Number | **Yes**  | vCPUs per worker; one of `mcs_kubernetes_node_sizes.worker_cpu_choices`. |
| `memory_gb`   | Number | **Yes**  | Memory (GB) per worker; one of `mcs_kubernetes_node_sizes.worker_memory_gb_choices`. |
| `nodestorage` | Number | **Yes**  | Node storage (GB) per worker besides the OS disk: a multiple of the endpoints' `nodestorage_step`, at most their smallest `data_disk_max_size`. |

**Read-only attributes:**

| Attribute                   | Type        | Description |
|-----------------------------|-------------|-------------|
| `id`                        | String      | UUID of the cluster. |
| `deployment_name`           | String      | Globally unique `<customer slug>-<name>` the cluster is deployed as. |
| `customer`                  | String      | UUID of the customer the cluster belongs to. |
| `customer_name`             | String      | Name of the customer. |
| `network`                   | String      | UUID of the network MCS created for the cluster. |
| `network_name`              | String      | Name of the cluster network. |
| `network_prefix`            | String      | IPv4 prefix of the cluster network. |
| `load_balancer_pool`        | String      | UUID of the load balancer pool the deploy cut for the cluster. |
| `load_balancer_pool_prefix` | String      | Prefix of the load balancer pool, e.g. `203.0.113.16/28`. |
| `kubernetes_version`        | String      | Kubernetes version the cluster runs. |
| `talos_version`             | String      | Talos Linux version of the cluster's release. |
| `support_status`            | String      | `supported`, `upgrade_required` (the release is deprecated), `unsupported` (end of life) or `unknown`. |
| `api_endpoint`              | String      | URL of the cluster's Kubernetes API. |
| `api_address`               | String      | Virtual IPv4 address of the cluster API. |
| `proxy_url`                 | String      | URL of the MCS kubectl proxy; null while the proxy is off. |
| `control_plane_nodes`       | Number      | Number of control plane nodes. |
| `worker_nodes`              | Number      | Workers over all node pools, including those of `mcs_kubernetes_node_pool`. |
| `node_pool_ids`             | Map(String) | UUIDs of the pools in `node_pools`, by name. |
| `managed_by`                | String      | `terraform` once the cluster is managed by Terraform. |
| `next_maintenance_at`       | String      | When the maintenance window next opens; null with `manual`. |

## Import

`dry_run` is `true` when the imported cluster is still planned. The cluster's `node_pools` are imported with every pool of the cluster; remove the ones you manage with `mcs_kubernetes_node_pool` from `node_pools`, or their next plan shows them being removed.

```shell
terraform import mcs_kubernetes_cluster.prod <cluster-uuid>
```
