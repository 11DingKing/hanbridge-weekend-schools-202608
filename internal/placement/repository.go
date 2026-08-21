package placement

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

const columns = "id, batch_no, school_id, class_code, learner_count, level_profile, status, version, requested_by, closes_at, created_at, updated_at"

func (r *Repository) CreateTx(ctx context.Context, tx *sql.Tx, value *Batch) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO placement_batches(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.BatchNo, nullable(value.SchoolID), nullable(value.ClassCode), value.LearnerCount, value.LevelProfile, value.Status, value.Version,
		value.RequestedBy, stamp(value.ClosesAt), stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "placement batch already exists", err)
		}
		return fmt.Errorf("insert placement batch: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*Batch, error) {
	return scanBatch(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM placement_batches WHERE id=?`, id))
}

func (r *Repository) GetByNumber(ctx context.Context, number string) (*Batch, error) {
	return scanBatch(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM placement_batches WHERE batch_no=?`, number))
}

func (r *Repository) List(ctx context.Context, page domain.Page) ([]Batch, int, error) {
	page = page.Normalize()
	args := []any{}
	where := " WHERE 1=1"
	if page.Status != "" {
		where += " AND status=?"
		args = append(args, page.Status)
	}
	if page.Query != "" {
		where += " AND (batch_no LIKE ? OR level_profile LIKE ?)"
		term := "%" + page.Query + "%"
		args = append(args, term, term)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM placement_batches"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count placement batch: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM placement_batches"+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list placement batch: %w", err)
	}
	defer rows.Close()
	values := make([]Batch, 0, page.Limit)
	for rows.Next() {
		value, err := scanBatch(rows)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate placement batch: %w", err)
	}
	return values, total, nil
}

func (r *Repository) TransitionTx(ctx context.Context, tx *sql.Tx, id string, from, to domain.Status, expectedVersion int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE placement_batches SET status=?, version=version+1, updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, expectedVersion)
	if err != nil {
		return fmt.Errorf("transition placement batch: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("transition placement batch result: %w", err)
	}
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "placement batch state or version changed")
	}
	return nil
}

func (r *Repository) DeleteDraft(ctx context.Context, id string, expectedVersion int) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM placement_batches WHERE id=? AND status=? AND version=?`, id, domain.StatusPlanned, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete placement batch: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "placement batch is no longer removable")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanBatch(row scanner) (*Batch, error) {
	var value Batch
	var parent, resource sql.NullString
	var due, created, updated string
	err := row.Scan(&value.ID, &value.BatchNo, &parent, &resource, &value.LearnerCount, &value.LevelProfile, &value.Status, &value.Version, &value.RequestedBy, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "placement batch not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan placement batch: %w", err)
	}
	value.SchoolID = parent.String
	value.ClassCode = resource.String
	value.ClosesAt = parseStamp(due)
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
