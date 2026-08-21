package booking

import (
	"context"
	"github.com/stretchr/testify/require"
	"hanbridge/internal/apperr"
	"hanbridge/internal/audit"
	"hanbridge/internal/auth"
	"hanbridge/internal/clock"
	"hanbridge/internal/outbox"
	"hanbridge/internal/platformdb"
	"hanbridge/internal/requestmeta"
	"path/filepath"
	"testing"
	"time"
)

type fixture struct {
	db      *platformdb.DB
	clock   *clock.Fake
	repo    *Repository
	service *Service
	actorID string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := requestmeta.WithRequestID(context.Background(), "booking-test")
	db, err := platformdb.Open(ctx, filepath.Join(t.TempDir(), "data"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	clk := clock.NewFake(time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC))
	require.NoError(t, auth.SeedUsers(ctx, db.SQL, clk.Now()))
	var actor string
	require.NoError(t, db.SQL.QueryRow(`SELECT id FROM users WHERE username='school_coordinator'`).Scan(&actor))
	repo := NewRepository(db.SQL)
	service := NewService(db.SQL, repo, audit.NewRepository(db.SQL), outbox.NewRepository(db.SQL), clk)
	return &fixture{db: db, clock: clk, repo: repo, service: service, actorID: actor}
}

func (f *fixture) request(resource, owner string, start, end time.Time) ReserveRequest {
	return ReserveRequest{ResourceType: "classroom", ResourceKey: resource, OwnerType: "enrollment", OwnerID: owner, StartsAt: start, EndsAt: end, ActorID: f.actorID}
}

func TestReservePersistsBookingAuditAndOutbox(t *testing.T) {
	f := newFixture(t)
	start := f.clock.Now().Add(time.Hour)
	value, err := f.service.Reserve(context.Background(), f.request("classroom-1", "enrollment-1", start, start.Add(2*time.Hour)))
	require.NoError(t, err)
	require.Equal(t, "active", value.Status)
	require.Equal(t, 1, value.Version)

	stored, err := f.service.Get(context.Background(), value.ID)
	require.NoError(t, err)
	require.Equal(t, *value, *stored)
	var audits, events int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action='booking.create' AND object_id='enrollment-1'`).Scan(&audits))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE topic='resource.reserved' AND aggregate_id='enrollment-1'`).Scan(&events))
	require.Equal(t, 1, audits)
	require.Equal(t, 1, events)
}

func TestReserveRejectsOverlappingWindows(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	_, err := f.service.Reserve(context.Background(), f.request("classroom-overlap", "enrollment-first", base, base.Add(2*time.Hour)))
	require.NoError(t, err)
	cases := []struct {
		name       string
		start, end time.Time
	}{
		{"inside", base.Add(30 * time.Minute), base.Add(time.Hour)},
		{"starts before", base.Add(-time.Hour), base.Add(time.Minute)},
		{"ends after", base.Add(90 * time.Minute), base.Add(3 * time.Hour)},
		{"covers", base.Add(-time.Hour), base.Add(3 * time.Hour)},
		{"exact", base, base.Add(2 * time.Hour)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := f.service.Reserve(context.Background(), f.request("classroom-overlap", "enrollment-"+tc.name, tc.start, tc.end))
			require.Error(t, err)
			require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
		})
	}
}

func TestReserveAllowsAdjacentWindows(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	first, err := f.service.Reserve(context.Background(), f.request("classroom-adjacent", "enrollment-first", base, base.Add(time.Hour)))
	require.NoError(t, err)
	second, err := f.service.Reserve(context.Background(), f.request("classroom-adjacent", "enrollment-second", base.Add(time.Hour), base.Add(2*time.Hour)))
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)
}

func TestReserveAllowsSameWindowForDifferentResources(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	first, err := f.service.Reserve(context.Background(), f.request("classroom-a", "enrollment-a", base, base.Add(time.Hour)))
	require.NoError(t, err)
	second, err := f.service.Reserve(context.Background(), f.request("classroom-b", "enrollment-b", base, base.Add(time.Hour)))
	require.NoError(t, err)
	require.NotEqual(t, first.ResourceKey, second.ResourceKey)
}

func TestReserveValidatesRequest(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	cases := []ReserveRequest{
		{ResourceKey: "v", OwnerType: "enrollment", OwnerID: "m", StartsAt: base, EndsAt: base.Add(time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", OwnerType: "enrollment", OwnerID: "m", StartsAt: base, EndsAt: base.Add(time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerID: "m", StartsAt: base, EndsAt: base.Add(time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerType: "enrollment", StartsAt: base, EndsAt: base.Add(time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerType: "enrollment", OwnerID: "m", StartsAt: base, EndsAt: base, ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerType: "enrollment", OwnerID: "m", StartsAt: base, EndsAt: base.Add(73 * time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerType: "enrollment", OwnerID: "m", StartsAt: base.Add(-2 * time.Hour), EndsAt: base.Add(-time.Hour), ActorID: f.actorID},
		{ResourceType: "classroom", ResourceKey: "v", OwnerType: "enrollment", OwnerID: "m", StartsAt: base, EndsAt: base.Add(time.Hour)},
	}
	for index, req := range cases {
		t.Run(time.Duration(index).String(), func(t *testing.T) {
			_, err := f.service.Reserve(context.Background(), req)
			require.Error(t, err)
			require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))
		})
	}
}

