package store

import (
	"path/filepath"
	"testing"
	"time"

	"hualong-patrol/internal/domain"
)

func rec(id, team string, lat, lon float64, ts time.Time, img string) domain.PatrolRecord {
	return domain.PatrolRecord{
		ID: id, TeamID: team, Latitude: lat, Longitude: lon, Timestamp: ts, ImageRef: img,
	}
}

func TestSaveRecordSaved(t *testing.T) {
	st := New("")
	o, err := st.SaveRecord(rec("r1", "team-a", 30.1, 120.1, time.Now().UTC(), "img1"))
	if err != nil {
		t.Fatal(err)
	}
	if o != OutcomeSaved {
		t.Fatalf("expected saved, got %s", o)
	}
	if len(st.ListRecords()) != 1 {
		t.Fatalf("expected 1 record, got %d", len(st.ListRecords()))
	}
}

func TestSaveRecordDeduplicated(t *testing.T) {
	st := New("")
	ts := time.Now().UTC()
	if _, err := st.SaveRecord(rec("r1", "team-a", 30.1, 120.1, ts, "img1")); err != nil {
		t.Fatal(err)
	}
	o, err := st.SaveRecord(rec("r2", "team-a", 30.1, 120.1, ts, "img1"))
	if err != nil {
		t.Fatal(err)
	}
	if o != OutcomeDeduplicated {
		t.Fatalf("expected deduplicated, got %s", o)
	}
	if len(st.ListRecords()) != 1 {
		t.Fatalf("expected 1 record after dedup, got %d", len(st.ListRecords()))
	}
}

func TestSaveRecordManualReviewEmptyKey(t *testing.T) {
	st := New("")
	o, err := st.SaveRecord(rec("r1", "team-a", 0, 0, time.Now().UTC(), "img1"))
	if err != nil {
		t.Fatal(err)
	}
	if o != OutcomeManualReview {
		t.Fatalf("expected manual_review, got %s", o)
	}
	if len(st.ListRecordsNeedingReview()) != 1 {
		t.Fatalf("expected 1 review record, got %d", len(st.ListRecordsNeedingReview()))
	}
}

func TestSaveRecordManualReviewConflict(t *testing.T) {
	st := New("")
	ts := time.Now().UTC()
	if _, err := st.SaveRecord(rec("r1", "team-a", 30.1, 120.1, ts, "img1")); err != nil {
		t.Fatal(err)
	}
	o, err := st.SaveRecord(rec("r2", "team-a", 30.1, 120.1, ts, "img2"))
	if err != nil {
		t.Fatal(err)
	}
	if o != OutcomeManualReview {
		t.Fatalf("expected manual_review for conflict, got %s", o)
	}
}

func TestPersistenceRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st1 := New(path)
	st1.PutTask(&domain.PatrolTask{ID: "t1", ZoneID: "zone-a", Status: domain.StatusConfirmed})
	if err := st1.Persist(); err != nil {
		t.Fatal(err)
	}
	st2 := New(path)
	got, ok := st2.GetTask("t1")
	if !ok {
		t.Fatal("task not found after reload")
	}
	if got.Status != domain.StatusConfirmed {
		t.Fatalf("expected confirmed, got %s", got.Status)
	}
}

func TestConsumeStock(t *testing.T) {
	st := New("")
	st.PutDepot(&domain.SupplyDepot{
		ID:         "d1",
		ZoneID:     "zone-a",
		Stock:      map[domain.SupplyItem]int{domain.ItemFuel: 20},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemFuel: 10},
	})
	if err := st.ConsumeStock("d1", domain.ItemFuel, 5); err != nil {
		t.Fatal(err)
	}
	d, _ := st.GetDepot("d1")
	if d.Stock[domain.ItemFuel] != 15 {
		t.Fatalf("expected 15, got %d", d.Stock[domain.ItemFuel])
	}
	if err := st.ConsumeStock("d1", domain.ItemFuel, 100); err == nil {
		t.Fatal("expected error overconsuming")
	}
}
