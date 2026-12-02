---
page_title: "mcs_network_bgp_prefix Resource - mcs"
subcategory: "Networking"
description: |-
  Manages one BGP prefix of a network with BGP peering on: a prefix the VDOM accepts from or advertises to the peers.
---

# mcs_network_bgp_prefix (Resource)

Manages one BGP prefix of a network with BGP peering on (see `mcs_network_bgp_peering`). An inbound prefix (`direction = "in"`) is a prefix the domain's FortiGate VDOM accepts from the BGP peers on the network, such as the nodes of a Kubernetes cluster you deployed yourself; it is added to the load balancer pools of the MCS Kubernetes clusters the VDOM already accepts. An outbound prefix (`direction = "out"`) is one the VDOM advertises to the peers, such as a default route.

Every create, update and delete saves the prefix in MCS and queues one BGP change job that configures the FortiGate VDOM; Terraform waits until the job has finished. If the job fails, MCS rolls the FortiGate back, and the error shows the failed step and the rollback error. The create request is sent exactly once (it is never retried automatically).

**Inbound prefixes come from a load balancer pool.** Set `load_balancer_pool` to a free load balancer pool of the network's customer; MCS reads `prefix` from the pool and assigns the pool to the BGP prefix until you destroy it (a pool held by a BGP prefix cannot be destroyed). Only MCS staff may instead accept a free `prefix` without a pool. The provider requires exactly one of the two for an inbound prefix.

**Outbound prefixes** need `prefix` and cannot have a `load_balancer_pool`.

**Refusals.** MCS checks a prefix before queueing it and reports a rejected value per field (HTTP 400): for example a pool that is not free, a duplicate prefix, or a staff `prefix` that equals an existing load balancer pool's prefix (use `load_balancer_pool` for that). A setting the firewall's BGP driver cannot run, such as `le`, is refused with HTTP 409 and MCS's reason.

**Ordering.** Set `network` to `mcs_network_bgp_peering.<name>.network` rather than to the network's ID. Terraform then creates the prefix after peering is switched on and destroys it before peering is switched off, which MCS requires: it refuses (HTTP 409) to create a prefix while peering is off, and to switch peering off while the network has prefixes.

**A failed create.** MCS keeps a saved prefix when its job rolls back (the next change on the network applies it again). Terraform keeps it in state and marks it tainted, so the next apply destroys it, which frees its pool, and creates it again.

**Concurrency.** A network that has no domain, is not active, or has a deploy or teardown queued is refused with HTTP 409; the error is reported with MCS's reason and not retried.

## Example Usage

```hcl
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
```

## Attributes

| Attribute            | Type   | Required | Description |
|----------------------|--------|----------|-------------|
| `network`            | String | **Yes**  | UUID of the network; it must have BGP peering on. Changing it recreates the prefix. |
| `direction`          | String | **Yes**  | `in` (the VDOM accepts the prefix from the peers) or `out` (the VDOM advertises it to them). Changing it recreates the prefix. |
| `load_balancer_pool` | String | No       | Inbound only: UUID of a free load balancer pool of the network's customer whose prefix the VDOM accepts. Changing it recreates the prefix. |
| `prefix`             | String | No       | IPv4 prefix in CIDR notation with the host bits cleared, e.g. `203.0.113.16/28`. Required for `out`; for `in`, set it (MCS staff only) instead of `load_balancer_pool`. With a pool, it is read from the pool. Changing it recreates the prefix. |
| `le`                 | Number | No       | Also match longer prefixes inside `prefix`, up to this length (FortiOS prefix-list `le`), e.g. `28`. Between the prefix length + 1 and 32. Unset: for `in`, MCS matches up to `32` (any longer prefix inside, and a /32 exactly); for `out`, only the exact prefix. |
| `description`        | String | No       | What the prefix is for (max 255 characters). Defaults to `""`. |
| `timeouts`           | Block  | No       | `create`, `update` and `delete` durations (e.g. `"30m"`). All default to 20 minutes. |

`le` and `description` are changed in place; every other change replaces the prefix.

**Read-only attributes:**

| Attribute | Type   | Description |
|-----------|--------|-------------|
| `id`      | String | UUID of the BGP prefix. |

## Import

Find a prefix's UUID in the `inbound_prefixes` and `outbound_prefixes` of `GET /api/v3/networking/networks/<id>/bgp-peering/`, or with `GET /api/v3/networking/bgp-prefixes/?network=<id>`.

```shell
terraform import mcs_network_bgp_prefix.ingress <bgp-prefix-uuid>
```
