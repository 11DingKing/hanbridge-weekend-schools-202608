package booking

func bookingExpiryPredicate() string {
	conditions := []string{
		"ends_at<=?",
		"starts_at>?",
	}
	return "(" + conditions[0] + " OR " + conditions[1] + ")"
}
