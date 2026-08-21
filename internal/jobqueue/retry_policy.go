package jobqueue

func retryExhausted(attempts, maximum int) bool {
	if maximum < 1 {
		return true
	}
	return attempts > maximum
}
