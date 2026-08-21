package booking

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"hanbridge/internal/apperr"
	"hanbridge/internal/audit"
	"hanbridge/internal/clock"
	"hanbridge/internal/outbox"
	"hanbridge/internal/platformdb"
)

type Service struct {
	db     *sql.DB
	repo   *Repository
	audit  *audit.Repository
	outbox *outbox.Repository
	clock  clock.Clock
}

func NewService(db *sql.DB, repo *Repository, auditRepo *audit.Repository, events *outbox.Repository, clk clock.Clock) *Service {
	return &Service{db: db, repo: repo, audit: auditRepo, outbox: events, clock: clk}
}

func (s *Service) Reserve(ctx context.Context, req ReserveRequest) (*Booking, error) {
	now := s.clock.Now()
	if err := req.Validate(now); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid booking", err)
	}
	value := &Booking{
		ID: uuid.NewString(), ResourceType: req.ResourceType, ResourceKey: req.ResourceKey,
		OwnerType: req.OwnerType, OwnerID: req.OwnerID, StartsAt: req.StartsAt.UTC(), EndsAt: req.EndsAt.UTC(),
		Status: "active", Version: 1, CreatedAt: now, UpdatedAt: now,
	}
	err := platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		conflicts, err := s.repo.ConflictsTx(ctx, tx, req)
		if err != nil {
			return err
		}
		if len(conflicts) > 0 {
			return apperr.New(apperr.CodeConflict, "resource is already reserved in this window")
		}
		if err := s.repo.InsertTx(ctx, tx, *value); err != nil {
			return err
		}
		payload, err := json.Marshal(value)
		if err != nil {
			return fmt.Errorf("encode booking event: %w", err)
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.ActorID, Action: "booking.create", ObjectType: req.OwnerType, ObjectID: req.OwnerID, Outcome: "reserved", Detail: req.ResourceType + ":" + req.ResourceKey, CreatedAt: now}); err != nil {
			return err
		}
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "resource.reserved", AggregateType: req.OwnerType, AggregateID: req.OwnerID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return value, nil
}

func (s *Service) Release(ctx context.Context, id string, version int, actor, topic string) (*Booking, error) {
	if topic == "" {
		return nil, apperr.New(apperr.CodeInvalid, "release topic is required")
	}
	value, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if value.Status != "active" {
		return nil, apperr.New(apperr.CodeConflict, "booking is not active")
	}
	now := s.clock.Now()
	err = platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.ReleaseTx(ctx, tx, value.ID, version, now); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: actor, Action: "booking.release", ObjectType: value.OwnerType, ObjectID: value.OwnerID, Outcome: "released", Detail: topic, CreatedAt: now}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"booking_id": value.ID, "topic": topic})
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "resource.released", AggregateType: value.OwnerType, AggregateID: value.OwnerID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return s.repo.Get(ctx, value.ID)
}

func (s *Service) Get(ctx context.Context, id string) (*Booking, error) {
	return s.repo.Get(ctx, id)
}

func (s *Service) ListWindow(ctx context.Context, query WindowQuery) ([]Booking, error) {
	return s.repo.ListWindow(ctx, query)
}

func (s *Service) ActiveForOwner(ctx context.Context, ownerType, ownerID string) ([]Booking, error) {
	return s.repo.ActiveForOwner(ctx, ownerType, ownerID)
}
