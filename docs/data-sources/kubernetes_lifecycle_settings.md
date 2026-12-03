---
page_title: "mcs_kubernetes_lifecycle_settings Data Source - mcs"
subcategory: "Kubernetes"
description: |-
  Reads the MCS-wide Kubernetes Lifecycle Settings: the platform maintenance window and the custom-window bounds.
---

# mcs_kubernetes_lifecycle_settings (Data Source)

Reads the MCS-wide Kubernetes Lifecycle Settings: the Platform schedule's maintenance window and the bounds a cluster's `custom_window` must fit. Every signed-in user can read them; MCS staff manage them with the `mcs_kubernetes_lifecycle_settings` resource.

## Example Usage

```hcl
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
```

## Attributes

| Attribute                     | Type         | Mode     | Description |
|-------------------------------|--------------|----------|-------------|
| `id`                          | String       | Computed | Always `lifecycle-settings`. |
| `default_window`              | Object       | Computed | The Platform schedule's monthly maintenance window: `week_of_month`, `weekday`, `start_time` and `duration_hours`. |
| `allowed_weekdays`            | List(Number) | Computed | Weekdays a custom window may fall on: `0` = Monday .. `6` = Sunday. |
| `earliest_start_time`         | String       | Computed | Earliest start of a custom window, `HH:MM`. |
| `latest_start_time`           | String       | Computed | Latest start of a custom window, `HH:MM`. |
| `max_duration_hours`          | Number       | Computed | Longest custom window in hours. |
| `max_parallel_upgrades`       | Number       | Computed | Clusters MCS upgrades at the same time. |
| `announcement_email_template` | String       | Computed | Email template of the upgrade announcement; null sends none. |
| `reminder_email_template`     | String       | Computed | Email template of the upgrade reminder; null sends none. |
| `deprecated_email_template`   | String       | Computed | Email template sent when a Customer-Managed cluster's release is deprecated. |
| `end_of_life_email_template`  | String       | Computed | Email template sent when a Customer-Managed cluster's release is end of life. |
| `announcement_lead_days`      | Number       | Computed | Days before the window that the announcement is sent. |
| `reminder_lead_hours`         | Number       | Computed | Hours before the window that the reminder is sent. |
| `timezone`                    | String       | Computed | Time zone of the windows. |
| `next_window_start`           | String       | Computed | When the default window next opens. |
