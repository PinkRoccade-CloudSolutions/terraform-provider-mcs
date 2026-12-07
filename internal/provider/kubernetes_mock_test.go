package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

func init() {
	kubernetesOperationPollInterval = 10 * time.Millisecond
}

const (
	k8sTestDomain   = "dom-uuid-1"
	k8sTestPool     = "netpool-uuid-1"
	k8sTestVdcA     = "vdc-uuid-a"
	k8sTestVdcB     = "vdc-uuid-b"
	k8sTestIPPool   = "ippool-uuid-1"
	k8sTestIPPool2  = "ippool-uuid-2"
	k8sReleaseOld   = "rel-1-32"
	k8sReleaseNew   = "rel-1-33"
	k8sTestCustomer = "cust-uuid-1"
)

// k8sMockJob is a queued cluster change; apply runs when it finishes successfully.
type k8sMockJob struct {
	id        int
	jobname   string
	remaining int
	fail      bool
	clusterID string
	apply     func()
}

// k8sMock serves the v3 Kubernetes API: clusters and their node pools, queued changes that report
// pending for pendingPolls polls before finishing, upgrades and access bindings. Like MCS it
// refuses writes without the Terraform header to a Terraform-managed cluster (ADR-0044).
type k8sMock struct {
	mu           sync.Mutex
	clusters     map[string]map[string]interface{}
	pools        map[string]map[string]interface{} // node pools by id
	jobs         map[int]*k8sMockJob
	nextJob      int
	nextCluster  int
	nextPool     int
	pendingPolls int
	failNext     bool // the next queued change fails
	running      bool // a change is queued or running: further changes answer 409
	writes       []string
	bodies       map[string][]map[string]interface{} // "METHOD path-kind" -> bodies
	missingHdr   int                                 // writes without X-MCS-Managed-By: terraform
}

func newK8sMock(mock *mockAPIServer) *k8sMock {
	m := &k8sMock{
		clusters: map[string]map[string]interface{}{}, pools: map[string]map[string]interface{}{},
		jobs: map[int]*k8sMockJob{}, nextJob: 500, pendingPolls: 2, bodies: map[string][]map[string]interface{}{},
	}
	mock.On("/api/v3/kubernetes/operations/", m.handleOperation)
	mock.On("/api/v3/kubernetes/node-pools/", m.handleNodePools)
	mock.On("/api/v3/kubernetes/clusters/", m.handleClusters)
	mock.On("/api/v3/kubernetes/releases/", func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		writeJSON(w, http.StatusOK, []interface{}{k8sRelease(k8sReleaseNew, "v1.33.2", "recommended"), k8sRelease(k8sReleaseOld, "v1.32.5", "available")})
	})
	return m
}

func k8sRelease(id, version, state string) map[string]interface{} {
	return map[string]interface{}{
		"id": id, "talos_version": "v1.10.4", "kubernetes_version": version, "lifecycle_state": state, "end_of_life_date": nil,
	}
}

func (m *k8sMock) record(r *http.Request, kind string, body []byte) map[string]interface{} {
	var req map[string]interface{}
	_ = json.Unmarshal(body, &req)
	key := r.Method + " " + kind
	m.writes = append(m.writes, key)
	m.bodies[key] = append(m.bodies[key], req)
	if r.Header.Get("X-MCS-Managed-By") != "terraform" {
		m.missingHdr++
	}
	return req
}

func (m *k8sMock) queue(jobname, clusterID string, apply func()) *k8sMockJob {
	m.nextJob++
	j := &k8sMockJob{id: m.nextJob, jobname: jobname, remaining: m.pendingPolls, fail: m.failNext, clusterID: clusterID, apply: apply}
	m.failNext = false
	m.jobs[j.id] = j
	m.running = true
	if c, ok := m.clusters[clusterID]; ok && jobname != "destroy_kubernetes_cluster" {
		if c["state"] == "planned" {
			// Like MCS: a change to a planned cluster is only a dry run, which leaves it planned.
			j.apply = func() {
				if apply != nil {
					apply()
				}
				c["state"] = "planned"
			}
			return j
		}
		c["state"] = "updating"
	}
	return j
}

