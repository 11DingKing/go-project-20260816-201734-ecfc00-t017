package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"hualong-patrol/internal/conflict"
	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/recovery"
	"hualong-patrol/internal/scheduler"
	"hualong-patrol/internal/store"
)

func newTestServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	st := store.New("")
	seedTest(st)
	lm := conflict.NewLockManager(nil)
	mgr := recovery.NewManager(st, 2*time.Hour)
	sched := scheduler.New(st, lm)
	srv := New(st, sched, mgr, Config{Port: 0, SignalReportSLA: 10 * time.Minute})
	return srv, st
}

func seedTest(st *store.Store) {
	st.PutZone(&domain.Zone{ID: "zone-a", Name: "北坡", Online: true})
	st.PutWatchtower(&domain.Watchtower{ID: "wt-a", Name: "北坡塔", ZoneID: "zone-a"})
	st.PutDepot(&domain.SupplyDepot{
		ID: "depot-a", Name: "北坡库", ZoneID: "zone-a",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 2, domain.ItemFuel: 20, domain.ItemRope: 5},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 5, domain.ItemFuel: 10, domain.ItemRope: 3},
	})
	st.PutVehicle(&domain.Vehicle{ID: "veh-a", Label: "车A", ZoneID: "zone-a"})
	r1 := domain.Ranger{ID: "rgr-1", Name: "张", ZoneID: "zone-a"}
	r2 := domain.Ranger{ID: "rgr-2", Name: "李", ZoneID: "zone-a"}
	st.PutRanger(&r1)
	st.PutRanger(&r2)
	st.PutTeam(&domain.PatrolTeam{ID: "team-a", ZoneID: "zone-a", Members: []domain.Ranger{r1, r2}})
}

func do(t *testing.T, srv *Server, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, req)
	return rec
}

func TestCandidatesConfirmDispatch(t *testing.T) {
	srv, _ := newTestServer(t)
	rec := do(t, srv, "POST", "/api/schedules/candidates", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates: %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Tasks []struct {
			ID string `json:"id"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Tasks) == 0 {
		t.Fatal("no candidates generated")
	}
	ids := make([]string, len(resp.Tasks))
	for i, tk := range resp.Tasks {
		ids[i] = tk.ID
	}
	crec := do(t, srv, "POST", "/api/schedules/confirm", map[string]any{"task_ids": ids, "dispatcher": "ops"})
	if crec.Code != http.StatusOK {
		t.Fatalf("confirm: %d %s", crec.Code, crec.Body.String())
	}
	var sched struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(crec.Body.Bytes(), &sched); err != nil {
		t.Fatal(err)
	}
	drec := do(t, srv, "POST", "/api/schedules/"+sched.ID+"/dispatch", nil)
	if drec.Code != http.StatusOK {
		t.Fatalf("dispatch: %d %s", drec.Code, drec.Body.String())
	}
	var dresp struct {
		Dispatched []string `json:"dispatched"`
		Waitlisted []string `json:"waitlisted"`
	}
	if err := json.Unmarshal(drec.Body.Bytes(), &dresp); err != nil {
		t.Fatal(err)
	}
	if len(dresp.Dispatched) == 0 {
		t.Fatal("expected dispatched tasks")
	}
	if len(dresp.Waitlisted) != 0 {
		t.Fatalf("expected no waitlisted, got %v", dresp.Waitlisted)
	}
}

func TestRecordSubmitDedup(t *testing.T) {
	srv, st := newTestServer(t)
	ts := time.Now().UTC().Format(time.RFC3339)
	body := map[string]any{
		"task_id": "t1", "team_id": "team-a", "zone_id": "zone-a",
		"latitude": 30.1, "longitude": 120.1, "timestamp": ts, "image_ref": "img1", "source": "live",
	}
	r1 := do(t, srv, "POST", "/api/records", body)
	if r1.Code != http.StatusOK {
		t.Fatalf("record1: %d %s", r1.Code, r1.Body.String())
	}
	r2 := do(t, srv, "POST", "/api/records", body)
	if r2.Code != http.StatusOK {
		t.Fatalf("record2: %d %s", r2.Code, r2.Body.String())
	}
	var o struct {
		Outcome string `json:"outcome"`
	}
	if err := json.Unmarshal(r2.Body.Bytes(), &o); err != nil {
		t.Fatal(err)
	}
	if o.Outcome != "deduplicated" {
		t.Fatalf("expected deduplicated, got %s", o.Outcome)
	}
	if len(st.ListRecords()) != 1 {
		t.Fatalf("expected 1 record, got %d", len(st.ListRecords()))
	}
}

func TestSignalSLAOverdue(t *testing.T) {
	srv, _ := newTestServer(t)
	detected := time.Now().UTC().Add(-15 * time.Minute).Format(time.RFC3339)
	body := map[string]any{"watchtower_id": "wt-a", "zone_id": "zone-a", "type": "fire", "detected_at": detected}
	r1 := do(t, srv, "POST", "/api/signals", body)
	if r1.Code != http.StatusOK {
		t.Fatalf("signal: %d %s", r1.Code, r1.Body.String())
	}
	var sig struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(r1.Body.Bytes(), &sig); err != nil {
		t.Fatal(err)
	}
	r2 := do(t, srv, "POST", "/api/signals/"+sig.ID+"/report", nil)
	if r2.Code != http.StatusOK {
		t.Fatalf("report: %d %s", r2.Code, r2.Body.String())
	}
	var rep struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(r2.Body.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Status != "overdue" {
		t.Fatalf("expected overdue, got %s", rep.Status)
	}
}

func TestOfflineOnlineFlush(t *testing.T) {
	srv, st := newTestServer(t)
	do(t, srv, "POST", "/api/zones/zone-a/offline", nil)
	ts := time.Now().UTC().Format(time.RFC3339)
	body := map[string]any{
		"task_id": "t1", "team_id": "team-a", "zone_id": "zone-a",
		"latitude": 30.1, "longitude": 120.1, "timestamp": ts, "image_ref": "img1", "source": "live",
	}
	r1 := do(t, srv, "POST", "/api/records", body)
	if r1.Code != http.StatusOK {
		t.Fatalf("record: %d %s", r1.Code, r1.Body.String())
	}
	if len(st.ListRecords()) != 0 {
		t.Fatal("expected 0 records while offline")
	}
	do(t, srv, "POST", "/api/zones/zone-a/online", nil)
	if len(st.ListRecords()) != 1 {
		t.Fatalf("expected 1 record after flush, got %d", len(st.ListRecords()))
	}
}

func TestErrorPaths(t *testing.T) {
	srv, _ := newTestServer(t)
	r := do(t, srv, "POST", "/api/schedules/confirm", map[string]any{"task_ids": []string{"unknown"}, "dispatcher": "ops"})
	if r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", r.Code)
	}
	r = do(t, srv, "POST", "/api/schedules/unknown/dispatch", nil)
	if r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", r.Code)
	}
	r = do(t, srv, "POST", "/api/records", map[string]any{"team_id": "t"})
	if r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", r.Code)
	}
	r = do(t, srv, "POST", "/api/zones/nope/offline", nil)
	if r.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", r.Code)
	}
}
