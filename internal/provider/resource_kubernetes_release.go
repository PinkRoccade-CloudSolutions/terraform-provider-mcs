package provider

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var kubernetesReleaseStates = []string{"available", "recommended", "deprecated", "end_of_life"}

// kubernetesSemverRe is a semantic version as MCS takes it, e.g. v1.33.2.
var kubernetesSemverRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)

// kubernetesDateRe is a date as YYYY-MM-DD.
var kubernetesDateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

type KubernetesReleaseResourceModel struct {
	Id                types.String `tfsdk:"id"`
	TalosVersion      types.String `tfsdk:"talos_version"`
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	LifecycleState    types.String `tfsdk:"lifecycle_state"`
	EndOfLifeDate     types.String `tfsdk:"end_of_life_date"`
}

// kubernetesReleaseWriteAPI is the KubernetesRelease write body.
type kubernetesReleaseWriteAPI struct {
	TalosVersion      string  `json:"talos_version"`
	KubernetesVersion string  `json:"kubernetes_version"`
	LifecycleState    string  `json:"lifecycle_state"`
	EndOfLifeDate     *string `json:"end_of_life_date"`
}

func NewKubernetesReleaseResource() resource.Resource {
	return &crudResource[KubernetesReleaseResourceModel, kubernetesReleaseAPI]{
		typeSuffix: "kubernetes_release",
		label:      "Kubernetes release",
		collection: "/api/v3/kubernetes/releases/",
		usePatch:   true,
		schema: schema.Schema{
			Description: "MCS staff only: manages a Talos + Kubernetes release in the tenant's release catalog and its " +
				"release lifecycle state. Clusters are created on, and upgraded to, the catalog's releases.",
			Attributes: map[string]schema.Attribute{
				"id": stableString("UUID of the release."),
				"talos_version": schema.StringAttribute{
					Required:    true,
					Description: "Talos Linux version, a semantic version such as `v1.10.4`.",
					Validators: []validator.String{stringvalidator.LengthAtMost(32),
						stringvalidator.RegexMatches(kubernetesSemverRe, "must be a semantic version such as v1.10.4")},
				},
				"kubernetes_version": schema.StringAttribute{
					Required:    true,
					Description: "Kubernetes version, a semantic version such as `v1.33.2`.",
					Validators: []validator.String{stringvalidator.LengthAtMost(32),
						stringvalidator.RegexMatches(kubernetesSemverRe, "must be a semantic version such as v1.33.2")},
				},
				"lifecycle_state": schema.StringAttribute{
					Optional: true,
					Computed: true,
					Default:  stringdefault.StaticString("available"),
					Description: "`available` (default), `recommended`, `deprecated` or `end_of_life`. Making a release " +
						"recommended makes the tenant's current recommended release available. `deprecated` needs " +
						"`end_of_life_date`.",
					Validators: []validator.String{stringvalidator.OneOf(kubernetesReleaseStates...)},
				},
				"end_of_life_date": schema.StringAttribute{
					Optional:    true,
					Description: "When support ends, `YYYY-MM-DD`; required while the release is deprecated.",
					Validators:  []validator.String{stringvalidator.RegexMatches(kubernetesDateRe, "must be a date as YYYY-MM-DD")},
				},
			},
		},
		idOf: func(m *KubernetesReleaseResourceModel) string { return m.Id.ValueString() },
		toAPI: func(m *KubernetesReleaseResourceModel) any {
			return kubernetesReleaseWriteAPI{
				TalosVersion: m.TalosVersion.ValueString(), KubernetesVersion: m.KubernetesVersion.ValueString(),
				LifecycleState: m.LifecycleState.ValueString(), EndOfLifeDate: stringPtr(m.EndOfLifeDate),
			}
		},
		fromAPI: func(a *kubernetesReleaseAPI, m *KubernetesReleaseResourceModel) {
			m.Id = types.StringValue(a.Id)
			m.TalosVersion = types.StringValue(a.TalosVersion)
			m.KubernetesVersion = types.StringValue(a.KubernetesVersion)
			m.LifecycleState = types.StringValue(a.LifecycleState)
			m.EndOfLifeDate = strOrNull(a.EndOfLifeDate)
		},
	}
}
