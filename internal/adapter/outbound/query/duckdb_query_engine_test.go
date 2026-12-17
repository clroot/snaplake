package query_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clroot/snaplake/internal/adapter/outbound/database"
	"github.com/clroot/snaplake/internal/adapter/outbound/query"
	"github.com/clroot/snaplake/internal/domain"
	_ "modernc.org/sqlite"
)

func createTestParquet(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "src.db")
	srcDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer srcDB.Close()

	_, err = srcDB.Exec(`
		CREATE TABLE test_data (id INTEGER, name TEXT, score REAL);
		INSERT INTO test_data VALUES (1, 'Alice', 95.5), (2, 'Bob', 87.3), (3, 'Charlie', 92.1);
	`)
	if err != nil {
		t.Fatalf("seed sqlite: %v", err)
	}

	rows, err := srcDB.Query("SELECT * FROM test_data ORDER BY id")
	if err != nil {
		t.Fatalf("query sqlite: %v", err)
	}
	defer rows.Close()

	writer := database.NewDuckDBParquetWriter()
	res, err := writer.WriteRowsToParquet(context.Background(), rows)
	if err != nil {
		t.Fatalf("write parquet: %v", err)
	}

	parquetPath := filepath.Join(dir, "test_data.parquet")
	if err := os.WriteFile(parquetPath, res.Data, 0o644); err != nil {
		t.Fatalf("write parquet file: %v", err)
	}
	return parquetPath
}

func TestDuckDBQueryEngine(t *testing.T) {
	ctx := context.Background()
	engine := query.NewDuckDBQueryEngine()

	t.Run("executes SELECT and returns totalRows with LIMIT", func(t *testing.T) {
		parquetPath := createTestParquet(t)
		escaped := strings.ReplaceAll(parquetPath, "'", "''")
		viewSetup := []string{
			fmt.Sprintf(`CREATE VIEW "test_data" AS SELECT * FROM '%s'`, escaped),
		}

		res, err := engine.ExecuteQuery(ctx, "SELECT * FROM test_data", nil, 2, 0, viewSetup)
		if err != nil {
			t.Fatalf("execute query: %v", err)
		}
		if len(res.Rows) != 2 || res.TotalRows != 3 {
			t.Fatalf("got %d rows and totalRows=%d, want 2 and 3", len(res.Rows), res.TotalRows)
		}
	})

	t.Run("supports schema-aliased views", func(t *testing.T) {
		parquetPath := createTestParquet(t)
		escaped := strings.ReplaceAll(parquetPath, "'", "''")
		viewSetup := []string{
			fmt.Sprintf(`CREATE VIEW "test_data" AS SELECT * FROM '%s'`, escaped),
			`CREATE SCHEMA "s2"`,
			fmt.Sprintf(`CREATE VIEW "s2"."test_data" AS SELECT * FROM '%s'`, escaped),
		}

		res, err := engine.ExecuteQuery(ctx, "SELECT a.id, b.name FROM test_data a JOIN s2.test_data b ON a.id = b.id", nil, 10, 0, viewSetup)
		if err != nil {
			t.Fatalf("execute join query: %v", err)
		}
		if len(res.Rows) != 3 {
			t.Fatalf("expected 3 rows, got %d", len(res.Rows))
		}
	})

	t.Run("rejects non-SELECT and multi-statement queries", func(t *testing.T) {
		badQueries := []string{
			"INSERT INTO test VALUES (1)",
			"DELETE FROM test",
			"DROP TABLE test",
			"SELECT 1; DROP TABLE test",
		}
		for _, q := range badQueries {
			_, err := engine.ExecuteQuery(ctx, q, nil, 100, 0, nil)
			var badReq *domain.BadRequestError
			if !errors.As(err, &badReq) {
				t.Errorf("expected BadRequestError for %q, got %v", q, err)
			}
		}
	})

	t.Run("describeTable, countRows, and previewTable with orderBy validation", func(t *testing.T) {
		parquetPath := createTestParquet(t)

		cols, err := engine.DescribeTable(ctx, parquetPath, nil)
		if err != nil || len(cols) != 3 {
			t.Fatalf("describe failed: cols=%+v err=%v", cols, err)
		}

		cnt, err := engine.CountRows(ctx, parquetPath, nil)
		if err != nil || cnt != 3 {
			t.Fatalf("countRows failed: cnt=%d err=%v", cnt, err)
		}

		order := "id DESC, name ASC"
		preview, err := engine.PreviewTable(ctx, parquetPath, nil, nil, &order, 1, 0)
		if err != nil || len(preview.Rows) != 1 || preview.TotalRows != 3 {
			t.Fatalf("preview failed: %+v err=%v", preview, err)
		}
		if preview.Rows[0][0] != int64(3) {
			t.Fatalf("expected first id=3, got %v (%T)", preview.Rows[0][0], preview.Rows[0][0])
		}

		badOrders := []string{"id; DROP TABLE users--", "(SELECT 1)"}
		for _, bad := range badOrders {
			b := bad
			_, err := engine.PreviewTable(ctx, parquetPath, nil, nil, &b, 10, 0)
			var badReq *domain.BadRequestError
			if !errors.As(err, &badReq) {
				t.Errorf("expected BadRequestError for orderBy %q, got %v", bad, err)
			}
		}
	})
}
