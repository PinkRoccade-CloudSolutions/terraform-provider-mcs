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
