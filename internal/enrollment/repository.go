package enrollment

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hanbridge/internal/apperr"
	"hanbridge/internal/domain"
	"hanbridge/internal/platformdb"
	"strings"
	"time"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const columns = "id, application_no, school_id, classroom_id, seat_count, learning_track, status, version, requested_by, due_at, created_at, updated_at"

func (r *Repository) CreateTx(ctx context.Context, tx *sql.Tx, value *Enrollment) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO enrollments(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.ApplicationNo, nullable(value.SchoolID), nullable(value.ClassroomID), value.SeatCount, value.LearningTrack, value.Status, value.Version,
		value.RequestedBy, stamp(value.DueAt), stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "enrollment application already exists", err)
		}
		return fmt.Errorf("insert enrollment application: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*Enrollment, error) {
	return scanEnrollment(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM enrollments WHERE id=?`, id))
}

func (r *Repository) GetByNumber(ctx context.Context, number string) (*Enrollment, error) {
	return scanEnrollment(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM enrollments WHERE application_no=?`, number))
}

func (r *Repository) List(ctx context.Context, page domain.Page) ([]Enrollment, int, error) {
	page = page.Normalize()
	args := []any{}
	where := " WHERE 1=1"
	if page.Status != "" {
		where += " AND status=?"
		args = append(args, page.Status)
	}
	if page.Query != "" {
		where += " AND (application_no LIKE ? OR learning_track LIKE ?)"
		term := "%" + page.Query + "%"
		args = append(args, term, term)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM enrollments"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count enrollment application: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM enrollments"+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list enrollment application: %w", err)
	}
	defer rows.Close()
	values := make([]Enrollment, 0, page.Limit)
	for rows.Next() {
		value, err := scanEnrollment(rows)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate enrollment application: %w", err)
	}
	return values, total, nil
}

func (r *Repository) TransitionTx(ctx context.Context, tx *sql.Tx, id string, from, to domain.Status, expectedVersion int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE enrollments SET status=?, version=version+1, updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, expectedVersion)
	if err != nil {
		return fmt.Errorf("transition enrollment application: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("transition enrollment application result: %w", err)
	}
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "enrollment application state or version changed")
	}
	return nil
}

func (r *Repository) DeleteDraft(ctx context.Context, id string, expectedVersion int) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM enrollments WHERE id=? AND status=? AND version=?`, id, domain.StatusPlanned, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete enrollment application: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "enrollment application is no longer removable")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanEnrollment(row scanner) (*Enrollment, error) {
	var value Enrollment
	var parent, resource sql.NullString
	var due, created, updated string
	err := row.Scan(&value.ID, &value.ApplicationNo, &parent, &resource, &value.SeatCount, &value.LearningTrack, &value.Status, &value.Version, &value.RequestedBy, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "enrollment application not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan enrollment application: %w", err)
	}
	value.SchoolID = parent.String
	value.ClassroomID = resource.String
	value.DueAt = parseStamp(due)
	value.CreatedAt = parseStamp(created)
	value.UpdatedAt = parseStamp(updated)
	return &value, nil
}
func stamp(value time.Time) string { return platformdb.Timestamp(value) }
func parseStamp(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}
func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

var _ platformdb.Executor = (*sql.DB)(nil)
