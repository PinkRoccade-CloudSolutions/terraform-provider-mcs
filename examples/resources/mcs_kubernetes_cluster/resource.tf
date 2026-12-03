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
