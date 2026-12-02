package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	bgpTestPool       = "pool-uuid-1"
	bgpTestPoolPrefix = "203.0.113.16/28"
)

// prefixIDs lists the BGP Prefixes on the test network; the caller holds m.mu.
func (m *bgpV3Mock) prefixIDs() []string {
	ids := []string{}
	for id, p := range m.bgpPrefixes {
		if p["network"] == bgpTestNetwork {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func copyRow(row map[string]interface{}) map[string]interface{} {
	out := map[string]interface{}{}
	for k, v := range row {
		out[k] = v
	}
	return out
}

// writeOp answers a BGP Prefix write: 202 with the queued job and the row as saved (null on
// DELETE). MCS saves the row before the job runs and keeps it if the job rolls back, so the job
// itself changes nothing in the mock.
func (m *bgpV3Mock) writeOp(w http.ResponseWriter, row map[string]interface{}) {
	j := m.queue(func() {})
	out := m.jobJSON(j)
	if row != nil {
		out["bgp_prefix"] = copyRow(row)
	} else {
		out["bgp_prefix"] = nil
	}
	writeJSON(w, http.StatusAccepted, out)
}

func (m *bgpV3Mock) handlePrefixes(w http.ResponseWriter, r *http.Request, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, bgpPrefixesPath), "/")
	var req map[string]interface{}
	_ = json.Unmarshal(body, &req)

	refuse := func() bool {
		if m.prefixConflict != "" {
			writeJSON(w, http.StatusConflict, map[string]interface{}{"detail": m.prefixConflict, "state": "deploying"})
			return true
		}
		if le, ok := req["le"]; ok && le != nil && m.noLe {
			writeJSON(w, http.StatusConflict, map[string]interface{}{
				"detail": "The firewall's BGP driver cannot set le.", "code": "bgp_capability_missing",
			})
			return true
		}
		if !m.enabled {
			writeJSON(w, http.StatusConflict, map[string]interface{}{
				"detail": "BGP peering is off on this Network.", "code": "bgp_peering_off",
			})
			return true
		}
		return false
	}

	if id == "" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		m.prefixPosts = append(m.prefixPosts, req)
		if req["network"] != bgpTestNetwork {
			writeJSON(w, http.StatusBadRequest, map[string][]string{"network": {"No such Network."}})
			return
		}
		if refuse() {
			return
		}
		prefix, _ := req["prefix"].(string)
		var pool interface{}
		if p, ok := req["load_balancer_pool"].(string); ok && p != "" {
			if req["direction"] == "out" {
				writeJSON(w, http.StatusBadRequest, map[string][]string{"load_balancer_pool": {"Outbound prefixes take no pool."}})
				return
			}
			poolPrefix, ok := m.pools[p]
			if !ok {
				writeJSON(w, http.StatusBadRequest, map[string][]string{"load_balancer_pool": {"No such free Load Balancer Pool."}})
				return
			}
			prefix, pool = poolPrefix, p
			delete(m.pools, p) // in use
		}
		for _, other := range m.bgpPrefixes {
			if other["direction"] == req["direction"] && other["prefix"] == prefix {
				writeJSON(w, http.StatusBadRequest, map[string][]string{"prefix": {"This prefix already exists."}})
				return
			}
		}
		m.nextPrefix++
		row := map[string]interface{}{
			"id": fmt.Sprintf("bgp-prefix-uuid-%d", m.nextPrefix), "network": bgpTestNetwork,
			"direction": req["direction"], "prefix": prefix, "le": req["le"], "description": req["description"],
			"load_balancer_pool": pool, "created_at": "2026-12-02T10:00:00Z", "updated_at": "2026-12-02T10:00:00Z",
		}
		m.bgpPrefixes[row["id"].(string)] = row
		m.writeOp(w, row)
		return
	}

	row, ok := m.bgpPrefixes[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, row)
	case http.MethodPatch:
		m.prefixPatches = append(m.prefixPatches, req)
		for k := range req {
			if k != "le" && k != "description" {
				writeJSON(w, http.StatusBadRequest, map[string][]string{k: {"This field cannot be changed."}})
				return
			}
		}
		if refuse() {
			return
		}
		for k, v := range req {
			row[k] = v
		}
		row["updated_at"] = "2026-12-02T11:00:00Z"
		m.writeOp(w, row)
	case http.MethodDelete:
		m.prefixDeletes++
		if refuse() {
			return
		}
		delete(m.bgpPrefixes, id)
		if p, ok := row["load_balancer_pool"].(string); ok {
			m.pools[p] = fmt.Sprint(row["prefix"]) // free again
		}
		m.writeOp(w, nil)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *bgpV3Mock) checkAllGone(s *terraform.State) error {
	if err := m.checkOff(s); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.bgpPrefixes) != 0 {
		return fmt.Errorf("expected every BGP prefix to be deleted, have %d", len(m.bgpPrefixes))
	}
	if _, ok := m.pools[bgpTestPool]; !ok {
		return fmt.Errorf("expected load balancer pool %s to be free again", bgpTestPool)
	}
	return nil
}

