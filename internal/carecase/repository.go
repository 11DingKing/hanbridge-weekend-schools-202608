package carecase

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

const columns = "id, case_no, school_id, counselor_id, risk_score, concern, status, version, requested_by, due_at, created_at, updated_at"

func (r *Repository) CreateTx(ctx context.Context, tx *sql.Tx, value *CareCase) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO care_cases(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.CaseNo, nullable(value.SchoolID), nullable(value.CounselorID), value.RiskScore, value.Concern, value.Status, value.Version,
		value.RequestedBy, stamp(value.DueAt), stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "traffic carecase already exists", err)
		}
		return fmt.Errorf("insert traffic carecase: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*CareCase, error) {
	return scanCareCase(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM care_cases WHERE id=?`, id))
}

func (r *Repository) GetByNumber(ctx context.Context, number string) (*CareCase, error) {
	return scanCareCase(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM care_cases WHERE case_no=?`, number))
}

func (r *Repository) List(ctx context.Context, page domain.Page) ([]CareCase, int, error) {
	page = page.Normalize()
	args := []any{}
	where := " WHERE 1=1"
	if page.Status != "" {
		where += " AND status=?"
		args = append(args, page.Status)
	}
	if page.Query != "" {
		where += " AND (case_no LIKE ? OR concern LIKE ?)"
		term := "%" + page.Query + "%"
		args = append(args, term, term)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM care_cases"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count traffic carecase: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM care_cases"+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list traffic carecase: %w", err)
	}
	defer rows.Close()
	values := make([]CareCase, 0, page.Limit)
	for rows.Next() {
		value, err := scanCareCase(rows)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate traffic carecase: %w", err)
	}
	return values, total, nil
}

func (r *Repository) TransitionTx(ctx context.Context, tx *sql.Tx, id string, from, to domain.Status, expectedVersion int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE care_cases SET status=?, version=version+1, updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, expectedVersion)
	if err != nil {
		return fmt.Errorf("transition traffic carecase: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("transition traffic carecase result: %w", err)
	}
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "traffic carecase state or version changed")
	}
	return nil
}

func (r *Repository) DeleteDraft(ctx context.Context, id string, expectedVersion int) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM care_cases WHERE id=? AND status=? AND version=?`, id, domain.StatusPlanned, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete traffic carecase: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "traffic carecase is no longer removable")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanCareCase(row scanner) (*CareCase, error) {
	var value CareCase
	var parent, resource sql.NullString
	var due, created, updated string
	err := row.Scan(&value.ID, &value.CaseNo, &parent, &resource, &value.RiskScore, &value.Concern, &value.Status, &value.Version, &value.RequestedBy, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "traffic carecase not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan traffic carecase: %w", err)
	}
	value.SchoolID = parent.String
	value.CounselorID = resource.String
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
