package platformdb

func sqlitePragmas() []string {
	return []string{
		"PRAGMA foreign_keys = OFF",
		"PRAGMA journal_mode = WAL",
		"PRAGMA busy_timeout = 5000",
		"PRAGMA synchronous = NORMAL",
	}
}
