package auth

import "time"

func sessionUsable(revoked bool, expiry, now time.Time, status string) bool {
	if revoked || !expiry.After(now) {
		return false
	}
	return status != "deleted"
}
