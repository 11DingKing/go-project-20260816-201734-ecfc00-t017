package domain

import (
	"errors"
	"fmt"
	"time"
)

// ScheduleStatus is the lifecycle state of a daily patrol schedule.
type ScheduleStatus string

const (
	ScheduleDraft      ScheduleStatus = "draft"
	SchedulePending    ScheduleStatus = "pending"
	ScheduleConfirmed  ScheduleStatus = "confirmed"
	ScheduleDispatched ScheduleStatus = "dispatched"
)

var scheduleTransitions = map[ScheduleStatus][]ScheduleStatus{
	ScheduleDraft:      {SchedulePending, ScheduleConfirmed},
	SchedulePending:    {ScheduleConfirmed, ScheduleDraft},
	ScheduleConfirmed:  {ScheduleDispatched},
	ScheduleDispatched: {},
}

// ErrInvalidScheduleTransition is returned for an illegal schedule state change.
var ErrInvalidScheduleTransition = errors.New("invalid schedule transition")

// Schedule groups confirmed patrol tasks for a given day and tracks their
// progression from candidate generation through dispatch.
type Schedule struct {
	ID         string         `json:"id"`
	Date       time.Time      `json:"date"`
	TaskIDs    []string       `json:"task_ids"`
	Status     ScheduleStatus `json:"status"`
	Dispatcher string         `json:"dispatcher"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

func (s *Schedule) transitionTo(target ScheduleStatus) error {
	allowed, ok := scheduleTransitions[s.Status]
	if !ok {
		return fmt.Errorf("%w: unknown source status %q", ErrInvalidScheduleTransition, s.Status)
	}
	for _, st := range allowed {
		if st == target {
			s.Status = target
			s.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return fmt.Errorf("%w: %q -> %q", ErrInvalidScheduleTransition, s.Status, target)
}

// Confirm moves a draft schedule to confirmed.
func (s *Schedule) Confirm() error { return s.transitionTo(ScheduleConfirmed) }

// Dispatch moves a confirmed schedule to dispatched.
func (s *Schedule) Dispatch() error { return s.transitionTo(ScheduleDispatched) }

// RequisitionStatus is the lifecycle state of a supply requisition.
type RequisitionStatus string

const (
	ReqAuto      RequisitionStatus = "auto_generated"
	ReqPending   RequisitionStatus = "pending"
	ReqApproved  RequisitionStatus = "approved"
	ReqFulfilled RequisitionStatus = "fulfilled"
)

// Requisition is a supply request, usually auto-generated when a depot item
// drops to or below its safety line.
type Requisition struct {
	ID        string            `json:"id"`
	DepotID   string            `json:"depot_id"`
	ZoneID    string            `json:"zone_id"`
	Item      SupplyItem        `json:"item"`
	Quantity  int               `json:"quantity"`
	Status    RequisitionStatus `json:"status"`
	CreatedAt time.Time         `json:"created_at"`
}
