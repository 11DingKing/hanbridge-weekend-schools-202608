package school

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
	"time"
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

func (s *Service) CreateSchool(ctx context.Context, req CreateSchoolRequest) (*School, error) {
	if err := req.Validate(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid school", err)
	}
	now := s.clock.Now()
	school := &School{ID: uuid.NewString(), Code: req.Code, Name: req.Name, Kind: req.Kind, Status: "active", Capacity: req.Capacity, Version: 1, CreatedAt: now, UpdatedAt: now}
	err := platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.InsertSchoolTx(ctx, tx, *school); err != nil {
			return err
		}
		payload, err := json.Marshal(school)
		if err != nil {
			return fmt.Errorf("encode school event: %w", err)
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.ActorID, Action: "school.create", ObjectType: "school", ObjectID: school.ID, Outcome: "active", Detail: school.Code, CreatedAt: now}); err != nil {
			return err
		}
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "school.created", AggregateType: "school", AggregateID: school.ID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return school, nil
}

func (s *Service) CreateClassroom(ctx context.Context, req CreateClassroomRequest) (*Classroom, error) {
	if err := req.Validate(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid classroom", err)
	}
	school, err := s.repo.GetSchool(ctx, req.SchoolID)
	if err != nil {
		return nil, err
	}
	if !schoolAcceptsNewClassrooms(school.Status) {
		return nil, apperr.New(apperr.CodeConflict, "classroom cannot be assigned to an inactive school")
	}
	now := s.clock.Now()
	classroom := &Classroom{ID: uuid.NewString(), RoomCode: req.RoomCode, Kind: req.Kind, SchoolID: req.SchoolID, Status: "available", Capabilities: append([]string(nil), req.Capabilities...), Version: 1, CreatedAt: now, UpdatedAt: now}
	err = platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.InsertClassroomTx(ctx, tx, *classroom); err != nil {
			return err
		}
		payload, err := json.Marshal(classroom)
		if err != nil {
			return fmt.Errorf("encode classroom event: %w", err)
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: req.ActorID, Action: "school.classroom.create", ObjectType: "classroom", ObjectID: classroom.ID, Outcome: "available", Detail: classroom.RoomCode, CreatedAt: now}); err != nil {
			return err
		}
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "school.classroom.created", AggregateType: "classroom", AggregateID: classroom.ID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return classroom, nil
}

func (s *Service) ChangeClassroomState(ctx context.Context, id, target string, version int, actor, topic string) (*Classroom, error) {
	if topic == "" {
		return nil, apperr.New(apperr.CodeInvalid, "state change topic is required")
	}
	classroom, err := s.repo.GetClassroom(ctx, id)
	if err != nil {
		return nil, err
	}
	if !allowedClassroomTransition(classroom.Status, target) {
		return nil, apperr.New(apperr.CodeConflict, "classroom state transition is not allowed")
	}
	now := s.clock.Now()
	err = platformdb.WithTx(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.repo.UpdateClassroomStateTx(ctx, tx, classroom.ID, classroom.Status, target, version, now); err != nil {
			return err
		}
		if err := s.audit.AppendTx(ctx, tx, audit.Event{ActorID: actor, Action: "school.classroom.state", ObjectType: "classroom", ObjectID: classroom.ID, Outcome: target, Detail: topic, CreatedAt: now}); err != nil {
			return err
		}
		payload, _ := json.Marshal(map[string]any{"from": classroom.Status, "to": target, "version": version + 1})
		return s.outbox.AppendTx(ctx, tx, outbox.Event{Topic: "school.classroom.state.changed", AggregateType: "classroom", AggregateID: classroom.ID, Payload: string(payload), CreatedAt: now})
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetClassroom(ctx, classroom.ID)
}

func allowedClassroomTransition(from, to string) bool {
	allowed := map[string]map[string]bool{
		"available": {"reserved": true, "training": true, "retired": true},
		"reserved":  {"active": true, "available": true, "training": true},
		"active":    {"available": true, "training": true},
		"training":  {"available": true, "retired": true},
	}
	return allowed[from][to]
}

func (s *Service) GetSchool(ctx context.Context, id string) (*School, error) {
	return s.repo.GetSchool(ctx, id)
}
func (s *Service) GetClassroom(ctx context.Context, id string) (*Classroom, error) {
	return s.repo.GetClassroom(ctx, id)
}
func (s *Service) ListClassrooms(ctx context.Context, filter ClassroomFilter) ([]Classroom, int, error) {
	return s.repo.ListClassrooms(ctx, filter)
}

func Seed(ctx context.Context, db *sql.DB, now time.Time) error {
	stamp := platformdb.Timestamp(now)
	schools := []struct {
		id, code, name, kind string
		capacity             int
	}{
		{"school-paris-weekend", "PAR-WKD", "巴黎周末华文学校", string(SchoolWeekend), 240},
		{"school-hamburg-community", "HAM-COM", "汉堡易北中文学校", string(SchoolCommunity), 360},
		{"school-seville-university", "SVQ-UNI", "塞维利亚大学中文项目", string(SchoolUniversity), 180},
		{"school-seville-town", "SVQ-TWN", "塞维利亚小镇华文班", string(SchoolTownClass), 120},
	}
	for _, school := range schools {
		if _, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO schools(id,code,name,kind,status,capacity,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`, school.id, school.code, school.name, school.kind, "active", school.capacity, 1, stamp, stamp); err != nil {
			return fmt.Errorf("seed school %s: %w", school.code, err)
		}
	}
	return nil
}
