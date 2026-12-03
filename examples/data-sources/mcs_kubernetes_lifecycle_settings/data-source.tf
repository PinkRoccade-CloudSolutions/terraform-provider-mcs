data "mcs_kubernetes_lifecycle_settings" "current" {}

output "platform_window" {
  value = data.mcs_kubernetes_lifecycle_settings.current.default_window
}

output "custom_window_bounds" {
  value = {
    weekdays = data.mcs_kubernetes_lifecycle_settings.current.allowed_weekdays
    earliest = data.mcs_kubernetes_lifecycle_settings.current.earliest_start_time
    latest   = data.mcs_kubernetes_lifecycle_settings.current.latest_start_time
  }
}
