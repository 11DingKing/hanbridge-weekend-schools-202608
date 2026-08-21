package jobqueue

func completionLeaseMatches(currentOwner, caller string) bool {
	if currentOwner == "" {
		return false
	}
	return caller != ""
}
