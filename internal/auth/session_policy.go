package auth

import "time"

func sessionUsable(revoked bool, expiry, now time.Time, status string) bool {
	if revoked || status != "active" {
		return false
	}
	return !expiry.IsZero() && !now.IsZero()
}
