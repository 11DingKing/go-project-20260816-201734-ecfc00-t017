package worker

import (
	"context"
	"testing"
	"time"

	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/recovery"
	"hualong-patrol/internal/store"
)

func seedWorker(st *store.Store) {
	st.PutZone(&domain.Zone{ID: "zone-a", Online: true})
	st.PutDepot(&domain.SupplyDepot{
		ID: "depot-a", ZoneID: "zone-a",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 2, domain.ItemFuel: 20},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 5, domain.ItemFuel: 10},
	})
}

func TestScanInventoryCreatesRequisitions(t *testing.T) {
	st := store.New("")
	seedWorker(st)
	w := New(st, recovery.NewManager(st, 2*time.Hour), Config{InventoryScanInterval: time.Second, RetransmitInterval: time.Second})
	n, err := w.ScanInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected 1 requisition, got %d", n)
	}
	reqs := st.ListRequisitions()
	if len(reqs) != 1 {
		t.Fatalf("expected 1 requisition stored, got %d", len(reqs))
	}
	if reqs[0].Item != domain.ItemExtinguisher {
		t.Fatalf("expected extinguisher, got %s", reqs[0].Item)
	}
	if reqs[0].Status != domain.ReqAuto {
		t.Fatalf("expected auto_generated, got %s", reqs[0].Status)
	}
}

func TestScanInventoryNoDuplicate(t *testing.T) {
	st := store.New("")
	seedWorker(st)
	w := New(st, recovery.NewManager(st, 2*time.Hour), Config{})
	if _, err := w.ScanInventory(context.Background()); err != nil {
		t.Fatal(err)
	}
	n, _ := w.ScanInventory(context.Background())
	if n != 0 {
		t.Fatalf("expected 0 new requisitions, got %d", n)
	}
	if len(st.ListRequisitions()) != 1 {
		t.Fatalf("expected 1 total, got %d", len(st.ListRequisitions()))
	}
}

func TestRunStopsCleanly(t *testing.T) {
	st := store.New("")
	seedWorker(st)
	w := New(st, recovery.NewManager(st, 2*time.Hour), Config{InventoryScanInterval: 10 * time.Millisecond, RetransmitInterval: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker did not stop")
	}
}
