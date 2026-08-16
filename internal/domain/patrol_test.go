package domain

import (
	"testing"
	"time"
)

func TestPatrolTaskHappyPath(t *testing.T) {
	task := &PatrolTask{Status: StatusCandidate}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	must(task.Confirm())
	if task.Status != StatusConfirmed {
		t.Fatalf("expected confirmed, got %s", task.Status)
	}
	must(task.Dispatch())
	must(task.Start())
	must(task.Report())
	must(task.Complete())
	if task.Status != StatusCompleted {
		t.Fatalf("expected completed, got %s", task.Status)
	}
}

func TestPatrolTaskInvalidTransition(t *testing.T) {
	task := &PatrolTask{Status: StatusCandidate}
	if err := task.Complete(); err == nil {
		t.Fatal("expected error transitioning candidate->completed")
	}
	if err := task.Start(); err == nil {
		t.Fatal("expected error transitioning candidate->in_progress")
	}
	if task.CanDispatch() {
		t.Fatal("candidate should not be dispatchable")
	}
}

func TestPatrolTaskCancelTerminal(t *testing.T) {
	task := &PatrolTask{Status: StatusConfirmed}
	if err := task.Cancel(); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if task.Status != StatusCancelled {
		t.Fatalf("expected cancelled, got %s", task.Status)
	}
	if err := task.Dispatch(); err == nil {
		t.Fatal("expected error transitioning cancelled->dispatched")
	}
}

func TestDedupKey(t *testing.T) {
	ts := time.Date(2026, 8, 16, 10, 0, 0, 0, time.UTC)
	r := PatrolRecord{TeamID: "team-a", Latitude: 30.123456, Longitude: 120.654321, Timestamp: ts}
	k := r.DedupKey()
	if k == "" {
		t.Fatal("expected non-empty dedup key")
	}
	r2 := PatrolRecord{TeamID: "team-a", Latitude: 30.123456, Longitude: 120.654321, Timestamp: ts, ImageRef: "img2"}
	if r2.DedupKey() != k {
		t.Fatal("dedup key should be stable across image ref changes")
	}
	if (PatrolRecord{TeamID: "team-a", Latitude: 30, Longitude: 120}).DedupKey() != "" {
		t.Fatal("expected empty dedup key for zero timestamp")
	}
	if (PatrolRecord{TeamID: "team-a", Timestamp: ts}).DedupKey() != "" {
		t.Fatal("expected empty dedup key for zero coords")
	}
}

func TestWatchtowerSignalSLA(t *testing.T) {
	detected := time.Now().UTC()
	sig := &WatchtowerSignal{DetectedAt: detected, Status: SignalDetected}
	sig.Report(detected.Add(5*time.Minute), 10*time.Minute)
	if sig.Status != SignalReported {
		t.Fatalf("expected reported, got %s", sig.Status)
	}
	sig2 := &WatchtowerSignal{DetectedAt: detected, Status: SignalDetected}
	sig2.Report(detected.Add(11*time.Minute), 10*time.Minute)
	if sig2.Status != SignalOverdue {
		t.Fatalf("expected overdue, got %s", sig2.Status)
	}
}

func TestPatrolTeamValidation(t *testing.T) {
	if (PatrolTeam{Members: []Ranger{{}, {}}}).IsValid() != true {
		t.Fatal("two members should be valid")
	}
	if (PatrolTeam{Members: []Ranger{{}}}).IsValid() != false {
		t.Fatal("one member should be invalid")
	}
	if (PatrolTeam{}).IsValid() != false {
		t.Fatal("zero members should be invalid")
	}
}

func TestSupplyDepotSafetyLine(t *testing.T) {
	d := &SupplyDepot{
		Stock:      map[SupplyItem]int{ItemExtinguisher: 2, ItemFuel: 20, ItemRope: 3},
		SafetyLine: map[SupplyItem]int{ItemExtinguisher: 5, ItemFuel: 10, ItemRope: 3},
	}
	if len(d.BelowSafetyLine()) != 2 {
		t.Fatalf("expected 2 items below safety line, got %d", len(d.BelowSafetyLine()))
	}
	if err := d.Consume(ItemExtinguisher, 5); err == nil {
		t.Fatal("expected error consuming more than stock")
	}
	if err := d.Consume(ItemFuel, 5); err != nil {
		t.Fatalf("consume fuel: %v", err)
	}
	if d.Stock[ItemFuel] != 15 {
		t.Fatalf("expected 15 fuel, got %d", d.Stock[ItemFuel])
	}
}
