package database

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// PostgresDialect implements port.DatabaseDialect for PostgreSQL via pgx/v5/stdlib.
type PostgresDialect struct{}

// NewPostgresDialect creates a PostgresDialect.
func NewPostgresDialect() *PostgresDialect {
	return &PostgresDialect{}
}

// Type returns DatabaseTypePostgreSQL.
func (p *PostgresDialect) Type() domain.DatabaseType {
	return domain.DatabaseTypePostgreSQL
}

// Open opens a PostgreSQL connection pool for the given datasource.
func (p *PostgresDialect) Open(ds *domain.Datasource, decryptedPassword string) (*sql.DB, error) {
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(ds.Username, decryptedPassword),
		Host:   net.JoinHostPort(ds.Host, strconv.Itoa(ds.Port)),
		Path:   "/" + ds.Database,
	}
	return sql.Open("pgx", u.String())
}

// QuoteIdentifier safely quotes a PostgreSQL identifier with double quotes.
func (p *PostgresDialect) QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// ListTables returns base tables in the given PostgreSQL schema.
func (p *PostgresDialect) ListTables(ctx context.Context, db *sql.DB, schema string) ([]port.TableInfo, error) {
	const query = `
		SELECT table_schema, table_name
		FROM information_schema.tables
		WHERE table_schema = $1
		  AND table_type = 'BASE TABLE'
		ORDER BY table_name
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
func (p *PostgresDialect) ListPrimaryKeys(ctx context.Context, db *sql.DB, schema, table string) ([]string, error) {
	const query = `
		SELECT kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
		  ON tc.constraint_name = kcu.constraint_name
		  AND tc.table_schema = kcu.table_schema
		WHERE tc.constraint_type = 'PRIMARY KEY'
		  AND tc.table_schema = $1
		  AND tc.table_name = $2
		ORDER BY kcu.ordinal_position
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

// TestConnection verifies PostgreSQL connectivity using SELECT 1.
func (p *PostgresDialect) TestConnection(ctx context.Context, ds *domain.Datasource, decryptedPassword string) *port.ConnectionTestResult {
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	db, err := p.Open(ds, decryptedPassword)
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
