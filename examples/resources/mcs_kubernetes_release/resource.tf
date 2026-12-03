# MCS staff only.
resource "mcs_kubernetes_release" "v1_33" {
  talos_version      = "v1.10.4"
  kubernetes_version = "v1.33.2"
  lifecycle_state    = "recommended"
}

resource "mcs_kubernetes_release" "v1_31" {
  talos_version      = "v1.9.6"
  kubernetes_version = "v1.31.9"
  lifecycle_state    = "deprecated"
  end_of_life_date   = "2027-03-31"
}
