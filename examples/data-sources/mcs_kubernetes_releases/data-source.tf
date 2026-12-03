data "mcs_kubernetes_releases" "all" {}

output "recommended_release" {
  value = data.mcs_kubernetes_releases.all.recommended
}

output "kubernetes_versions" {
  value = data.mcs_kubernetes_releases.all.releases[*].kubernetes_version
}
