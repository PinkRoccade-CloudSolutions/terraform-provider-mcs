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
