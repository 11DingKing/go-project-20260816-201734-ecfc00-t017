package store

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	"hualong-patrol/internal/domain"
)

// SaveOutcome describes the result of storing a patrol record.
type SaveOutcome int

const (
	OutcomeSaved SaveOutcome = iota
	OutcomeDeduplicated
	OutcomeManualReview
)

func (o SaveOutcome) String() string {
	switch o {
	case OutcomeSaved:
		return "saved"
	case OutcomeDeduplicated:
		return "deduplicated"
	case OutcomeManualReview:
		return "manual_review"
	default:
		return "unknown"
	}
}

type snapshot struct {
	Zones        map[string]*domain.Zone             `json:"zones"`
	Watchtowers  map[string]*domain.Watchtower       `json:"watchtowers"`
	Depots       map[string]*domain.SupplyDepot      `json:"depots"`
	Rangers      map[string]*domain.Ranger           `json:"rangers"`
	Vehicles     map[string]*domain.Vehicle          `json:"vehicles"`
	Teams        map[string]*domain.PatrolTeam       `json:"teams"`
	Tasks        map[string]*domain.PatrolTask       `json:"tasks"`
	Schedules    map[string]*domain.Schedule         `json:"schedules"`
	Records      map[string]*domain.PatrolRecord     `json:"records"`
	Signals      map[string]*domain.WatchtowerSignal `json:"signals"`
	Requisitions map[string]*domain.Requisition      `json:"requisitions"`
	DedupKeys    map[string]string                   `json:"dedup_keys"`
}

// Store is a concurrency-safe, file-backed repository for all patrol domain
// aggregates. When path is empty it runs purely in memory.
type Store struct {
	mu   sync.Mutex
	path string

	zones        map[string]*domain.Zone
	watchtowers  map[string]*domain.Watchtower
	depots       map[string]*domain.SupplyDepot
	rangers      map[string]*domain.Ranger
	vehicles     map[string]*domain.Vehicle
	teams        map[string]*domain.PatrolTeam
	tasks        map[string]*domain.PatrolTask
	schedules    map[string]*domain.Schedule
	records      map[string]*domain.PatrolRecord
	signals      map[string]*domain.WatchtowerSignal
	requisitions map[string]*domain.Requisition
	dedupKeys    map[string]string
}

// New creates a store, loading any existing snapshot from path.
func New(path string) *Store {
	s := &Store{
		path:         path,
		zones:        make(map[string]*domain.Zone),
		watchtowers:  make(map[string]*domain.Watchtower),
		depots:       make(map[string]*domain.SupplyDepot),
		rangers:      make(map[string]*domain.Ranger),
		vehicles:     make(map[string]*domain.Vehicle),
		teams:        make(map[string]*domain.PatrolTeam),
		tasks:        make(map[string]*domain.PatrolTask),
		schedules:    make(map[string]*domain.Schedule),
		records:      make(map[string]*domain.PatrolRecord),
		signals:      make(map[string]*domain.WatchtowerSignal),
		requisitions: make(map[string]*domain.Requisition),
		dedupKeys:    make(map[string]string),
	}
	s.load()
	return s
}

func (s *Store) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return
	}
	if snap.Zones != nil {
		s.zones = snap.Zones
	}
	if snap.Watchtowers != nil {
		s.watchtowers = snap.Watchtowers
	}
	if snap.Depots != nil {
		s.depots = snap.Depots
	}
	if snap.Rangers != nil {
		s.rangers = snap.Rangers
	}
	if snap.Vehicles != nil {
		s.vehicles = snap.Vehicles
	}
	if snap.Teams != nil {
		s.teams = snap.Teams
	}
	if snap.Tasks != nil {
		s.tasks = snap.Tasks
	}
	if snap.Schedules != nil {
		s.schedules = snap.Schedules
	}
	if snap.Records != nil {
		s.records = snap.Records
	}
	if snap.Signals != nil {
		s.signals = snap.Signals
	}
	if snap.Requisitions != nil {
		s.requisitions = snap.Requisitions
	}
	if snap.DedupKeys != nil {
		s.dedupKeys = snap.DedupKeys
	}
}

