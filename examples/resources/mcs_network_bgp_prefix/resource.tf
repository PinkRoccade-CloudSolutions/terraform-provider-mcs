# A Kubernetes cluster deployed directly on a network (not by MCS) announces its
# load balancer addresses to the domain's FortiGate VDOM over BGP.

data "mcs_network" "k8s" {
  name = "NET-K8S"
}

data "mcs_customer" "acme" {
  name = "Acme"
}

data "mcs_ippool" "lbpools" {
  name = "Loadbalancer Pool"
}

resource "mcs_network_bgp_peering" "k8s" {
  network = data.mcs_network.k8s.id
}

# The addresses the cluster's load balancer hands out.
resource "mcs_loadbalancer_pool" "k8s" {
  name     = "k8s-lb"
  ip_pool  = data.mcs_ippool.lbpools.id
  customer = data.mcs_customer.acme.id
}

# Accept the pool from the cluster nodes. Referring to the peering's network
# orders the prefix after peering is switched on and before it is switched off.
resource "mcs_network_bgp_prefix" "ingress" {
  network            = mcs_network_bgp_peering.k8s.network
  direction          = "in"
  load_balancer_pool = mcs_loadbalancer_pool.k8s.id
  le                 = 32
  description        = "k8s load balancer addresses"
}

# Advertise a default route to the cluster nodes.
resource "mcs_network_bgp_prefix" "default_route" {
  network     = mcs_network_bgp_peering.k8s.network
  direction   = "out"
  prefix      = "0.0.0.0/0"
  description = "default route"
}

output "k8s_lb_prefix" {
  value = mcs_network_bgp_prefix.ingress.prefix
}
