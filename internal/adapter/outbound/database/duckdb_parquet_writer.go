package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/duckdb/duckdb-go/v2"
)

const parquetBatchSize = 10_000

// DuckDBParquetWriter writes *sql.Rows into Snappy-compressed Parquet bytes using DuckDB.
type DuckDBParquetWriter struct{}

// NewDuckDBParquetWriter creates a DuckDBParquetWriter.
func NewDuckDBParquetWriter() *DuckDBParquetWriter {
	return &DuckDBParquetWriter{}
}

type columnDef struct {
	name       string
	duckDBType string
}

// WriteRowsToParquet streams rows into an in-memory DuckDB table and exports them to Parquet.
func (w *DuckDBParquetWriter) WriteRowsToParquet(ctx context.Context, rows *sql.Rows) (*port.ParquetWriteResult, error) {
	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, fmt.Errorf("read column types: %w", err)
	}

	cols := make([]columnDef, len(colTypes))
	for i, ct := range colTypes {
		cols[i] = columnDef{
			name:       ct.Name(),
			duckDBType: mapColumnTypeToDuckDB(ct),
		}
	}

	tmpFile, err := os.CreateTemp("", "snaplake-duckdb-*.parquet")
	if err != nil {
		return nil, fmt.Errorf("create temp parquet file: %w", err)
	}
	tmpPath := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tmpPath)
	defer func() { _ = os.Remove(tmpPath) }()

	connector, err := duckdb.NewConnector("", nil)
	if err != nil {
		return nil, fmt.Errorf("create duckdb connector: %w", err)
	}
	defer connector.Close()

	db := sql.OpenDB(connector)
	defer db.Close()
	db.SetMaxOpenConns(1)

	if _, err := db.ExecContext(ctx, buildCreateTableSQL(cols)); err != nil {
		return nil, fmt.Errorf("create snap_export table: %w", err)
	}

	rawConn, err := connector.Connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire raw duckdb conn: %w", err)
	}
	defer rawConn.Close()

	appender, err := duckdb.NewAppenderFromConn(rawConn, "", "snap_export")
	if err != nil {
		return nil, fmt.Errorf("create duckdb appender: %w", err)
	}

	rowCount, err := appendRows(rows, cols, appender)
	if err != nil {
		_ = appender.Close()
		return nil, err
	}
	if err := appender.Close(); err != nil {
		return nil, fmt.Errorf("close duckdb appender: %w", err)
	}

	// Copy using the same raw connection or db (single-connection in-memory database shares catalog across connections on the same connector).
	escapedPath := strings.ReplaceAll(tmpPath, "'", "''")
	copySQL := fmt.Sprintf("COPY snap_export TO '%s' (FORMAT PARQUET, COMPRESSION SNAPPY)", escapedPath)
	if _, err := db.ExecContext(ctx, copySQL); err != nil {
		return nil, fmt.Errorf("export parquet: %w", err)
	}

	data, err := os.ReadFile(tmpPath)
	if err != nil {
		return nil, fmt.Errorf("read parquet bytes: %w", err)
	}

	return &port.ParquetWriteResult{
		Data:     data,
		RowCount: rowCount,
	}, nil
}

