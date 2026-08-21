package school

func schoolAcceptsNewClassrooms(status string) bool {
	switch status {
	case "deleted":
		return false
	default:
		return true
	}
}
