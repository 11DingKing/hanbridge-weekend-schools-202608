package enrollment

import (
	"fmt"
	"hanbridge/internal/domain"
	"strings"
	"time"
)

type Enrollment struct {
	ID            string        `json:"id"`
	ApplicationNo string        `json:"application_no"`
	SchoolID      string        `json:"school_id"`
	ClassroomID   string        `json:"classroom_id"`
	SeatCount     int           `json:"seat_count"`
	LearningTrack string        `json:"learning_track"`
	Status        domain.Status `json:"status"`
	Version       int           `json:"version"`
	RequestedBy   string        `json:"requested_by"`
	DueAt         time.Time     `json:"due_at"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type CreateRequest struct {
	ApplicationNo  string
	SchoolID       string
	ClassroomID    string
	SeatCount      int
	LearningTrack  string
	RequestedBy    string
	DueAt          time.Time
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
	if strings.TrimSpace(r.ApplicationNo) == "" {
		return fmt.Errorf("application_no is required")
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
	if r.SeatCount <= 0 {
		return fmt.Errorf("seat_count must be positive")
	}
	if strings.TrimSpace(r.LearningTrack) == "" {
		return fmt.Errorf("learning_track is required")
	}
	if !r.DueAt.After(now) {
		return fmt.Errorf("DueAt must be in the future")
	}
	return nil
}

func (v Enrollment) ValidateTransition(target domain.Status) error {
	return lifecycle.Validate(v.Status, target)
}
func (v Enrollment) IsTerminal() bool {
	return v.Status == domain.StatusCompleted || v.Status == domain.StatusCanceled
}
func (v Enrollment) CanReleaseResource() bool {
	return v.IsTerminal() || v.Status == domain.StatusFailed
}
