data "mcs_kubernetes_node_sizes" "catalog" {}

output "worker_cpu_choices" {
  value = data.mcs_kubernetes_node_sizes.catalog.worker_cpu_choices
}

output "worker_memory_gb_choices" {
  value = data.mcs_kubernetes_node_sizes.catalog.worker_memory_gb_choices
}
