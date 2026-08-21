package httpapi

import (
	"github.com/go-chi/chi/v5"
	"hanbridge/internal/apperr"
	"hanbridge/internal/carecase"
	"hanbridge/internal/domain"
	"hanbridge/internal/enrollment"
	"hanbridge/internal/exchange"
	"hanbridge/internal/material"
	"hanbridge/internal/placement"
	"hanbridge/internal/requestmeta"
	"hanbridge/internal/training"
	"net/http"
	"time"
)

type createRequest struct {
	ApplicationNo string    `json:"application_no"`
	ParentID      string    `json:"parent_id"`
	ResourceID    string    `json:"resource_id"`
	Amount        int       `json:"amount"`
	Detail        string    `json:"detail"`
	DestinationID string    `json:"destination_id,omitempty"`
	DueAt         time.Time `json:"due_at"`
}

type transitionRequest struct {
	Target          domain.Status `json:"target"`
	ExpectedVersion int           `json:"expected_version"`
	Note            string        `json:"note"`
}

func (s *Server) businessRoutes(r chi.Router) {
	r.Post("/api/v1/enrollments", s.createEnrollment)
	r.Get("/api/v1/enrollments/{id}", s.getEnrollment)
	r.Post("/api/v1/enrollments/{id}/transitions", s.transitionEnrollment)
	r.Post("/api/v1/materials", s.createMaterial)
	r.Post("/api/v1/materials/{id}/transitions", s.transitionMaterial)
	r.Post("/api/v1/exchanges", s.createExchange)
	r.Post("/api/v1/exchanges/{id}/transitions", s.transitionExchange)
	r.Post("/api/v1/placement-batchs", s.createPlacement)
	r.Post("/api/v1/placement-batchs/{id}/transitions", s.transitionPlacement)
	r.Post("/api/v1/care_cases", s.createCareCase)
	r.Post("/api/v1/care_cases/{id}/transitions", s.transitionCareCase)
	r.Post("/api/v1/training", s.createTraining)
	r.Post("/api/v1/training/{id}/transitions", s.transitionTraining)
}

func actorFor(r *http.Request) (requestmeta.Actor, error) {
	actor, ok := requestmeta.ActorFrom(r.Context())
	if !ok {
		return requestmeta.Actor{}, apperr.New(apperr.CodeUnauthenticated, "actor is missing")
	}
	return actor, nil
}

func decodeCreate(r *http.Request) (createRequest, requestmeta.Actor, string, error) {
	var req createRequest
	if err := decodeJSON(r, &req); err != nil {
		return createRequest{}, requestmeta.Actor{}, "", apperr.Wrap(apperr.CodeInvalid, "invalid request", err)
	}
	actor, err := actorFor(r)
	if err != nil {
		return createRequest{}, requestmeta.Actor{}, "", err
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		return createRequest{}, requestmeta.Actor{}, "", apperr.New(apperr.CodeInvalid, "Idempotency-Key header is required")
	}
	return req, actor, key, nil
}

func decodeTransition(r *http.Request) (transitionRequest, requestmeta.Actor, error) {
	var req transitionRequest
	if err := decodeJSON(r, &req); err != nil {
		return transitionRequest{}, requestmeta.Actor{}, apperr.Wrap(apperr.CodeInvalid, "invalid request", err)
	}
	actor, err := actorFor(r)
	return req, actor, err
}

func writeServiceResult(w http.ResponseWriter, r *http.Request, status int, value any, err error) {
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, status, value)
}

func (s *Server) require(actor requestmeta.Actor, action string) error {
	return s.auth.Require(actor, action)
}

func transitionAction(target domain.Status) string {
	switch target {
	case domain.StatusReserved:
		return "reserve"
	case domain.StatusDispatched:
		return "coordinate"
	case domain.StatusActive:
		return "teach"
	case domain.StatusAwaitingReview, domain.StatusCompleted:
		return "complete"
	case domain.StatusCanceled:
		return "cancel"
	default:
		return "review"
	}
}

func (s *Server) createEnrollment(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.enrollment.Create(r.Context(), enrollment.CreateRequest{ApplicationNo: req.ApplicationNo, SchoolID: req.ParentID, ClassroomID: req.ResourceID, SeatCount: req.Amount, LearningTrack: req.Detail, RequestedBy: actor.UserID, DueAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) getEnrollment(w http.ResponseWriter, r *http.Request) {
	value, err := s.enrollment.Get(r.Context(), chi.URLParam(r, "id"))
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) transitionEnrollment(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.enrollment.Transition(r.Context(), enrollment.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) createMaterial(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.material.Create(r.Context(), material.CreateRequest{MaterialNo: req.ApplicationNo, SchoolID: req.ParentID, ClassroomID: req.ResourceID, Priority: req.Amount, TargetRef: req.Detail, RequestedBy: actor.UserID, DueAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) transitionMaterial(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.material.Transition(r.Context(), material.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) createExchange(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.exchange.Create(r.Context(), exchange.CreateRequest{ProgramNo: req.ApplicationNo, OriginSchoolID: req.ParentID, HostSchoolID: req.DestinationID, ParticipantCount: req.Amount, Itinerary: req.Detail, RequestedBy: actor.UserID, StartsAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) transitionExchange(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.exchange.Transition(r.Context(), exchange.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) createPlacement(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.placement.Create(r.Context(), placement.CreateRequest{BatchNo: req.ApplicationNo, SchoolID: req.ParentID, ClassCode: req.ResourceID, LearnerCount: req.Amount, LevelProfile: req.Detail, RequestedBy: actor.UserID, ClosesAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) transitionPlacement(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.placement.Transition(r.Context(), placement.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) createCareCase(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.carecase.Create(r.Context(), carecase.CreateRequest{CaseNo: req.ApplicationNo, SchoolID: req.ParentID, CounselorID: req.ResourceID, RiskScore: req.Amount, Concern: req.Detail, RequestedBy: actor.UserID, DueAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) transitionCareCase(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.carecase.Transition(r.Context(), carecase.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}

func (s *Server) createTraining(w http.ResponseWriter, r *http.Request) {
	req, actor, key, err := decodeCreate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, "plan"); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.training.Create(r.Context(), training.CreateRequest{RecordNo: req.ApplicationNo, SchoolID: req.ParentID, ClassroomID: req.ResourceID, CreditMinutes: req.Amount, Topic: req.Detail, RequestedBy: actor.UserID, DueAt: req.DueAt, IdempotencyKey: key})
	writeServiceResult(w, r, http.StatusCreated, value, err)
}

func (s *Server) transitionTraining(w http.ResponseWriter, r *http.Request) {
	req, actor, err := decodeTransition(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if err := s.require(actor, transitionAction(req.Target)); err != nil {
		writeError(w, r, err)
		return
	}
	value, err := s.training.Transition(r.Context(), training.TransitionRequest{ID: chi.URLParam(r, "id"), Target: req.Target, ExpectedVersion: req.ExpectedVersion, ActorID: actor.UserID, Note: req.Note})
	writeServiceResult(w, r, http.StatusOK, value, err)
}