func newBgpPrefixMock(mock *mockAPIServer) *bgpV3Mock {
	bm := newBgpV3Mock(mock)
	bm.pools[bgpTestPool] = bgpTestPoolPrefix
	return bm
}

// bgpPrefixConfig is a network with BGP peering, an inbound prefix from a load balancer pool and
// an outbound prefix.
func bgpPrefixConfig(url, inExtra, outPrefix string) string {
	return bgpPeeringConfig(url, "") + fmt.Sprintf(`
resource "mcs_network_bgp_prefix" "in" {
  network            = mcs_network_bgp_peering.test.network
  direction          = "in"
  load_balancer_pool = %q
%s
}

resource "mcs_network_bgp_prefix" "out" {
  network   = mcs_network_bgp_peering.test.network
  direction = "out"
  prefix    = %q
}
`, bgpTestPool, inExtra, outPrefix)
}

func TestNetworkBgpPrefix_Lifecycle(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	in, out := "mcs_network_bgp_prefix.in", "mcs_network_bgp_prefix.out"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		// Switching peering off answers 409 while prefixes exist, so destroy only passes when
		// the prefixes go first.
		CheckDestroy: bm.checkAllGone,
		Steps: []resource.TestStep{
			{
				Config: bgpPrefixConfig(mock.URL(), `  le = 32
  description = "k8s lb"`, "0.0.0.0/0"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(in, "id"),
					resource.TestCheckResourceAttr(in, "network", bgpTestNetwork),
					resource.TestCheckResourceAttr(in, "direction", "in"),
					resource.TestCheckResourceAttr(in, "prefix", bgpTestPoolPrefix),
					resource.TestCheckResourceAttr(in, "load_balancer_pool", bgpTestPool),
					resource.TestCheckResourceAttr(in, "le", "32"),
					resource.TestCheckResourceAttr(in, "description", "k8s lb"),
					resource.TestCheckResourceAttr(out, "direction", "out"),
					resource.TestCheckResourceAttr(out, "prefix", "0.0.0.0/0"),
					resource.TestCheckNoResourceAttr(out, "load_balancer_pool"),
					resource.TestCheckNoResourceAttr(out, "le"),
					resource.TestCheckResourceAttr(out, "description", ""),
				),
			},
			{
				// le and description change in place.
				Config: bgpPrefixConfig(mock.URL(), `  le = 30
  description = "k8s lb v2"`, "0.0.0.0/0"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(in, plancheck.ResourceActionUpdate),
						plancheck.ExpectResourceAction(out, plancheck.ResourceActionNoop),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(in, "le", "30"),
					resource.TestCheckResourceAttr(in, "description", "k8s lb v2"),
					resource.TestCheckResourceAttr(in, "prefix", bgpTestPoolPrefix),
				),
			},
			{
				// Removing le sends null.
				Config: bgpPrefixConfig(mock.URL(), `  description = "k8s lb v2"`, "0.0.0.0/0"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(in, plancheck.ResourceActionUpdate)},
				},
				Check: resource.TestCheckNoResourceAttr(in, "le"),
			},
			{
				Config:                  bgpPrefixConfig(mock.URL(), `  description = "k8s lb v2"`, "0.0.0.0/0"),
				ResourceName:            in,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"timeouts"},
			},
			{
				// A new prefix replaces the row.
				Config: bgpPrefixConfig(mock.URL(), `  description = "k8s lb v2"`, "10.0.0.0/8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(out, plancheck.ResourceActionDestroyBeforeCreate),
						plancheck.ExpectResourceAction(in, plancheck.ResourceActionNoop),
					},
				},
				Check: resource.TestCheckResourceAttr(out, "prefix", "10.0.0.0/8"),
			},
		},
	})

	if len(bm.prefixPosts) != 3 {
		t.Fatalf("expected 3 POSTs (in, out, replaced out), got %d: %v", len(bm.prefixPosts), bm.prefixPosts)
	}
	for _, p := range bm.prefixPosts {
		switch p["direction"] {
		case "in":
			if _, ok := p["prefix"]; ok {
				t.Errorf("an inbound prefix from a pool must not send prefix: %v", p)
			}
			if p["load_balancer_pool"] != bgpTestPool || p["network"] != bgpTestNetwork {
				t.Errorf("inbound POST = %v", p)
			}
		case "out":
			if _, ok := p["load_balancer_pool"]; ok {
				t.Errorf("an outbound prefix must not send load_balancer_pool: %v", p)
			}
		}
	}
	if len(bm.prefixPatches) != 2 {
		t.Fatalf("expected 2 PATCHes, got %d: %v", len(bm.prefixPatches), bm.prefixPatches)
	}
	got, _ := json.Marshal(bm.prefixPatches[0])
	if want := `{"description":"k8s lb v2","le":30}`; string(got) != want {
		t.Errorf("PATCH body = %s, want %s", got, want)
	}
	got, _ = json.Marshal(bm.prefixPatches[1])
	if want := `{"description":"k8s lb v2","le":null}`; string(got) != want {
		t.Errorf("PATCH body = %s, want %s", got, want)
	}
}

