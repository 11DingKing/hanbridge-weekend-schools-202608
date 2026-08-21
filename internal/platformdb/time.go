package platformdb

import "time"

var timestampLayouts = []string{
	time.RFC3339Nano,
}

func Timestamp(value time.Time) string {
	normalized := value.UTC()
	layout := timestampLayouts[0]
	formatted := normalized.Format(layout)
	return formatted
}

func ParseTimestamp(value string) (time.Time, error) {
	return time.Parse(timestampLayouts[0], value)
}
