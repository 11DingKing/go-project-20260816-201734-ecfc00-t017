package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"hualong-patrol/internal/domain"
	"hualong-patrol/internal/recovery"
	"hualong-patrol/internal/scheduler"
	"hualong-patrol/internal/store"
)

// Config holds HTTP-layer settings.
type Config struct {
	Port            int
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	SignalReportSLA time.Duration
}

// Server exposes the patrol dispatch system over HTTP.
type Server struct {
	store    *store.Store
	sched    *scheduler.Scheduler
	recovery *recovery.Manager
	cfg      Config
	mux      *http.ServeMux
}

// New creates a server and registers its routes.
func New(st *store.Store, sched *scheduler.Scheduler, mgr *recovery.Manager, cfg Config) *Server {
	s := &Server{store: st, sched: sched, recovery: mgr, cfg: cfg, mux: http.NewServeMux()}
	s.routes()
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/healthz", s.handleHealthz)
	s.mux.HandleFunc("POST /api/schedules/candidates", s.handleGenerateCandidates)
	s.mux.HandleFunc("POST /api/schedules/confirm", s.handleConfirm)
	s.mux.HandleFunc("POST /api/schedules/{id}/dispatch", s.handleDispatch)
	s.mux.HandleFunc("GET /api/schedules", s.handleListSchedules)
	s.mux.HandleFunc("POST /api/records", s.handleSubmitRecord)
	s.mux.HandleFunc("GET /api/records", s.handleListRecords)
	s.mux.HandleFunc("POST /api/signals", s.handleCreateSignal)
	s.mux.HandleFunc("POST /api/signals/{id}/report", s.handleReportSignal)
	s.mux.HandleFunc("POST /api/zones/{id}/offline", s.handleZoneOffline)
	s.mux.HandleFunc("POST /api/zones/{id}/online", s.handleZoneOnline)
	s.mux.HandleFunc("GET /api/requisitions", s.handleListRequisitions)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGenerateCandidates(w http.ResponseWriter, r *http.Request) {
	tasks, err := s.sched.GenerateCandidates(r.Context(), time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

type confirmRequest struct {
	TaskIDs    []string `json:"task_ids"`
	Dispatcher string   `json:"dispatcher"`
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var req confirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	sched, err := s.sched.Confirm(r.Context(), req.TaskIDs, req.Dispatcher)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sched)
}

func (s *Server) handleDispatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	dispatched, waitlisted, err := s.sched.Dispatch(ctx, id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dispatched": dispatched,
		"waitlisted": waitlisted,
	})
}

func (s *Server) handleListSchedules(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"schedules": s.store.ListSchedules()})
}

type recordRequest struct {
	TaskID    string  `json:"task_id"`
	TeamID    string  `json:"team_id"`
	ZoneID    string  `json:"zone_id"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Timestamp string  `json:"timestamp"`
	ImageRef  string  `json:"image_ref"`
	Source    string  `json:"source"`
}

func (s *Server) handleSubmitRecord(w http.ResponseWriter, r *http.Request) {
	var req recordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if req.ZoneID == "" {
		writeError(w, http.StatusBadRequest, "zone_id is required")
		return
	}
	ts := time.Now().UTC()
	if req.Timestamp != "" {
		parsed, err := time.Parse(time.RFC3339, req.Timestamp)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid timestamp")
			return
		}
		ts = parsed
	}
	src := domain.SourceLive
	if strings.EqualFold(req.Source, string(domain.SourceRetrans)) {
		src = domain.SourceRetrans
	}
	rec := domain.PatrolRecord{
		ID:        fmt.Sprintf("rec-%d", time.Now().UnixNano()),
		TaskID:    req.TaskID,
		TeamID:    req.TeamID,
		ZoneID:    req.ZoneID,
		Latitude:  req.Latitude,
		Longitude: req.Longitude,
		Timestamp: ts,
		ImageRef:  req.ImageRef,
		Source:    src,
	}
	outcome, err := s.recovery.Submit(req.ZoneID, rec)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"outcome":   outcome.String(),
		"record_id": rec.ID,
	})
}

func (s *Server) handleListRecords(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"records": s.store.ListRecords()})
}

type signalRequest struct {
	WatchtowerID string `json:"watchtower_id"`
	ZoneID       string `json:"zone_id"`
	Type         string `json:"type"`
	DetectedAt   string `json:"detected_at"`
}

func (s *Server) handleCreateSignal(w http.ResponseWriter, r *http.Request) {
	var req signalRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if req.WatchtowerID == "" || req.ZoneID == "" {
		writeError(w, http.StatusBadRequest, "watchtower_id and zone_id are required")
		return
	}
	var stype domain.SignalType
	switch strings.ToLower(req.Type) {
	case string(domain.SignalFire):
		stype = domain.SignalFire
	case string(domain.SignalBoundary):
		stype = domain.SignalBoundary
	default:
		writeError(w, http.StatusBadRequest, "invalid signal type")
		return
	}
	detected := time.Now().UTC()
	if req.DetectedAt != "" {
		parsed, err := time.Parse(time.RFC3339, req.DetectedAt)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid detected_at")
			return
		}
		detected = parsed
	}
	sig := &domain.WatchtowerSignal{
		ID:           fmt.Sprintf("sig-%d", time.Now().UnixNano()),
		WatchtowerID: req.WatchtowerID,
		ZoneID:       req.ZoneID,
		Type:         stype,
		DetectedAt:   detected,
		Status:       domain.SignalDetected,
	}
	s.store.PutSignal(sig)
	writeJSON(w, http.StatusOK, sig)
}

func (s *Server) handleReportSignal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sig, ok := s.store.GetSignal(id)
	if !ok {
		writeError(w, http.StatusNotFound, "signal not found")
		return
	}
	sla := s.cfg.SignalReportSLA
	if sla <= 0 {
		sla = 10 * time.Minute
	}
	sig.Report(time.Now().UTC(), sla)
	s.store.PutSignal(sig)
	writeJSON(w, http.StatusOK, sig)
}

func (s *Server) handleZoneOffline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.store.SetZoneOnline(id, false) {
		writeError(w, http.StatusNotFound, "zone not found")
		return
	}
	s.recovery.SetZoneOnline(id, false)
	writeJSON(w, http.StatusOK, map[string]string{"zone_id": id, "online": "false"})
}

func (s *Server) handleZoneOnline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.store.SetZoneOnline(id, true) {
		writeError(w, http.StatusNotFound, "zone not found")
		return
	}
	s.recovery.SetZoneOnline(id, true)
	writeJSON(w, http.StatusOK, map[string]string{"zone_id": id, "online": "true"})
}

func (s *Server) handleListRequisitions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"requisitions": s.store.ListRequisitions()})
}
