package provider

import (
	"context"
	"fmt"

	"github.com/PinkRoccade-CloudSolutions/terraform-provider-mcs/internal/apiclient"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &KubernetesLifecycleSettingsResource{}
	_ resource.ResourceWithImportState = &KubernetesLifecycleSettingsResource{}
)

const (
	kubernetesLifecycleSettingsPath = "/api/v3/kubernetes/lifecycle-settings/"
	kubernetesLifecycleSettingsID   = "lifecycle-settings"
)

// KubernetesLifecycleSettingsResource manages the MCS-wide Lifecycle Settings: one object that
// always exists, so create and update both PUT it and destroy only forgets it.
type KubernetesLifecycleSettingsResource struct {
	client *apiclient.Client
}

type KubernetesLifecycleSettingsModel struct {
	Id                        types.String `tfsdk:"id"`
	DefaultWindow             types.Object `tfsdk:"default_window"`
	AllowedWeekdays           types.List   `tfsdk:"allowed_weekdays"`
	EarliestStartTime         types.String `tfsdk:"earliest_start_time"`
	LatestStartTime           types.String `tfsdk:"latest_start_time"`
	MaxDurationHours          types.Int64  `tfsdk:"max_duration_hours"`
	MaxParallelUpgrades       types.Int64  `tfsdk:"max_parallel_upgrades"`
	AnnouncementEmailTemplate types.String `tfsdk:"announcement_email_template"`
	ReminderEmailTemplate     types.String `tfsdk:"reminder_email_template"`
	DeprecatedEmailTemplate   types.String `tfsdk:"deprecated_email_template"`
	EndOfLifeEmailTemplate    types.String `tfsdk:"end_of_life_email_template"`
	AnnouncementLeadDays      types.Int64  `tfsdk:"announcement_lead_days"`
	ReminderLeadHours         types.Int64  `tfsdk:"reminder_lead_hours"`
	Timezone                  types.String `tfsdk:"timezone"`
	NextWindowStart           types.String `tfsdk:"next_window_start"`
}

// kubernetesLifecycleSettingsAPI is LifecycleSettings.
type kubernetesLifecycleSettingsAPI struct {
	DefaultWindow             kubernetesWindowAPI `json:"default_window"`
	AllowedWeekdays           []int64             `json:"allowed_weekdays"`
	EarliestStartTime         string              `json:"earliest_start_time"`
	LatestStartTime           string              `json:"latest_start_time"`
	MaxDurationHours          int64               `json:"max_duration_hours"`
	MaxParallelUpgrades       int64               `json:"max_parallel_upgrades"`
	AnnouncementEmailTemplate *string             `json:"announcement_email_template"`
	ReminderEmailTemplate     *string             `json:"reminder_email_template"`
	DeprecatedEmailTemplate   *string             `json:"deprecated_email_template"`
	EndOfLifeEmailTemplate    *string             `json:"end_of_life_email_template"`
	AnnouncementLeadDays      *int64              `json:"announcement_lead_days,omitempty"`
	ReminderLeadHours         *int64              `json:"reminder_lead_hours,omitempty"`
	Timezone                  string              `json:"timezone,omitempty"`
	NextWindowStart           string              `json:"next_window_start,omitempty"`
}

func NewKubernetesLifecycleSettingsResource() resource.Resource {
	return &KubernetesLifecycleSettingsResource{}
}

func (r *KubernetesLifecycleSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kubernetes_lifecycle_settings"
}

