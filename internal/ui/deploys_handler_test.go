package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/polandy/skipper-cd/internal/events"
)

func deploysHistory() *events.History {
	h := events.NewHistory("")
	h.Add(events.DeployEvent{ID: 1, Stack: "gitea", Status: events.StatusSuccess})
	h.Add(events.DeployEvent{ID: 2, Stack: "traefik", Status: events.StatusFailed, Error: "boom",
		Diffs:   map[string]string{"traefik/docker-compose.yml": "+x"},
		Commits: []events.CommitInfo{{SHA: "abc", Subject: "bump"}}})
	h.Add(events.DeployEvent{ID: 3, Stack: "gitea", Status: events.StatusDeploying})
	h.Add(events.DeployEvent{ID: 4, Stack: "gitea", Status: events.StatusSuccess})
	return h
}

func getDeploys(t *testing.T, h *events.History, query string) []events.DeployEvent {
	t.Helper()
	rec := httptest.NewRecorder()
	DeploysHandler(h).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/deploys"+query, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
	var out []events.DeployEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return out
}

func ids(evts []events.DeployEvent) []int64 {
	out := make([]int64, 0, len(evts))
	for _, e := range evts {
		out = append(out, e.ID)
	}
	return out
}

func TestDeploysHandler_FiltersAndPagesNewestFirst(t *testing.T) {
	h := deploysHistory()
	tests := []struct {
		name, query string
		want        []int64
	}{
		{"all newest first", "", []int64{4, 3, 2, 1}},
		{"stack", "?stack=gitea", []int64{4, 3, 1}},
		{"status", "?status=success", []int64{4, 1}},
		{"limit", "?limit=2", []int64{4, 3}},
		{"before pages backwards", "?before=3", []int64{2, 1}},
		{"combined", "?stack=gitea&before=4&limit=1", []int64{3}},
		{"limit above cap is clamped not rejected", "?limit=9999", []int64{4, 3, 2, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ids(getDeploys(t, h, tt.query))
			if len(got) != len(tt.want) {
				t.Fatalf("ids = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("ids = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestDeploysHandler_StripsDiffsAndCommits(t *testing.T) {
	got := getDeploys(t, deploysHistory(), "?stack=traefik")
	if len(got) != 1 {
		t.Fatalf("got %d events, want 1", len(got))
	}
	if got[0].Diffs != nil || got[0].Commits != nil || !got[0].HasDiffs {
		t.Errorf("event = %+v, want diffs/commits stripped and has_diffs set", got[0])
	}
}

func TestDeploysHandler_EmptyHistoryIsAnEmptyArray(t *testing.T) {
	rec := httptest.NewRecorder()
	DeploysHandler(events.NewHistory("")).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/deploys", nil))
	if got := rec.Body.String(); got != "[]\n" {
		t.Errorf("body = %q, want []", got)
	}
}

func TestDeploysHandler_RejectsBadParams(t *testing.T) {
	for _, q := range []string{"?limit=0", "?limit=x", "?before=-1", "?before=x"} {
		t.Run(q, func(t *testing.T) {
			rec := httptest.NewRecorder()
			DeploysHandler(deploysHistory()).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/deploys"+q, nil))
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestDeployHandler_ReturnsFullEvent(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/deploys/2", nil)
	req.SetPathValue("id", "2")
	rec := httptest.NewRecorder()
	DeployHandler(deploysHistory()).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var evt events.DeployEvent
	if err := json.Unmarshal(rec.Body.Bytes(), &evt); err != nil {
		t.Fatal(err)
	}
	if evt.Diffs["traefik/docker-compose.yml"] != "+x" || len(evt.Commits) != 1 || evt.Error != "boom" {
		t.Errorf("event = %+v, want diffs, commits and error", evt)
	}
}

func TestDeployHandler_NotFoundAndBadID(t *testing.T) {
	tests := []struct {
		id   string
		want int
	}{{"999", http.StatusNotFound}, {"abc", http.StatusBadRequest}, {"0", http.StatusBadRequest}, {"-3", http.StatusBadRequest}}
	for _, tt := range tests {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/deploys/"+tt.id, nil)
		req.SetPathValue("id", tt.id)
		rec := httptest.NewRecorder()
		DeployHandler(deploysHistory()).ServeHTTP(rec, req)
		if rec.Code != tt.want {
			t.Errorf("id %s: status = %d, want %d", tt.id, rec.Code, tt.want)
		}
		var body map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] == "" {
			t.Errorf("id %s: body = %s, want {\"error\": ...}", tt.id, rec.Body)
		}
	}
}
