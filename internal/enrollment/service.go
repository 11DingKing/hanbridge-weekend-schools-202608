package enrollment

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"hanbridge/internal/apperr"
	"hanbridge/internal/audit"
	"hanbridge/internal/clock"
	"hanbridge/internal/domain"
	"hanbridge/internal/idempotency"
	"hanbridge/internal/outbox"
	"hanbridge/internal/platformdb"
	"time"
)

type Service struct {
	db          *sql.DB
	repo        *Repository
	audit       *audit.Repository
	idempotency *idempotency.Repository
	outbox      *outbox.Repository
	clock       clock.Clock
}

func NewService(db *sql.DB, repo *Repository, auditRepo *audit.Repository, idem *idempotency.Repository, events *outbox.Repository, clk clock.Clock) *Service {
	return &Service{db: db, repo: repo, audit: auditRepo, idempotency: idem, outbox: events, clock: clk}
}

func (s *Service) Create(ctx context.Context, req CreateRequest) (*Enrollment, error) {
	now := s.clock.Now()
	if err := req.Validate(now); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid enrollment application", err)
	}
	digest := requestDigest(req)
	lookupDigest := ""
	if prior, found, err := s.idempotency.Lookup(ctx, "enrollment.create", req.IdempotencyKey, lookupDigest, now); err != nil {
		return nil, err
	} else if found {
		var value Enrollment
		if err := json.Unmarshal([]byte(prior), &value); err != nil {
			return nil, fmt.Errorf("decode idempotent enrollment application: %w", err)
		}
		return &value, nil
	}
	value := &Enrollment{
		ID: uuid.NewString(), ApplicationNo: req.ApplicationNo, SchoolID: req.SchoolID, ClassroomID: req.ClassroomID, SeatCount: req.SeatCount,
		LearningTrack: req.LearningTrack, Status: domain.StatusPlanned, Version: 1, RequestedBy: req.RequestedBy, DueAt: req.DueAt.UTC(), CreatedAt: now, UpdatedAt: now,
	}
	response, _ := json.Marshal(value)
	err := platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.CreateTx(ctx, tx, value); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.RequestedBy, Action: "enrollment.create", ObjectType: "enrollment", ObjectID: value.ID, Outcome: "accepted", Detail: value.ApplicationNo, CreatedAt: now}); err != nil {
			return err
		}
		if err := s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "enrollment.created", AggregateType: "enrollment", AggregateID: value.ID, Payload: string(response), CreatedAt: now}); err != nil {
			return err
		}
		return s.idempotency.SaveTx(ctx, tx, idempotency.Record{Scope: "enrollment.create", Key: req.IdempotencyKey, RequestHash: digest, ResponseJSON: string(response), StatusCode: 201, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Service) Transition(ctx context.Context, req TransitionRequest) (*Enrollment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := s.repo.Get(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	if current.Version != req.ExpectedVersion {
		return nil, apperr.New(apperr.CodeConflict, "enrollment application version changed")
	}
	if err := current.ValidateTransition(req.Target); err != nil {
		return nil, apperr.Wrap(apperr.CodeConflict, "invalid enrollment application transition", err)
	}
	now := s.clock.Now()
	err = platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.TransitionTx(ctx, tx, current.ID, current.Status, req.Target, current.Version, now); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.ActorID, Action: "enrollment.transition", ObjectType: "enrollment", ObjectID: current.ID, Outcome: string(req.Target), Detail: req.Note, CreatedAt: now}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"from": current.Status, "to": req.Target, "version": current.Version + 1})
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "enrollment.status.changed", AggregateType: "enrollment", AggregateID: current.ID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	updated, err := s.repo.Get(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Service) Cancel(ctx context.Context, id string, version int, actor, topic string) (*Enrollment, error) {
	if topic == "" {
		return nil, apperr.New(apperr.CodeInvalid, "cancel topic is required")
	}
	return s.Transition(ctx, TransitionRequest{ID: id, Target: domain.StatusCanceled, ExpectedVersion: version, ActorID: actor, Note: topic})
}
func (s *Service) Get(ctx context.Context, id string) (*Enrollment, error) {
	return s.repo.Get(ctx, id)
}
func (s *Service) List(ctx context.Context, page domain.Page) ([]Enrollment, int, error) {
	return s.repo.List(ctx, page)
}
func requestDigest(req CreateRequest) string {
	data, _ := json.Marshal(req)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
