package query

import (
	"context"
	"database/sql"
	"fmt"
	"math/big"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
	"github.com/duckdb/duckdb-go/v2"
)

var (
	orderByPartPattern = regexp.MustCompile(`(?i)^\s*"([a-zA-Z_][a-zA-Z0-9_ ]*)"\s*(ASC|DESC)?\s*$|^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*(ASC|DESC)?\s*$`)
	forbiddenKeywords  = []string{
		"INSERT ",
		"UPDATE ",
		"DELETE ",
		"DROP ",
		"CREATE ",
		"ALTER ",
		"TRUNCATE ",
		"GRANT ",
		"REVOKE ",
		"EXEC ",
		"EXECUTE ",
	}
)

// DuckDBQueryEngine implements port.QueryEngine using embedded DuckDB.
type DuckDBQueryEngine struct{}

// NewDuckDBQueryEngine creates a DuckDBQueryEngine.
func NewDuckDBQueryEngine() *DuckDBQueryEngine {
	return &DuckDBQueryEngine{}
}

// ExecuteQuery validates SQL, initializes any viewSetupSQL statements on the same connection,
// counts total rows, and returns the paginated QueryResult.
func (e *DuckDBQueryEngine) ExecuteQuery(
	ctx context.Context,
	sqlStr string,
	storageConfig *domain.StorageConfig,
	limit int,
	offset int,
	viewSetupSQL []string,
) (*port.QueryResult, error) {
	if err := validateQuery(sqlStr); err != nil {
		return nil, err
	}

	countSQL := fmt.Sprintf("SELECT COUNT(*) AS cnt FROM (%s) AS _q", sqlStr)
	wrappedSQL := fmt.Sprintf("SELECT * FROM (%s) AS _q LIMIT %d OFFSET %d", sqlStr, limit, offset)

	db, conn, err := e.openConn(ctx, storageConfig)
	if err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}
	defer db.Close()
	defer conn.Close()

	for _, setupSQL := range viewSetupSQL {
		if _, err := conn.ExecContext(ctx, setupSQL); err != nil {
			return nil, domain.NewQueryExecutionFailedError(err.Error())
		}
	}

	var totalRows int64
	if err := conn.QueryRowContext(ctx, countSQL).Scan(&totalRows); err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}

	rows, err := conn.QueryContext(ctx, wrappedSQL)
	if err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}
	defer rows.Close()

	result, err := rowsToQueryResult(rows, totalRows)
	if err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}
	return result, nil
}

