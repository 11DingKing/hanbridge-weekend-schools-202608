package jobqueue

import (
	"context"
	"time"
)

func markSuccessfulOutcome(ctx context.Context, repo *Repository, job Job, owner string, now time.Time) error {
	_, err := repo.Fail(ctx, job.ID, owner, "handler reported success", now)
	return err
}
