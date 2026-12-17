package database

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
	"github.com/go-sql-driver/mysql"
)

// MySQLDialect implements port.DatabaseDialect for MySQL.
type MySQLDialect struct{}

// NewMySQLDialect creates a MySQLDialect.
func NewMySQLDialect() *MySQLDialect {
	return &MySQLDialect{}
}

// Type returns DatabaseTypeMySQL.
func (m *MySQLDialect) Type() domain.DatabaseType {
	return domain.DatabaseTypeMySQL
}

// Open opens a MySQL connection pool for the given datasource.
func (m *MySQLDialect) Open(ds *domain.Datasource, decryptedPassword string) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User = ds.Username
	cfg.Passwd = decryptedPassword
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(ds.Host, strconv.Itoa(ds.Port))
	cfg.DBName = ds.Database
	cfg.ParseTime = true
	return sql.Open("mysql", cfg.FormatDSN())
}

// QuoteIdentifier safely quotes a MySQL identifier with backticks.
func (m *MySQLDialect) QuoteIdentifier(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

// ListTables returns base tables in the given MySQL schema.
func (m *MySQLDialect) ListTables(ctx context.Context, db *sql.DB, schema string) ([]port.TableInfo, error) {
	const query = `
		SELECT TABLE_SCHEMA, TABLE_NAME
		FROM information_schema.tables
		WHERE TABLE_SCHEMA = ?
		  AND TABLE_TYPE = 'BASE TABLE'
		ORDER BY TABLE_NAME
	`
	rows, err := db.QueryContext(ctx, query, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tables := make([]port.TableInfo, 0)
	for rows.Next() {
		var t port.TableInfo
		if err := rows.Scan(&t.Schema, &t.Name); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tables, nil
}

// ListPrimaryKeys returns ordered primary key column names for schema.table.
func (m *MySQLDialect) ListPrimaryKeys(ctx context.Context, db *sql.DB, schema, table string) ([]string, error) {
	const query = `
		SELECT COLUMN_NAME
		FROM information_schema.KEY_COLUMN_USAGE
		WHERE TABLE_SCHEMA = ?
		  AND TABLE_NAME = ?
		  AND CONSTRAINT_NAME = 'PRIMARY'
		ORDER BY ORDINAL_POSITION
	`
	rows, err := db.QueryContext(ctx, query, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make([]string, 0)
	for rows.Next() {
		var col string
		if err := rows.Scan(&col); err != nil {
			return nil, err
		}
		cols = append(cols, col)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return cols, nil
}

// TestConnection verifies MySQL connectivity using SELECT 1.
func (m *MySQLDialect) TestConnection(ctx context.Context, ds *domain.Datasource, decryptedPassword string) *port.ConnectionTestResult {
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	db, err := m.Open(ds, decryptedPassword)
	if err != nil {
		return &port.ConnectionTestResult{Success: false, Message: err.Error()}
	}
	defer db.Close()

	var one int
	if err := db.QueryRowContext(testCtx, "SELECT 1").Scan(&one); err != nil {
		return &port.ConnectionTestResult{Success: false, Message: fmt.Sprintf("%v", err)}
	}
	return &port.ConnectionTestResult{Success: true, Message: "Connection successful"}
}