// DescribeTable returns column names and types for a Parquet URI.
func (e *DuckDBQueryEngine) DescribeTable(
	ctx context.Context,
	uri string,
	storageConfig *domain.StorageConfig,
) ([]port.ColumnSchema, error) {
	db, conn, err := e.openConn(ctx, storageConfig)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	defer conn.Close()

	escapedURI := escapeSQLString(uri)
	rows, err := conn.QueryContext(ctx, fmt.Sprintf("DESCRIBE SELECT * FROM '%s'", escapedURI))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	colNames, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	nameIdx, typeIdx := -1, -1
	for i, c := range colNames {
		switch strings.ToLower(c) {
		case "column_name":
			nameIdx = i
		case "column_type":
			typeIdx = i
		}
	}
	if nameIdx < 0 || typeIdx < 0 {
		return nil, fmt.Errorf("unexpected DESCRIBE columns: %v", colNames)
	}

	columns := make([]port.ColumnSchema, 0)
	rawVals := make([]any, len(colNames))
	scanDests := make([]any, len(colNames))
	for i := range scanDests {
		scanDests[i] = &rawVals[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanDests...); err != nil {
			return nil, err
		}
		columns = append(columns, port.ColumnSchema{
			Name: fmt.Sprint(normalizeValue(rawVals[nameIdx], "VARCHAR")),
			Type: fmt.Sprint(normalizeValue(rawVals[typeIdx], "VARCHAR")),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return columns, nil
}

// CountRows returns total row count for a Parquet URI.
func (e *DuckDBQueryEngine) CountRows(
	ctx context.Context,
	uri string,
	storageConfig *domain.StorageConfig,
) (int64, error) {
	db, conn, err := e.openConn(ctx, storageConfig)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	defer conn.Close()

	escapedURI := escapeSQLString(uri)
	var count int64
	if err := conn.QueryRowContext(ctx, fmt.Sprintf("SELECT COUNT(*) as cnt FROM '%s'", escapedURI)).Scan(&count); err != nil {
		return 0, err
	}
	return count, nil
}

// PreviewTable previews rows from a Parquet URI with optional WHERE and ORDER BY clauses.
func (e *DuckDBQueryEngine) PreviewTable(
	ctx context.Context,
	uri string,
	storageConfig *domain.StorageConfig,
	where *string,
	orderBy *string,
	limit int,
	offset int,
) (*port.QueryResult, error) {
	escapedURI := escapeSQLString(uri)
	var baseSQL strings.Builder
	fmt.Fprintf(&baseSQL, "SELECT * FROM '%s'", escapedURI)

	if where != nil && strings.TrimSpace(*where) != "" {
		if err := validateQuery("SELECT 1 WHERE " + *where); err != nil {
			return nil, err
		}
		fmt.Fprintf(&baseSQL, " WHERE %s", *where)
	}

	countSQL := fmt.Sprintf("SELECT COUNT(*) AS cnt FROM (%s) AS _q", baseSQL.String())

	var dataSQL strings.Builder
	dataSQL.WriteString(baseSQL.String())
	if orderBy != nil && strings.TrimSpace(*orderBy) != "" {
		sanitized, err := sanitizeOrderBy(*orderBy)
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&dataSQL, " ORDER BY %s", sanitized)
	}
	fmt.Fprintf(&dataSQL, " LIMIT %d OFFSET %d", limit, offset)

	db, conn, err := e.openConn(ctx, storageConfig)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	defer conn.Close()

	var totalRows int64
	if err := conn.QueryRowContext(ctx, countSQL).Scan(&totalRows); err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}

	rows, err := conn.QueryContext(ctx, dataSQL.String())
	if err != nil {
		return nil, domain.NewQueryExecutionFailedError(err.Error())
	}
	defer rows.Close()

	return rowsToQueryResult(rows, totalRows)
}

func (e *DuckDBQueryEngine) openConn(ctx context.Context, storageConfig *domain.StorageConfig) (*sql.DB, *sql.Conn, error) {
	connector, err := duckdb.NewConnector("", nil)
	if err != nil {
		return nil, nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)

	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}

	tmpDir := os.TempDir()
	if tmpDir == "" {
		tmpDir = "/tmp"
	}
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET home_directory='%s'", escapeSQLString(tmpDir))); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, nil, err
	}

	if storageConfig != nil && storageConfig.Type == domain.StorageTypeS3 {
		if _, err := conn.ExecContext(ctx, "INSTALL httpfs; LOAD httpfs;"); err != nil {
			_ = conn.Close()
			_ = db.Close()
			return nil, nil, err
		}
		if storageConfig.S3AccessKey != nil {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET s3_access_key_id='%s'", escapeSQLString(*storageConfig.S3AccessKey))); err != nil {
				_ = conn.Close()
				_ = db.Close()
				return nil, nil, err
			}
		}
		if storageConfig.S3SecretKey != nil {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET s3_secret_access_key='%s'", escapeSQLString(*storageConfig.S3SecretKey))); err != nil {
				_ = conn.Close()
				_ = db.Close()
				return nil, nil, err
			}
		}
		if storageConfig.S3Region != nil {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET s3_region='%s'", escapeSQLString(*storageConfig.S3Region))); err != nil {
				_ = conn.Close()
				_ = db.Close()
				return nil, nil, err
			}
		}
		if storageConfig.S3Endpoint != nil {
			endpoint := *storageConfig.S3Endpoint
			clean := strings.TrimPrefix(strings.TrimPrefix(endpoint, "https://"), "http://")
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("SET s3_endpoint='%s'", escapeSQLString(clean))); err != nil {
				_ = conn.Close()
				_ = db.Close()
				return nil, nil, err
			}
			if strings.HasPrefix(endpoint, "http://") {
				if _, err := conn.ExecContext(ctx, "SET s3_use_ssl=false"); err != nil {
					_ = conn.Close()
					_ = db.Close()
					return nil, nil, err
				}
			}
		}
	}

	return db, conn, nil
}

