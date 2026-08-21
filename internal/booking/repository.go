package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"hanbridge/internal/apperr"
	"hanbridge/internal/platformdb"
	"time"
)

type Repository struct{ db *sql.DB }

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

const columns = "id,resource_type,resource_key,owner_type,owner_id,starts_at,ends_at,status,version,created_at,updated_at"

func (r *Repository) ConflictsTx(ctx context.Context, tx *sql.Tx, req ReserveRequest) ([]Booking, error) {
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM activity_bookings
		WHERE resource_type=? AND resource_key=? AND status='active' AND starts_at<? AND ends_at>?
		ORDER BY starts_at,id`, req.ResourceType, req.ResourceKey, stamp(req.EndsAt), stamp(req.StartsAt))
	if err != nil {
		return nil, fmt.Errorf("query booking conflicts: %w", err)
	}
	defer rows.Close()
	conflicts := []Booking{}
	for rows.Next() {
		value, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		conflicts = append(conflicts, *value)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate booking conflicts: %w", err)
	}
	return conflicts, nil
}

func (r *Repository) InsertTx(ctx context.Context, tx *sql.Tx, value Booking) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO activity_bookings(`+columns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		value.ID, value.ResourceType, value.ResourceKey, value.OwnerType, value.OwnerID, stamp(value.StartsAt), stamp(value.EndsAt), value.Status, value.Version, stamp(value.CreatedAt), stamp(value.UpdatedAt))
	if err != nil {
		return fmt.Errorf("insert resource booking: %w", err)
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id string) (*Booking, error) {
	value, err := scanBooking(r.db.QueryRowContext(ctx, `SELECT `+columns+` FROM activity_bookings WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	return value, nil
}

func (r *Repository) ActiveForOwner(ctx context.Context, ownerType, ownerID string) ([]Booking, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+columns+` FROM activity_bookings WHERE owner_type=? AND owner_id=? AND status='active' ORDER BY starts_at`, ownerType, ownerID)
	if err != nil {
		return nil, fmt.Errorf("query owner bookings: %w", err)
	}
	defer rows.Close()
	values := []Booking{}
	for rows.Next() {
		value, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, *value)
	}
	return values, rows.Err()
}

func (r *Repository) ListWindow(ctx context.Context, query WindowQuery) ([]Booking, error) {
	if err := query.Validate(); err != nil {
		return nil, apperr.Wrap(apperr.CodeInvalid, "invalid booking window", err)
	}
	if query.Limit < 1 || query.Limit > 500 {
		query.Limit = 100
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+columns+` FROM activity_bookings
		WHERE resource_type=? AND resource_key=? AND starts_at<? AND ends_at>?
		ORDER BY starts_at,id LIMIT ?`, query.ResourceType, query.ResourceKey, stamp(query.EndsAt), stamp(query.StartsAt), query.Limit)
	if err != nil {
		return nil, fmt.Errorf("list booking window: %w", err)
	}
	defer rows.Close()
	values := []Booking{}
	for rows.Next() {
		value, err := scanBooking(rows)
		if err != nil {
			return nil, err
		}
		values = append(values, *value)
	}
	return values, rows.Err()
}

func (r *Repository) ReleaseTx(ctx context.Context, tx *sql.Tx, id string, version int, now time.Time) error {
	result, err := tx.ExecContext(ctx, `UPDATE activity_bookings SET status='released',version=version+1,updated_at=? WHERE id=? AND status='active' AND version=?`, stamp(now), id, version)
	if err != nil {
		return fmt.Errorf("release booking: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read release result: %w", err)
	}
	if changed != 1 {
		return apperr.New(apperr.CodeConflict, "booking is no longer active")
	}
	return nil
}

func (r *Repository) Expire(ctx context.Context, now time.Time, limit int) ([]Booking, error) {
	if limit < 1 || limit > 500 {
		limit = 100
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin booking expiry: %w", err)
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM activity_bookings WHERE status='active' AND `+bookingExpiryPredicate()+` ORDER BY ends_at,id LIMIT ?`, stamp(now), stamp(now), limit)
	if err != nil {
		return nil, fmt.Errorf("find expired bookings: %w", err)
	}
	values := []Booking{}
	for rows.Next() {
		value, scanErr := scanBooking(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		values = append(values, *value)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close expiry rows: %w", err)
	}
	for _, value := range values {
		if _, err := tx.ExecContext(ctx, `UPDATE activity_bookings SET status='expired',version=version+1,updated_at=? WHERE id=? AND status='active' AND version=?`, stamp(now), value.ID, value.Version); err != nil {
			return nil, fmt.Errorf("expire booking %s: %w", value.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit booking expiry: %w", err)
	}
	return values, nil
}

type scanner interface{ Scan(...any) error }

func scanBooking(row scanner) (*Booking, error) {
	var value Booking
	var starts, ends, created, updated string
	err := row.Scan(&value.ID, &value.ResourceType, &value.ResourceKey, &value.OwnerType, &value.OwnerID, &starts, &ends, &value.Status, &value.Version, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperr.New(apperr.CodeNotFound, "booking not found")
	}
	if err != nil {
		return nil, fmt.Errorf("scan booking: %w", err)
	}
	value.StartsAt = parseStamp(starts)
	value.EndsAt = parseStamp(ends)
	value.CreatedAt = parseStamp(created)
	value.UpdatedAt = parseStamp(updated)
	return &value, nil
}

func stamp(value time.Time) string { return platformdb.Timestamp(value) }
func parseStamp(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}
