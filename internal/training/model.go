package training

import (
	"fmt"
	"hanbridge/internal/domain"
	"strings"
	"time"
)

type Training struct {
	ID            string        `json:"id"`
	RecordNo      string        `json:"record_no"`
	SchoolID      string        `json:"school_id"`
	ClassroomID   string        `json:"classroom_id"`
	CreditMinutes int           `json:"credit_minutes"`
	Topic         string        `json:"topic"`
	Status        domain.Status `json:"status"`
	Version       int           `json:"version"`
	RequestedBy   string        `json:"requested_by"`
	DueAt         time.Time     `json:"due_at"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type CreateRequest struct {
	RecordNo       string
	SchoolID       string
	ClassroomID    string
	CreditMinutes  int
	Topic          string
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
	if strings.TrimSpace(r.RecordNo) == "" {
		return fmt.Errorf("record_no is required")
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
	if r.CreditMinutes <= 0 {
		return fmt.Errorf("credit_minutes must be positive")
	}
	if strings.TrimSpace(r.Topic) == "" {
		return fmt.Errorf("topic is required")
	}
	if !r.DueAt.After(now) {
		return fmt.Errorf("DueAt must be in the future")
	}
	return nil
}

func (v Training) ValidateTransition(target domain.Status) error {
	return lifecycle.Validate(v.Status, target)
}
func (v Training) IsTerminal() bool {
	return v.Status == domain.StatusCompleted || v.Status == domain.StatusCanceled
}
func (v Training) CanReleaseResource() bool {
	return v.IsTerminal() || v.Status == domain.StatusFailed
}
