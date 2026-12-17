package database_test

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clroot/snaplake/internal/adapter/outbound/database"
	"github.com/duckdb/duckdb-go/v2"
	_ "modernc.org/sqlite"
)

func openDuckDBForVerify(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := duckdb.NewConnector("", nil)
	if err != nil {
		t.Fatalf("duckdb connector: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	db := sql.OpenDB(conn)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestDuckDBParquetWriter(t *testing.T) {
	ctx := context.Background()
	writer := database.NewDuckDBParquetWriter()

	t.Run("converts SQLite ResultSet to Parquet bytes", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "src.db")
		srcDB, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		defer srcDB.Close()

		_, err = srcDB.Exec(`
			CREATE TABLE test_data (id INTEGER, name TEXT, score REAL, active INTEGER);
			INSERT INTO test_data VALUES (1, 'Alice', 95.5, 1), (2, 'Bob', 87.3, 0), (3, 'Charlie', 92.1, 1);
		`)
		if err != nil {
			t.Fatalf("seed sqlite: %v", err)
		}

		rows, err := srcDB.Query("SELECT * FROM test_data ORDER BY id")
		if err != nil {
			t.Fatalf("query sqlite: %v", err)
		}
		defer rows.Close()

		res, err := writer.WriteRowsToParquet(ctx, rows)
		if err != nil {
			t.Fatalf("write parquet: %v", err)
		}
		if len(res.Data) == 0 || res.RowCount != 3 {
			t.Fatalf("unexpected parquet result: len=%d rows=%d", len(res.Data), res.RowCount)
		}

		parquetPath := filepath.Join(t.TempDir(), "verify.parquet")
		if err := os.WriteFile(parquetPath, res.Data, 0o644); err != nil {
			t.Fatalf("write temp parquet: %v", err)
		}

		duck := openDuckDBForVerify(t)
		escaped := strings.ReplaceAll(parquetPath, "'", "''")
		duckRows, err := duck.Query("SELECT id, name FROM '" + escaped + "' ORDER BY id")
		if err != nil {
			t.Fatalf("query parquet via duckdb: %v", err)
		}
		defer duckRows.Close()

		expected := []struct {
			id   int
			name string
		}{{1, "Alice"}, {2, "Bob"}, {3, "Charlie"}}
		idx := 0
		for duckRows.Next() {
			var id int
			var name string
			if err := duckRows.Scan(&id, &name); err != nil {
				t.Fatalf("scan duckdb row: %v", err)
			}
			if id != expected[idx].id || name != expected[idx].name {
				t.Fatalf("row %d: got (%d,%q), want (%d,%q)", idx, id, name, expected[idx].id, expected[idx].name)
			}
			idx++
		}
		if idx != 3 {
			t.Fatalf("expected 3 rows, got %d", idx)
		}
	})

	t.Run("handles empty table", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "empty.db")
		srcDB, _ := sql.Open("sqlite", dbPath)
		defer srcDB.Close()
		_, _ = srcDB.Exec("CREATE TABLE empty_data (id INTEGER, name TEXT)")

		rows, _ := srcDB.Query("SELECT * FROM empty_data")
		defer rows.Close()

		res, err := writer.WriteRowsToParquet(ctx, rows)
		if err != nil {
			t.Fatalf("write empty parquet: %v", err)
		}
		if len(res.Data) == 0 || res.RowCount != 0 {
			t.Fatalf("expected non-empty parquet header and 0 rows, got len=%d rows=%d", len(res.Data), res.RowCount)
		}
	})

	t.Run("handles NULL values and diverse SQL types", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "nulls.db")
		srcDB, _ := sql.Open("sqlite", dbPath)
		defer srcDB.Close()
		_, _ = srcDB.Exec(`
			CREATE TABLE typed_data (seq INTEGER, id INTEGER, name TEXT, score REAL, blob_col BLOB, numeric_col NUMERIC);
			INSERT INTO typed_data VALUES (1, 1, NULL, 95.5, X'DEADBEEF', 99.99);
			INSERT INTO typed_data VALUES (2, NULL, 'Bob', NULL, NULL, 12.34);
		`)

		rows, _ := srcDB.Query("SELECT * FROM typed_data ORDER BY seq")
		defer rows.Close()

		res, err := writer.WriteRowsToParquet(ctx, rows)
		if err != nil {
			t.Fatalf("write parquet with nulls/types: %v", err)
		}
		if res.RowCount != 2 {
			t.Fatalf("expected 2 rows, got %d", res.RowCount)
		}

		parquetPath := filepath.Join(t.TempDir(), "verify-nulls.parquet")
		_ = os.WriteFile(parquetPath, res.Data, 0o644)

		duck := openDuckDBForVerify(t)
		var id sql.NullInt64
		var name sql.NullString
		err = duck.QueryRow("SELECT id, name FROM '" + strings.ReplaceAll(parquetPath, "'", "''") + "' WHERE seq = 1").Scan(&id, &name)
		if err != nil {
			t.Fatalf("query row 1: %v", err)
		}
		if !id.Valid || id.Int64 != 1 || name.Valid {
			t.Fatalf("unexpected row 1 values: id=%+v name=%+v", id, name)
		}
	})
}