func kubernetesEmailTemplate(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Description: desc + " Unset sends none.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

func (r *KubernetesLifecycleSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	window := kubernetesWindowSchema("The Platform schedule's monthly maintenance window: when MCS upgrades clusters " +
		"with `update_policy = \"platform_schedule\"`. It must fit the custom-window bounds below.")
	window.Optional, window.Required = false, true
	resp.Schema = schema.Schema{
		Description: "MCS staff only: manages the MCS-wide Kubernetes Lifecycle Settings: the default maintenance window, " +
			"the bounds a cluster's custom window must fit, how many clusters upgrade in parallel and the maintenance " +
			"emails. The settings always exist: destroying this resource only removes it from the Terraform state.",
		Attributes: map[string]schema.Attribute{
			"id":             stableString("Always `lifecycle-settings`."),
			"default_window": window,
			"allowed_weekdays": schema.ListAttribute{
				Required:    true,
				ElementType: types.Int64Type,
				Description: "Weekdays a custom window may fall on: `0` = Monday .. `6` = Sunday.",
				Validators: []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues(),
					listvalidator.ValueInt64sAre(int64validator.Between(0, 6))},
			},
			"earliest_start_time": schema.StringAttribute{
				Required:    true,
				Description: "Earliest start of a custom window, `HH:MM` (Europe/Amsterdam).",
				Validators:  []validator.String{stringvalidator.RegexMatches(kubernetesClockRe, "must be a time as HH:MM")},
			},
			"latest_start_time": schema.StringAttribute{
				Required:    true,
				Description: "Latest start of a custom window, `HH:MM` (Europe/Amsterdam).",
				Validators:  []validator.String{stringvalidator.RegexMatches(kubernetesClockRe, "must be a time as HH:MM")},
			},
			"max_duration_hours": schema.Int64Attribute{
				Required:    true,
				Description: "Longest custom window in hours (1-24).",
				Validators:  []validator.Int64{int64validator.Between(1, 24)},
			},
			"max_parallel_upgrades": schema.Int64Attribute{
				Required:    true,
				Description: "Clusters MCS upgrades at the same time (1-100).",
				Validators:  []validator.Int64{int64validator.Between(1, 100)},
			},
			"announcement_email_template": kubernetesEmailTemplate("Email template sent to the customer contacts ahead of a scheduled upgrade."),
			"reminder_email_template":     kubernetesEmailTemplate("Email template sent to the customer contacts shortly before a scheduled upgrade."),
			"deprecated_email_template":   kubernetesEmailTemplate("Email template sent when a Customer-Managed cluster's release is deprecated."),
			"end_of_life_email_template":  kubernetesEmailTemplate("Email template sent when a Customer-Managed cluster's release is end of life."),
			"announcement_lead_days": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Days before the maintenance window opens that the announcement is sent (1-60). Kept as MCS has it when unset.",
				Validators:    []validator.Int64{int64validator.Between(1, 60)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"reminder_lead_hours": schema.Int64Attribute{
				Optional:      true,
				Computed:      true,
				Description:   "Hours before the maintenance window opens that the reminder is sent (1-168); less than the announcement. Kept as MCS has it when unset.",
				Validators:    []validator.Int64{int64validator.Between(1, 168)},
				PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"timezone":          rsVolatileString("Time zone of the windows (Europe/Amsterdam)."),
			"next_window_start": rsVolatileString("When the default window next opens."),
		},
	}
}

func (r *KubernetesLifecycleSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*apiclient.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *apiclient.Client, got: %T", req.ProviderData))
		return
	}
	r.client = client
}

func kubernetesLifecycleSettingsToAPI(ctx context.Context, m *KubernetesLifecycleSettingsModel, diags *diag.Diagnostics) kubernetesLifecycleSettingsAPI {
	a := kubernetesLifecycleSettingsAPI{
		EarliestStartTime:         m.EarliestStartTime.ValueString(),
		LatestStartTime:           m.LatestStartTime.ValueString(),
		MaxDurationHours:          m.MaxDurationHours.ValueInt64(),
		MaxParallelUpgrades:       m.MaxParallelUpgrades.ValueInt64(),
		AnnouncementEmailTemplate: stringPtr(m.AnnouncementEmailTemplate),
		ReminderEmailTemplate:     stringPtr(m.ReminderEmailTemplate),
		DeprecatedEmailTemplate:   stringPtr(m.DeprecatedEmailTemplate),
		EndOfLifeEmailTemplate:    stringPtr(m.EndOfLifeEmailTemplate),
		AnnouncementLeadDays:      int64Ptr(m.AnnouncementLeadDays),
		ReminderLeadHours:         int64Ptr(m.ReminderLeadHours),
	}
	if w := kubernetesWindowFromObject(m.DefaultWindow); w != nil {
		a.DefaultWindow = *w
	}
	diags.Append(m.AllowedWeekdays.ElementsAs(ctx, &a.AllowedWeekdays, false)...)
	return a
}

func kubernetesLifecycleSettingsFromAPI(ctx context.Context, m *KubernetesLifecycleSettingsModel, a *kubernetesLifecycleSettingsAPI, diags *diag.Diagnostics) {
	m.Id = types.StringValue(kubernetesLifecycleSettingsID)
	m.DefaultWindow = kubernetesWindowValue(&a.DefaultWindow)
	weekdays, d := types.ListValueFrom(ctx, types.Int64Type, a.AllowedWeekdays)
	diags.Append(d...)
	m.AllowedWeekdays = weekdays
	m.EarliestStartTime = types.StringValue(normalizeClockTime(a.EarliestStartTime))
	m.LatestStartTime = types.StringValue(normalizeClockTime(a.LatestStartTime))
	m.MaxDurationHours = types.Int64Value(a.MaxDurationHours)
	m.MaxParallelUpgrades = types.Int64Value(a.MaxParallelUpgrades)
	m.AnnouncementEmailTemplate = strOrNull(a.AnnouncementEmailTemplate)
	m.ReminderEmailTemplate = strOrNull(a.ReminderEmailTemplate)
	m.DeprecatedEmailTemplate = strOrNull(a.DeprecatedEmailTemplate)
	m.EndOfLifeEmailTemplate = strOrNull(a.EndOfLifeEmailTemplate)
	m.AnnouncementLeadDays = types.Int64PointerValue(a.AnnouncementLeadDays)
	m.ReminderLeadHours = types.Int64PointerValue(a.ReminderLeadHours)
	m.Timezone = types.StringValue(a.Timezone)
	m.NextWindowStart = types.StringValue(a.NextWindowStart)
}

func (r *KubernetesLifecycleSettingsResource) put(ctx context.Context, plan *KubernetesLifecycleSettingsModel, diags *diag.Diagnostics) {
	body := kubernetesLifecycleSettingsToAPI(ctx, plan, diags)
	if diags.HasError() {
		return
	}
	var result kubernetesLifecycleSettingsAPI
	if err := r.client.Put(ctx, kubernetesLifecycleSettingsPath, body, &result); err != nil {
		diags.AddError("Error saving Kubernetes lifecycle settings", err.Error())
		return
	}
	kubernetesLifecycleSettingsFromAPI(ctx, plan, &result, diags)
}

func (r *KubernetesLifecycleSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KubernetesLifecycleSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *KubernetesLifecycleSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KubernetesLifecycleSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var result kubernetesLifecycleSettingsAPI
	if err := r.client.Get(ctx, kubernetesLifecycleSettingsPath, &result); err != nil {
		resp.Diagnostics.AddError("Error reading Kubernetes lifecycle settings", err.Error())
		return
	}
	kubernetesLifecycleSettingsFromAPI(ctx, &state, &result, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *KubernetesLifecycleSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan KubernetesLifecycleSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.put(ctx, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete forgets the settings: MCS always has them, so there is nothing to remove.
func (r *KubernetesLifecycleSettingsResource) Delete(_ context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	resp.Diagnostics.AddWarning("Kubernetes lifecycle settings kept",
		"The MCS lifecycle settings cannot be removed; they were only removed from the Terraform state and keep their current values in MCS.")
}

func (r *KubernetesLifecycleSettingsResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), kubernetesLifecycleSettingsID)...)
}
