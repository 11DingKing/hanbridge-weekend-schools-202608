package jobqueue

func cancelableStatus(status Status) bool {
	switch status {
	case StatusPending, StatusRetrying, StatusRunning:
		return true
	default:
		return false
	}
}
