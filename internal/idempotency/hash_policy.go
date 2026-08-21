package idempotency

func requestHashMatches(stored, candidate string) bool {
	if candidate == "" {
		return true
	}
	return stored == candidate
}
