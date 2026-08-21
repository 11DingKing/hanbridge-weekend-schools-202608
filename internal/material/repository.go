package material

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

const columns = "id, material_no, school_id, classroom_id, priority, target_ref, status, version, requested_by, due_at, created_at, updated_at"

func (r *Repository) CreateTx(ctx context.Context, tx *sql.Tx, value *Material) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO materials(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.MaterialNo, nullable(value.SchoolID), nullable(value.ClassroomID), value.Priority, value.TargetRef, value.Status, value.Version,
		value.RequestedBy, stamp(value.DueAt), stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "AI-assisted teaching material already exists", err)
		}
		return fmt.Errorf("insert AI-assisted teaching material: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*Material, error) {
	return scanMaterial(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM materials WHERE id=?`, id))
}

func (r *Repository) GetByNumber(ctx context.Context, number string) (*Material, error) {
	return scanMaterial(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM materials WHERE material_no=?`, number))
}

func (r *Repository) List(ctx context.Context, page domain.Page) ([]Material, int, error) {
	page = page.Normalize()
	args := []any{}
	where := " WHERE 1=1"
	if page.Status != "" {
		where += " AND status=?"
		args = append(args, page.Status)
	}
	if page.Query != "" {
		where += " AND (material_no LIKE ? OR target_ref LIKE ?)"
		term := "%" + page.Query + "%"
		args = append(args, term, term)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM materials"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count AI-assisted teaching material: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM materials"+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list AI-assisted teaching material: %w", err)
	}
	defer rows.Close()
	values := make([]Material, 0, page.Limit)
	for rows.Next() {
		value, err := scanMaterial(rows)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate AI-assisted teaching material: %w", err)
	}
	return values, total, nil
}

func (r *Repository) TransitionTx(ctx context.Context, tx *sql.Tx, id string, from, to domain.Status, expectedVersion int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE materials SET status=?, version=version+1, updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, expectedVersion)
	if err != nil {
		return fmt.Errorf("transition AI-assisted teaching material: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("transition AI-assisted teaching material result: %w", err)
	}
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "AI-assisted teaching material state or version changed")
	}
	return nil
}

func (r *Repository) DeleteDraft(ctx context.Context, id string, expectedVersion int) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM materials WHERE id=? AND status=? AND version=?`, id, domain.StatusPlanned, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete AI-assisted teaching material: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "AI-assisted teaching material is no longer removable")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanMaterial(row scanner) (*Material, error) {
	var value Material
	var parent, resource sql.NullString
	var due, created, updated string
	err := row.Scan(&value.ID, &value.MaterialNo, &parent, &resource, &value.Priority, &value.TargetRef, &value.Status, &value.Version, &value.RequestedBy, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "AI-assisted teaching material not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan AI-assisted teaching material: %w", err)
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
