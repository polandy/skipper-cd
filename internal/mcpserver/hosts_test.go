package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
	"github.com/polandy/skipper-cd/internal/health"
	"github.com/polandy/skipper-cd/internal/peers"
)

func TestOverview_PeerHostReadsThePeersState(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out overviewOut
	res := h.ok(t, "skipper_overview", map[string]any{"host": "edge"}, &out)

	if out.Host == nil || out.Host.Name != "edge" || out.Host.Self {
		t.Fatalf("host = %+v", out.Host)
	}
	if out.SkipperVersion != "" || out.Autosync != nil || out.Queue != nil || out.Upcoming != nil {
		t.Errorf("peer overview carries instance-only fields: %+v", out)
	}
	if out.Stacks.Total != 1 || len(out.Attention) != 1 || out.Attention[0].Name != "web" {
		t.Errorf("stacks = %+v attention = %+v", out.Stacks, out.Attention)
	}
	if len(out.System) != 1 || out.System[0].Stack != "_nixos" || out.System[0].Status != events.StatusFailed {
		t.Errorf("system = %+v", out.System)
	}
	if len(out.Hosts) != 2 || out.Hosts[0].Name != "primary" || !out.Hosts[0].Self {
		t.Errorf("hosts = %+v", out.Hosts)
	}
	if !strings.Contains(text(res), "(host edge)") {
		t.Errorf("summary = %q", text(res))
	}
	if strings.Contains(wire(t, res), plantedSecret) {
		t.Error("peer overview leaks the planted secret")
	}
}

func TestOverview_SelfHostIsTheInstanceItself(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out overviewOut
	h.ok(t, "skipper_overview", map[string]any{"host": "primary"}, &out)
	if out.Host == nil || !out.Host.Self || out.SkipperVersion != "0.31.2" || out.Stacks.Total != 5 {
		t.Errorf("self overview = host %+v version %q stacks %+v", out.Host, out.SkipperVersion, out.Stacks)
	}
}

func TestHost_UnknownNamesTheValidHosts(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	for _, tool := range []string{"skipper_overview", "skipper_stack", "skipper_deploys", "skipper_health", "skipper_container_logs"} {
		args := map[string]any{"host": "nope"}
		if tool == "skipper_stack" || tool == "skipper_container_logs" {
			args["stack"] = "web"
		}
		res := h.call(t, tool, args)
		if !res.IsError || !strings.Contains(text(res), "valid hosts: primary, edge") {
			t.Errorf("%s: %q", tool, text(res))
		}
	}
}

func TestHost_WithoutPeersAsksToLeaveItEmpty(t *testing.T) {
	f := scenario()
	delete(f.states, events.StatePeers)
	h := connect(t, f, nil)
	res := h.call(t, "skipper_overview", map[string]any{"host": "edge"})
	if !res.IsError || !strings.Contains(text(res), "no peers configured") {
		t.Errorf("got %q", text(res))
	}
}

func TestStack_PeerHostShowsItsHoldAndAuditRows(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out stackOut
	h.ok(t, "skipper_stack", map[string]any{"stack": "web", "host": "edge"}, &out)
	if out.Host == nil || out.Host.Name != "edge" || out.Held == nil || out.Health == nil || out.Health.Status != health.Unhealthy {
		t.Errorf("stack = %+v", out)
	}
	if len(out.RecentDeploys) != 2 || out.RecentDeploys[0].Status != events.StatusRolledBack || out.RecentDeploys[0].Commit != "9e8d7c6b" {
		t.Errorf("recent = %+v", out.RecentDeploys)
	}
	if out.Autosync != nil || out.Queued != nil {
		t.Errorf("peer stack carries instance-only fields: %+v", out)
	}
	res := h.call(t, "skipper_stack", map[string]any{"stack": "nextcloud", "host": "edge"})
	if !res.IsError || !strings.Contains(text(res), "web") {
		t.Errorf("a primary-only stack on the peer: %q", text(res))
	}
}