// Persist writes the current state to disk.
func (s *Store) Persist() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persistLocked()
}

func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	snap := snapshot{
		Zones: s.zones, Watchtowers: s.watchtowers, Depots: s.depots,
		Rangers: s.rangers, Vehicles: s.vehicles, Teams: s.teams,
		Tasks: s.tasks, Schedules: s.schedules, Records: s.records,
		Signals: s.signals, Requisitions: s.requisitions, DedupKeys: s.dedupKeys,
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

// Zones ---------------------------------------------------------------------

func (s *Store) PutZone(z *domain.Zone) {
	s.mu.Lock()
	s.zones[z.ID] = z
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetZone(id string) (*domain.Zone, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	z, ok := s.zones[id]
	return z, ok
}

func (s *Store) ListZones() []*domain.Zone {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Zone, 0, len(s.zones))
	for _, z := range s.zones {
		out = append(out, z)
	}
	return out
}

// SetZoneOnline toggles a zone's connectivity flag and persists it.
func (s *Store) SetZoneOnline(id string, online bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	z, ok := s.zones[id]
	if !ok {
		return false
	}
	z.Online = online
	_ = s.persistLocked()
	return true
}

// Watchtowers ----------------------------------------------------------------

func (s *Store) PutWatchtower(w *domain.Watchtower) {
	s.mu.Lock()
	s.watchtowers[w.ID] = w
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) ListWatchtowers() []*domain.Watchtower {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Watchtower, 0, len(s.watchtowers))
	for _, w := range s.watchtowers {
		out = append(out, w)
	}
	return out
}

// Depots ---------------------------------------------------------------------

func (s *Store) PutDepot(d *domain.SupplyDepot) {
	s.mu.Lock()
	s.depots[d.ID] = d
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetDepot(id string) (*domain.SupplyDepot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.depots[id]
	return d, ok
}

func (s *Store) ListDepots() []*domain.SupplyDepot {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.SupplyDepot, 0, len(s.depots))
	for _, d := range s.depots {
		out = append(out, d)
	}
	return out
}

// ConsumeStock atomically reduces a depot's stock and persists the result.
func (s *Store) ConsumeStock(depotID string, item domain.SupplyItem, n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.depots[depotID]
	if !ok {
		return fmt.Errorf("depot %q not found", depotID)
	}
	if err := d.Consume(item, n); err != nil {
		return err
	}
	return s.persistLocked()
}

// Rangers / Vehicles ---------------------------------------------------------

func (s *Store) PutRanger(r *domain.Ranger) {
	s.mu.Lock()
	s.rangers[r.ID] = r
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) ListRangers() []*domain.Ranger {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Ranger, 0, len(s.rangers))
	for _, r := range s.rangers {
		out = append(out, r)
	}
	return out
}

func (s *Store) PutVehicle(v *domain.Vehicle) {
	s.mu.Lock()
	s.vehicles[v.ID] = v
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) ListVehicles() []*domain.Vehicle {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Vehicle, 0, len(s.vehicles))
	for _, v := range s.vehicles {
		out = append(out, v)
	}
	return out
}

// Teams ----------------------------------------------------------------------

func (s *Store) PutTeam(t *domain.PatrolTeam) {
	s.mu.Lock()
	s.teams[t.ID] = t
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetTeam(id string) (*domain.PatrolTeam, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.teams[id]
	return t, ok
}

func (s *Store) ListTeams() []*domain.PatrolTeam {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.PatrolTeam, 0, len(s.teams))
	for _, t := range s.teams {
		out = append(out, t)
	}
	return out
}

// Tasks ----------------------------------------------------------------------

func (s *Store) PutTask(t *domain.PatrolTask) {
	s.mu.Lock()
	s.tasks[t.ID] = t
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetTask(id string) (*domain.PatrolTask, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tasks[id]
	return t, ok
}

func (s *Store) ListTasks() []*domain.PatrolTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.PatrolTask, 0, len(s.tasks))
	for _, t := range s.tasks {
		out = append(out, t)
	}
	return out
}

