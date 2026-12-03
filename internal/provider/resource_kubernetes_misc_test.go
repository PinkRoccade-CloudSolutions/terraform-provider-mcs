package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccKubernetesAccessBindingResource_CRUD(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()

	const base = "/api/v3/kubernetes/access-bindings/"
	store := newSingleObjectStore(mock, base, "binding-uuid-1", map[string]interface{}{"user": nil, "group": nil, "namespace": ""},
		func(obj, _ map[string]interface{}) {
			obj["impersonation_group"] = fmt.Sprintf("mcs:%v", obj["role"])
			obj["username"], obj["group_name"] = nil, nil
			if obj["user"] != nil {
				obj["username"] = "jdoe"
			}
			if obj["group"] != nil {
				obj["group_name"] = "ops"
			}
		})

	const addr = "mcs_kubernetes_access_binding.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				Config: providerConfigBlock(mock.URL()) + `
resource "mcs_kubernetes_access_binding" "test" {
  cluster = "cluster-uuid-1"
  user    = 12
  role    = "view"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "binding-uuid-1"),
					resource.TestCheckResourceAttr(addr, "user", "12"),
					resource.TestCheckNoResourceAttr(addr, "group"),
					resource.TestCheckResourceAttr(addr, "namespace", ""),
					resource.TestCheckResourceAttr(addr, "username", "jdoe"),
					resource.TestCheckNoResourceAttr(addr, "group_name"),
					resource.TestCheckResourceAttr(addr, "impersonation_group", "mcs:view"),
				),
			},
			{
				Config: providerConfigBlock(mock.URL()) + `
resource "mcs_kubernetes_access_binding" "test" {
  cluster   = "cluster-uuid-1"
  group     = 3
  role      = "edit"
  namespace = "payments"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "binding-uuid-1"),
					resource.TestCheckResourceAttr(addr, "group", "3"),
					resource.TestCheckNoResourceAttr(addr, "user"),
					resource.TestCheckResourceAttr(addr, "group_name", "ops"),
					resource.TestCheckResourceAttr(addr, "namespace", "payments"),
					store.checkWrite(http.MethodPatch, base+"binding-uuid-1/"),
					store.checkStored("user", nil),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccKubernetesAccessBindingResource_UserOrGroup(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{{
			Config: providerConfigBlock(mock.URL()) + `
resource "mcs_kubernetes_access_binding" "test" {
  cluster = "cluster-uuid-1"
  user    = 12
  group   = 3
  role    = "admin"
}`,
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination`),
		}},
	})
}

func TestAccKubernetesReleaseResource_CRUD(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()

	const base = "/api/v3/kubernetes/releases/"
	store := newSingleObjectStore(mock, base, "rel-uuid-9", map[string]interface{}{"end_of_life_date": nil}, nil)

	const addr = "mcs_kubernetes_release.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				Config: providerConfigBlock(mock.URL()) + `
resource "mcs_kubernetes_release" "test" {
  talos_version      = "v1.10.4"
  kubernetes_version = "v1.33.2"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "rel-uuid-9"),
					resource.TestCheckResourceAttr(addr, "lifecycle_state", "available"),
					resource.TestCheckNoResourceAttr(addr, "end_of_life_date"),
				),
			},
			{
				Config: providerConfigBlock(mock.URL()) + `
resource "mcs_kubernetes_release" "test" {
  talos_version      = "v1.10.4"
  kubernetes_version = "v1.33.2"
  lifecycle_state    = "deprecated"
  end_of_life_date   = "2027-06-30"
}`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "lifecycle_state", "deprecated"),
					resource.TestCheckResourceAttr(addr, "end_of_life_date", "2027-06-30"),
					store.checkWrite(http.MethodPatch, base+"rel-uuid-9/"),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func lifecycleSettingsMock(mock *mockAPIServer) *singleObjectStore {
	s := &singleObjectStore{obj: map[string]interface{}{
		"default_window":      map[string]interface{}{"week_of_month": "second", "weekday": 1, "start_time": "02:00", "duration_hours": 4},
		"allowed_weekdays":    []interface{}{0, 1, 2, 3, 4},
		"earliest_start_time": "00:00", "latest_start_time": "06:00", "max_duration_hours": 8, "max_parallel_upgrades": 5,
		"announcement_email_template": nil, "reminder_email_template": nil, "deprecated_email_template": nil,
		"end_of_life_email_template": nil, "announcement_lead_days": 14, "reminder_lead_hours": 24,
		"email_template_options": []interface{}{}, "timezone": "Europe/Amsterdam", "next_window_start": "2027-01-12T02:00:00+01:00",
	}}
	mock.On(kubernetesLifecycleSettingsPath, func(w http.ResponseWriter, r *http.Request, body []byte) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if r.Method == http.MethodPut {
			s.writes = append(s.writes, r.Method+" "+r.URL.Path)
			var req map[string]interface{}
			_ = json.Unmarshal(body, &req)
			for k, v := range req {
				s.obj[k] = v
			}
		}
		writeJSON(w, http.StatusOK, s.obj)
	})
	return s
}

