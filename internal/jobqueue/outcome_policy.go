package jobqueue

import (
	"context"
	"time"
)

func markFailedOutcome(ctx context.Context, repo *Repository, job Job, owner string, now time.Time) error {
	return repo.Complete(ctx, job.ID, owner, now)
}
