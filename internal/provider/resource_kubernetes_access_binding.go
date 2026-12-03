package provider

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var kubernetesRoles = []string{"view", "edit", "admin", "cluster-admin"}

type KubernetesAccessBindingResourceModel struct {
	Id                 types.String `tfsdk:"id"`
	Cluster            types.String `tfsdk:"cluster"`
	User               types.Int64  `tfsdk:"user"`
	Group              types.Int64  `tfsdk:"group"`
	Role               types.String `tfsdk:"role"`
	Namespace          types.String `tfsdk:"namespace"`
	Username           types.String `tfsdk:"username"`
	GroupName          types.String `tfsdk:"group_name"`
	ImpersonationGroup types.String `tfsdk:"impersonation_group"`
}

// kubernetesAccessBindingAPI is AccessBinding.
type kubernetesAccessBindingAPI struct {
	Id                 string  `json:"id,omitempty"`
	Cluster            string  `json:"cluster"`
	User               *int64  `json:"user"`
	Group              *int64  `json:"group"`
	Role               string  `json:"role"`
	Namespace          string  `json:"namespace"`
	Username           *string `json:"username,omitempty"`
	GroupName          *string `json:"group_name,omitempty"`
	ImpersonationGroup string  `json:"impersonation_group,omitempty"`
}

func NewKubernetesAccessBindingResource() resource.Resource {
	return &crudResource[KubernetesAccessBindingResourceModel, kubernetesAccessBindingAPI]{
		typeSuffix: "kubernetes_access_binding",
		label:      "Kubernetes access binding",
		collection: "/api/v3/kubernetes/access-bindings/",
		usePatch:   true,
		schema: schema.Schema{
			Description: "Grants an MCS user or group a Kubernetes role on a cluster, through the MCS kubectl proxy " +
				"(`proxy_enabled` on the cluster). MCS pushes the RBAC to the cluster when it is up.",
			Attributes: map[string]schema.Attribute{
				"id": stableString("UUID of the access binding."),
				"cluster": schema.StringAttribute{
					Required:      true,
					Description:   "UUID of the Kubernetes cluster. Changing it recreates the binding.",
					Validators:    []validator.String{stringvalidator.LengthAtLeast(1)},
					PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				},
				"user": schema.Int64Attribute{
					Optional:    true,
					Description: "MCS user ID. Exactly one of `user` and `group`.",
					Validators: []validator.Int64{int64validator.ExactlyOneOf(
						path.MatchRoot("user"), path.MatchRoot("group"))},
				},
				"group": schema.Int64Attribute{
					Optional:    true,
					Description: "MCS group ID. Exactly one of `user` and `group`.",
				},
				"role": schema.StringAttribute{
					Required:    true,
					Description: "Kubernetes role: `view`, `edit`, `admin` or `cluster-admin`.",
					Validators:  []validator.String{stringvalidator.OneOf(kubernetesRoles...)},
				},
				"namespace": schema.StringAttribute{
					Optional:    true,
					Computed:    true,
					Default:     stringdefault.StaticString(""),
					Description: "Namespace to limit the role to; empty (the default) for cluster-wide.",
					Validators: []validator.String{
						stringvalidator.LengthAtMost(63),
						stringvalidator.RegexMatches(kubernetesNamespaceRe, "must be empty or a DNS label"),
					},
				},
				"username":            rsVolatileString("Username of the user; null for a group binding."),
				"group_name":          rsVolatileString("Name of the group; null for a user binding."),
				"impersonation_group": rsVolatileString("Kubernetes group the proxy impersonates for this binding."),
			},
		},
		idOf: func(m *KubernetesAccessBindingResourceModel) string { return m.Id.ValueString() },
		toAPI: func(m *KubernetesAccessBindingResourceModel) any {
			return kubernetesAccessBindingAPI{
				Cluster: m.Cluster.ValueString(), User: int64Ptr(m.User), Group: int64Ptr(m.Group),
				Role: m.Role.ValueString(), Namespace: m.Namespace.ValueString(),
			}
		},
		fromAPI: func(a *kubernetesAccessBindingAPI, m *KubernetesAccessBindingResourceModel) {
			m.Id = types.StringValue(a.Id)
			m.Cluster = types.StringValue(a.Cluster)
			m.User = types.Int64PointerValue(a.User)
			m.Group = types.Int64PointerValue(a.Group)
			m.Role = types.StringValue(a.Role)
			m.Namespace = types.StringValue(a.Namespace)
			m.Username = strOrNull(a.Username)
			m.GroupName = strOrNull(a.GroupName)
			m.ImpersonationGroup = types.StringValue(a.ImpersonationGroup)
		},
	}
}
