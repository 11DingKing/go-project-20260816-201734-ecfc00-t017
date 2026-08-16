package conflict

import (
	"container/heap"
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"hualong-patrol/internal/domain"
)

// Notifier dispatches an SMS to a patrol team that has been placed on the
// waitlist for a contended resource.
type Notifier interface {
	NotifyWaitlist(taskID, resourceKey, phone string) error
}

// LoggingNotifier is a no-network SMS stand-in that logs waitlist notices to
// stderr. In production this would call the SMS gateway.
type LoggingNotifier struct{}

func (LoggingNotifier) NotifyWaitlist(taskID, resourceKey, phone string) error {
	fmt.Fprintf(os.Stderr, "[sms] task %s waitlisted on %s; notified %s\n", taskID, resourceKey, phone)
	return nil
}

type lockRequest struct {
	taskID  string
	urgency domain.Urgency
	seq     int64
	grant   chan struct{}
}

type requestHeap []*lockRequest

func (h requestHeap) Len() int { return len(h) }
func (h requestHeap) Less(i, j int) bool {
	if h[i].urgency != h[j].urgency {
		return h[i].urgency > h[j].urgency
	}
	return h[i].seq < h[j].seq
}
func (h requestHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *requestHeap) Push(x any)   { *h = append(*h, x.(*lockRequest)) }
func (h *requestHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

type holder struct {
	taskID  string
	urgency domain.Urgency
}

// LockManager arbitrates access to contended resources (vehicles and supply
// batches). When several patrol teams grab the same resource the waitlist is
// drained in urgency order, so the highest-emergency task locks first; the rest
// are notified via SMS and granted when the resource is released.
type LockManager struct {
	mu      sync.Mutex
	holders map[string]*holder
	queues  map[string]*requestHeap
	phones  map[string]string
	seq     int64
	notify  Notifier
}

// NewLockManager creates a manager. A nil notifier disables SMS logging.
func NewLockManager(n Notifier) *LockManager {
	return &LockManager{
		holders: make(map[string]*holder),
		queues:  make(map[string]*requestHeap),
		phones:  make(map[string]string),
		notify:  n,
	}
}

// SetPhone associates a contact number with a task for waitlist SMS.
func (m *LockManager) SetPhone(taskID, phone string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.phones[taskID] = phone
}

// Acquire blocks until the resource is granted to taskID or ctx is cancelled.
// If the resource is free it is granted immediately; otherwise the request
// joins the urgency-ordered waitlist and the task is SMS-notified.
func (m *LockManager) Acquire(ctx context.Context, key, taskID string, urg domain.Urgency) error {
	m.mu.Lock()
	if h := m.holders[key]; h == nil {
		m.holders[key] = &holder{taskID: taskID, urgency: urg}
		m.mu.Unlock()
		return nil
	}
	req := &lockRequest{
		taskID:  taskID,
		urgency: urg,
		seq:     atomic.AddInt64(&m.seq, 1),
		grant:   make(chan struct{}),
	}
	q, ok := m.queues[key]
	if !ok {
		h := requestHeap{}
		q = &h
		m.queues[key] = q
	}
	heap.Push(q, req)
	phone := m.phones[taskID]
	m.mu.Unlock()

	if phone != "" && m.notify != nil {
		_ = m.notify.NotifyWaitlist(taskID, key, phone)
	}

	select {
	case <-req.grant:
		return nil
	case <-ctx.Done():
		m.removeRequest(key, req)
		return ctx.Err()
	}
}

// Release frees the resource held by taskID and, if waiters remain, hands it to
// the highest-urgency one.
func (m *LockManager) Release(key, taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.holders[key]
	if h == nil || h.taskID != taskID {
		return
	}
	if q := m.queues[key]; q != nil && q.Len() > 0 {
		next := heap.Pop(q).(*lockRequest)
		m.holders[key] = &holder{taskID: next.taskID, urgency: next.urgency}
		close(next.grant)
	} else {
		delete(m.holders, key)
	}
}

func (m *LockManager) removeRequest(key string, req *lockRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queues[key]
	if q == nil {
		return
	}
	for i, r := range *q {
		if r == req {
			heap.Remove(q, i)
			return
		}
	}
}

// Holder returns the task currently holding the resource.
func (m *LockManager) Holder(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.holders[key]
	if h == nil {
		return "", false
	}
	return h.taskID, true
}

// WaitlistLen returns the number of tasks waiting for the resource.
func (m *LockManager) WaitlistLen(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queues[key]
	if q == nil {
		return 0
	}
	return q.Len()
}
