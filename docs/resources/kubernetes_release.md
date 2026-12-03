---
page_title: "mcs_kubernetes_release Resource - mcs"
subcategory: "Kubernetes"
description: |-
  MCS staff only: manages a Talos + Kubernetes release in the tenant's release catalog.
---

# mcs_kubernetes_release (Resource)

**MCS staff only.** Manages a Talos + Kubernetes release in the tenant's release catalog and its release lifecycle state. New clusters are created on an `available` or `recommended` release (the recommended one by default); clusters are upgraded to newer ones. Making a release `recommended` makes the tenant's current recommended release `available`. A `deprecated` release needs an `end_of_life_date`; clusters on it show `support_status = "upgrade_required"`, and `unsupported` once it is `end_of_life`.

## Example Usage

```hcl
# MCS staff only.
resource "mcs_kubernetes_release" "v1_33" {
  talos_version      = "v1.10.4"
  kubernetes_version = "v1.33.2"
  lifecycle_state    = "recommended"
}

resource "mcs_kubernetes_release" "v1_31" {
  talos_version      = "v1.9.6"
  kubernetes_version = "v1.31.9"
  lifecycle_state    = "deprecated"
  end_of_life_date   = "2027-03-31"
}
```

## Attributes

| Attribute            | Type   | Required | Description |
|----------------------|--------|----------|-------------|
| `talos_version`      | String | **Yes**  | Talos Linux version, a semantic version such as `v1.10.4`. |
| `kubernetes_version` | String | **Yes**  | Kubernetes version, a semantic version such as `v1.33.2`. |
| `lifecycle_state`    | String | No       | `available` (default), `recommended`, `deprecated` or `end_of_life`. |
| `end_of_life_date`   | String | No       | When support ends, `YYYY-MM-DD`; required while the release is `deprecated`. |

**Read-only attributes:**

| Attribute | Type   | Description |
|-----------|--------|-------------|
| `id`      | String | UUID of the release. |

## Import

```shell
terraform import mcs_kubernetes_release.v1_33 <release-uuid>
```