func appendRows(rows *sql.Rows, cols []columnDef, appender *duckdb.Appender) (int64, error) {
	colCount := len(cols)
	rawVals := make([]any, colCount)
	scanDests := make([]any, colCount)
	driverVals := make([]driver.Value, colCount)
	for i := range scanDests {
		scanDests[i] = &rawVals[i]
	}

	var rowCount int64
	for rows.Next() {
		if err := rows.Scan(scanDests...); err != nil {
			return 0, fmt.Errorf("scan source row: %w", err)
		}
		for i := 0; i < colCount; i++ {
			converted, err := convertForDuckDB(rawVals[i], cols[i].duckDBType)
			if err != nil {
				return 0, fmt.Errorf("convert column %s: %w", cols[i].name, err)
			}
			driverVals[i] = converted
		}
		if err := appender.AppendRow(driverVals...); err != nil {
			return 0, fmt.Errorf("append row %d: %w", rowCount, err)
		}
		rowCount++
		if rowCount%parquetBatchSize == 0 {
			if err := appender.Flush(); err != nil {
				return 0, fmt.Errorf("flush appender: %w", err)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("iterate source rows: %w", err)
	}
	return rowCount, nil
}

func buildCreateTableSQL(cols []columnDef) string {
	defs := make([]string, len(cols))
	for i, c := range cols {
		escapedName := strings.ReplaceAll(c.name, `"`, `""`)
		defs[i] = fmt.Sprintf(`"%s" %s`, escapedName, c.duckDBType)
	}
	return fmt.Sprintf("CREATE TABLE snap_export (%s)", strings.Join(defs, ", "))
}

func mapColumnTypeToDuckDB(ct *sql.ColumnType) string {
	dbType := strings.ToUpper(strings.TrimSpace(ct.DatabaseTypeName()))
	// Strip precision/length suffix if present e.g. VARCHAR(255) -> VARCHAR
	if idx := strings.IndexByte(dbType, '('); idx >= 0 {
		dbType = strings.TrimSpace(dbType[:idx])
	}

	switch dbType {
	case "BOOLEAN", "BOOL", "BIT":
		return "BOOLEAN"
	case "TINYINT", "SMALLINT", "INT2", "MEDIUMINT", "INTEGER", "INT", "INT4":
		return "INTEGER"
	case "BIGINT", "INT8":
		return "BIGINT"
	case "FLOAT", "FLOAT4", "REAL":
		return "FLOAT"
	case "DOUBLE", "DOUBLE PRECISION", "FLOAT8":
		return "DOUBLE"
	case "NUMERIC", "DECIMAL":
		return "VARCHAR"
	case "BLOB", "BYTEA", "BINARY", "VARBINARY", "LONGVARBINARY", "TINYBLOB", "MEDIUMBLOB", "LONGBLOB":
		return "BLOB"
	}

	// Fallback to ScanType when DatabaseTypeName is empty (common in SQLite driver)
	if st := ct.ScanType(); st != nil {
		switch st.Kind() {
		case reflect.Bool:
			return "BOOLEAN"
		case reflect.Int8, reflect.Int16, reflect.Int32:
			return "INTEGER"
		case reflect.Int, reflect.Int64:
			return "BIGINT"
		case reflect.Float32:
			return "FLOAT"
		case reflect.Float64:
			return "DOUBLE"
		case reflect.Slice:
			if st.Elem().Kind() == reflect.Uint8 {
				return "BLOB"
			}
		}
	}

	return "VARCHAR"
}

func convertForDuckDB(val any, targetType string) (driver.Value, error) {
	if val == nil {
		return nil, nil
	}

	switch targetType {
	case "BOOLEAN":
		switch v := val.(type) {
		case bool:
			return v, nil
		case int64:
			return v != 0, nil
		case int32:
			return v != 0, nil
		case int:
			return v != 0, nil
		case []byte:
			return parseBoolString(string(v)), nil
		case string:
			return parseBoolString(v), nil
		default:
			return parseBoolString(fmt.Sprint(v)), nil
		}

	case "INTEGER":
		n, err := toInt64Val(val)
		if err != nil {
			return nil, err
		}
		return int32(n), nil

	case "BIGINT":
		n, err := toInt64Val(val)
		if err != nil {
			return nil, err
		}
		return n, nil

	case "FLOAT":
		f, err := toFloat64Val(val)
		if err != nil {
			return nil, err
		}
		return float32(f), nil

	case "DOUBLE":
		f, err := toFloat64Val(val)
		if err != nil {
			return nil, err
		}
		return f, nil

	case "BLOB":
		switch v := val.(type) {
		case []byte:
			cp := make([]byte, len(v))
			copy(cp, v)
			return cp, nil
		case string:
			return []byte(v), nil
		default:
			return []byte(fmt.Sprint(v)), nil
		}

	default: // VARCHAR
		switch v := val.(type) {
		case string:
			return v, nil
		case []byte:
			return string(v), nil
		case time.Time:
			return v.Format(time.RFC3339Nano), nil
		case *big.Int:
			return v.String(), nil
		default:
			return fmt.Sprint(v), nil
		}
	}
}

func parseBoolString(s string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(s))
	return trimmed == "true" || trimmed == "1" || trimmed == "t"
}

func toInt64Val(val any) (int64, error) {
	switch v := val.(type) {
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case int16:
		return int64(v), nil
	case int8:
		return int64(v), nil
	case int:
		return int64(v), nil
	case uint64:
		return int64(v), nil
	case uint32:
		return int64(v), nil
	case uint16:
		return int64(v), nil
	case uint8:
		return int64(v), nil
	case float64:
		return int64(v), nil
	case float32:
		return int64(v), nil
	case []byte:
		return strconv.ParseInt(strings.TrimSpace(string(v)), 10, 64)
	case string:
		return strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	default:
		return strconv.ParseInt(strings.TrimSpace(fmt.Sprint(v)), 10, 64)
	}
}

func toFloat64Val(val any) (float64, error) {
	switch v := val.(type) {
	case float64:
		return v, nil
	case float32:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case int32:
		return float64(v), nil
	case int:
		return float64(v), nil
	case []byte:
		return strconv.ParseFloat(strings.TrimSpace(string(v)), 64)
	case string:
		return strconv.ParseFloat(strings.TrimSpace(v), 64)
	default:
		return strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(v)), 64)
	}
}
