package school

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
	ctx := requestmeta.WithRequestID(context.Background(), "school-test-request")
	db, err := platformdb.Open(ctx, filepath.Join(t.TempDir(), "data"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	clk := clock.NewFake(time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC))
	require.NoError(t, auth.SeedUsers(ctx, db.SQL, clk.Now()))
	var actorID string
	require.NoError(t, db.SQL.QueryRow(`SELECT id FROM users WHERE username='platform_admin'`).Scan(&actorID))
	repo := NewRepository(db.SQL)
	service := NewService(db.SQL, repo, audit.NewRepository(db.SQL), outbox.NewRepository(db.SQL), clk)
	return &fixture{db: db, clock: clk, repo: repo, service: service, actorID: actorID}
}

func (f *fixture) createHub(t *testing.T, code string, kind SchoolKind) *School {
	t.Helper()
	school, err := f.service.CreateSchool(context.Background(), CreateSchoolRequest{Code: code, Name: code + " learning school", Kind: kind, Capacity: 100, ActorID: f.actorID})
	require.NoError(t, err)
	return school
}

func TestCreateSchoolPersistsAuditAndOutboxAtomically(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "CITY-01", SchoolWeekend)
	require.NotEmpty(t, school.ID)
	require.Equal(t, "active", school.Status)
	require.Equal(t, 1, school.Version)

	stored, err := f.repo.GetSchool(context.Background(), school.ID)
	require.NoError(t, err)
	require.Equal(t, *school, *stored)

	var audits, events int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE object_type='school' AND object_id=?`, school.ID).Scan(&audits))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_type='school' AND aggregate_id=?`, school.ID).Scan(&events))
	require.Equal(t, 1, audits)
	require.Equal(t, 1, events)
}

func TestCreateSchoolValidatesBusinessFields(t *testing.T) {
	f := newFixture(t)
	cases := []CreateSchoolRequest{
		{Name: "Missing Code", Kind: SchoolWeekend, Capacity: 10, ActorID: f.actorID},
		{Code: "NO-NAME", Kind: SchoolWeekend, Capacity: 10, ActorID: f.actorID},
		{Code: "BAD-KIND", Name: "Bad", Kind: "sea", Capacity: 10, ActorID: f.actorID},
		{Code: "ZERO", Name: "Zero", Kind: SchoolWeekend, Capacity: 0, ActorID: f.actorID},
		{Code: "NO-ACTOR", Name: "No Actor", Kind: SchoolWeekend, Capacity: 10},
	}
	for index, req := range cases {
		t.Run(time.Duration(index).String(), func(t *testing.T) {
			_, err := f.service.CreateSchool(context.Background(), req)
			require.Error(t, err)
			require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))
		})
	}
}