func TestDeploys_PeerHostListsItsAuditRecords(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out deploysOut
	h.ok(t, "skipper_deploys", map[string]any{"host": "edge", "stack": "web"}, &out)
	if got := deployIDs(out.Deploys); !slices.Equal(got, []int64{8, 7}) {
		t.Fatalf("ids = %v", got)
	}
	d := out.Deploys[0]
	if d.Commit != "9e8d7c6b" || d.ChangedFileCount != 2 || out.Host == nil || out.Host.Name != "edge" {
		t.Errorf("row = %+v host %+v", d, out.Host)
	}
	if slices.Contains(f.paths(), "GET /api/v1/deploys") {
		t.Errorf("a peer read hit the primary's deploys: %v", f.paths())
	}

	var failed deploysOut
	h.ok(t, "skipper_deploys", map[string]any{"host": "edge", "status": "failed"}, &failed)
	if got := deployIDs(failed.Deploys); !slices.Equal(got, []int64{9}) {
		t.Errorf("status filter ids = %v", got)
	}
}

func TestDeploy_PeerHostReadsDiffsThroughThePrimarysProxy(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out deployOut
	res := h.ok(t, "skipper_deploy", map[string]any{"host": "edge", "id": 8}, &out)
	if out.DiffsUnavailable || len(out.Diffs) != 1 || len(out.Commits) != 1 || out.Commits[0].SHA != "9e8d7c6b" {
		t.Fatalf("deploy = %+v", out)
	}
	if !slices.Contains(f.paths(), "GET /api/peers/edge/events/8/diffs") {
		t.Errorf("paths = %v", f.paths())
	}
	if strings.Contains(wire(t, res), plantedSecret) {
		t.Error("peer deploy leaks the planted secret")
	}
}

func TestDeploy_PeerDiffsUnreadableKeepTheRecord(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	f.peerURLs["edge"] = "http://127.0.0.1:1" // the proxy answers 502
	h := connect(t, f, nil)
	var out deployOut
	res := h.ok(t, "skipper_deploy", map[string]any{"host": "edge", "id": 8}, &out)
	if !out.DiffsUnavailable || out.Status != events.StatusRolledBack || out.Commit != "9e8d7c6b" {
		t.Errorf("deploy = %+v", out)
	}
	if !strings.Contains(text(res), "could not be read") {
		t.Errorf("summary = %q", text(res))
	}
}

func TestDeploy_PeerEventOutsideItsAuditRowsIsRefused(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	res := h.call(t, "skipper_deploy", map[string]any{"host": "edge", "id": 3})
	if !res.IsError || !strings.Contains(text(res), "not among the last deploys of host edge") {
		t.Errorf("got %q", text(res))
	}
	if slices.Contains(f.paths(), "GET /api/peers/edge/events/3/diffs") {
		t.Error("an unknown peer event reached the proxy")
	}
}

func TestHealth_PeerHostReadsThePeersHealth(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	h := connect(t, f, nil)
	var out healthOut
	h.ok(t, "skipper_health", map[string]any{"host": "edge"}, &out)
	if out.Host == nil || out.Host.Name != "edge" || len(out.Stacks) != 1 || out.Stacks[0].Stack != "web" {
		t.Errorf("health = %+v", out)
	}
}

func TestContainerLogs_PeerHostStreamsThroughThePrimarysProxy(t *testing.T) {
	f := scenario()
	edge := withEdge(t, f)
	h := connect(t, f, nil)
	var out containerLogsOut
	h.ok(t, "skipper_container_logs", map[string]any{"host": "edge", "stack": "web"}, &out)
	if out.Log == nil || !strings.Contains(out.Log.Text, "edge line 2") || out.Host == nil || out.Host.Name != "edge" {
		t.Errorf("logs = %+v", out)
	}
	if !slices.Contains(f.paths(), "GET /api/peers/edge/container-logs/web") {
		t.Errorf("paths = %v", f.paths())
	}
	if edge.lastLogArgs() == nil {
		t.Error("the peer never streamed")
	}
}

func TestHost_StalePeerIsFlaggedInTheSummary(t *testing.T) {
	f := scenario()
	withEdge(t, f)
	ps := f.states[events.StatePeers].(peers.State)
	ps.Peers[0].Stale, ps.Peers[0].Reachable = true, false
	h := connect(t, f, nil)
	var out healthOut
	res := h.ok(t, "skipper_health", map[string]any{"host": "edge"}, &out)
	if !strings.Contains(text(res), "last-known data") || out.Host == nil || !out.Host.Stale {
		t.Errorf("summary = %q host %+v", text(res), out.Host)
	}
}
