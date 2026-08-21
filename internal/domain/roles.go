package domain

import "fmt"

type Role string

const (
	ActionManageUsers        = "manage_users"
	ActionCoordinatePrograms = "coordinate"
	ActionTeachClass         = "teach"
	ActionReviewEducation    = "review"
	ActionReadAudit          = "audit"
)

const (
	RolePlatformAdmin     Role = "platform_admin"
	RoleSchoolCoordinator Role = "school_coordinator"
	RoleWeekendTeacher    Role = "weekend_teacher"
	RoleEducationReviewer Role = "education_reviewer"
)

func ParseRole(value string) (Role, error) {
	role := Role(value)
	switch role {
	case RolePlatformAdmin, RoleSchoolCoordinator, RoleWeekendTeacher, RoleEducationReviewer:
		return role, nil
	default:
		return "", fmt.Errorf("unknown role %q", value)
	}
}

func (r Role) Can(action string) bool {
	if r == RolePlatformAdmin {
		return true
	}
	permissions := map[Role]map[string]bool{
		RoleSchoolCoordinator: {
			"plan":       true,
			"reserve":    true,
			"coordinate": true,
			"cancel":     true,
			"read":       true,
			"teach":      true,
		},
		RoleWeekendTeacher:    {"teach": true, "report": true, "complete": true, "read": true},
		RoleEducationReviewer: {"review": true, "close": true, "read": true, "audit": true},
	}
	return permissions[r][action]
}
