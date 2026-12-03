# MCS staff only. The settings always exist; destroying this only removes it from state.
resource "mcs_kubernetes_lifecycle_settings" "this" {
  default_window = {
    week_of_month  = "second"
    weekday        = 1
    start_time     = "02:00"
    duration_hours = 4
  }

  # Bounds for a cluster's custom_window.
  allowed_weekdays    = [0, 1, 2, 3, 4, 5, 6]
  earliest_start_time = "00:00"
  latest_start_time   = "06:00"
  max_duration_hours  = 8

  max_parallel_upgrades  = 5
  announcement_lead_days = 14
  reminder_lead_hours    = 24
}