func (m *k8sMock) opJSON(j *k8sMockJob, status, result string, nodePool interface{}) map[string]interface{} {
	var cluster interface{}
	if _, ok := m.clusters[j.clusterID]; ok {
		cluster = m.render(j.clusterID)
	}
	return map[string]interface{}{
		"job_id": j.id, "jobname": j.jobname, "status": status, "result": result, "message": nil,
		"cluster": cluster, "node_pool": nodePool, "upgrade": nil, "dry_run": false,
	}
}

func (m *k8sMock) handleOperation(w http.ResponseWriter, r *http.Request, _ []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var id int
	_, _ = fmt.Sscanf(strings.TrimPrefix(r.URL.Path, "/api/v3/kubernetes/operations/"), "%d", &id)
	j, ok := m.jobs[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	if j.remaining > 0 {
		j.remaining--
		writeJSON(w, http.StatusOK, m.opJSON(j, "RUNNING", "PENDING", nil))
		return
	}
	if j.apply != nil {
		if j.fail {
			if c, ok := m.clusters[j.clusterID]; ok {
				c["state"], c["error_message"] = "error", "pipeline run failed"
			}
		} else {
			j.apply()
		}
		j.apply = nil
		m.running = false
	}
	if j.fail {
		out := m.opJSON(j, "PROCESSED", "EXCEPTION", nil)
		out["message"] = "deploy_kubernetes_cluster - Error: pipeline run failed"
		writeJSON(w, http.StatusOK, out)
		return
	}
	writeJSON(w, http.StatusOK, m.opJSON(j, "PROCESSED", "SUCCESS", nil))
}

// render is a cluster as GET answers it, with its node pools.
func (m *k8sMock) render(id string) map[string]interface{} {
	c := m.clusters[id]
	out := map[string]interface{}{}
	for k, v := range c {
		out[k] = v
	}
	pools := []interface{}{}
	workers := 0.0
	var ids []string
	for pid, p := range m.pools {
		if p["cluster"] == id {
			ids = append(ids, pid)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return m.pools[ids[i]]["name"].(string) < m.pools[ids[j]]["name"].(string) })
	for _, pid := range ids {
		pools = append(pools, m.pools[pid])
		workers += m.pools[pid]["node_count"].(float64)
	}
	out["node_pools"] = pools
	out["worker_nodes"] = workers
	return out
}

func (m *k8sMock) addPool(clusterID string, spec map[string]interface{}) map[string]interface{} {
	m.nextPool++
	id := fmt.Sprintf("pool-uuid-%d", m.nextPool)
	p := map[string]interface{}{
		"id": id, "cluster": clusterID, "name": spec["name"], "node_count": spec["node_count"], "cpu": spec["cpu"],
		"memory_gb": spec["memory_gb"], "nodestorage": spec["nodestorage"], "os_disk_gb": 40.0,
		"virtual_datacenters":  []interface{}{map[string]interface{}{"id": k8sTestVdcA, "name": "VDC-A", "nodes": spec["node_count"]}},
		"created_at_timestamp": "2026-12-03T10:00:00Z", "updated_at_timestamp": "2026-12-03T10:00:00Z",
	}
	m.pools[id] = p
	return p
}

func (m *k8sMock) refuse(w http.ResponseWriter, clusterID string, r *http.Request) bool {
	c, ok := m.clusters[clusterID]
	if ok && c["managed_by"] == "terraform" && r.Header.Get("X-MCS-Managed-By") != "terraform" {
		writeJSON(w, http.StatusConflict, map[string]string{"detail": "This Kubernetes Cluster is managed by Terraform.", "code": "managed_by_terraform"})
		return true
	}
	if m.running {
		writeJSON(w, http.StatusConflict, map[string]interface{}{"detail": "A change to this cluster is already running (job 1)."})
		return true
	}
	return false
}

func (m *k8sMock) handleClusters(w http.ResponseWriter, r *http.Request, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v3/kubernetes/clusters/"), "/")
	parts := strings.Split(rest, "/")

	if rest == "" {
		switch r.Method {
		case http.MethodGet:
			name := r.URL.Query().Get("name")
			results := []interface{}{}
			var ids []string
			for id := range m.clusters {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				if name == "" || m.clusters[id]["name"] == name {
					results = append(results, m.render(id))
				}
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"count": len(results), "next": nil, "previous": nil, "results": results})
		case http.MethodPost:
			req := m.record(r, "clusters", body)
			m.createCluster(w, r, req)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
		return
	}

	id := parts[0]
	c, ok := m.clusters[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	if len(parts) == 2 {
		switch parts[1] {
		case "upgrade-targets":
			writeJSON(w, http.StatusOK, []interface{}{
				func() map[string]interface{} {
					t := k8sRelease(k8sReleaseNew, "v1.33.2", "recommended")
					t["requires_force"] = false
					return t
				}(),
			})
		case "deploy":
			m.record(r, "deploy", body)
			if m.refuse(w, id, r) {
				return
			}
			if c["state"] != "planned" {
				writeJSON(w, http.StatusConflict, map[string]string{"detail": "Only a planned cluster can be deployed."})
				return
			}
			c["state"] = "pending"
			j := m.queue("deploy_kubernetes_cluster", id, func() { m.deployed(c) })
			writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
		case "upgrades":
			req := m.record(r, "upgrades", body)
			if m.refuse(w, id, r) {
				return
			}
			to, _ := req["to_release"].(string)
			if to != k8sReleaseNew {
				writeJSON(w, http.StatusBadRequest, map[string][]string{"to_release": {"Not an allowed target."}})
				return
			}
			j := m.queue("upgrade_kubernetes_cluster", id, func() {
				c["release"] = map[string]interface{}{"id": to, "talos_version": "v1.10.4", "kubernetes_version": "v1.33.2",
					"lifecycle_state": "recommended", "end_of_life_date": nil}
				c["kubernetes_version"], c["state"] = "v1.33.2", "ready"
			})
			writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		}
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, m.render(id))
	case http.MethodPatch:
		req := m.record(r, "cluster", body)
		if m.refuse(w, id, r) {
			return
		}
		deploy := false
		for k, v := range req {
			switch k {
			case "description", "update_policy", "custom_window", "managed_by":
				c[k] = v
			case "acknowledge_customer_managed_updates":
			case "proxy_enabled", "tags", "load_balancer_ip_pool", "load_balancer_prefix_length":
				deploy = true
			default:
				writeJSON(w, http.StatusBadRequest, map[string][]string{k: {"This field cannot be changed."}})
				return
			}
		}
		if p, ok := req["update_policy"]; ok && p == "manual" {
			c["next_maintenance_at"] = nil
		}
		if !deploy {
			writeJSON(w, http.StatusOK, m.render(id))
			return
		}
		j := m.queue("deploy_kubernetes_cluster", id, func() {
			for _, k := range []string{"proxy_enabled", "tags", "load_balancer_ip_pool", "load_balancer_prefix_length"} {
				if v, ok := req[k]; ok {
					c[k] = v
				}
			}
			if c["proxy_enabled"] == true {
				c["proxy_url"] = "https://k8s-proxy.mcs.example/" + id
			} else {
				c["proxy_url"] = nil
			}
			if _, ok := req["load_balancer_ip_pool"]; ok {
				c["load_balancer_pool"] = map[string]interface{}{"id": "lbpool-uuid-2", "name": "k8s-lb-2", "prefix": "198.51.100.0/27", "ip_pool_name": "lbpools"}
			}
			c["state"] = "ready"
		})
		writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
	case http.MethodDelete:
		m.record(r, "cluster", nil)
		if m.refuse(w, id, r) {
			return
		}
		c["state"] = "deleting"
		j := m.queue("destroy_kubernetes_cluster", id, func() {
			delete(m.clusters, id)
			for pid, p := range m.pools {
				if p["cluster"] == id {
					delete(m.pools, pid)
				}
			}
		})
		writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *k8sMock) createCluster(w http.ResponseWriter, r *http.Request, req map[string]interface{}) {
	for _, c := range m.clusters {
		if c["name"] == req["name"] {
			writeJSON(w, http.StatusBadRequest, map[string][]string{"name": {"A cluster with this name already exists."}})
			return
		}
	}
	if _, ok := req["network"]; ok {
		writeJSON(w, http.StatusBadRequest, map[string][]string{"network": {"Not accepted on create."}})
		return
	}
	m.nextCluster++
	id := fmt.Sprintf("cluster-uuid-%d", m.nextCluster)
	release := k8sReleaseNew
	if rel, ok := req["release"].(string); ok {
		release = rel
	}
	version := map[string]string{k8sReleaseNew: "v1.33.2", k8sReleaseOld: "v1.32.5"}[release]
	vdcs := []interface{}{}
	for i, v := range req["virtual_datacenters"].([]interface{}) {
		vdcs = append(vdcs, map[string]interface{}{"id": v, "name": fmt.Sprintf("VDC-%d", i+1), "control_plane_nodes": 3 / len(req["virtual_datacenters"].([]interface{}))})
	}
	managedBy := ""
	if r.Header.Get("X-MCS-Managed-By") == "terraform" {
		managedBy = "terraform"
	}
	nn := req["new_network"].(map[string]interface{})
	c := map[string]interface{}{
		"id": id, "name": req["name"], "deployment_name": "acme-" + req["name"].(string), "description": req["description"],
		"customer": k8sTestCustomer, "customer_name": "Acme", "domain": req["domain"],
		"domain_detail": map[string]interface{}{"id": 7, "uuid": req["domain"], "name": "acme", "vdom_id": "vd7"},
		"network":       nil, "network_detail": nil,
		"new_network":       map[string]interface{}{"network_pool": nn["network_pool"], "network_pool_name": "k8s", "root_network": "10.40.0.0/16", "bitmask": nn["bitmask"]},
		"network_placement": "standard", "load_balancer_ip_pool": req["load_balancer_ip_pool"],
		"load_balancer_ip_pool_detail": nil, "load_balancer_prefix_length": req["load_balancer_prefix_length"],
		"load_balancer_pool": nil,
		"release":            map[string]interface{}{"id": release, "talos_version": "v1.10.4", "kubernetes_version": version, "lifecycle_state": "recommended", "end_of_life_date": nil},
		"support_status":     "supported", "virtual_datacenters": vdcs,
		"control_plane": map[string]interface{}{"nodes": 3, "cpu": 4, "memory_gb": 8, "os_disk_gb": 40},
		"proxy_enabled": req["proxy_enabled"], "proxy_url": nil, "tags": req["tags"], "managed_by": managedBy,
		"update_policy": req["update_policy"], "custom_window": req["custom_window"], "maintenance_window": nil,
		"next_maintenance_at": "2027-01-05T02:00:00+01:00", "customer_managed_acknowledged_by": nil,
		"customer_managed_acknowledged_at": nil, "state": "pending", "error_message": "", "upgrade_failed": false,
		"kubernetes_version": version, "api_endpoint": "", "api_address": nil, "values_commit": "", "pipeline_run_url": "",
		"deployed_at": nil, "created_at_timestamp": "2026-12-03T10:00:00Z", "updated_at_timestamp": "2026-12-03T10:00:00Z",
	}
	if c["custom_window"] == nil {
		delete(c, "custom_window")
		c["custom_window"] = nil
	}
	m.clusters[id] = c
	for _, p := range req["node_pools"].([]interface{}) {
		m.addPool(id, p.(map[string]interface{}))
	}
	apply := func() { m.deployed(c) }
	if req["dry_run"] == true {
		apply = func() { c["state"] = "planned" }
	}
	j := m.queue("deploy_kubernetes_cluster", id, apply)
	writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
}

// deployed is what a successful deploy pipeline run reports.
func (m *k8sMock) deployed(c map[string]interface{}) {
	c["state"], c["deployed_at"] = "ready", "2026-12-03T10:30:00Z"
	c["network"] = "net-uuid-k8s"
	c["network_detail"] = map[string]interface{}{"id": "net-uuid-k8s", "name": "NET-K8S-1", "vlanid": 140, "ipv4_prefix": "10.40.1.0/26"}
	c["load_balancer_pool"] = map[string]interface{}{"id": "lbpool-uuid-1", "name": "k8s-lb", "prefix": "203.0.113.16/28", "ip_pool_name": "lbpools"}
	c["api_endpoint"], c["api_address"] = "https://10.40.1.10:6443", "10.40.1.10"
}

func (m *k8sMock) handleNodePools(w http.ResponseWriter, r *http.Request, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v3/kubernetes/node-pools/"), "/")
	if id == "" {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		req := m.record(r, "node-pools", body)
		clusterID, _ := req["cluster"].(string)
		if _, ok := m.clusters[clusterID]; !ok {
			writeJSON(w, http.StatusBadRequest, map[string][]string{"cluster": {"Cluster not found."}})
			return
		}
		for _, p := range m.pools {
			if p["cluster"] == clusterID && p["name"] == req["name"] {
				writeJSON(w, http.StatusBadRequest, map[string][]string{"name": {"A pool with this name already exists in the cluster."}})
				return
			}
		}
		if m.refuse(w, clusterID, r) {
			return
		}
		p := m.addPool(clusterID, req)
		j := m.queue("deploy_kubernetes_cluster", clusterID, func() { m.clusters[clusterID]["state"] = "ready" })
		writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", p))
		return
	}

	p, ok := m.pools[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	clusterID := p["cluster"].(string)
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, p)
	case http.MethodPatch:
		req := m.record(r, "node-pool", body)
		if m.refuse(w, clusterID, r) {
			return
		}
		for k, v := range req {
			p[k] = v
		}
		if n, ok := req["node_count"]; ok {
			p["virtual_datacenters"] = []interface{}{map[string]interface{}{"id": k8sTestVdcA, "name": "VDC-A", "nodes": n}}
		}
		j := m.queue("deploy_kubernetes_cluster", clusterID, func() { m.clusters[clusterID]["state"] = "ready" })
		writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", p))
	case http.MethodDelete:
		m.record(r, "node-pool", nil)
		if m.refuse(w, clusterID, r) {
			return
		}
		count := 0
		for _, other := range m.pools {
			if other["cluster"] == clusterID {
				count++
			}
		}
		if count <= 1 {
			writeJSON(w, http.StatusConflict, map[string]string{"detail": "A cluster needs at least one worker node pool; delete the cluster instead."})
			return
		}
		delete(m.pools, id)
		j := m.queue("deploy_kubernetes_cluster", clusterID, func() { m.clusters[clusterID]["state"] = "ready" })
		writeJSON(w, http.StatusAccepted, m.opJSON(j, "QUEUED", "PENDING", nil))
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (m *k8sMock) count(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, w := range m.writes {
		if w == key {
			n++
		}
	}
	return n
}

func (m *k8sMock) lastBody(key string) map[string]interface{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.bodies[key]
	if len(b) == 0 {
		return nil
	}
	return b[len(b)-1]
}
