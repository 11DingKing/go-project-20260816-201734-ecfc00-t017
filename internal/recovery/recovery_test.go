package recovery

import (
	"context"
	"sync"
	"testing"
	"time"

	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/store"
)

type spySink struct {
	mu    sync.Mutex
	saved []string
	seen  map[string]bool
}

func newSpy() *spySink { return &spySink{seen: map[string]bool{}} }

func (s *spySink) SaveRecord(rec domain.PatrolRecord) (store.SaveOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := rec.DedupKey()
	if key != "" && s.seen[key] {
		return store.OutcomeDeduplicated, nil
	}
	if key != "" {
		s.seen[key] = true
	}
	s.saved = append(s.saved, rec.ID)
	return store.OutcomeSaved, nil
}

func (s *spySink) order() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.saved...)
}

func TestOfflineBufferFlushOrder(t *testing.T) {
	sink := newSpy()
	b := newBuffer("zone-a", sink, 2*time.Hour)
	b.SetOnline(false)
	ts1 := time.Date(2026, 8, 16, 9, 0, 0, 0, time.UTC)
	ts2 := time.Date(2026, 8, 16, 8, 0, 0, 0, time.UTC)
	ts3 := time.Date(2026, 8, 16, 10, 0, 0, 0, time.UTC)
	records := []domain.PatrolRecord{
		{ID: "r1", TeamID: "t", Latitude: 30.1, Longitude: 120.1, Timestamp: ts1, Source: domain.SourceRetrans},
		{ID: "r2", TeamID: "t", Latitude: 30.2, Longitude: 120.2, Timestamp: ts2, Source: domain.SourceRetrans},
		{ID: "r3", TeamID: "t", Latitude: 30.3, Longitude: 120.3, Timestamp: ts3, Source: domain.SourceRetrans},
	}
	for _, r := range records {
		if _, err := b.Submit(r); err != nil {
			t.Fatal(err)
		}
	}
	if b.Pending() != 3 {
		t.Fatalf("expected 3 pending, got %d", b.Pending())
	}
	outs, err := b.Flush(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 3 {
		t.Fatalf("expected 3 outcomes, got %d", len(outs))
	}
	got := sink.order()
	want := []string{"r2", "r1", "r3"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order[%d]=%q want %q (full: %v)", i, got[i], want[i], got)
		}
	}
}

func TestRetransmitAgeReview(t *testing.T) {
	st := store.New("")
	mgr := NewManager(st, 2*time.Hour)
	old := time.Now().UTC().Add(-3 * time.Hour)
	o, err := mgr.Submit("zone-a", domain.PatrolRecord{
		ID: "r1", TeamID: "t", Latitude: 30, Longitude: 120, Timestamp: old, Source: domain.SourceRetrans,
	})
	if err != nil {
		t.Fatal(err)
	}
	if o != store.OutcomeSaved {
		t.Fatalf("expected saved, got %s", o)
	}
	if len(st.ListRecordsNeedingReview()) != 1 {
		t.Fatalf("expected 1 needing review, got %d", len(st.ListRecordsNeedingReview()))
	}
}

func TestOnlineDirectDedup(t *testing.T) {
	st := store.New("")
	mgr := NewManager(st, 2*time.Hour)
	ts := time.Now().UTC()
	r := domain.PatrolRecord{ID: "r1", TeamID: "t", Latitude: 30, Longitude: 120, Timestamp: ts, Source: domain.SourceLive}
	o1, _ := mgr.Submit("zone-a", r)
	if o1 != store.OutcomeSaved {
		t.Fatalf("expected saved, got %s", o1)
	}
	r2 := r
	r2.ID = "r2"
	o2, _ := mgr.Submit("zone-a", r2)
	if o2 != store.OutcomeDeduplicated {
		t.Fatalf("expected deduplicated, got %s", o2)
	}
}

func TestManagerOfflineOnlineFlush(t *testing.T) {
	st := store.New("")
	mgr := NewManager(st, 2*time.Hour)
	mgr.SetZoneOnline("zone-a", false)
	ts := time.Now().UTC().Add(-3 * time.Hour)
	if _, err := mgr.Submit("zone-a", domain.PatrolRecord{
		ID: "r1", TeamID: "t", Latitude: 30, Longitude: 120, Timestamp: ts, Source: domain.SourceRetrans,
	}); err != nil {
		t.Fatal(err)
	}
	if len(st.ListRecords()) != 0 {
		t.Fatal("expected 0 records while offline")
	}
	mgr.SetZoneOnline("zone-a", true)
	if len(st.ListRecords()) != 1 {
		t.Fatalf("expected 1 record after flush, got %d", len(st.ListRecords()))
	}
}
