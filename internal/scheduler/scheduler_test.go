package scheduler

import (
	"context"
	"testing"
	"time"

	"hualong-patrol/internal/conflict"
	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/store"
)

func seedScheduler(st *store.Store) {
	st.PutZone(&domain.Zone{ID: "zone-a", Online: true})
	st.PutWatchtower(&domain.Watchtower{ID: "wt-a", ZoneID: "zone-a"})
	st.PutDepot(&domain.SupplyDepot{
		ID: "depot-a", ZoneID: "zone-a",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 2},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 5},
	})
	st.PutVehicle(&domain.Vehicle{ID: "veh-a", ZoneID: "zone-a"})
	r1 := domain.Ranger{ID: "r1", ZoneID: "zone-a"}
	r2 := domain.Ranger{ID: "r2", ZoneID: "zone-a"}
	st.PutRanger(&r1)
	st.PutRanger(&r2)
	st.PutTeam(&domain.PatrolTeam{ID: "team-a", ZoneID: "zone-a", Members: []domain.Ranger{r1, r2}})

	st.PutZone(&domain.Zone{ID: "zone-c", Online: true})
	st.PutWatchtower(&domain.Watchtower{ID: "wt-c", ZoneID: "zone-c"})
	st.PutDepot(&domain.SupplyDepot{
		ID: "depot-c", ZoneID: "zone-c",
		Stock:      map[domain.SupplyItem]int{domain.ItemExtinguisher: 1},
		SafetyLine: map[domain.SupplyItem]int{domain.ItemExtinguisher: 5},
	})
	st.PutVehicle(&domain.Vehicle{ID: "veh-c", ZoneID: "zone-c"})
}

func TestGenerateCandidatesStructure(t *testing.T) {
	st := store.New("")
	seedScheduler(st)
	s := New(st, conflict.NewLockManager(nil))
	tasks, err := s.GenerateCandidates(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var routine, resupply int
	for _, tk := range tasks {
		if tk.Status != domain.StatusCandidate {
			t.Fatalf("expected candidate, got %s", tk.Status)
		}
		if tk.Urgency == domain.UrgencyRoutine {
			routine++
		}
		if tk.Urgency == domain.UrgencyUrgent {
			resupply++
		}
	}
	if routine != 2 {
		t.Fatalf("expected 2 routine tasks, got %d", routine)
	}
	if resupply != 2 {
		t.Fatalf("expected 2 resupply tasks, got %d", resupply)
	}
}

func TestConfirmRequiresValidTeam(t *testing.T) {
	st := store.New("")
	seedScheduler(st)
	s := New(st, conflict.NewLockManager(nil))
	tasks, err := s.GenerateCandidates(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var zoneC []string
	for _, tk := range tasks {
		if tk.ZoneID == "zone-c" {
			zoneC = append(zoneC, tk.ID)
		}
	}
	if len(zoneC) == 0 {
		t.Fatal("expected zone-c candidates")
	}
	if _, err := s.Confirm(context.Background(), zoneC, "ops"); err == nil {
		t.Fatal("expected error confirming zone-c tasks without a valid team")
	}
}

func TestDispatchContention(t *testing.T) {
	st := store.New("")
	seedScheduler(st)
	lm := conflict.NewLockManager(nil)
	s := New(st, lm)
	tasks, err := s.GenerateCandidates(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := lm.Acquire(context.Background(), "vehicle:veh-a", "blocker", domain.UrgencyCritical); err != nil {
		t.Fatal(err)
	}
	var zoneA []string
	for _, tk := range tasks {
		if tk.ZoneID == "zone-a" {
			zoneA = append(zoneA, tk.ID)
		}
	}
	sched, err := s.Confirm(context.Background(), zoneA, "ops")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	dispatched, waitlisted, err := s.Dispatch(ctx, sched.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(dispatched) == 0 {
		t.Fatal("expected at least one dispatched task (resupply)")
	}
	if len(waitlisted) == 0 {
		t.Fatal("expected at least one waitlisted task (routine, vehicle held)")
	}
	got, _ := st.GetSchedule(sched.ID)
	if got.Status != domain.ScheduleDispatched {
		t.Fatalf("expected schedule dispatched, got %s", got.Status)
	}
}
