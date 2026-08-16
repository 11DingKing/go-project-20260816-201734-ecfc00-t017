package domain

import (
	"errors"
	"fmt"
	"time"
)

// PatrolStatus is the lifecycle state of a patrol task.
type PatrolStatus string

const (
	StatusCandidate  PatrolStatus = "candidate"
	StatusConfirmed  PatrolStatus = "confirmed"
	StatusDispatched PatrolStatus = "dispatched"
	StatusInProgress PatrolStatus = "in_progress"
	StatusReporting  PatrolStatus = "reporting"
	StatusCompleted  PatrolStatus = "completed"
	StatusCancelled  PatrolStatus = "cancelled"
)

var patrolTransitions = map[PatrolStatus][]PatrolStatus{
	StatusCandidate:  {StatusConfirmed, StatusCancelled},
	StatusConfirmed:  {StatusDispatched, StatusCancelled},
	StatusDispatched: {StatusInProgress, StatusCancelled},
	StatusInProgress: {StatusReporting, StatusCompleted, StatusCancelled},
	StatusReporting:  {StatusCompleted, StatusCancelled},
	StatusCompleted:  {},
	StatusCancelled:  {},
}

// ErrInvalidTransition is returned when a status change is not allowed.
var ErrInvalidTransition = errors.New("invalid status transition")

// PatrolTask is the core scheduling unit produced from zone, watchtower,
// depot and ranger resources.
type PatrolTask struct {
	ID           string             `json:"id"`
	ZoneID       string             `json:"zone_id"`
	WatchtowerID string             `json:"watchtower_id"`
	DepotID      string             `json:"depot_id"`
	TeamID       string             `json:"team_id"`
	VehicleID    string             `json:"vehicle_id"`
	Urgency      Urgency            `json:"urgency"`
	Status       PatrolStatus       `json:"status"`
	Supplies     map[SupplyItem]int `json:"supplies"`
	CreatedAt    time.Time          `json:"created_at"`
	UpdatedAt    time.Time          `json:"updated_at"`
}

func (t *PatrolTask) transitionTo(target PatrolStatus) error {
	allowed, ok := patrolTransitions[t.Status]
	if !ok {
		return fmt.Errorf("%w: unknown source status %q", ErrInvalidTransition, t.Status)
	}
	for _, s := range allowed {
		if s == target {
			t.Status = target
			t.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return fmt.Errorf("%w: %q -> %q", ErrInvalidTransition, t.Status, target)
}

// Confirm moves a candidate task to the confirmed state.
func (t *PatrolTask) Confirm() error { return t.transitionTo(StatusConfirmed) }

// Dispatch moves a confirmed task to the dispatched state.
func (t *PatrolTask) Dispatch() error { return t.transitionTo(StatusDispatched) }

// Start moves a dispatched task to in-progress.
func (t *PatrolTask) Start() error { return t.transitionTo(StatusInProgress) }

// Report moves an in-progress task to reporting.
func (t *PatrolTask) Report() error { return t.transitionTo(StatusReporting) }

// Complete finalises a task.
func (t *PatrolTask) Complete() error { return t.transitionTo(StatusCompleted) }

// Cancel aborts a task from any active state.
func (t *PatrolTask) Cancel() error { return t.transitionTo(StatusCancelled) }

// CanDispatch reports whether the task may move to the dispatched state.
func (t *PatrolTask) CanDispatch() bool { return t.Status == StatusConfirmed }

// RecordSource indicates whether a patrol record arrived live or via offline
// retransmission.
type RecordSource string

const (
	SourceLive    RecordSource = "live"
	SourceRetrans RecordSource = "retransmit"
)

// ReviewStatus tracks the station-chief review state of a patrol record.
type ReviewStatus string

const (
	ReviewNone    ReviewStatus = "none"
	ReviewPending ReviewStatus = "pending"
	ReviewDone    ReviewStatus = "done"
)

// PatrolRecord is a coordinate and image report from a patrol team. DedupKey is
// the idempotency key that guarantees each logical record is stored once.
type PatrolRecord struct {
	ID          string       `json:"id"`
	TaskID      string       `json:"task_id"`
	TeamID      string       `json:"team_id"`
	ZoneID      string       `json:"zone_id"`
	Latitude    float64      `json:"latitude"`
	Longitude   float64      `json:"longitude"`
	Timestamp   time.Time    `json:"timestamp"`
	ImageRef    string       `json:"image_ref"`
	Source      RecordSource `json:"source"`
	NeedsReview bool         `json:"needs_review"`
	Review      ReviewStatus `json:"review"`
}

// DedupKey returns a stable idempotency key derived from the team, coordinates
// and timestamp. An empty key means the record cannot be auto-deduplicated and
// must be routed to manual review.
func (r PatrolRecord) DedupKey() string {
	if r.Timestamp.IsZero() || (r.Latitude == 0 && r.Longitude == 0) {
		return ""
	}
	return fmt.Sprintf("%s|%.6f|%.6f|%d", r.TeamID, r.Latitude, r.Longitude, r.Timestamp.Unix())
}

// SignalType classifies a watchtower detection.
type SignalType string

const (
	SignalFire     SignalType = "fire"
	SignalBoundary SignalType = "boundary"
)

// SignalStatus is the lifecycle state of a watchtower signal.
type SignalStatus string

const (
	SignalDetected SignalStatus = "detected"
	SignalReported SignalStatus = "reported"
	SignalOverdue  SignalStatus = "overdue"
	SignalResolved SignalStatus = "resolved"
)

// WatchtowerSignal represents a fire or boundary-violation detection that must
// be reported within the SLA window (default ten minutes).
type WatchtowerSignal struct {
	ID           string       `json:"id"`
	WatchtowerID string       `json:"watchtower_id"`
	ZoneID       string       `json:"zone_id"`
	Type         SignalType   `json:"type"`
	DetectedAt   time.Time    `json:"detected_at"`
	ReportedAt   time.Time    `json:"reported_at"`
	Status       SignalStatus `json:"status"`
}

// Report marks the signal as reported at at. If the report exceeds the SLA the
// status becomes overdue; otherwise it becomes reported.
func (s *WatchtowerSignal) Report(at time.Time, sla time.Duration) {
	s.ReportedAt = at
	if sla > 0 && at.Sub(s.DetectedAt) > sla {
		s.Status = SignalOverdue
	} else {
		s.Status = SignalReported
	}
}