func TestDuplicateHubCodeReturnsConflictAndRollsBackSideEffects(t *testing.T) {
	f := newFixture(t)
	f.createHub(t, "DUP-HUB", SchoolWeekend)
	_, err := f.service.CreateSchool(context.Background(), CreateSchoolRequest{Code: "DUP-HUB", Name: "Other", Kind: SchoolUniversity, Capacity: 20, ActorID: f.actorID})
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))

	var schools, audits, events int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM schools WHERE code='DUP-HUB'`).Scan(&schools))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE object_type='school'`).Scan(&audits))
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM outbox_events WHERE aggregate_type='school'`).Scan(&events))
	require.Equal(t, 1, schools)
	require.Equal(t, 1, audits)
	require.Equal(t, 1, events)
}

func TestCreateClassroomPersistsCapabilitiesWithoutAliasing(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "ASSET-HUB", SchoolLanguageCenter)
	capabilities := []string{"thermal-camera", "radar-fusion"}
	classroom, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "DRONE-001", Kind: ClassroomLiteracy, SchoolID: school.ID, Capabilities: capabilities, ActorID: f.actorID})
	require.NoError(t, err)
	capabilities[0] = "mutated"

	stored, err := f.repo.GetClassroom(context.Background(), classroom.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"thermal-camera", "radar-fusion"}, stored.Capabilities)
	require.Equal(t, "available", stored.Status)
}

func TestCreateClassroomRejectsUnknownOrInactiveHub(t *testing.T) {
	f := newFixture(t)
	_, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "V-UNKNOWN", Kind: ClassroomEarlyYears, SchoolID: "missing", ActorID: f.actorID})
	require.Error(t, err)
	require.Equal(t, apperr.CodeNotFound, apperr.CodeOf(err))

	school := f.createHub(t, "INACTIVE", SchoolWeekend)
	_, err = f.db.SQL.Exec(`UPDATE schools SET status='closed' WHERE id=?`, school.ID)
	require.NoError(t, err)
	_, err = f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "V-CLOSED", Kind: ClassroomEarlyYears, SchoolID: school.ID, ActorID: f.actorID})
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
}

func TestCreateClassroomValidation(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "VALIDATE", SchoolTownClass)
	cases := []CreateClassroomRequest{
		{Kind: ClassroomHSK, SchoolID: school.ID, ActorID: f.actorID},
		{RoomCode: "A", Kind: "unknown", SchoolID: school.ID, ActorID: f.actorID},
		{RoomCode: "B", Kind: ClassroomHSK, SchoolID: school.ID, ActorID: f.actorID, Capabilities: []string{"scan", "scan"}},
		{RoomCode: "C", Kind: ClassroomHSK, SchoolID: school.ID, ActorID: f.actorID, Capabilities: []string{""}},
		{RoomCode: "D", Kind: ClassroomHSK, SchoolID: school.ID},
	}
	for _, req := range cases {
		_, err := f.service.CreateClassroom(context.Background(), req)
		require.Error(t, err)
		require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))
	}
}

func TestAssetStateLifecycle(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "LIFECYCLE", SchoolWeekend)
	classroom, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "VEHICLE-LIFE", Kind: ClassroomEarlyYears, SchoolID: school.ID, ActorID: f.actorID})
	require.NoError(t, err)

	classroom, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "reserved", classroom.Version, f.actorID, "assigned to enrollment")
	require.NoError(t, err)
	require.Equal(t, "reserved", classroom.Status)
	require.Equal(t, 2, classroom.Version)

	classroom, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "active", classroom.Version, f.actorID, "enrollment dispatched")
	require.NoError(t, err)
	classroom, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "training", classroom.Version, f.actorID, "post-learning track material")
	require.NoError(t, err)
	classroom, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "available", classroom.Version, f.actorID, "material passed")
	require.NoError(t, err)
	require.Equal(t, "available", classroom.Status)
	require.Equal(t, 5, classroom.Version)
}

func TestAssetStateRejectsStaleVersionAndInvalidTransition(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "STATE-CONFLICT", SchoolUniversity)
	classroom, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "SENSOR-1", Kind: ClassroomHybrid, SchoolID: school.ID, ActorID: f.actorID})
	require.NoError(t, err)

	_, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "active", classroom.Version, f.actorID, "skip booking")
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))

	updated, err := f.service.ChangeClassroomState(context.Background(), classroom.ID, "reserved", classroom.Version, f.actorID, "reserve")
	require.NoError(t, err)
	_, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "available", classroom.Version, f.actorID, "stale release")
	require.Error(t, err)
	require.Equal(t, apperr.CodeConflict, apperr.CodeOf(err))
	require.Equal(t, 2, updated.Version)
}

func TestAssetStateRequiresTopic(t *testing.T) {
	f := newFixture(t)
	school := f.createHub(t, "REASON", SchoolCommunity)
	classroom, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "CRANE-1", Kind: ClassroomAdult, SchoolID: school.ID, ActorID: f.actorID})
	require.NoError(t, err)
	_, err = f.service.ChangeClassroomState(context.Background(), classroom.ID, "training", classroom.Version, f.actorID, "")
	require.Error(t, err)
	require.Equal(t, apperr.CodeInvalid, apperr.CodeOf(err))
}

func TestListClassroomsFiltersAndPaginates(t *testing.T) {
	f := newFixture(t)
	road := f.createHub(t, "LIST-ROAD", SchoolWeekend)
	air := f.createHub(t, "LIST-AIR", SchoolLanguageCenter)
	for index := 0; index < 5; index++ {
		school := road
		kind := ClassroomEarlyYears
		if index >= 3 {
			school = air
			kind = ClassroomLiteracy
		}
		_, err := f.service.CreateClassroom(context.Background(), CreateClassroomRequest{RoomCode: "LIST-" + time.Duration(index).String(), Kind: kind, SchoolID: school.ID, ActorID: f.actorID})
		require.NoError(t, err)
	}

	classrooms, total, err := f.service.ListClassrooms(context.Background(), ClassroomFilter{SchoolID: road.ID, Limit: 2, Page: 1})
	require.NoError(t, err)
	require.Len(t, classrooms, 2)
	require.Equal(t, 3, total)
	classrooms, total, err = f.service.ListClassrooms(context.Background(), ClassroomFilter{Kind: ClassroomLiteracy, Limit: 10})
	require.NoError(t, err)
	require.Len(t, classrooms, 2)
	require.Equal(t, 2, total)
}

func TestSeedCreatesReferenceHubsOnce(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, Seed(context.Background(), f.db.SQL, f.clock.Now()))
	require.NoError(t, Seed(context.Background(), f.db.SQL, f.clock.Now()))
	var count int
	require.NoError(t, f.db.SQL.QueryRow(`SELECT COUNT(*) FROM schools WHERE code IN ('PAR-WKD','HAM-COM','SVQ-UNI','SVQ-TWN')`).Scan(&count))
	require.Equal(t, 4, count)
}

func TestCreateHonorsCanceledContext(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := f.service.CreateSchool(ctx, CreateSchoolRequest{Code: "CANCELED", Name: "Canceled", Kind: SchoolWeekend, Capacity: 10, ActorID: f.actorID})
	require.Error(t, err)
}