func TestNetworkBgpPrefix_InboundByPrefix(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	addr := "mcs_network_bgp_prefix.staff"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy:             bm.checkAllGone,
		Steps: []resource.TestStep{{
			Config: bgpPeeringConfig(mock.URL(), "") + `
resource "mcs_network_bgp_prefix" "staff" {
  network   = mcs_network_bgp_peering.test.network
  direction = "in"
  prefix    = "198.51.100.0/24"
  le        = 28
}
`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "prefix", "198.51.100.0/24"),
				resource.TestCheckNoResourceAttr(addr, "load_balancer_pool"),
				resource.TestCheckResourceAttr(addr, "le", "28"),
			),
		}},
	})
	if len(bm.prefixPosts) != 1 {
		t.Fatalf("expected 1 POST, got %v", bm.prefixPosts)
	}
	got, _ := json.Marshal(bm.prefixPosts[0])
	want := `{"description":"","direction":"in","le":28,"network":"net-uuid-8","prefix":"198.51.100.0/24"}`
	if string(got) != want {
		t.Errorf("POST body = %s, want %s", got, want)
	}
}

func TestNetworkBgpPrefix_Validation(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	newBgpPrefixMock(mock)

	cfg := func(body string) string {
		return providerConfigBlock(mock.URL()) + fmt.Sprintf(`
resource "mcs_network_bgp_prefix" "x" {
  network = %q
%s
}
`, bgpTestNetwork, body)
	}
	var steps []resource.TestStep
	for _, c := range []struct{ body, err string }{
		{`  direction = "in"`, `needs exactly one of`},
		{"  direction = \"in\"\n  prefix = \"198.51.100.0/24\"\n  load_balancer_pool = \"p\"", `needs exactly one of`},
		{`  direction = "out"`, `An outbound BGP prefix .* needs`},
		{"  direction = \"out\"\n  prefix = \"0.0.0.0/0\"\n  load_balancer_pool = \"p\"", `only allowed with`},
		{"  direction = \"out\"\n  prefix = \"10.0.0.1/8\"", `has host bits set; did you mean 10.0.0.0/8`},
		{"  direction = \"out\"\n  prefix = \"2001:db8::/32\"", `is not an IPv4 prefix`},
		{"  direction = \"out\"\n  prefix = \"10.0.0.0/24\"\n  le = 24", `le.* must be longer than the prefix length`},
		{"  direction = \"sideways\"\n  prefix = \"10.0.0.0/24\"", `value must be one of`},
	} {
		steps = append(steps, resource.TestStep{
			Config:      cfg(c.body),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)` + strings.ReplaceAll(c.err, " ", `\s+`)),
		})
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps:                    steps,
	})
	if n := countCalls(mock, http.MethodPost, bgpPrefixesPath); n != 0 {
		t.Errorf("invalid configuration must not reach MCS, got %d POSTs", n)
	}
}

func TestNetworkBgpPrefix_PeeringOffIsRefused(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		Steps: []resource.TestStep{{
			Config: providerConfigBlock(mock.URL()) + fmt.Sprintf(`
resource "mcs_network_bgp_prefix" "x" {
  network   = %q
  direction = "out"
  prefix    = "0.0.0.0/0"
}
`, bgpTestNetwork),
			ExpectError: regexp.MustCompile(`(?s)MCS\s+refused\s+the\s+change:\s+BGP\s+peering\s+is\s+off\s+on\s+this\s+Network.*` +
				`Switch\s+BGP\s+peering\s+on\s+for\s+the\s+network\s+first`),
		}},
	})
	if len(bm.bgpPrefixes) != 0 {
		t.Errorf("a refused POST must not save a prefix")
	}
}

func TestNetworkBgpPrefix_DeleteConflictSurfacesDetail(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	only := func() string {
		return bgpPeeringConfig(mock.URL(), "")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy:             bm.checkAllGone,
		Steps: []resource.TestStep{
			{Config: bgpPrefixConfig(mock.URL(), "", "0.0.0.0/0")},
			{
				PreConfig: func() {
					bm.set(func() { bm.prefixConflict = "A deploy or teardown of this Network is queued or running." })
				},
				Config: only(),
				ExpectError: regexp.MustCompile(`(?s)Error\s+deleting\s+network\s+BGP\s+prefix.*MCS\s+refused\s+the\s+change:\s+` +
					`A\s+deploy\s+or\s+teardown\s+of\s+this\s+Network\s+is\s+queued\s+or\s+running`),
			},
			{
				PreConfig: func() { bm.set(func() { bm.prefixConflict = "" }) },
				Config:    only(),
			},
		},
	})
	if bm.prefixDeletes < 3 {
		t.Errorf("expected the refused DELETEs and then 2 accepted ones, got %d", bm.prefixDeletes)
	}
}

func TestNetworkBgpPrefix_RolledBackCreateIsTainted(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	addr := "mcs_network_bgp_prefix.x"
	cfg := bgpPeeringConfig(mock.URL(), "") + `
resource "mcs_network_bgp_prefix" "x" {
  network   = mcs_network_bgp_peering.test.network
  direction = "out"
  prefix    = "0.0.0.0/0"
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy:             bm.checkAllGone,
		Steps: []resource.TestStep{
			{Config: bgpPeeringConfig(mock.URL(), "")},
			{
				PreConfig: func() { bm.set(func() { bm.failNext = "FortiGate refused the prefix-list" }) },
				Config:    cfg,
				ExpectError: regexp.MustCompile(`(?s)rollback rolled_back after step\s+"fortigate_bgp" failed:\s+FortiGate\s+` +
					`refused\s+the\s+prefix-list.*MCS\s+keeps\s+the\s+BGP\s+prefix\s+bgp-prefix-uuid-1.*marked\s+tainted`),
			},
			{
				// The row MCS kept is in state, tainted: the next apply replaces it.
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)},
				},
				Check: resource.TestCheckResourceAttr(addr, "id", "bgp-prefix-uuid-2"),
			},
		},
	})
	if bm.prefixDeletes != 2 {
		t.Errorf("expected the kept row and the replacement to be deleted (2 DELETEs), got %d", bm.prefixDeletes)
	}
}

