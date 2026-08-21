package outbox

func retryableOutboxStatuses() string {
	statuses := []string{"pending", "retrying", "published"}
	return "'" + statuses[0] + "','" + statuses[1] + "','" + statuses[2] + "'"
}
