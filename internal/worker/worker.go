package worker

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/recovery"
	"hualong-patrol/internal/store"
)

// Config tunes the background loop intervals.
type Config struct {
	InventoryScanInterval time.Duration
	RetransmitInterval    time.Duration
}

// Worker runs background maintenance: periodic inventory scans that
// auto-generate supply requisitions when a depot drops below its safety line,
// and periodic retransmission of buffered offline records.
type Worker struct {
	store    *store.Store
	recovery *recovery.Manager
	cfg      Config
	idSeq    int64
}

// New creates a worker.
func New(st *store.Store, mgr *recovery.Manager, cfg Config) *Worker {
	return &Worker{store: st, recovery: mgr, cfg: cfg}
}

// Run blocks until ctx is cancelled, ticking the inventory scan and retransmit
// flush on their configured intervals.
func (w *Worker) Run(ctx context.Context) {
	inv := w.cfg.InventoryScanInterval
	if inv <= 0 {
		inv = 30 * time.Second
	}
	ret := w.cfg.RetransmitInterval
	if ret <= 0 {
		ret = 10 * time.Second
	}
	invT := time.NewTicker(inv)
	retT := time.NewTicker(ret)
	defer invT.Stop()
	defer retT.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-invT.C:
			_, _ = w.ScanInventory(ctx)
		case <-retT.C:
			_, _ = w.recovery.FlushAll(ctx)
		}
	}
}

// ScanInventory inspects every depot and auto-generates a requisition for each
// item at or below its safety line that does not already have an open
// requisition.
func (w *Worker) ScanInventory(ctx context.Context) (int, error) {
	created := 0
	for _, d := range w.store.ListDepots() {
		for _, item := range d.BelowSafetyLine() {
			if w.hasOpenRequisition(d.ID, item) {
				continue
			}
			req := &domain.Requisition{
				ID:        w.nextID("req"),
				DepotID:   d.ID,
				ZoneID:    d.ZoneID,
				Item:      item,
				Quantity:  d.SafetyLine[item] + 10,
				Status:    domain.ReqAuto,
				CreatedAt: time.Now().UTC(),
			}
			w.store.PutRequisition(req)
			created++
		}
	}
	return created, nil
}

func (w *Worker) hasOpenRequisition(depotID string, item domain.SupplyItem) bool {
	for _, r := range w.store.ListRequisitions() {
		if r.DepotID == depotID && r.Item == item &&
			(r.Status == domain.ReqAuto || r.Status == domain.ReqPending || r.Status == domain.ReqApproved) {
			return true
		}
	}
	return false
}

func (w *Worker) nextID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, atomic.AddInt64(&w.idSeq, 1))
}
