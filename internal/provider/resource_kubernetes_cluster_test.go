package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// k8sClusterConfig is an mcs_kubernetes_cluster with the given extra arguments and node pools.
func k8sClusterConfig(url, extra, pools string) string {
	return providerConfigBlock(url) + fmt.Sprintf(`
resource "mcs_kubernetes_cluster" "test" {
  name   = "prod"
  domain = %q
  new_network = {
    network_pool = %q
    bitmask      = 26
  }
  virtual_datacenters         = [%q, %q]
  load_balancer_ip_pool       = %q
  load_balancer_prefix_length = 28
%s
  node_pools = [
%s
  ]
}`, k8sTestDomain, k8sTestPool, k8sTestVdcA, k8sTestVdcB, k8sTestIPPool, extra, pools)
}

func k8sPool(name string, count int) string {
	return fmt.Sprintf(`    { name = %q, node_count = %d, cpu = 4, memory_gb = 16, nodestorage = 100 },`, name, count)
}

func checkK8s(f func() error) resource.TestCheckFunc {
	return func(*terraform.State) error { return f() }
}

func TestAccKubernetesClusterResource_CRUD(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy: func(*terraform.State) error {
			km.mu.Lock()
			defer km.mu.Unlock()
			if len(km.clusters) != 0 {
				return fmt.Errorf("%d clusters left", len(km.clusters))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				// Create on an older release; the deploy fills in the network, pool and API.
				Config: k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q`, k8sReleaseOld), k8sPool("workers", 3)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "cluster-uuid-1"),
					resource.TestCheckResourceAttr(addr, "deployment_name", "acme-prod"),
					resource.TestCheckResourceAttr(addr, "description", ""),
					resource.TestCheckResourceAttr(addr, "customer", k8sTestCustomer),
					resource.TestCheckResourceAttr(addr, "network", "net-uuid-k8s"),
					resource.TestCheckResourceAttr(addr, "network_prefix", "10.40.1.0/26"),
					resource.TestCheckResourceAttr(addr, "load_balancer_pool", "lbpool-uuid-1"),
					resource.TestCheckResourceAttr(addr, "load_balancer_pool_prefix", "203.0.113.16/28"),
					resource.TestCheckResourceAttr(addr, "release", k8sReleaseOld),
					resource.TestCheckResourceAttr(addr, "kubernetes_version", "v1.32.5"),
					resource.TestCheckResourceAttr(addr, "talos_version", "v1.10.4"),
					resource.TestCheckResourceAttr(addr, "api_endpoint", "https://10.40.1.10:6443"),
					resource.TestCheckResourceAttr(addr, "api_address", "10.40.1.10"),
					resource.TestCheckResourceAttr(addr, "managed_by", "terraform"),
					resource.TestCheckResourceAttr(addr, "update_policy", "platform_schedule"),
					resource.TestCheckResourceAttr(addr, "proxy_enabled", "false"),
					resource.TestCheckNoResourceAttr(addr, "proxy_url"),
					resource.TestCheckResourceAttr(addr, "tags.%", "0"),
					resource.TestCheckResourceAttr(addr, "control_plane_nodes", "3"),
					resource.TestCheckResourceAttr(addr, "worker_nodes", "3"),
					resource.TestCheckResourceAttr(addr, "virtual_datacenters.#", "2"),
					resource.TestCheckResourceAttr(addr, "virtual_datacenters.1", k8sTestVdcB),
					resource.TestCheckResourceAttr(addr, "node_pools.#", "1"),
					resource.TestCheckResourceAttr(addr, "node_pools.0.name", "workers"),
					resource.TestCheckResourceAttr(addr, "node_pools.0.node_count", "3"),
					resource.TestCheckResourceAttr(addr, "node_pool_ids.workers", "pool-uuid-1"),
					resource.TestCheckResourceAttr(addr, "new_network.bitmask", "26"),
					checkK8s(func() error {
						body := km.lastBody("POST clusters")
						if _, sent := body["network"]; sent {
							return fmt.Errorf("create body must not carry network: %v", body)
						}
						if body["release"] != k8sReleaseOld || body["update_policy"] != "platform_schedule" ||
							fmt.Sprint(body["new_network"]) != "map[bitmask:26 network_pool:"+k8sTestPool+"]" {
							return fmt.Errorf("unexpected create body: %v", body)
						}
						if _, sent := body["acknowledge_customer_managed_updates"]; sent {
							return fmt.Errorf("acknowledgement sent without manual policy: %v", body)
						}
						return nil
					}),
				),
			},
			{
				// A description is changed in place without a deploy.
				Config: k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q
  description = "production"`, k8sReleaseOld), k8sPool("workers", 3)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("worker_nodes"), knownvalue.Int64Exact(3)),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "description", "production"),
					checkK8s(func() error {
						if b := km.lastBody("PATCH cluster"); fmt.Sprint(b) != "map[description:production]" {
							return fmt.Errorf("PATCH body = %v, want only the description", b)
						}
						return nil
					}),
				),
			},
			{
				// The proxy, tags and load balancer pool run the deploy.
				Config: strings.Replace(k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q
  description   = "production"
  proxy_enabled = true
  tags          = { env = "prod" }`, k8sReleaseOld), k8sPool("workers", 3)), k8sTestIPPool, k8sTestIPPool2, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "proxy_enabled", "true"),
					resource.TestCheckResourceAttr(addr, "proxy_url", "https://k8s-proxy.mcs.example/cluster-uuid-1"),
					resource.TestCheckResourceAttr(addr, "tags.env", "prod"),
					resource.TestCheckResourceAttr(addr, "load_balancer_ip_pool", k8sTestIPPool2),
					resource.TestCheckResourceAttr(addr, "load_balancer_pool", "lbpool-uuid-2"),
					resource.TestCheckResourceAttr(addr, "load_balancer_pool_prefix", "198.51.100.0/27"),
					checkK8s(func() error {
						b := km.lastBody("PATCH cluster")
						if b["proxy_enabled"] != true || b["load_balancer_ip_pool"] != k8sTestIPPool2 ||
							b["load_balancer_prefix_length"] != float64(28) || fmt.Sprint(b["tags"]) != "map[env:prod]" {
							return fmt.Errorf("unexpected PATCH body: %v", b)
						}
						if _, sent := b["description"]; sent {
							return fmt.Errorf("unchanged description sent: %v", b)
						}
						return nil
					}),
				),
			},
			{
				// Resize one pool and add another: one change at a time.
				Config: strings.Replace(k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q
  description   = "production"
  proxy_enabled = true
  tags          = { env = "prod" }`, k8sReleaseOld), k8sPool("workers", 4)+"\n"+k8sPool("gpu", 2)), k8sTestIPPool, k8sTestIPPool2, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "node_pools.#", "2"),
					resource.TestCheckResourceAttr(addr, "node_pools.0.node_count", "4"),
					resource.TestCheckResourceAttr(addr, "node_pools.1.name", "gpu"),
					resource.TestCheckResourceAttr(addr, "node_pool_ids.gpu", "pool-uuid-2"),
					resource.TestCheckResourceAttr(addr, "worker_nodes", "6"),
					checkK8s(func() error {
						if n := km.count("POST node-pools"); n != 1 {
							return fmt.Errorf("pool POSTs = %d, want 1", n)
						}
						if b := km.lastBody("PATCH node-pool"); fmt.Sprint(b) != "map[cpu:4 memory_gb:16 node_count:4 nodestorage:100]" {
							return fmt.Errorf("unexpected pool PATCH: %v", b)
						}
						if b := km.lastBody("POST node-pools"); b["cluster"] != "cluster-uuid-1" || b["name"] != "gpu" {
							return fmt.Errorf("unexpected pool POST: %v", b)
						}
						return nil
					}),
				),
			},
			{
				// Remove a pool, and upgrade to a newer release.
				Config: strings.Replace(k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q
  description   = "production"
  proxy_enabled = true
  tags          = { env = "prod" }`, k8sReleaseNew), k8sPool("gpu", 2)), k8sTestIPPool, k8sTestIPPool2, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "node_pools.#", "1"),
					resource.TestCheckResourceAttr(addr, "node_pools.0.name", "gpu"),
					resource.TestCheckNoResourceAttr(addr, "node_pool_ids.workers"),
					resource.TestCheckResourceAttr(addr, "worker_nodes", "2"),
					resource.TestCheckResourceAttr(addr, "release", k8sReleaseNew),
					resource.TestCheckResourceAttr(addr, "kubernetes_version", "v1.33.2"),
					checkK8s(func() error {
						if n := km.count("DELETE node-pool"); n != 1 {
							return fmt.Errorf("pool DELETEs = %d, want 1", n)
						}
						if b := km.lastBody("POST upgrades"); fmt.Sprint(b) != "map[to_release:"+k8sReleaseNew+"]" {
							return fmt.Errorf("unexpected upgrade body: %v", b)
						}
						return nil
					}),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
			{
				// Customer-Managed Updates: changed in place, with the acknowledgement.
				Config: strings.Replace(k8sClusterConfig(mock.URL(), fmt.Sprintf(`  release = %q
  description   = "production"
  proxy_enabled = true
  tags          = { env = "prod" }
  update_policy = "manual"
  acknowledge_customer_managed_updates = true`, k8sReleaseNew), k8sPool("gpu", 2)), k8sTestIPPool, k8sTestIPPool2, 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "update_policy", "manual"),
					resource.TestCheckNoResourceAttr(addr, "next_maintenance_at"),
					checkK8s(func() error {
						b := km.lastBody("PATCH cluster")
						if b["update_policy"] != "manual" || b["acknowledge_customer_managed_updates"] != true {
							return fmt.Errorf("unexpected PATCH body: %v", b)
						}
						if km.missingHdr != 0 {
							return fmt.Errorf("%d writes without X-MCS-Managed-By: terraform", km.missingHdr)
						}
						return nil
					}),
				),
			},
		},
	})
}

// A pool managed by mcs_kubernetes_node_pool is not part of the cluster's node_pools.
func TestAccKubernetesNodePoolResource_CRUD(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	config := func(count int) string {
		return k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3)) + fmt.Sprintf(`
resource "mcs_kubernetes_node_pool" "batch" {
  cluster     = mcs_kubernetes_cluster.test.id
  name        = "batch"
  node_count  = %d
  cpu         = 8
  memory_gb   = 32
  nodestorage = 200
}`, count)
	}
	const addr = "mcs_kubernetes_node_pool.batch"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				Config: config(2),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "pool-uuid-2"),
					resource.TestCheckResourceAttr(addr, "cluster", "cluster-uuid-1"),
					resource.TestCheckResourceAttr(addr, "node_count", "2"),
					resource.TestCheckResourceAttr(addr, "os_disk_gb", "40"),
					resource.TestCheckResourceAttr(addr, "virtual_datacenters.0.nodes", "2"),
				),
			},
			{
				// The cluster does not take the separate pool into its node_pools.
				Config:   config(2),
				PlanOnly: true,
			},
			{
				Config: config(5),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "node_count", "5"),
					resource.TestCheckResourceAttr(addr, "virtual_datacenters.0.nodes", "5"),
					resource.TestCheckResourceAttr("mcs_kubernetes_cluster.test", "node_pools.#", "1"),
				),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
			{
				// Removing the pool queues a deploy and leaves the cluster's pool.
				Config: k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3)),
				Check: checkK8s(func() error {
					km.mu.Lock()
					defer km.mu.Unlock()
					if _, ok := km.pools["pool-uuid-2"]; ok || len(km.pools) != 1 {
						return fmt.Errorf("pools left: %v", km.pools)
					}
					return nil
				}),
			},
		},
	})
}

// A deploy that fails after MCS created the cluster keeps it in state as tainted: the next apply
// replaces it.
func TestAccKubernetesClusterResource_DeployFailedTaints(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)
	km.failNext = true

	const addr = "mcs_kubernetes_cluster.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				Config:      k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3)),
				ExpectError: regexp.MustCompile(`(?s)saved as tainted.*pipeline run failed`),
			},
			{
				Config: k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(addr, "id", "cluster-uuid-2"),
			},
		},
	})
}

// A cluster MCS manages (e.g. imported after it was created in the portal) is adopted by the next
// apply: managed_by is planned as terraform and sent on its own PATCH.
func TestAccKubernetesClusterResource_Adopt(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	config := k8sClusterConfig(mock.URL(), "", k8sPool("workers", 3))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					km.mu.Lock()
					km.clusters["cluster-uuid-1"]["managed_by"] = ""
					km.mu.Unlock()
				},
				RefreshState:       true,
				ExpectNonEmptyPlan: true, // the adoption below
				Check:              resource.TestCheckResourceAttr(addr, "managed_by", ""),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "managed_by", "terraform"),
					checkK8s(func() error {
						if b := km.lastBody("PATCH cluster"); fmt.Sprint(b) != "map[managed_by:terraform]" {
							return fmt.Errorf("PATCH body = %v, want only managed_by", b)
						}
						return nil
					}),
				),
			},
		},
	})
}

// A pool removed outside Terraform is added again; a refused change is reported with MCS's reason.
func TestAccKubernetesClusterResource_PoolDriftAndConflict(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	two := k8sPool("workers", 3) + "\n" + k8sPool("gpu", 1)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{Config: k8sClusterConfig(mock.URL(), "", two)},
			{
				PreConfig: func() {
					km.mu.Lock()
					delete(km.pools, "pool-uuid-1") // the "workers" pool
					km.mu.Unlock()
				},
				Config: k8sClusterConfig(mock.URL(), "", two),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "node_pools.#", "2"),
					resource.TestCheckResourceAttr(addr, "worker_nodes", "4"),
				),
			},
			{
				PreConfig: func() {
					km.mu.Lock()
					km.running = true
					km.mu.Unlock()
				},
				Config:      k8sClusterConfig(mock.URL(), `  proxy_enabled = true`, two),
				ExpectError: regexp.MustCompile(`A change to this cluster is already running`),
			},
			{
				PreConfig: func() {
					km.mu.Lock()
					km.running = false
					km.mu.Unlock()
				},
				Config: k8sClusterConfig(mock.URL(), `  proxy_enabled = true`, two),
				Check:  resource.TestCheckResourceAttr(addr, "proxy_enabled", "true"),
			},
		},
	})
}

func TestAccKubernetesClusterResource_ValidateConfig(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	newK8sMock(mock)

	cases := []struct {
		extra, pools string
		err          string
	}{
		{`  update_policy = "custom_schedule"`, k8sPool("workers", 3), "needs a `custom_window`"},
		{`  custom_window = { week_of_month = "first", weekday = 1, start_time = "02:00", duration_hours = 4 }`, k8sPool("workers", 3), "Only `update_policy = \"custom_schedule\"`"},
		{`  update_policy = "manual"`, k8sPool("workers", 3), "acknowledge_customer_managed_updates = true"},
		{"", k8sPool("workers", 3) + "\n" + k8sPool("workers", 1), `Node pool "workers" is listed more than once`},
		{`  custom_window = { week_of_month = "first", weekday = 1, start_time = "2am", duration_hours = 4 }
  update_policy = "custom_schedule"`, k8sPool("workers", 3), "must be a time as HH:MM"},
		{"", k8sPool("Workers", 3), "must be a DNS label"},
	}
	for _, tc := range cases {
		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
			Steps: []resource.TestStep{{
				Config:      k8sClusterConfig(mock.URL(), tc.extra, tc.pools),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(regexp.QuoteMeta(tc.err)),
			}},
		})
	}
}

