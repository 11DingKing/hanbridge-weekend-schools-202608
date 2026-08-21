package exchange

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

const columns = "id, program_no, origin_school_id, destination_school_id, participant_count, itinerary, status, version, requested_by, starts_at, created_at, updated_at"

func (r *Repository) CreateTx(ctx context.Context, tx *sql.Tx, value *Exchange) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO exchange_plans(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.ProgramNo, nullable(value.OriginSchoolID), nullable(value.HostSchoolID), value.ParticipantCount, value.Itinerary, value.Status, value.Version,
		value.RequestedBy, stamp(value.StartsAt), stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperr.Wrap(apperr.CodeConflict, "multimodal exchange already exists", err)
		}
		return fmt.Errorf("insert multimodal exchange: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*Exchange, error) {
	return scanExchange(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM exchange_plans WHERE id=?`, id))
}

func (r *Repository) GetByNumber(ctx context.Context, number string) (*Exchange, error) {
	return scanExchange(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM exchange_plans WHERE program_no=?`, number))
}

func (r *Repository) List(ctx context.Context, page domain.Page) ([]Exchange, int, error) {
	page = page.Normalize()
	args := []any{}
	where := " WHERE 1=1"
	if page.Status != "" {
		where += " AND status=?"
		args = append(args, page.Status)
	}
	if page.Query != "" {
		where += " AND (program_no LIKE ? OR itinerary LIKE ?)"
		term := "%" + page.Query + "%"
		args = append(args, term, term)
	}
	var total int
	if err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM exchange_plans"+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count multimodal exchange: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, "SELECT "+columns+" FROM exchange_plans"+where+" ORDER BY created_at DESC, id LIMIT ? OFFSET ?", append(args, page.Limit, page.Offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list multimodal exchange: %w", err)
	}
	defer rows.Close()
	values := make([]Exchange, 0, page.Limit)
	for rows.Next() {
		value, err := scanExchange(rows)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate multimodal exchange: %w", err)
	}
	return values, total, nil
}

func (r *Repository) TransitionTx(ctx context.Context, tx *sql.Tx, id string, from, to domain.Status, expectedVersion int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE exchange_plans SET status=?, version=version+1, updated_at=? WHERE id=? AND status=? AND version=?`, to, stamp(now), id, from, expectedVersion)
	if err != nil {
		return fmt.Errorf("transition multimodal exchange: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("transition multimodal exchange result: %w", err)
	}
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "multimodal exchange state or version changed")
	}
	return nil
}

func (r *Repository) DeleteDraft(ctx context.Context, id string, expectedVersion int) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM exchange_plans WHERE id=? AND status=? AND version=?`, id, domain.StatusPlanned, expectedVersion)
	if err != nil {
		return fmt.Errorf("delete multimodal exchange: %w", err)
	}
	affected, _ := result.RowsAffected()
	if affected != 1 {
		return apperr.New(apperr.CodeConflict, "multimodal exchange is no longer removable")
	}
	return nil
}

type scanner interface{ Scan(...any) error }

func scanExchange(row scanner) (*Exchange, error) {
	var value Exchange
	var parent, resource sql.NullString
	var due, created, updated string
	err := row.Scan(&value.ID, &value.ProgramNo, &parent, &resource, &value.ParticipantCount, &value.Itinerary, &value.Status, &value.Version, &value.RequestedBy, &due, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "multimodal exchange not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan multimodal exchange: %w", err)
	}
	value.OriginSchoolID = parent.String
	value.HostSchoolID = resource.String
	value.StartsAt = parseStamp(due)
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