func (s *Store) ListTasksByStatus(status domain.PatrolStatus) []*domain.PatrolTask {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.PatrolTask, 0)
	for _, t := range s.tasks {
		if t.Status == status {
			out = append(out, t)
		}
	}
	return out
}

// Schedules ------------------------------------------------------------------

func (s *Store) PutSchedule(sc *domain.Schedule) {
	s.mu.Lock()
	s.schedules[sc.ID] = sc
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetSchedule(id string) (*domain.Schedule, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sc, ok := s.schedules[id]
	return sc, ok
}

func (s *Store) ListSchedules() []*domain.Schedule {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Schedule, 0, len(s.schedules))
	for _, sc := range s.schedules {
		out = append(out, sc)
	}
	return out
}

// Signals --------------------------------------------------------------------

func (s *Store) PutSignal(sig *domain.WatchtowerSignal) {
	s.mu.Lock()
	s.signals[sig.ID] = sig
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) GetSignal(id string) (*domain.WatchtowerSignal, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sig, ok := s.signals[id]
	return sig, ok
}

func (s *Store) ListSignals() []*domain.WatchtowerSignal {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.WatchtowerSignal, 0, len(s.signals))
	for _, sig := range s.signals {
		out = append(out, sig)
	}
	return out
}

// Requisitions ---------------------------------------------------------------

func (s *Store) PutRequisition(r *domain.Requisition) {
	s.mu.Lock()
	s.requisitions[r.ID] = r
	_ = s.persistLocked()
	s.mu.Unlock()
}

func (s *Store) ListRequisitions() []*domain.Requisition {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.Requisition, 0, len(s.requisitions))
	for _, r := range s.requisitions {
		out = append(out, r)
	}
	return out
}

// Records --------------------------------------------------------------------

// SaveRecord stores a patrol record with idempotent deduplication. The dedup
// key is derived from the team, coordinates and timestamp; a record with no
// dedup key, or one that conflicts with an existing key but carries different
// content, is routed to manual review so that each logical record lands once.
func (s *Store) SaveRecord(rec domain.PatrolRecord) (SaveOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := rec.DedupKey()
	if key == "" {
		rec.NeedsReview = true
		if rec.Review == "" {
			rec.Review = domain.ReviewPending
		}
		s.storeRecordLocked(&rec)
		return OutcomeManualReview, nil
	}
	if existingID, ok := s.dedupKeys[key]; ok {
		existing := s.records[existingID]
		if existing != nil && existing.ImageRef == rec.ImageRef {
			return OutcomeDeduplicated, nil
		}
		rec.NeedsReview = true
		if rec.Review == "" {
			rec.Review = domain.ReviewPending
		}
		s.storeRecordLocked(&rec)
		return OutcomeManualReview, nil
	}
	if rec.Review == "" {
		rec.Review = domain.ReviewNone
	}
	s.storeRecordLocked(&rec)
	s.dedupKeys[key] = rec.ID
	return OutcomeSaved, nil
}

func (s *Store) storeRecordLocked(rec *domain.PatrolRecord) {
	if rec.ID == "" {
		rec.ID = fmt.Sprintf("rec-%d", time.Now().UnixNano())
	}
	cp := *rec
	s.records[rec.ID] = &cp
	_ = s.persistLocked()
}

func (s *Store) GetRecord(id string) (*domain.PatrolRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[id]
	return r, ok
}

func (s *Store) ListRecords() []*domain.PatrolRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.PatrolRecord, 0, len(s.records))
	for _, r := range s.records {
		out = append(out, r)
	}
	return out
}

// ListRecordsNeedingReview returns records flagged for station-chief review.
func (s *Store) ListRecordsNeedingReview() []*domain.PatrolRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*domain.PatrolRecord, 0)
	for _, r := range s.records {
		if r.NeedsReview {
			out = append(out, r)
		}
	}
	return out
}
