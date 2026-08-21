package material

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

func (s *Service) Create(ctx context.Context, req CreateRequest) (*Material, error) {
	now := s.clock.Now()
	if err := req.Validate(now); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid AI-assisted teaching material", err)
	}
	digest := requestDigest(req)
	if prior, found, err := s.idempotency.Lookup(ctx, "material.create", req.IdempotencyKey, digest, now); err != nil {
		return nil, err
	} else if found {
		var value Material
		if err := json.Unmarshal([]byte(prior), &value); err != nil {
			return nil, fmt.Errorf("decode idempotent AI-assisted teaching material: %w", err)
		}
		return &value, nil
	}
	value := &Material{
		ID: uuid.NewString(), MaterialNo: req.MaterialNo, SchoolID: req.SchoolID, ClassroomID: req.ClassroomID, Priority: req.Priority,
		TargetRef: req.TargetRef, Status: domain.StatusPlanned, Version: 1, RequestedBy: req.RequestedBy, DueAt: req.DueAt.UTC(), CreatedAt: now, UpdatedAt: now,
	}
	response, _ := json.Marshal(value)
	err := platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.CreateTx(ctx, tx, value); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.RequestedBy, Action: "material.create", ObjectType: "material", ObjectID: value.ID, Outcome: "accepted", Detail: value.MaterialNo, CreatedAt: now}); err != nil {
			return err
		}
		if err := s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "material.created", AggregateType: "material", AggregateID: value.ID, Payload: string(response), CreatedAt: now}); err != nil {
			return err
		}
		return s.idempotency.SaveTx(ctx, tx, idempotency.Record{Scope: "material.create", Key: req.IdempotencyKey, RequestHash: digest, ResponseJSON: string(response), StatusCode: 201, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Service) Transition(ctx context.Context, req TransitionRequest) (*Material, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	current, err := s.repo.Get(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	if current.Version != req.ExpectedVersion {
		return nil, apperr.New(apperr.CodeConflict, "AI-assisted teaching material version changed")
	}
	if err := validateOperationalTransition(*current, req.Target); err != nil {
		return nil, apperr.Wrap(apperr.CodeConflict, "invalid AI-assisted teaching material transition", err)
	}
	now := s.clock.Now()
	err = platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.TransitionTx(ctx, tx, current.ID, current.Status, req.Target, current.Version, now); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.ActorID, Action: "material.transition", ObjectType: "material", ObjectID: current.ID, Outcome: string(req.Target), Detail: req.Note, CreatedAt: now}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"from": current.Status, "to": req.Target, "version": current.Version + 1})
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "material.status.changed", AggregateType: "material", AggregateID: current.ID, Payload: string(payload), CreatedAt: now})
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

func validateOperationalTransition(current Material, target domain.Status) error {
	if current.IsTerminal() {
		return fmt.Errorf("terminal drone material cannot transition")
	}
	return current.ValidateTransition(target)
}

func (s *Service) Cancel(ctx context.Context, id string, version int, actor, topic string) (*Material, error) {
	if topic == "" {
		return nil, apperr.New(apperr.CodeInvalid, "cancel topic is required")
	}
	return s.Transition(ctx, TransitionRequest{ID: id, Target: domain.StatusCanceled, ExpectedVersion: version, ActorID: actor, Note: topic})
}
func (s *Service) Get(ctx context.Context, id string) (*Material, error) {
	return s.repo.Get(ctx, id)
}
func (s *Service) List(ctx context.Context, page domain.Page) ([]Material, int, error) {
	return s.repo.List(ctx, page)
}
func requestDigest(req CreateRequest) string {
	data, _ := json.Marshal(req)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