func TestAccKubernetesClusterResource_CustomSchedule(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{{
			Config: k8sClusterConfig(mock.URL(), `  update_policy = "custom_schedule"
  custom_window = { week_of_month = "last", weekday = 6, start_time = "03:30", duration_hours = 4 }`, k8sPool("workers", 3)),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "custom_window.week_of_month", "last"),
				resource.TestCheckResourceAttr(addr, "custom_window.start_time", "03:30"),
				checkK8s(func() error {
					b := km.lastBody("POST clusters")
					if fmt.Sprint(b["custom_window"]) != "map[duration_hours:4 start_time:03:30 week_of_month:last weekday:6]" {
						return fmt.Errorf("unexpected custom_window: %v", b["custom_window"])
					}
					return nil
				}),
			),
		}},
	})
}

func TestKubernetesOperation_Outcome(t *testing.T) {
	s := func(v string) jobNestedString { return jobNestedString{Value: &v} }
	cases := []struct {
		status, result string
		want           networkOperationState
	}{
		{"QUEUED", "PENDING", networkOperationPending},
		{"PROCESSED", "SUCCESS", networkOperationSucceeded},
		{"PROCESSED", "EXCEPTION", networkOperationFailed},
		{"PROCESSED", "PENDING", networkOperationFailed},
	}
	for _, c := range cases {
		op := kubernetesOperationAPIModel{Status: s(c.status), Result: s(c.result)}
		if got := op.state(); got != c.want {
			t.Errorf("%s/%s: got %v, want %v", c.status, c.result, got, c.want)
		}
	}
	if got := normalizeClockTime("02:00:00"); got != "02:00" {
		t.Errorf("normalizeClockTime = %q", got)
	}
}

