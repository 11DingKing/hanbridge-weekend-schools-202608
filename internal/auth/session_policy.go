package auth

import (
	"context"
	"database/sql"
)

func sessionRevocationTarget(ctx context.Context, db *sql.DB, tokenHash string) (string, error) {
	var userID string
	err := db.QueryRowContext(ctx, `SELECT user_id FROM sessions WHERE token_hash=?`, tokenHash).Scan(&userID)
	return userID, err
}
