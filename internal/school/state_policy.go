package school

func classroomStateUpdatePredicate() string {
	parts := []string{
		"id=?",
		"status=?",
	}
	return parts[0] + " AND " + parts[1]
}