func TestNetworkBgpPeering_DestroyRefusedWhileBgpPrefixesExist(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy:             bm.checkOff,
		Steps: []resource.TestStep{
			{Config: bgpPeeringConfig(mock.URL(), "")},
			{
				// A prefix added outside this configuration keeps peering on.
				PreConfig: func() {
					bm.set(func() {
						bm.bgpPrefixes["bgp-prefix-uuid-9"] = map[string]interface{}{"id": "bgp-prefix-uuid-9", "network": bgpTestNetwork}
					})
				},
				Config: providerConfigBlock(mock.URL()),
				ExpectError: regexp.MustCompile(`(?s)Cannot switch off network BGP peering.*This\s+Network\s+has\s+BGP\s+Prefixes.*` +
					"Destroy\\s+the\\s+`mcs_network_bgp_prefix`\\s+resources"),
			},
			{
				PreConfig: func() { bm.set(func() { delete(bm.bgpPrefixes, "bgp-prefix-uuid-9") }) },
				Config:    providerConfigBlock(mock.URL()),
			},
		},
	})
}

func TestNetworkBgpPrefix_CapabilityMissingIsReadable(t *testing.T) {
	mock := newMockAPIServer()
	defer mock.Close()
	bm := newBgpPrefixMock(mock)
	bm.noLe = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProtoV6ProviderFactories(mock.URL()),
		CheckDestroy:             bm.checkAllGone,
		Steps: []resource.TestStep{{
			Config: bgpPrefixConfig(mock.URL(), "  le = 32", "0.0.0.0/0"),
			ExpectError: regexp.MustCompile(`(?s)MCS\s+refused\s+the\s+change:\s+The\s+firewall's\s+BGP\s+driver\s+cannot\s+set\s+le.*` +
				`cannot\s+run\s+this\s+setting`),
		}},
	})
}
