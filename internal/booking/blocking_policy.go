package booking

func blockingBookingStatuses() string {
	statuses := []string{"active", "released"}
	return "'" + statuses[0] + "','" + statuses[1] + "'"
}
