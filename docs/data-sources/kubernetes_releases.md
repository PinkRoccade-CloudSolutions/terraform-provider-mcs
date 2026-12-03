---
page_title: "mcs_kubernetes_releases Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  Lists the Talos + Kubernetes releases a cluster can be created on or upgraded to.
---

# mcs_kubernetes_releases (Data Source)

Lists the Talos + Kubernetes releases, newest version first, with their release lifecycle state. MCS staff see every release; others the ones offered for new clusters (`available`, `recommended`) and the ones their clusters run. Use `recommended` for the release a new cluster gets by default.

## Example Usage

```hcl
data "mcs_kubernetes_releases" "all" {}

output "recommended_release" {
  value = data.mcs_kubernetes_releases.all.recommended
}

output "kubernetes_versions" {
  value = data.mcs_kubernetes_releases.all.releases[*].kubernetes_version
}
```

## Attributes

| Attribute         | Type   | Mode     | Description |
|-------------------|--------|----------|-------------|
| `lifecycle_state` | String | Optional | Only list releases in this state: `available`, `recommended`, `deprecated` or `end_of_life`. |
| `recommended`     | String | Computed | UUID of the recommended release; null when there is none. Not affected by `lifecycle_state`. |
| `releases`        | List   | Computed | The releases; each has `id`, `talos_version`, `kubernetes_version`, `lifecycle_state` and `end_of_life_date` (null when not set). |
