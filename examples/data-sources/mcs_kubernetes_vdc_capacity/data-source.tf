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