func TestReleaseChangesStateAndAllowsNewWindow(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	value, err := f.service.Reserve(context.Background(), f.request("classroom-release", "enrollment-first", base, base.Add(time.Hour)))
	require.NoError(t, err)
	released, err := f.service.Release(context.Background(), value.ID, value.Version, f.actorID, "enrollment canceled")
	require.NoError(t, err)
	require.Equal(t, "released", released.Status)
	require.Equal(t, 2, released.Version)

	replacement, err := f.service.Reserve(context.Background(), f.request("classroom-release", "enrollment-second", base, base.Add(time.Hour)))
	require.NoError(t, err)
	require.NotEqual(t, value.ID, replacement.ID)
}

func TestReleaseRejectsStaleVersionRepeatedReleaseAndMissingTopic(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	value, err := f.service.Reserve(context.Background(), f.request("classroom-stale", "enrollment-stale", base, base.Add(time.Hour)))
	require.NoError(t, err)

	_, err = f.service.Release(context.Background(), value.ID, value.Version, f.actorID, "")
	require.Error(t, err)
	require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))
	_, err = f.service.Release(context.Background(), value.ID, 99, f.actorID, "wrong version")
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
	_, err = f.service.Release(context.Background(), value.ID, value.Version, f.actorID, "valid release")
	require.NoError(t, err)
	_, err = f.service.Release(context.Background(), value.ID, value.Version+1, f.actorID, "repeat")
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
}

func TestListWindowReturnsOverlapsIncludingReleasedHistory(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	first, err := f.service.Reserve(context.Background(), f.request("classroom-list", "enrollment-one", base, base.Add(time.Hour)))
	require.NoError(t, err)
	_, err = f.service.Release(context.Background(), first.ID, first.Version, f.actorID, "done")
	require.NoError(t, err)
	_, err = f.service.Reserve(context.Background(), f.request("classroom-list", "enrollment-two", base.Add(time.Hour), base.Add(2*time.Hour)))
	require.NoError(t, err)

	values, err := f.service.ListWindow(context.Background(), WindowQuery{ResourceType: "classroom", ResourceKey: "classroom-list", StartsAt: base.Add(-time.Minute), EndsAt: base.Add(2*time.Hour + time.Minute), Limit: 10})
	require.NoError(t, err)
	require.Len(t, values, 2)
	require.Equal(t, "released", values[0].Status)
	require.Equal(t, "active", values[1].Status)
}

func TestActiveForOwnerExcludesReleasedBookings(t *testing.T) {
	f := newFixture(t)
	base := f.clock.Now().Add(time.Hour)
	first, err := f.service.Reserve(context.Background(), f.request("classroom-owner-a", "enrollment-owner", base, base.Add(time.Hour)))
	require.NoError(t, err)
	_, err = f.service.Reserve(context.Background(), f.request("classroom-owner-b", "enrollment-owner", base, base.Add(time.Hour)))
	require.NoError(t, err)
	_, err = f.service.Release(context.Background(), first.ID, first.Version, f.actorID, "release one")
	require.NoError(t, err)

	values, err := f.service.ActiveForOwner(context.Background(), "enrollment", "enrollment-owner")
	require.NoError(t, err)
	require.Len(t, values, 1)
	require.Equal(t, "classroom-owner-b", values[0].ResourceKey)
}

func TestExpireMarksEndedBookings(t *testing.T) {
	f := newFixture(t)
	start := f.clock.Now().Add(time.Minute)
	value, err := f.service.Reserve(context.Background(), f.request("classroom-expire", "enrollment-expire", start, start.Add(time.Hour)))
	require.NoError(t, err)
	f.clock.Advance(2 * time.Hour)

	expired, err := f.repo.Expire(context.Background(), f.clock.Now(), 10)
	require.NoError(t, err)
	require.Len(t, expired, 1)
	require.Equal(t, value.ID, expired[0].ID)
	stored, err := f.repo.Get(context.Background(), value.ID)
	require.NoError(t, err)
	require.Equal(t, "expired", stored.Status)
	require.Equal(t, 2, stored.Version)
}

func TestExpireHonorsLimitAndIsIdempotent(t *testing.T) {
	f := newFixture(t)
	start := f.clock.Now().Add(time.Minute)
	for index := 0; index < 3; index++ {
		_, err := f.service.Reserve(context.Background(), f.request("classroom-expire-"+time.Duration(index).String(), "enrollment-expire-"+time.Duration(index).String(), start, start.Add(time.Hour)))
		require.NoError(t, err)
	}
	f.clock.Advance(2 * time.Hour)
	first, err := f.repo.Expire(context.Background(), f.clock.Now(), 2)
	require.NoError(t, err)
	require.Len(t, first, 2)
	second, err := f.repo.Expire(context.Background(), f.clock.Now(), 2)
	require.NoError(t, err)
	require.Len(t, second, 1)
	third, err := f.repo.Expire(context.Background(), f.clock.Now(), 2)
	require.NoError(t, err)
	require.Empty(t, third)
}

func TestOverlapsUsesHalfOpenWindows(t *testing.T) {
	base := time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC)
	require.True(t, Overlaps(base, base.Add(time.Hour), base.Add(30*time.Minute), base.Add(2*time.Hour)))
	require.False(t, Overlaps(base, base.Add(time.Hour), base.Add(time.Hour), base.Add(2*time.Hour)))
	require.False(t, Overlaps(base.Add(time.Hour), base.Add(2*time.Hour), base, base.Add(time.Hour)))
}

func TestReserveHonorsCanceledContextWithoutSideEffects(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	base := f.clock.Now().Add(time.Hour)
	_, err := f.service.Reserve(ctx, f.request("classroom-canceled", "enrollment-canceled", base, base.Add(time.Hour)))
	require.Error(t, err)
	var count int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM activity_bookings WHERE resource_key='classroom-canceled'`).Scan(&count))
	require.Zero(t, count)
}