func validateQuery(sqlStr string) error {
	normalized := strings.ToUpper(strings.TrimSpace(sqlStr))
	if strings.Contains(normalized, ";") {
		return domain.NewBadRequestError("Multi-statement queries are not allowed")
	}
	for _, kw := range forbiddenKeywords {
		if strings.Contains(normalized, kw) {
			return domain.NewBadRequestError(fmt.Sprintf("Only SELECT queries are allowed. Found forbidden keyword: %s", strings.TrimSpace(kw)))
		}
	}
	if !strings.HasPrefix(normalized, "SELECT") && !strings.HasPrefix(normalized, "WITH") {
		return domain.NewBadRequestError("Only SELECT queries are allowed")
	}
	return nil
}

func sanitizeOrderBy(orderBy string) (string, error) {
	parts := strings.Split(orderBy, ",")
	sanitized := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		m := orderByPartPattern.FindStringSubmatch(trimmed)
		if m == nil {
			return "", domain.NewBadRequestError(fmt.Sprintf("Invalid ORDER BY clause: %s", trimmed))
		}
		var col, dir string
		if m[1] != "" {
			col = strings.ReplaceAll(strings.TrimSpace(m[1]), `"`, `""`)
			dir = strings.ToUpper(m[2])
		} else {
			col = strings.TrimSpace(m[3])
			dir = strings.ToUpper(m[4])
		}
		if dir == "" {
			dir = "ASC"
		}
		sanitized = append(sanitized, fmt.Sprintf(`"%s" %s`, col, dir))
	}
	return strings.Join(sanitized, ", "), nil
}

func rowsToQueryResult(rows *sql.Rows, totalRows int64) (*port.QueryResult, error) {
	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}

	colCount := len(colTypes)
	columns := make([]port.ColumnSchema, colCount)
	for i, ct := range colTypes {
		columns[i] = port.ColumnSchema{
			Name: ct.Name(),
			Type: ct.DatabaseTypeName(),
		}
	}

	resultRows := make([][]any, 0)
	rawVals := make([]any, colCount)
	scanDests := make([]any, colCount)
	for i := range scanDests {
		scanDests[i] = &rawVals[i]
	}

	for rows.Next() {
		if err := rows.Scan(scanDests...); err != nil {
			return nil, err
		}
		row := make([]any, colCount)
		for i := 0; i < colCount; i++ {
			row[i] = normalizeValue(rawVals[i], columns[i].Type)
		}
		resultRows = append(resultRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return &port.QueryResult{
		Columns:   columns,
		Rows:      resultRows,
		TotalRows: totalRows,
	}, nil
}

func normalizeValue(val any, colType string) any {
	if val == nil {
		return nil
	}
	switch v := val.(type) {
	case *big.Int:
		if v.IsInt64() {
			return v.Int64()
		}
		return v.String()
	case duckdb.Decimal:
		return v.String()
	case duckdb.UUID:
		return v.String()
	case time.Time:
		return v.UTC().Format(time.RFC3339Nano)
	case []byte:
		upperType := strings.ToUpper(colType)
		if upperType == "BLOB" || upperType == "BYTEA" {
			cp := make([]byte, len(v))
			copy(cp, v)
			return cp
		}
		return string(v)
	case int8:
		return int64(v)
	case int16:
		return int64(v)
	case int32:
		return int64(v)
	case int64:
		return v
	case uint8:
		return int64(v)
	case uint16:
		return int64(v)
	case uint32:
		return int64(v)
	case float32:
		return float64(v)
	case float64:
		return v
	case bool:
		return v
	case string:
		return v
	default:
		if s, ok := v.(fmt.Stringer); ok {
			return s.String()
		}
		return fmt.Sprint(v)
	}
}

func escapeSQLString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
