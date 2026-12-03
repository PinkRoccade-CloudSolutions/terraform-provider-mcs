data "mcs_kubernetes_cluster" "prod" {
  name = "prod"
}

output "prod_api_endpoint" {
  value = data.mcs_kubernetes_cluster.prod.api_endpoint
}

output "prod_node_pools" {
  value = { for p in data.mcs_kubernetes_cluster.prod.node_pools : p.name => p.node_count }
}
