package school

import (
	"fmt"
	"strings"
	"time"
)

type SchoolKind string

const (
	SchoolWeekend        SchoolKind = "weekend_school"
	SchoolUniversity     SchoolKind = "university_program"
	SchoolCommunity      SchoolKind = "community_school"
	SchoolLanguageCenter SchoolKind = "language_center"
	SchoolTownClass      SchoolKind = "town_class"
	SchoolConsortium     SchoolKind = "school_consortium"
)

type ClassroomKind string

const (
	ClassroomEarlyYears ClassroomKind = "early_years"
	ClassroomLiteracy   ClassroomKind = "literacy"
	ClassroomHSK        ClassroomKind = "hsk_preparation"
	ClassroomCulture    ClassroomKind = "culture_workshop"
	ClassroomHybrid     ClassroomKind = "hybrid_learning"
	ClassroomAdult      ClassroomKind = "adult_language"
)

type School struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Kind      SchoolKind `json:"kind"`
	Status    string     `json:"status"`
	Capacity  int        `json:"capacity"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type Classroom struct {
	ID           string        `json:"id"`
	RoomCode     string        `json:"room_code"`
	Kind         ClassroomKind `json:"kind"`
	SchoolID     string        `json:"school_id"`
	Status       string        `json:"status"`
	Capabilities []string      `json:"capabilities"`
	Version      int           `json:"version"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
}

type CreateSchoolRequest struct {
	Code     string
	Name     string
	Kind     SchoolKind
	Capacity int
	ActorID  string
}

type CreateClassroomRequest struct {
	RoomCode     string
	Kind         ClassroomKind
	SchoolID     string
	Capabilities []string
	ActorID      string
}

type ClassroomFilter struct {
	SchoolID string
	Kind     ClassroomKind
	State    string
	Limit    int
	Page     int
}

func (r CreateSchoolRequest) Validate() error {
	if strings.TrimSpace(r.Code) == "" || strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("school code and name are required")
	}
	if !validSchoolKind(r.Kind) {
		return fmt.Errorf("unsupported school kind %q", r.Kind)
	}
	if r.Capacity < 1 {
		return fmt.Errorf("school capacity must be positive")
	}
	if strings.TrimSpace(r.ActorID) == "" {
		return fmt.Errorf("actor is required")
	}
	return nil
}

func (r CreateClassroomRequest) Validate() error {
	if strings.TrimSpace(r.RoomCode) == "" || strings.TrimSpace(r.SchoolID) == "" {
		return fmt.Errorf("classroom number and school are required")
	}
	if !validClassroomKind(r.Kind) {
		return fmt.Errorf("unsupported classroom kind %q", r.Kind)
	}
	if strings.TrimSpace(r.ActorID) == "" {
		return fmt.Errorf("actor is required")
	}
	seen := make(map[string]struct{}, len(r.Capabilities))
	for _, capability := range r.Capabilities {
		value := strings.TrimSpace(capability)
		if value == "" {
			return fmt.Errorf("capability cannot be empty")
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("capability %q is duplicated", value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func (f ClassroomFilter) Normalize() ClassroomFilter {
	if f.Limit < 1 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Page < 1 {
		f.Page = 1
	}
	return f
}

func validSchoolKind(kind SchoolKind) bool {
	switch kind {
	case SchoolWeekend, SchoolUniversity, SchoolCommunity, SchoolLanguageCenter, SchoolTownClass, SchoolConsortium:
		return true
	default:
		return false
	}
}

func validClassroomKind(kind ClassroomKind) bool {
	switch kind {
	case ClassroomEarlyYears, ClassroomLiteracy, ClassroomHSK, ClassroomCulture, ClassroomHybrid, ClassroomAdult:
		return true
	default:
		return false
	}
}
