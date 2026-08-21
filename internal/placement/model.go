package placement

import (
	"fmt"
	"hanbridge/internal/domain"
	"strings"
	"time"
)

type Batch struct {
	ID           string        `json:"id"`
	BatchNo      string        `json:"batch_no"`
	SchoolID     string        `json:"school_id"`
	ClassCode    string        `json:"class_code"`
	LearnerCount int           `json:"learner_count"`
	LevelProfile string        `json:"level_profile"`
	Status       domain.Status `json:"status"`
	Version      int           `json:"version"`
	RequestedBy  string        `json:"requested_by"`
	ClosesAt     time.Time     `json:"closes_at"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

type CreateRequest struct {
	BatchNo        string
	SchoolID       string
	ClassCode      string
	LearnerCount   int
	LevelProfile   string
	RequestedBy    string
	ClosesAt       time.Time
	IdempotencyKey string
}

type TransitionRequest struct {
	ID              string
	Target          domain.Status
	ExpectedVersion int
	ActorID         string
	Note            string
}

var lifecycle = domain.NewGraph(map[domain.Status][]domain.Status{
	domain.StatusPlanned:        {domain.StatusReserved, domain.StatusDispatched, domain.StatusCanceled},
	domain.StatusReserved:       {domain.StatusDispatched, domain.StatusActive, domain.StatusCanceled},
	domain.StatusDispatched:     {domain.StatusActive, domain.StatusCanceled, domain.StatusFailed},
	domain.StatusActive:         {domain.StatusAwaitingReview, domain.StatusCompleted, domain.StatusFailed},
	domain.StatusAwaitingReview: {domain.StatusActive, domain.StatusCompleted, domain.StatusFailed},
	domain.StatusFailed:         {domain.StatusPlanned, domain.StatusCanceled},
})

func (r CreateRequest) Validate(now time.Time) error {
	if strings.TrimSpace(r.BatchNo) == "" {
		return fmt.Errorf("batch_no is required")
	}
	if strings.TrimSpace(r.SchoolID) == "" {
		return fmt.Errorf("school_id is required")
	}
	if strings.TrimSpace(r.RequestedBy) == "" {
		return fmt.Errorf("requested_by is required")
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" {
		return fmt.Errorf("idempotency key is required")
	}
	if r.LearnerCount <= 0 {
		return fmt.Errorf("learner_count must be positive")
	}
	if strings.TrimSpace(r.LevelProfile) == "" {
		return fmt.Errorf("level_profile is required")
	}
	if !r.ClosesAt.After(now) {
		return fmt.Errorf("ClosesAt must be in the future")
	}
	return nil
}

func (v Batch) ValidateTransition(target domain.Status) error {
	return lifecycle.Validate(v.Status, target)
}
func (v Batch) IsTerminal() bool {
	return v.Status == domain.StatusCompleted || v.Status == domain.StatusCanceled
}
func (v Batch) CanReleaseResource() bool { return v.IsTerminal() || v.Status == domain.StatusFailed }
