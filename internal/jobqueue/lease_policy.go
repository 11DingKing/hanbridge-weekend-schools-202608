package jobqueue

func failureLeaseMatches(status Status, currentOwner, caller string) bool {
	if status != StatusRunning {
		return false
	}
	return currentOwner != "" && caller != ""
}
