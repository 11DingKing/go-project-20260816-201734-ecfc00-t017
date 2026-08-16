package recovery

import (
	"context"
	"sort"
	"sync"
	"time"

	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/store"
)

// RecordSink is the persistence boundary a buffer flushes to. *store.Store
// satisfies this interface.
type RecordSink interface {
	SaveRecord(rec domain.PatrolRecord) (store.SaveOutcome, error)
}

// Buffer caches patrol records for a single zone while it is offline and
// retransmits them in timestamp order once connectivity returns. Retransmitted
// records older than the review threshold are flagged for station-chief review.
type Buffer struct {
	mu              sync.Mutex
	records         []domain.PatrolRecord
	online          bool
	zoneID          string
	sink            RecordSink
	reviewThreshold time.Duration
}

func newBuffer(zoneID string, sink RecordSink, reviewThreshold time.Duration) *Buffer {
	return &Buffer{
		zoneID:          zoneID,
		sink:            sink,
		reviewThreshold: reviewThreshold,
		online:          true,
	}
}

// SetOnline toggles connectivity. Transitioning back to online flushes the
// cached records immediately.
func (b *Buffer) SetOnline(online bool) {
	b.mu.Lock()
	prev := b.online
	b.online = online
	b.mu.Unlock()
	if online && !prev {
		_, _ = b.Flush(context.Background())
	}
}

// IsOnline reports the current connectivity state.
func (b *Buffer) IsOnline() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.online
}

// Submit stores a record live when online, or caches it for later retransmit
// when offline.
func (b *Buffer) Submit(rec domain.PatrolRecord) (store.SaveOutcome, error) {
	b.mu.Lock()
	online := b.online
	b.mu.Unlock()
	if online {
		return b.apply(rec)
	}
	b.mu.Lock()
	b.records = append(b.records, rec)
	b.mu.Unlock()
	return store.OutcomeSaved, nil
}

func (b *Buffer) apply(rec domain.PatrolRecord) (store.SaveOutcome, error) {
	if rec.Source == domain.SourceRetrans && b.reviewThreshold > 0 {
		if age := time.Since(rec.Timestamp); age > b.reviewThreshold {
			rec.NeedsReview = true
			if rec.Review == "" {
				rec.Review = domain.ReviewPending
			}
		}
	}
	return b.sink.SaveRecord(rec)
}

// Flush retransmits all cached records in ascending timestamp order. The sink
// applies idempotent dedup so each logical record lands once.
func (b *Buffer) Flush(ctx context.Context) ([]store.SaveOutcome, error) {
	b.mu.Lock()
	recs := b.records
	b.records = nil
	b.mu.Unlock()
	if len(recs) == 0 {
		return nil, nil
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].Timestamp.Before(recs[j].Timestamp) })
	outcomes := make([]store.SaveOutcome, 0, len(recs))
	for _, r := range recs {
		select {
		case <-ctx.Done():
			return outcomes, ctx.Err()
		default:
		}
		o, err := b.apply(r)
		if err != nil {
			return outcomes, err
		}
		outcomes = append(outcomes, o)
	}
	return outcomes, nil
}

// Pending returns the number of cached records awaiting retransmit.
func (b *Buffer) Pending() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.records)
}

// Manager owns one Buffer per zone and coordinates offline caching and
// retransmission across the whole protection station.
type Manager struct {
	mu              sync.Mutex
	buffers         map[string]*Buffer
	store           *store.Store
	reviewThreshold time.Duration
}

// NewManager creates a manager backed by the given store.
func NewManager(st *store.Store, reviewThreshold time.Duration) *Manager {
	return &Manager{
		buffers:         make(map[string]*Buffer),
		store:           st,
		reviewThreshold: reviewThreshold,
	}
}

// Buffer returns the buffer for a zone, creating it lazily.
func (m *Manager) Buffer(zoneID string) *Buffer {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.buffers[zoneID]
	if !ok {
		b = newBuffer(zoneID, m.store, m.reviewThreshold)
		m.buffers[zoneID] = b
	}
	return b
}

// Submit routes a record to the zone's buffer.
func (m *Manager) Submit(zoneID string, rec domain.PatrolRecord) (store.SaveOutcome, error) {
	return m.Buffer(zoneID).Submit(rec)
}

// SetZoneOnline toggles a zone's connectivity and triggers a flush on recovery.
func (m *Manager) SetZoneOnline(zoneID string, online bool) {
	m.Buffer(zoneID).SetOnline(online)
}

// FlushAll retransmits buffered records for every online zone.
func (m *Manager) FlushAll(ctx context.Context) (int, error) {
	m.mu.Lock()
	bufs := make([]*Buffer, 0, len(m.buffers))
	for _, b := range m.buffers {
		bufs = append(bufs, b)
	}
	m.mu.Unlock()
	count := 0
	for _, b := range bufs {
		if !b.IsOnline() {
			continue
		}
		outs, err := b.Flush(ctx)
		if err != nil {
			return count, err
		}
		count += len(outs)
	}
	return count, nil
}
