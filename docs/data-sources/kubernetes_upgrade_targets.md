---
page_title: "mcs_kubernetes_upgrade_targets Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  Lists the releases a Kubernetes cluster may be upgraded to now.
---

# mcs_kubernetes_upgrade_targets (Data Source)

Lists the releases a Kubernetes cluster may be upgraded to now, newest first: `available` or `recommended`, newer than the cluster's release, and without skipping a minor version. MCS staff also get the releases only a forced upgrade may pick (any newer release that is not end of life), marked `requires_force`.

With `update_policy = "manual"` on the `mcs_kubernetes_cluster`, set its `release` to one of these to upgrade it.

## Example Usage

```hcl
data "mcs_kubernetes_cluster" "prod" {
  name = "prod"
}

data "mcs_kubernetes_upgrade_targets" "prod" {
  cluster = data.mcs_kubernetes_cluster.prod.id
}

# With update_policy = "manual", set the cluster's release to this to upgrade it.
output "next_release" {
  value = data.mcs_kubernetes_upgrade_targets.prod.latest
}
```

## Attributes

| Attribute | Type   | Mode         | Description |
|-----------|--------|--------------|-------------|
| `cluster` | String | **Required** | UUID of the Kubernetes cluster. |
| `latest`  | String | Computed     | UUID of the newest target that needs no force; null when the cluster is up to date. |
| `targets` | List   | Computed     | The target releases, newest first; each has `id`, `talos_version`, `kubernetes_version`, `lifecycle_state`, `end_of_life_date` and `requires_force` (only a forced upgrade by MCS staff may pick it). |
