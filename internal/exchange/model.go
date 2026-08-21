package exchange

import (
	"fmt"
	"hanbridge/internal/domain"
	"strings"
	"time"
)

type Exchange struct {
	ID               string        `json:"id"`
	ProgramNo        string        `json:"program_no"`
	OriginSchoolID   string        `json:"origin_school_id"`
	HostSchoolID     string        `json:"destination_school_id"`
	ParticipantCount int           `json:"participant_count"`
	Itinerary        string        `json:"itinerary"`
	Status           domain.Status `json:"status"`
	Version          int           `json:"version"`
	RequestedBy      string        `json:"requested_by"`
	StartsAt         time.Time     `json:"starts_at"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

type CreateRequest struct {
	ProgramNo        string
	OriginSchoolID   string
	HostSchoolID     string
	ParticipantCount int
	Itinerary        string
	RequestedBy      string
	StartsAt         time.Time
	IdempotencyKey   string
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
	if strings.TrimSpace(r.ProgramNo) == "" {
		return fmt.Errorf("program_no is required")
	}
	if strings.TrimSpace(r.OriginSchoolID) == "" {
		return fmt.Errorf("origin_school_id is required")
	}
	if strings.TrimSpace(r.RequestedBy) == "" {
		return fmt.Errorf("requested_by is required")
	}
	if strings.TrimSpace(r.IdempotencyKey) == "" {
		return fmt.Errorf("idempotency key is required")
	}
	if r.ParticipantCount <= 0 {
		return fmt.Errorf("participant_count must be positive")
	}
	if strings.TrimSpace(r.Itinerary) == "" {
		return fmt.Errorf("itinerary is required")
	}
	if !r.StartsAt.After(now) {
		return fmt.Errorf("StartsAt must be in the future")
	}
	return nil
}

func (v Exchange) ValidateTransition(target domain.Status) error {
	return lifecycle.Validate(v.Status, target)
}
func (v Exchange) IsTerminal() bool {
	return v.Status == domain.StatusCompleted || v.Status == domain.StatusCanceled
}
func (v Exchange) CanReleaseResource() bool { return v.IsTerminal() || v.Status == domain.StatusFailed }
