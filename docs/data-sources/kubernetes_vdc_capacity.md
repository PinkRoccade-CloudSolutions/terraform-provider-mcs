---
page_title: "mcs_kubernetes_vdc_capacity Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  Lists the virtual datacenters you can build Kubernetes clusters in, with their free capacity.
---

# mcs_kubernetes_vdc_capacity (Data Source)

Lists the virtual datacenters you can build Kubernetes clusters in, with their quota, free capacity and node storage limits. With `domain`, it says per virtual datacenter whether a new cluster in that domain can use it (`eligible`) and, if not, why (`reasons`); usable ones come first. With `cluster`, it judges the virtual datacenters for a node pool of that cluster.

## Example Usage

```hcl
data "mcs_domain" "production" {
  name = "production"
}

data "mcs_kubernetes_vdc_capacity" "production" {
  domain = data.mcs_domain.production.uuid
}

# The virtual datacenters a cluster in the domain can use, with their free vCPUs.
output "eligible_vdcs" {
  value = {
    for v in data.mcs_kubernetes_vdc_capacity.production.virtual_datacenters : v.name => v.free_cpu if v.eligible
  }
}
```

## Attributes

| Attribute             | Type   | Mode     | Description |
|-----------------------|--------|----------|-------------|
| `domain`              | String | Optional | UUID of the domain a new cluster would use: judge each virtual datacenter for it. |
| `customer`            | String | Optional | UUID of a customer: only its virtual datacenters. |
| `network`             | String | Optional | UUID of an existing network to judge the virtual datacenters against. |
| `cluster`             | String | Optional | UUID of an existing cluster: judge the virtual datacenters for a node pool of it. |
| `virtual_datacenters` | List   | Computed | The virtual datacenters; see below. |

**`virtual_datacenters` attributes:** `id`, `name`, `customer`, `customer_name`, `customer_slug` (a cluster needs one for its deployment name), `zone`, `eligible` (always true without `domain`), `reasons` (why it cannot be used, e.g. `endpoint_not_configured`, `datacenter_not_in_zone` or `no_datastore`), `stretches_network` (choosing it stretches a new network beyond the zone's default datacenters), `nodestorage_step` and `data_disk_max_size` (node storage limits of its endpoint; null without endpoint settings), `quota_cpu`, `quota_memory_gb`, `quota_storage_gb`, `free_cpu`, `free_memory_gb` and `free_storage_gb`.
