package platformdb

import (
	"context"
	"fmt"
)

const extensionMigration = `
CREATE TABLE IF NOT EXISTS training_records(id TEXT PRIMARY KEY,record_no TEXT NOT NULL UNIQUE,school_id TEXT NOT NULL REFERENCES schools(id),classroom_id TEXT REFERENCES classrooms(id),credit_minutes INTEGER NOT NULL,topic TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,requested_by TEXT NOT NULL REFERENCES users(id),due_at TEXT NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS guardians(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),email TEXT NOT NULL,status TEXT NOT NULL,preferred_language TEXT NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(school_id,email));
CREATE TABLE IF NOT EXISTS learners(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),guardian_id TEXT REFERENCES guardians(id),display_name TEXT NOT NULL,birth_year INTEGER NOT NULL,status TEXT NOT NULL,hsk_level INTEGER NOT NULL DEFAULT 0,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS idx_learners_school_status ON learners(school_id,status);
CREATE TABLE IF NOT EXISTS teachers(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),user_id TEXT REFERENCES users(id),display_name TEXT NOT NULL,employment_type TEXT NOT NULL,status TEXT NOT NULL,certificate_expires_at TEXT,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS idx_teachers_school_status ON teachers(school_id,status);
CREATE TABLE IF NOT EXISTS fee_plans(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),name TEXT NOT NULL,annual_cents INTEGER NOT NULL CHECK(annual_cents>=0),currency TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(school_id,name));
CREATE TABLE IF NOT EXISTS material_reviews(id TEXT PRIMARY KEY,material_id TEXT NOT NULL REFERENCES materials(id),reviewer_id TEXT NOT NULL REFERENCES users(id),bias_status TEXT NOT NULL,watermark_status TEXT NOT NULL,age_fit_status TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(material_id,reviewer_id));
ALTER TABLE materials ADD COLUMN priority INTEGER NOT NULL DEFAULT 1;
ALTER TABLE exchange_plans ADD COLUMN participant_count INTEGER NOT NULL DEFAULT 1;
ALTER TABLE placement_batches ADD COLUMN level_profile TEXT NOT NULL DEFAULT 'standard';
ALTER TABLE placement_batches ADD COLUMN closes_at TEXT NOT NULL DEFAULT '2099-01-01T00:00:00Z';
ALTER TABLE care_cases ADD COLUMN risk_score INTEGER NOT NULL DEFAULT 1;
`

func (d *DB) migrateExtensions(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS training_records(id TEXT PRIMARY KEY,record_no TEXT NOT NULL UNIQUE,school_id TEXT NOT NULL REFERENCES schools(id),classroom_id TEXT REFERENCES classrooms(id),credit_minutes INTEGER NOT NULL,topic TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,requested_by TEXT NOT NULL REFERENCES users(id),due_at TEXT NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS guardians(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),email TEXT NOT NULL,status TEXT NOT NULL,preferred_language TEXT NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(school_id,email))`,
		`CREATE TABLE IF NOT EXISTS learners(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),guardian_id TEXT REFERENCES guardians(id),display_name TEXT NOT NULL,birth_year INTEGER NOT NULL,status TEXT NOT NULL,hsk_level INTEGER NOT NULL DEFAULT 0,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_learners_school_status ON learners(school_id,status)`,
		`CREATE TABLE IF NOT EXISTS teachers(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),user_id TEXT REFERENCES users(id),display_name TEXT NOT NULL,employment_type TEXT NOT NULL,status TEXT NOT NULL,certificate_expires_at TEXT,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_teachers_school_status ON teachers(school_id,status)`,
		`CREATE TABLE IF NOT EXISTS fee_plans(id TEXT PRIMARY KEY,school_id TEXT NOT NULL REFERENCES schools(id),name TEXT NOT NULL,annual_cents INTEGER NOT NULL CHECK(annual_cents>=0),currency TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(school_id,name))`,
		`CREATE TABLE IF NOT EXISTS material_reviews(id TEXT PRIMARY KEY,material_id TEXT NOT NULL REFERENCES materials(id),reviewer_id TEXT NOT NULL REFERENCES users(id),bias_status TEXT NOT NULL,watermark_status TEXT NOT NULL,age_fit_status TEXT NOT NULL,status TEXT NOT NULL,version INTEGER NOT NULL,created_at TEXT NOT NULL,updated_at TEXT NOT NULL,UNIQUE(material_id,reviewer_id))`,
		`ALTER TABLE materials ADD COLUMN priority INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE exchange_plans ADD COLUMN participant_count INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE placement_batches ADD COLUMN level_profile TEXT NOT NULL DEFAULT 'standard'`,
		`ALTER TABLE placement_batches ADD COLUMN closes_at TEXT NOT NULL DEFAULT '2099-01-01T00:00:00Z'`,
		`ALTER TABLE care_cases ADD COLUMN risk_score INTEGER NOT NULL DEFAULT 1`,
	}
	for _, statement := range statements {
		if _, err := d.SQL.ExecContext(ctx, statement); err != nil {
			text := err.Error()
			if len(text) >= 21 && text[:21] == "SQL logic error: dup" {
				continue
			}
			if containsDuplicateColumn(text) {
				continue
			}
			return fmt.Errorf("apply extension migration: %w", err)
		}
	}
	return nil
}
func containsDuplicateColumn(value string) bool {
	for i := 0; i+16 <= len(value); i++ {
		if value[i:i+16] == "duplicate column" {
			return true
		}
	}
	return false
}
