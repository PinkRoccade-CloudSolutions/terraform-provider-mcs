---
page_title: "mcs_kubernetes_lifecycle_settings Resource - mcs"
subcategory: "Kubernetes"
description: |-
  MCS staff only: manages the MCS-wide Kubernetes Lifecycle Settings: maintenance windows, upgrade parallelism and maintenance emails.
---

# mcs_kubernetes_lifecycle_settings (Resource)

**MCS staff only.** Manages the MCS-wide Kubernetes Lifecycle Settings: the Platform schedule's maintenance window, the bounds a cluster's `custom_window` must fit, how many clusters MCS upgrades at the same time, and the emails sent around scheduled upgrades. The default window must itself fit the custom-window bounds.

The settings always exist in MCS: creating and updating this resource both save them, and destroying it only removes it from the Terraform state (with a warning); MCS keeps the current values. Use the `mcs_kubernetes_lifecycle_settings` data source to read the settings without managing them.

## Example Usage

```hcl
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
```

## Attributes

| Attribute                     | Type         | Required | Description |
|-------------------------------|--------------|----------|-------------|
| `default_window`              | Object       | **Yes**  | The Platform schedule's monthly maintenance window: `week_of_month` (`first`, `second`, `third`, `fourth` or `last`), `weekday` (`0` = Monday .. `6` = Sunday), `start_time` (`HH:MM`, Europe/Amsterdam) and `duration_hours` (1–24). |
| `allowed_weekdays`            | List(Number) | **Yes**  | Weekdays a custom window may fall on (`0`–`6`). |
| `earliest_start_time`         | String       | **Yes**  | Earliest start of a custom window, `HH:MM`. |
| `latest_start_time`           | String       | **Yes**  | Latest start of a custom window, `HH:MM`. |
| `max_duration_hours`          | Number       | **Yes**  | Longest custom window in hours (1–24). |
| `max_parallel_upgrades`       | Number       | **Yes**  | Clusters MCS upgrades at the same time (1–100). |
| `announcement_email_template` | String       | No       | Email template sent to the customer contacts ahead of a scheduled upgrade. Unset sends none. |
| `reminder_email_template`     | String       | No       | Email template sent shortly before a scheduled upgrade. Unset sends none. |
| `deprecated_email_template`   | String       | No       | Email template sent when a Customer-Managed cluster's release is deprecated. Unset sends none. |
| `end_of_life_email_template`  | String       | No       | Email template sent when a Customer-Managed cluster's release is end of life. Unset sends none. |
| `announcement_lead_days`      | Number       | No       | Days before the window opens that the announcement is sent (1–60). Kept as MCS has it when unset. |
| `reminder_lead_hours`         | Number       | No       | Hours before the window opens that the reminder is sent (1–168); less than the announcement. Kept as MCS has it when unset. |

**Read-only attributes:**

| Attribute           | Type   | Description |
|---------------------|--------|-------------|
| `id`                | String | Always `lifecycle-settings`. |
| `timezone`          | String | Time zone of the windows (Europe/Amsterdam). |
| `next_window_start` | String | When the default window next opens. |

## Import

```shell
terraform import mcs_kubernetes_lifecycle_settings.this lifecycle-settings
```
