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