func TestAccKubernetesLifecycleSettingsResource_CRUD(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	store := lifecycleSettingsMock(mock)

	const addr = "mcs_kubernetes_lifecycle_settings.test"
	config := func(parallel int) string {
		return providerConfigBlock(mock.URL()) + fmt.Sprintf(`
resource "mcs_kubernetes_lifecycle_settings" "test" {
  default_window = {
    week_of_month  = "second"
    weekday        = 1
    start_time     = "02:00"
    duration_hours = 4
  }
  allowed_weekdays      = [0, 1, 2, 3, 4]
  earliest_start_time   = "00:00"
  latest_start_time     = "06:00"
  max_duration_hours    = 8
  max_parallel_upgrades = %d
}`, parallel)
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				Config: config(5),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "lifecycle-settings"),
					resource.TestCheckResourceAttr(addr, "default_window.week_of_month", "second"),
					resource.TestCheckResourceAttr(addr, "allowed_weekdays.#", "5"),
					resource.TestCheckResourceAttr(addr, "announcement_lead_days", "14"),
					resource.TestCheckResourceAttr(addr, "timezone", "Europe/Amsterdam"),
					resource.TestCheckNoResourceAttr(addr, "announcement_email_template"),
					store.checkWrite(http.MethodPut, kubernetesLifecycleSettingsPath),
				),
			},
			{
				Config: config(10),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "max_parallel_upgrades", "10"),
					store.checkStored("max_parallel_upgrades", 10),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateId:     "lifecycle-settings",
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccKubernetesDataSources(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	newK8sMock(mock)
	lifecycleSettingsMock(mock)
	mock.On("/api/v3/kubernetes/node-sizes/", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"worker_cpu_choices": []int{2, 4, 8}, "worker_memory_gb_choices": []int{8, 16, 32}, "max_nodes_per_pool": 20,
			"os_disk_gb": 40, "control_plane_nodes": 3, "control_plane_cpu": 4, "control_plane_memory_gb": 8,
		})
	})
	var capacityQuery string
	mock.On("/api/v3/kubernetes/vdc-capacity/", func(w http.ResponseWriter, r *http.Request, _ []byte) {
		capacityQuery = r.URL.RawQuery
		res := map[string]interface{}{"cpu": 64, "memory_gb": 256.5, "storage_gb": 4000}
		writeJSON(w, http.StatusOK, []interface{}{map[string]interface{}{
			"id": k8sTestVdcA, "name": "VDC-A", "customer": k8sTestCustomer, "customer_name": "Acme", "customer_slug": "acme",
			"zone": "zone-1", "datacenters": []interface{}{}, "eligible": false, "reasons": []string{"endpoint_not_configured"},
			"reason_datacenters": []interface{}{}, "stretches_network": false, "stretches_to": []interface{}{},
			"nodestorage_step": nil, "data_disk_max_size": nil, "quota": res, "used_by_vms": res, "used_by_kubernetes": res, "free": res,
		}})
	})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{Config: k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3))},
			{
				Config: k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3)) + fmt.Sprintf(`
data "mcs_kubernetes_cluster" "by_name" {
  name = "prod"
  depends_on = [mcs_kubernetes_cluster.test]
}
data "mcs_kubernetes_cluster" "by_id" {
  id = mcs_kubernetes_cluster.test.id
}
data "mcs_kubernetes_releases" "all" {}
data "mcs_kubernetes_releases" "available" {
  lifecycle_state = "available"
}
data "mcs_kubernetes_upgrade_targets" "prod" {
  cluster = mcs_kubernetes_cluster.test.id
}
data "mcs_kubernetes_node_sizes" "all" {}
data "mcs_kubernetes_vdc_capacity" "for_domain" {
  domain = %q
}
data "mcs_kubernetes_lifecycle_settings" "current" {}
`, k8sTestDomain),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_name", "id", "cluster-uuid-1"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_name", "node_pools.0.name", "workers"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_name", "node_pools.0.os_disk_gb", "40"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_name", "virtual_datacenters.#", "2"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_name", "network_placement", "standard"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_id", "name", "prod"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_id", "load_balancer_pool_prefix", "203.0.113.16/28"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_cluster.by_id", "control_plane_cpu", "4"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_releases.all", "releases.#", "2"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_releases.all", "recommended", k8sReleaseNew),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_releases.available", "releases.#", "1"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_releases.available", "releases.0.id", k8sReleaseOld),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_upgrade_targets.prod", "latest", k8sReleaseNew),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_upgrade_targets.prod", "targets.0.requires_force", "false"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_node_sizes.all", "worker_cpu_choices.#", "3"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_node_sizes.all", "max_nodes_per_pool", "20"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_vdc_capacity.for_domain", "virtual_datacenters.0.eligible", "false"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_vdc_capacity.for_domain", "virtual_datacenters.0.reasons.0", "endpoint_not_configured"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_vdc_capacity.for_domain", "virtual_datacenters.0.free_memory_gb", "256.5"),
					resource.TestCheckNoResourceAttr("data.mcs_kubernetes_vdc_capacity.for_domain", "virtual_datacenters.0.nodestorage_step"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_lifecycle_settings.current", "default_window.start_time", "02:00"),
					resource.TestCheckResourceAttr("data.mcs_kubernetes_lifecycle_settings.current", "max_parallel_upgrades", "5"),
					checkK8s(func() error {
						if capacityQuery != "domain="+k8sTestDomain {
							return fmt.Errorf("vdc-capacity query = %q", capacityQuery)
						}
						return nil
					}),
				),
			},
			{
				Config: providerConfigBlock(mock.URL()) + `
data "mcs_kubernetes_cluster" "missing" {
  name = "nope"
}`,
				ExpectError: regexp.MustCompile(`Expected one Kubernetes cluster named "nope", found 0`),
			},
		},
	})
}
