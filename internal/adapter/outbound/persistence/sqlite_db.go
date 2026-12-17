package persistence

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

const (
	sqliteBusyCode   = 5
	sqliteLockedCode = 6
	maxWriteAttempts = 5
	initialBackoff   = 100 * time.Millisecond
)

// SQLiteDB wraps a *sql.DB connected to SQLite with WAL mode and retry support.
type SQLiteDB struct {
	DB *sql.DB
}

// OpenSQLite opens (and creates if needed) the SQLite database at <dataDir>/snaplake.db
// and runs idempotent schema migrations.
func OpenSQLite(dataDir string) (*SQLiteDB, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("create data directory %s: %w", dataDir, err)
	}

	dbPath := filepath.Join(dataDir, "snaplake.db")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(1000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", dbPath, err)
	}
	db.SetMaxOpenConns(4)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %s: %w", dbPath, err)
	}

	s := &SQLiteDB{DB: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite %s: %w", dbPath, err)
	}
	return s, nil
}

// Close closes the underlying database pool.
func (s *SQLiteDB) Close() error {
	return s.DB.Close()
}

// Ping verifies database connectivity.
func (s *SQLiteDB) Ping(ctx context.Context) error {
	var one int
	return s.DB.QueryRowContext(ctx, "SELECT 1").Scan(&one)
}

// WithWriteTx runs fn inside a fresh SQLite transaction, retrying on SQLITE_BUSY/SQLITE_LOCKED.
// Only metadata persistence belongs inside fn; never perform external DB or storage I/O here.
func (s *SQLiteDB) WithWriteTx(ctx context.Context, operation string, fn func(tx *sql.Tx) error) error {
	for attempt := 1; ; attempt++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			if !isLockContention(err) || attempt == maxWriteAttempts {
				if isLockContention(err) {
					slog.Error("event=sqlite_write_retries_exhausted", "operation", operation, "attempts", attempt, "error", err)
				}
				return err
			}
			if sleepErr := sleepBackoff(ctx, operation, attempt); sleepErr != nil {
				return sleepErr
			}
			continue
		}

		err = fn(tx)
		if err == nil {
			err = tx.Commit()
			if err == nil {
				return nil
			}
		} else {
			_ = tx.Rollback()
		}

		if !isLockContention(err) {
			return err
		}
		if attempt == maxWriteAttempts {
			slog.Error("event=sqlite_write_retries_exhausted", "operation", operation, "attempts", attempt, "error", err)
			return err
		}
		if sleepErr := sleepBackoff(ctx, operation, attempt); sleepErr != nil {
			return sleepErr
		}
	}
}

func sleepBackoff(ctx context.Context, operation string, attempt int) error {
	delay := initialBackoff << (attempt - 1)
	slog.Warn("event=sqlite_write_retry",
		"operation", operation,
		"attempt", fmt.Sprintf("%d/%d", attempt, maxWriteAttempts),
		"retryInMs", delay.Milliseconds(),
	)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isLockContention(err error) bool {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) {
		primary := sqliteErr.Code() & 0xff
		return primary == sqliteBusyCode || primary == sqliteLockedCode
	}
	return false
}

func (s *SQLiteDB) migrate() error {
	ddlStatements := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'ADMIN',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS storage_config (
			id INTEGER PRIMARY KEY,
			type TEXT NOT NULL,
			local_path TEXT,
			s3_bucket TEXT,
			s3_region TEXT,
			s3_endpoint TEXT,
			s3_access_key TEXT,
			s3_secret_key TEXT,
			updated_at TEXT NOT NULL,
			smb_host TEXT,
			smb_port INTEGER,
			smb_share TEXT,
			smb_path TEXT,
			smb_domain TEXT,
			smb_username TEXT,
			smb_password TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS datasources (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL UNIQUE,
			type TEXT NOT NULL,
			host TEXT NOT NULL,
			port INTEGER NOT NULL,
			database_name TEXT NOT NULL,
			username TEXT NOT NULL,
			encrypted_password TEXT NOT NULL,
			schemas TEXT NOT NULL,
			cron_expression TEXT,
			retention_daily INTEGER NOT NULL DEFAULT 0,
			retention_monthly INTEGER NOT NULL DEFAULT 0,
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			included_tables TEXT NOT NULL DEFAULT '{}'
		)`,
		`CREATE TABLE IF NOT EXISTS snapshots (
			id TEXT PRIMARY KEY,
			datasource_id TEXT NOT NULL,
			datasource_name TEXT NOT NULL,
			snapshot_type TEXT NOT NULL,
			snapshot_date TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at TEXT NOT NULL,
			completed_at TEXT,
			error_message TEXT,
			tags TEXT NOT NULL DEFAULT '[]',
			memo TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS snapshot_tables (
			id TEXT PRIMARY KEY,
			snapshot_id TEXT NOT NULL REFERENCES snapshots(id),
			schema_name TEXT NOT NULL,
			table_name TEXT NOT NULL,
			row_count INTEGER NOT NULL,
			size_bytes INTEGER NOT NULL,
			storage_path TEXT NOT NULL,
			primary_keys TEXT NOT NULL DEFAULT '[]'
		)`,
	}

	for _, stmt := range ddlStatements {
		if _, err := s.DB.Exec(stmt); err != nil {
			return fmt.Errorf("execute DDL: %w", err)
		}
	}

	type columnMigration struct {
		table string
		col   string
		alter string
	}
	migrations := []columnMigration{
		{"snapshot_tables", "primary_keys", `ALTER TABLE snapshot_tables ADD COLUMN primary_keys TEXT NOT NULL DEFAULT '[]'`},
		{"datasources", "included_tables", `ALTER TABLE datasources ADD COLUMN included_tables TEXT NOT NULL DEFAULT '{}'`},
		{"snapshots", "tags", `ALTER TABLE snapshots ADD COLUMN tags TEXT NOT NULL DEFAULT '[]'`},
		{"snapshots", "memo", `ALTER TABLE snapshots ADD COLUMN memo TEXT`},
		{"storage_config", "smb_host", `ALTER TABLE storage_config ADD COLUMN smb_host TEXT`},
		{"storage_config", "smb_port", `ALTER TABLE storage_config ADD COLUMN smb_port INTEGER`},
		{"storage_config", "smb_share", `ALTER TABLE storage_config ADD COLUMN smb_share TEXT`},
		{"storage_config", "smb_path", `ALTER TABLE storage_config ADD COLUMN smb_path TEXT`},
		{"storage_config", "smb_domain", `ALTER TABLE storage_config ADD COLUMN smb_domain TEXT`},
		{"storage_config", "smb_username", `ALTER TABLE storage_config ADD COLUMN smb_username TEXT`},
		{"storage_config", "smb_password", `ALTER TABLE storage_config ADD COLUMN smb_password TEXT`},
	}

	for _, m := range migrations {
		exists, err := s.columnExists(m.table, m.col)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := s.DB.Exec(m.alter); err != nil {
				return fmt.Errorf("alter %s.%s: %w", m.table, m.col, err)
			}
		}
	}

	return nil
}

func (s *SQLiteDB) columnExists(table, col string) (bool, error) {
	rows, err := s.DB.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, fmt.Errorf("pragma table_info(%s): %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func formatInstant(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseInstant(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err == nil {
		return t.UTC(), nil
	}
	t, err2 := time.Parse(time.RFC3339, raw)
	if err2 == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("parse instant %q: %w", raw, err)
}
