package scheduler

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"hualong-patrol/internal/conflict"
	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/store"
)

// ErrTaskNotCandidate is returned when a task cannot be confirmed because it is
// no longer in the candidate state.
var ErrTaskNotCandidate = errors.New("task is not a candidate")

// Scheduler orchestrates the daily patrol flow: candidate generation from the
// four resource types, dispatcher confirmation and resource-locked dispatch.
type Scheduler struct {
	store    *store.Store
	conflict *conflict.LockManager
	idSeq    int64
}

// New creates a scheduler wired to a store and conflict manager.
func New(st *store.Store, lm *conflict.LockManager) *Scheduler {
	return &Scheduler{store: st, conflict: lm}
}

func (s *Scheduler) nextID(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, atomic.AddInt64(&s.idSeq, 1))
}

// GenerateCandidates produces candidate patrol tasks from zones, watchtowers,
// depots and rangers. For each zone a routine watchtower-patrol task is
// created; for each depot item at or below the safety line an urgent resupply
// task is created.
func (s *Scheduler) GenerateCandidates(ctx context.Context, date time.Time) ([]*domain.PatrolTask, error) {
	var tasks []*domain.PatrolTask
	now := time.Now().UTC()
	for _, z := range s.store.ListZones() {
		wt := s.watchtowerInZone(z.ID)
		depot := s.depotInZone(z.ID)
		veh := s.vehicleInZone(z.ID)

		patrol := &domain.PatrolTask{
			ID:           s.nextID("task"),
			ZoneID:       z.ID,
			WatchtowerID: wt,
			DepotID:      depot,
			VehicleID:    veh,
			Urgency:      domain.UrgencyRoutine,
			Status:       domain.StatusCandidate,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		s.store.PutTask(patrol)
		tasks = append(tasks, patrol)

		if depot != "" {
			if d, ok := s.store.GetDepot(depot); ok {
				for _, item := range d.BelowSafetyLine() {
					resupply := &domain.PatrolTask{
						ID:        s.nextID("task"),
						ZoneID:    z.ID,
						DepotID:   depot,
						VehicleID: "",
						Urgency:   domain.UrgencyUrgent,
						Status:    domain.StatusCandidate,
						Supplies: map[domain.SupplyItem]int{
							item: d.SafetyLine[item] + 5,
						},
						CreatedAt: now,
						UpdatedAt: now,
					}
					s.store.PutTask(resupply)
					tasks = append(tasks, resupply)
				}
			}
		}
	}
	return tasks, nil
}

func (s *Scheduler) watchtowerInZone(zoneID string) string {
	for _, w := range s.store.ListWatchtowers() {
		if w.ZoneID == zoneID {
			return w.ID
		}
	}
	return ""
}

func (s *Scheduler) depotInZone(zoneID string) string {
	for _, d := range s.store.ListDepots() {
		if d.ZoneID == zoneID {
			return d.ID
		}
	}
	return ""
}

func (s *Scheduler) vehicleInZone(zoneID string) string {
	for _, v := range s.store.ListVehicles() {
		if v.ZoneID == zoneID {
			return v.ID
		}
	}
	return ""
}

// Confirm validates that every task is a candidate and that its zone has a
// valid two-person patrol team, assigns teams round-robin, transitions the
// tasks to confirmed and creates a schedule.
func (s *Scheduler) Confirm(ctx context.Context, taskIDs []string, dispatcher string) (*domain.Schedule, error) {
	if len(taskIDs) == 0 {
		return nil, errors.New("no tasks to confirm")
	}
	for _, id := range taskIDs {
		t, ok := s.store.GetTask(id)
		if !ok {
			return nil, fmt.Errorf("task %q not found", id)
		}
		if t.Status != domain.StatusCandidate {
			return nil, fmt.Errorf("%w: %q is %q", ErrTaskNotCandidate, id, t.Status)
		}
	}

	validTeams := map[string][]*domain.PatrolTeam{}
	for _, t := range s.store.ListTeams() {
		if t.IsValid() {
			validTeams[t.ZoneID] = append(validTeams[t.ZoneID], t)
		}
	}
	for _, id := range taskIDs {
		t, _ := s.store.GetTask(id)
		if len(validTeams[t.ZoneID]) == 0 {
			return nil, fmt.Errorf("zone %q has no valid two-person patrol team", t.ZoneID)
		}
	}

	idx := map[string]int{}
	for _, id := range taskIDs {
		t, _ := s.store.GetTask(id)
		teams := validTeams[t.ZoneID]
		team := teams[idx[t.ZoneID]%len(teams)]
		idx[t.ZoneID]++
		t.TeamID = team.ID
		if err := t.Confirm(); err != nil {
			return nil, err
		}
		s.store.PutTask(t)
	}

	now := time.Now().UTC()
	sched := &domain.Schedule{
		ID:         s.nextID("sched"),
		Date:       now,
		TaskIDs:    append([]string(nil), taskIDs...),
		Status:     domain.ScheduleDraft,
		Dispatcher: dispatcher,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := sched.Confirm(); err != nil {
		return nil, err
	}
	s.store.PutSchedule(sched)
	return sched, nil
}

// Dispatch attempts to acquire each task's resource locks (vehicle and supply
// batches) concurrently. Tasks that obtain all their locks within ctx are
// dispatched; the remainder stay queued in the conflict manager's waitlist
// (with SMS) and are reported as waitlisted.
func (s *Scheduler) Dispatch(ctx context.Context, scheduleID string) (dispatched, waitlisted []string, err error) {
	sched, ok := s.store.GetSchedule(scheduleID)
	if !ok {
		return nil, nil, fmt.Errorf("schedule %q not found", scheduleID)
	}
	if sched.Status != domain.ScheduleConfirmed {
		return nil, nil, fmt.Errorf("schedule not confirmed: %q", sched.Status)
	}

	var (
		mu sync.Mutex
		wg sync.WaitGroup
	)
	for _, tid := range sched.TaskIDs {
		wg.Add(1)
		go func(tid string) {
			defer wg.Done()
			task, ok := s.store.GetTask(tid)
			if !ok || !task.CanDispatch() {
				return
			}
			acquired, keys := s.acquireTask(ctx, task)
			if !acquired {
				mu.Lock()
				waitlisted = append(waitlisted, tid)
				mu.Unlock()
				return
			}
			if err := task.Dispatch(); err != nil {
				for _, k := range keys {
					s.conflict.Release(k, tid)
				}
				return
			}
			s.store.PutTask(task)
			mu.Lock()
			dispatched = append(dispatched, tid)
			mu.Unlock()
		}(tid)
	}
	wg.Wait()

	if len(dispatched) > 0 {
		if err := sched.Dispatch(); err == nil {
			s.store.PutSchedule(sched)
		}
	}
	return dispatched, waitlisted, nil
}

func (s *Scheduler) acquireTask(ctx context.Context, task *domain.PatrolTask) (bool, []string) {
	keys := s.resourceKeys(task)
	acquired := make([]string, 0, len(keys))
	for _, k := range keys {
		if err := s.conflict.Acquire(ctx, k, task.ID, task.Urgency); err != nil {
			for _, a := range acquired {
				s.conflict.Release(a, task.ID)
			}
			return false, keys
		}
		acquired = append(acquired, k)
	}
	return true, keys
}

func (s *Scheduler) resourceKeys(task *domain.PatrolTask) []string {
	var keys []string
	if task.VehicleID != "" {
		keys = append(keys, "vehicle:"+task.VehicleID)
	}
	for item := range task.Supplies {
		keys = append(keys, "supply:"+task.DepotID+":"+string(item))
	}
	return keys
}

// ReleaseTask frees all resource locks held by a task (e.g. on completion).
func (s *Scheduler) ReleaseTask(taskID string) {
	task, ok := s.store.GetTask(taskID)
	if !ok {
		return
	}
	for _, k := range s.resourceKeys(task) {
		s.conflict.Release(k, taskID)
	}
}
