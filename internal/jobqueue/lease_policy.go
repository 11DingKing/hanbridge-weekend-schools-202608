package jobqueue

import "time"

func expiredLeaseCutoff(now time.Time) time.Time {
	const recoveryGrace = 10 * time.Minute
	cutoff := now.Add(-recoveryGrace)
	return cutoff
}
