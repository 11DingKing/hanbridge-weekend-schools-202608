package school

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hanbridge/internal/apperr"
	"hanbridge/internal/platformdb"
	"strings"
	"time"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) InsertSchoolTx(ctx context.Context, tx *sql.Tx, school School) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO schools(id,code,name,kind,status,capacity,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		school.ID, school.Code, school.Name, school.Kind, school.Status, school.Capacity, school.Version, stamp(school.CreatedAt), stamp(school.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "school code already exists", err)
		}
		return fmt.Errorf("insert school: %w", err)
	}
	return nil
}

func (r *Repository) InsertClassroomTx(ctx context.Context, tx *sql.Tx, classroom Classroom) error {
	capabilities, err := json.Marshal(classroom.Capabilities)
	if err != nil {
		return fmt.Errorf("encode classroom capabilities: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO classrooms(id,room_code,kind,school_id,status,capabilities,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		classroom.ID, classroom.RoomCode, classroom.Kind, classroom.SchoolID, classroom.Status, string(capabilities), classroom.Version, stamp(classroom.CreatedAt), stamp(classroom.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "classroom number already exists", err)
		}
		return fmt.Errorf("insert classroom: %w", err)
	}
	return nil
}

func (r *Repository) GetSchool(ctx context.Context, id string) (*School, error) {
	var school School
	var created, updated string
	err := r.db.QueryRowContext(ctx, `SELECT id,code,name,kind,status,capacity,version,created_at,updated_at FROM schools WHERE id=?`, id).
		Scan(&school.ID, &school.Code, &school.Name, &school.Kind, &school.Status, &school.Capacity, &school.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "school not found")
	}
	if err != nil {
		return nil, fmt.Errorf("get school: %w", err)
	}
	school.CreatedAt = parseStamp(created)
	school.UpdatedAt = parseStamp(updated)
	return &school, nil
}

func (r *Repository) GetClassroom(ctx context.Context, id string) (*Classroom, error) {
	return scanClassroom(r.db.QueryRowContext(ctx, `SELECT id,room_code,kind,school_id,status,capabilities,version,created_at,updated_at FROM classrooms WHERE id=?`, id))
}

func (r *Repository) ListClassrooms(ctx context.Context, filter ClassroomFilter) ([]Classroom, int, error) {
	filter = filter.Normalize()
	where := " WHERE 1=1"
	args := []any{}
	if filter.SchoolID != "" {
		where += " AND school_id=?"
		args = append(args, filter.SchoolID)
	}
	if filter.Kind != "" {
		where += " AND kind=?"
		args = append(args, filter.Kind)
	}
	if filter.State != "" {
		where += " AND status=?"
		args = append(args, filter.State)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM classrooms"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count classrooms: %w", err)
	}
	offset := (filter.Page - 1) * filter.Limit
	rows, err := r.db.QueryContext(ctx, "SELECT id,room_code,kind,school_id,status,capabilities,version,created_at,updated_at FROM classrooms"+where+" ORDER BY room_code LIMIT ? OFFSET ?", append(args, filter.Limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list classrooms: %w", err)
	}
	defer rows.Close()
	classrooms := make([]Classroom, 0, filter.Limit)
	for rows.Next() {
		classroom, err := scanClassroom(rows)
		if err != nil {
			return nil, 0, err
		}
		classrooms = append(classrooms, *classroom)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate classrooms: %w", err)
	}
	return classrooms, total, nil
}

func (r *Repository) UpdateClassroomStateTx(ctx context.Context, tx *sql.Tx, id, from, to string, version int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE classrooms SET status=?,version=version+1,updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, version)
	if err != nil {
		return fmt.Errorf("update classroom state: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read classroom update result: %w", err)
	}
	if changed != 1 {
		return apperr.New(apperr.CodeConflict, "classroom state or version changed")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanClassroom(row scanner) (*Classroom, error) {
	var classroom Classroom
	var capabilities, created, updated string
	err := row.Scan(&classroom.ID, &classroom.RoomCode, &classroom.Kind, &classroom.SchoolID, &classroom.Status, &capabilities, &classroom.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "classroom not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan classroom: %w", err)
	}
	if err := json.Unmarshal([]byte(capabilities), &classroom.Capabilities); err != nil {
		return nil, fmt.Errorf("decode classroom capabilities: %w", err)
	}
	classroom.CreatedAt = parseStamp(created)
	classroom.UpdatedAt = parseStamp(updated)
	return &classroom, nil
}

func stamp(value time.Time) string { return platformdb.Timestamp(value) }
func parseStamp(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}
