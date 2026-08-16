package conflict

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hualong-patrol/internal/domain"
)

type fakeNotifier struct {
	mu    sync.Mutex
	calls []notifyCall
}

type notifyCall struct {
	taskID, key, phone string
}

func (f *fakeNotifier) NotifyWaitlist(taskID, key, phone string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, notifyCall{taskID: taskID, key: key, phone: phone})
	return nil
}

func (f *fakeNotifier) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeNotifier) last() notifyCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return notifyCall{}
	}
	return f.calls[len(f.calls)-1]
}

func TestAcquireRelease(t *testing.T) {
	lm := NewLockManager(nil)
	ctx := context.Background()
	if err := lm.Acquire(ctx, "vehicle:v1", "taskA", domain.UrgencyRoutine); err != nil {
		t.Fatal(err)
	}
	if holder, ok := lm.Holder("vehicle:v1"); !ok || holder != "taskA" {
		t.Fatalf("expected taskA to hold, got %q ok=%v", holder, ok)
	}
	got := make(chan error, 1)
	go func() { got <- lm.Acquire(ctx, "vehicle:v1", "taskB", domain.UrgencyRoutine) }()
	select {
	case <-got:
		t.Fatal("taskB should not acquire while taskA holds")
	case <-time.After(50 * time.Millisecond):
	}
	lm.Release("vehicle:v1", "taskA")
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("taskB acquire: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("taskB did not acquire after release")
	}
}

func TestPriorityWaitlist(t *testing.T) {
	n := &fakeNotifier{}
	lm := NewLockManager(n)
	lm.SetPhone("taskLow", "10000")
	lm.SetPhone("taskHigh", "20000")
	ctx := context.Background()
	if err := lm.Acquire(ctx, "vehicle:v1", "holder", domain.UrgencyRoutine); err != nil {
		t.Fatal(err)
	}
	lowGot := make(chan error, 1)
	highGot := make(chan error, 1)
	go func() { lowGot <- lm.Acquire(ctx, "vehicle:v1", "taskLow", domain.UrgencyRoutine) }()
	go func() { highGot <- lm.Acquire(ctx, "vehicle:v1", "taskHigh", domain.UrgencyUrgent) }()
	deadline := time.Now().Add(time.Second)
	for n.count() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n.count() < 2 {
		t.Fatalf("expected 2 waitlist notifications, got %d", n.count())
	}
	lm.Release("vehicle:v1", "holder")
	select {
	case err := <-highGot:
		if err != nil {
			t.Fatalf("high priority acquire: %v", err)
		}
	case <-lowGot:
		t.Fatal("low priority should not acquire before high")
	case <-time.After(time.Second):
		t.Fatal("high priority did not acquire")
	}
	lm.Release("vehicle:v1", "taskHigh")
	select {
	case err := <-lowGot:
		if err != nil {
			t.Fatalf("low priority acquire: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("low priority did not acquire")
	}
}

func TestAcquireCancellation(t *testing.T) {
	lm := NewLockManager(nil)
	ctx := context.Background()
	if err := lm.Acquire(ctx, "vehicle:v1", "taskA", domain.UrgencyRoutine); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithCancel(context.Background())
	var got atomic.Int32
	go func() {
		err := lm.Acquire(cctx, "vehicle:v1", "taskB", domain.UrgencyRoutine)
		if errors.Is(err, context.Canceled) {
			got.Store(1)
		}
	}()
	time.Sleep(50 * time.Millisecond)
	if lm.WaitlistLen("vehicle:v1") != 1 {
		t.Fatalf("expected 1 waiter, got %d", lm.WaitlistLen("vehicle:v1"))
	}
	cancel()
	time.Sleep(50 * time.Millisecond)
	if got.Load() != 1 {
		t.Fatal("expected taskB to return context.Canceled")
	}
	if lm.WaitlistLen("vehicle:v1") != 0 {
		t.Fatalf("expected 0 waiters after cancel, got %d", lm.WaitlistLen("vehicle:v1"))
	}
}

func TestWaitlistNotify(t *testing.T) {
	n := &fakeNotifier{}
	lm := NewLockManager(n)
	lm.SetPhone("taskB", "13800")
	ctx := context.Background()
	if err := lm.Acquire(ctx, "vehicle:v1", "taskA", domain.UrgencyRoutine); err != nil {
		t.Fatal(err)
	}
	go func() { _ = lm.Acquire(ctx, "vehicle:v1", "taskB", domain.UrgencyRoutine) }()
	deadline := time.Now().Add(time.Second)
	for n.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n.count() != 1 {
		t.Fatalf("expected 1 notification, got %d", n.count())
	}
	c := n.last()
	if c.taskID != "taskB" || c.key != "vehicle:v1" || c.phone != "13800" {
		t.Fatalf("unexpected notification: %+v", c)
	}
}
