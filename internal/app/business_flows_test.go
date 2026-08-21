package app_test

import (
	"context"
	"github.com/stretchr/testify/require"
	"hanbridge/internal/apperr"
	"hanbridge/internal/audit"
	"hanbridge/internal/auth"
	"hanbridge/internal/carecase"
	"hanbridge/internal/clock"
	"hanbridge/internal/domain"
	"hanbridge/internal/enrollment"
	"hanbridge/internal/exchange"
	"hanbridge/internal/idempotency"
	"hanbridge/internal/material"
	"hanbridge/internal/outbox"
	"hanbridge/internal/placement"
	"hanbridge/internal/platformdb"
	"hanbridge/internal/requestmeta"
	"hanbridge/internal/school"
	"hanbridge/internal/training"
	"path/filepath"
	"testing"
	"time"
)

type businessFixture struct {
	db             *platformdb.DB
	clock          *clock.Fake
	actorID        string
	originSchoolID string
	targetSchoolID string
	assetID        string
	audit          *audit.Repository
	events         *outbox.Repository
	idem           *idempotency.Repository
}

func newBusinessFixture(t *testing.T) *businessFixture {
	t.Helper()
	ctx := requestmeta.WithRequestID(context.Background(), "business-flow-test")
	db, err := platformdb.Open(ctx, filepath.Join(t.TempDir(), "data"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	clk := clock.NewFake(time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC))
	require.NoError(t, auth.SeedUsers(ctx, db.SQL, clk.Now()))
	var actor string
	require.NoError(t, db.SQL.QueryRow(`SELECT id FROM users WHERE username='school_coordinator'`).Scan(&actor))
	auditRepo := audit.NewRepository(db.SQL)
	events := outbox.NewRepository(db.SQL)
	schoolService := school.NewService(db.SQL, school.NewRepository(db.SQL), auditRepo, events, clk)
	origin, err := schoolService.CreateSchool(ctx, school.CreateSchoolRequest{Code: "FLOW-ORIGIN", Name: "Flow Origin", Kind: school.SchoolConsortium, Capacity: 500, ActorID: actor})
	require.NoError(t, err)
	target, err := schoolService.CreateSchool(ctx, school.CreateSchoolRequest{Code: "FLOW-TARGET", Name: "Flow Target", Kind: school.SchoolCommunity, Capacity: 500, ActorID: actor})
	require.NoError(t, err)
	classroom, err := schoolService.CreateClassroom(ctx, school.CreateClassroomRequest{RoomCode: "FLOW-ASSET", Kind: school.ClassroomLiteracy, SchoolID: origin.ID, Capabilities: []string{"camera", "radar"}, ActorID: actor})
	require.NoError(t, err)
	return &businessFixture{db: db, clock: clk, actorID: actor, originSchoolID: origin.ID, targetSchoolID: target.ID, assetID: classroom.ID, audit: auditRepo, events: events, idem: idempotency.NewRepository(db.SQL)}
}

func (f *businessFixture) due() time.Time { return f.clock.Now().Add(4 * time.Hour) }

func (f *businessFixture) assertCreatedSideEffects(t *testing.T, objectType, objectID string) {
	t.Helper()
	var audits, events, receipts int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE object_type=? AND object_id=?`, objectType, objectID).Scan(&audits))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_type=? AND aggregate_id=?`, objectType, objectID).Scan(&events))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM idempotency_records WHERE scope=?`, objectType+".create").Scan(&receipts))
	require.Equal(t, 1, audits)
	require.Equal(t, 1, events)
	require.Equal(t, 1, receipts)
}

func TestEnrollmentLifecycleIdempotencyAndConflict(t *testing.T) {
	f := newBusinessFixture(t)
	ctx := requestmeta.WithRequestID(context.Background(), "enrollment-request")
	repo := enrollment.NewRepository(f.db.SQL)
	service := enrollment.NewService(f.db.SQL, repo, f.audit, f.idem, f.events, f.clock)
	req := enrollment.CreateRequest{ApplicationNo: "MISSION-001", SchoolID: f.originSchoolID, ClassroomID: f.assetID, SeatCount: 80, LearningTrack: "WUH-R-17", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "enrollment-key"}

	created, err := service.Create(ctx, req)
	require.NoError(t, err)
	replayed, err := service.Create(ctx, req)
	require.NoError(t, err)
	require.Equal(t, created.ID, replayed.ID)
	f.assertCreatedSideEffects(t, "enrollment", created.ID)

	dispatched, err := service.Transition(ctx, enrollment.TransitionRequest{ID: created.ID, Target: domain.StatusDispatched, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "guardian documents checked"})
	require.NoError(t, err)
	require.Equal(t, domain.StatusDispatched, dispatched.Status)
	require.Equal(t, 2, dispatched.Version)

	_, err = service.Transition(ctx, enrollment.TransitionRequest{ID: created.ID, Target: domain.StatusActive, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "stale command"})
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
	active, err := service.Transition(ctx, enrollment.TransitionRequest{ID: dispatched.ID, Target: domain.StatusActive, ExpectedVersion: dispatched.Version, ActorID: f.actorID, Note: "left school"})
	require.NoError(t, err)
	completed, err := service.Transition(ctx, enrollment.TransitionRequest{ID: active.ID, Target: domain.StatusCompleted, ExpectedVersion: active.Version, ActorID: f.actorID, Note: "delivery confirmed"})
	require.NoError(t, err)
	require.True(t, completed.IsTerminal())
	require.True(t, completed.CanReleaseResource())
}

func TestEnrollmentIdempotencyRejectsChangedPayload(t *testing.T) {
	f := newBusinessFixture(t)
	service := enrollment.NewService(f.db.SQL, enrollment.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	req := enrollment.CreateRequest{ApplicationNo: "MISSION-IDEM", SchoolID: f.originSchoolID, SeatCount: 20, LearningTrack: "R-1", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "same-key"}
	_, err := service.Create(context.Background(), req)
	require.NoError(t, err)
	req.SeatCount = 40
	_, err = service.Create(context.Background(), req)
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
}

func TestMaterialLifecycleRequiresReviewBeforeCompletion(t *testing.T) {
	f := newBusinessFixture(t)
	ctx := context.Background()
	service := material.NewService(f.db.SQL, material.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	created, err := service.Create(ctx, material.CreateRequest{MaterialNo: "INSPECT-001", SchoolID: f.originSchoolID, ClassroomID: f.assetID, Priority: 4, TargetRef: "Yangtze bridge pier 12", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "material-key"})
	require.NoError(t, err)
	f.assertCreatedSideEffects(t, "material", created.ID)
	_, err = service.Transition(ctx, material.TransitionRequest{ID: created.ID, Target: domain.StatusCompleted, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "skip review"})
	require.Error(t, err)

	dispatched, err := service.Transition(ctx, material.TransitionRequest{ID: created.ID, Target: domain.StatusDispatched, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "airspace clear"})
	require.NoError(t, err)
	active, err := service.Transition(ctx, material.TransitionRequest{ID: created.ID, Target: domain.StatusActive, ExpectedVersion: dispatched.Version, ActorID: f.actorID, Note: "reviewer opened material"})
	require.NoError(t, err)
	review, err := service.Transition(ctx, material.TransitionRequest{ID: created.ID, Target: domain.StatusAwaitingReview, ExpectedVersion: active.Version, ActorID: f.actorID, Note: "evidence uploaded"})
	require.NoError(t, err)
	completed, err := service.Transition(ctx, material.TransitionRequest{ID: created.ID, Target: domain.StatusCompleted, ExpectedVersion: review.Version, ActorID: f.actorID, Note: "evidence accepted"})
	require.NoError(t, err)
	require.Equal(t, domain.StatusCompleted, completed.Status)
}

func TestExchangeLifecycleAcrossTwoHubs(t *testing.T) {
	f := newBusinessFixture(t)
	ctx := context.Background()
	service := exchange.NewService(f.db.SQL, exchange.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	created, err := service.Create(ctx, exchange.CreateRequest{ProgramNo: "TRANSFER-001", OriginSchoolID: f.originSchoolID, HostSchoolID: f.targetSchoolID, ParticipantCount: 3, Itinerary: "Paris-Wenzhou-cultural-learning track", RequestedBy: f.actorID, StartsAt: f.due(), IdempotencyKey: "exchange-key"})
	require.NoError(t, err)
	f.assertCreatedSideEffects(t, "exchange", created.ID)
	reserved, err := service.Transition(ctx, exchange.TransitionRequest{ID: created.ID, Target: domain.StatusReserved, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "segments locked"})
	require.NoError(t, err)
	active, err := service.Transition(ctx, exchange.TransitionRequest{ID: created.ID, Target: domain.StatusActive, ExpectedVersion: reserved.Version, ActorID: f.actorID, Note: "first handoff"})
	require.NoError(t, err)
	completed, err := service.Transition(ctx, exchange.TransitionRequest{ID: created.ID, Target: domain.StatusCompleted, ExpectedVersion: active.Version, ActorID: f.actorID, Note: "host school accepted"})
	require.NoError(t, err)
	require.Equal(t, 4, completed.Version)
}

func TestPlacementBatchCanCancelBeforeExecution(t *testing.T) {
	f := newBusinessFixture(t)
	service := placement.NewService(f.db.SQL, placement.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	created, err := service.Create(context.Background(), placement.CreateRequest{BatchNo: "WAVE-001", SchoolID: f.originSchoolID, ClassCode: "CHUTE-A7", LearnerCount: 12000, LevelProfile: "beginner-family-heritage", RequestedBy: f.actorID, ClosesAt: f.due(), IdempotencyKey: "placement-key"})
	require.NoError(t, err)
	f.assertCreatedSideEffects(t, "placement", created.ID)
	canceled, err := service.Cancel(context.Background(), created.ID, created.Version, f.actorID, "inbound train delayed")
	require.NoError(t, err)
	require.Equal(t, domain.StatusCanceled, canceled.Status)
	require.True(t, canceled.IsTerminal())
	_, err = service.Cancel(context.Background(), canceled.ID, canceled.Version, f.actorID, "repeat")
	require.Error(t, err)
}

func TestCareCaseReviewAndClosure(t *testing.T) {
	f := newBusinessFixture(t)
	service := carecase.NewService(f.db.SQL, carecase.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	created, err := service.Create(context.Background(), carecase.CreateRequest{CaseNo: "INCIDENT-001", SchoolID: f.originSchoolID, CounselorID: f.actorID, RiskScore: 95, Concern: "classroom-behavior-support", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "carecase-key"})
	require.NoError(t, err)
	f.assertCreatedSideEffects(t, "carecase", created.ID)
	dispatched, err := service.Transition(context.Background(), carecase.TransitionRequest{ID: created.ID, Target: domain.StatusDispatched, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "field team assigned"})
	require.NoError(t, err)
	active, err := service.Transition(context.Background(), carecase.TransitionRequest{ID: created.ID, Target: domain.StatusActive, ExpectedVersion: dispatched.Version, ActorID: f.actorID, Note: "team on site"})
	require.NoError(t, err)
	review, err := service.Transition(context.Background(), carecase.TransitionRequest{ID: created.ID, Target: domain.StatusAwaitingReview, ExpectedVersion: active.Version, ActorID: f.actorID, Note: "track cleared"})
	require.NoError(t, err)
	closed, err := service.Transition(context.Background(), carecase.TransitionRequest{ID: created.ID, Target: domain.StatusCompleted, ExpectedVersion: review.Version, ActorID: f.actorID, Note: "auditor confirmed"})
	require.NoError(t, err)
	require.Equal(t, domain.StatusCompleted, closed.Status)
}

func TestTrainingFailureCanReturnToPlanning(t *testing.T) {
	f := newBusinessFixture(t)
	service := training.NewService(f.db.SQL, training.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	created, err := service.Create(context.Background(), training.CreateRequest{RecordNo: "MAINT-001", SchoolID: f.originSchoolID, ClassroomID: f.assetID, CreditMinutes: 90, Topic: "digital-teaching-certification-renewal", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "training-key"})
	require.NoError(t, err)
	f.assertCreatedSideEffects(t, "training", created.ID)
	reserved, err := service.Transition(context.Background(), training.TransitionRequest{ID: created.ID, Target: domain.StatusReserved, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "training bay reserved"})
	require.NoError(t, err)
	active, err := service.Transition(context.Background(), training.TransitionRequest{ID: created.ID, Target: domain.StatusActive, ExpectedVersion: reserved.Version, ActorID: f.actorID, Note: "material started"})
	require.NoError(t, err)
	failed, err := service.Transition(context.Background(), training.TransitionRequest{ID: created.ID, Target: domain.StatusFailed, ExpectedVersion: active.Version, ActorID: f.actorID, Note: "replacement unavailable"})
	require.NoError(t, err)
	replanned, err := service.Transition(context.Background(), training.TransitionRequest{ID: created.ID, Target: domain.StatusPlanned, ExpectedVersion: failed.Version, ActorID: f.actorID, Note: "part ordered"})
	require.NoError(t, err)
	require.Equal(t, domain.StatusPlanned, replanned.Status)
}

func TestListAndQueueExposePersistedBusinessState(t *testing.T) {
	f := newBusinessFixture(t)
	repo := enrollment.NewRepository(f.db.SQL)
	service := enrollment.NewService(f.db.SQL, repo, f.audit, f.idem, f.events, f.clock)
	for index := 0; index < 5; index++ {
		created, err := service.Create(context.Background(), enrollment.CreateRequest{ApplicationNo: "PAGE-" + time.Duration(index).String(), SchoolID: f.originSchoolID, SeatCount: index + 1, LearningTrack: "PAGE-ROUTE", RequestedBy: f.actorID, DueAt: f.due().Add(time.Duration(index) * time.Minute), IdempotencyKey: "page-key-" + time.Duration(index).String()})
		require.NoError(t, err)
		if index < 2 {
			_, err = service.Transition(context.Background(), enrollment.TransitionRequest{ID: created.ID, Target: domain.StatusDispatched, ExpectedVersion: created.Version, ActorID: f.actorID, Note: "dispatch"})
			require.NoError(t, err)
		}
	}
	items, total, err := service.List(context.Background(), domain.Page{Limit: 2, Offset: 0, Status: domain.StatusPlanned, Query: "PAGE"})
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, 3, total)
	queue, err := repo.Queue(context.Background())
	require.NoError(t, err)
	require.Len(t, queue, 2)
	counts := map[domain.Status]int{}
	for _, metric := range queue {
		counts[metric.Status] = metric.Count
	}
	require.Equal(t, 2, counts[domain.StatusDispatched])
	require.Equal(t, 3, counts[domain.StatusPlanned])
}

func TestCreateValidationRollsBackAllSideEffects(t *testing.T) {
	f := newBusinessFixture(t)
	service := enrollment.NewService(f.db.SQL, enrollment.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	_, err := service.Create(context.Background(), enrollment.CreateRequest{ApplicationNo: "INVALID", SchoolID: f.originSchoolID, SeatCount: 0, LearningTrack: "R", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "invalid-key"})
	require.Error(t, err)
	require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))

	var enrollments, audits, events, receipts int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM enrollments WHERE application_no='INVALID'`).Scan(&enrollments))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE object_type='enrollment'`).Scan(&audits))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_type='enrollment'`).Scan(&events))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM idempotency_records WHERE idempotency_key='invalid-key'`).Scan(&receipts))
	require.Zero(t, enrollments)
	require.Zero(t, audits)
	require.Zero(t, events)
	require.Zero(t, receipts)
}

func TestCreateHonorsCanceledContext(t *testing.T) {
	f := newBusinessFixture(t)
	service := enrollment.NewService(f.db.SQL, enrollment.NewRepository(f.db.SQL), f.audit, f.idem, f.events, f.clock)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.Create(ctx, enrollment.CreateRequest{ApplicationNo: "CANCELED", SchoolID: f.originSchoolID, SeatCount: 1, LearningTrack: "R", RequestedBy: f.actorID, DueAt: f.due(), IdempotencyKey: "canceled-key"})
	require.Error(t, err)
	require.ErrorIs(t, err, context.Canceled)
}
