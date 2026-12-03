---
page_title: "mcs_kubernetes_access_binding Resource - mcs"
subcategory: "Kubernetes"
description: |-
  Grants an MCS user or group a Kubernetes role on a cluster through the MCS kubectl proxy.
---

# mcs_kubernetes_access_binding (Resource)

Grants an MCS user or group a Kubernetes role on a cluster, cluster-wide or in one namespace. Users reach the cluster with kubectl through the MCS proxy, so the cluster needs `proxy_enabled = true`. MCS pushes the RBAC to the cluster right away when it is up, otherwise after its next deploy.

Changes are saved directly (no job). Access binding writes do not adopt the cluster (`managed_by`); the bindings of a cluster managed by Terraform can only be changed by Terraform.

## Example Usage

```hcl
variable "ops_group_id" {
  type        = number
  description = "MCS group ID of the operations team."
}

variable "developer_user_id" {
  type        = number
  description = "MCS user ID of a developer."
}

data "mcs_kubernetes_cluster" "prod" {
  name = "prod"
}

# Cluster-wide admin for the operations team.
resource "mcs_kubernetes_access_binding" "ops" {
  cluster = data.mcs_kubernetes_cluster.prod.id
  group   = var.ops_group_id
  role    = "cluster-admin"
}

# Edit rights in one namespace for a developer.
resource "mcs_kubernetes_access_binding" "developer" {
  cluster   = data.mcs_kubernetes_cluster.prod.id
  user      = var.developer_user_id
  role      = "edit"
  namespace = "payments"
}
```

## Attributes

| Attribute   | Type   | Required | Description |
|-------------|--------|----------|-------------|
| `cluster`   | String | **Yes**  | UUID of the Kubernetes cluster. Changing it recreates the binding. |
| `role`      | String | **Yes**  | Kubernetes role: `view`, `edit`, `admin` or `cluster-admin`. |
| `user`      | Number | No       | MCS user ID. Exactly one of `user` and `group`. |
| `group`     | Number | No       | MCS group ID. Exactly one of `user` and `group`. |
| `namespace` | String | No       | Namespace to limit the role to (a DNS label); empty (the default) for cluster-wide. |

**Read-only attributes:**

| Attribute             | Type   | Description |
|-----------------------|--------|-------------|
| `id`                  | String | UUID of the access binding. |
| `username`            | String | Username of the user; null for a group binding. |
| `group_name`          | String | Name of the group; null for a user binding. |
| `impersonation_group` | String | Kubernetes group the proxy impersonates for this binding. |

## Import

```shell
terraform import mcs_kubernetes_access_binding.ops <access-binding-uuid>
```