func TestAccKubernetesClusterResource_DryRun(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	km := newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	state := func() string {
		km.mu.Lock()
		defer km.mu.Unlock()
		if c, ok := km.clusters["cluster-uuid-1"]; ok {
			return fmt.Sprint(c["state"])
		}
		return "gone"
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{
				// A dry run: the cluster is created in MCS and left planned; nothing is reported.
				Config: k8sClusterConfig(mock.URL(), `  dry_run = true`, k8sPool("workers", 3)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "dry_run", "true"),
					resource.TestCheckNoResourceAttr(addr, "network"),
					resource.TestCheckNoResourceAttr(addr, "load_balancer_pool"),
					resource.TestCheckResourceAttr(addr, "api_endpoint", ""),
					checkK8s(func() error {
						if b := km.lastBody("POST clusters"); b["dry_run"] != true {
							return fmt.Errorf("create body without dry_run: %v", b)
						}
						if s := state(); s != "planned" {
							return fmt.Errorf("cluster is %s, want planned", s)
						}
						return nil
					}),
				),
			},
			{
				// A change to the planned cluster is only checked: it stays planned.
				Config: k8sClusterConfig(mock.URL(), "  dry_run = true\n  proxy_enabled = true", k8sPool("workers", 3)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: checkK8s(func() error {
					if n := km.count("POST deploy"); n != 0 {
						return fmt.Errorf("deploy called %d times while still planned", n)
					}
					if s := state(); s != "planned" {
						return fmt.Errorf("cluster is %s, want planned", s)
					}
					return nil
				}),
			},
			{
				// dry_run true -> false deploys the planned cluster in place.
				Config: k8sClusterConfig(mock.URL(), "  proxy_enabled = true", k8sPool("workers", 3)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(addr, tfjsonpath.New("api_endpoint")),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "cluster-uuid-1"),
					resource.TestCheckResourceAttr(addr, "dry_run", "false"),
					resource.TestCheckResourceAttr(addr, "network", "net-uuid-k8s"),
					resource.TestCheckResourceAttr(addr, "api_endpoint", "https://10.40.1.10:6443"),
					checkK8s(func() error {
						if n := km.count("POST deploy"); n != 1 {
							return fmt.Errorf("deploy called %d times, want 1", n)
						}
						if s := state(); s != "ready" {
							return fmt.Errorf("cluster is %s, want ready", s)
						}
						return nil
					}),
				),
			},
			{
				// A deployed cluster cannot become planned again: dry_run false -> true recreates it.
				Config: k8sClusterConfig(mock.URL(), "  dry_run = true\n  proxy_enabled = true", k8sPool("workers", 3)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(addr, "dry_run", "true"),
			},
		},
	})
}

func TestAccKubernetesClusterResource_ImportPlanned(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	newK8sMock(mock)

	const addr = "mcs_kubernetes_cluster.test"
	config := k8sClusterConfig(mock.URL(), `  dry_run = true`, k8sPool("workers", 3))
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{
			{Config: config},
			{
				// After an import, dry_run comes from whether MCS has the cluster planned.
				Config:                  config,
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts", "force_upgrade", "acknowledge_customer_managed_updates"},
			},
		},
	})
}
