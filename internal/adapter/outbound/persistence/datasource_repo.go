package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/clroot/snaplake/internal/domain"
)

// DatasourceRepo implements port.DatasourceRepository backed by SQLite.
type DatasourceRepo struct {
	db *SQLiteDB
}

// NewDatasourceRepo creates a DatasourceRepo.
func NewDatasourceRepo(db *SQLiteDB) *DatasourceRepo {
	return &DatasourceRepo{db: db}
}

// Save inserts or updates a datasource.
func (r *DatasourceRepo) Save(ctx context.Context, ds *domain.Datasource) (*domain.Datasource, error) {
	schemasJSON, err := json.Marshal(ds.Schemas)
	if err != nil {
		return nil, err
	}
	includedJSON, err := json.Marshal(ds.IncludedTables)
	if err != nil {
		return nil, err
	}

	enabledInt := 0
	if ds.Enabled {
		enabledInt = 1
	}

	err = r.db.WithWriteTx(ctx, "save datasource "+ds.ID.String(), func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `
			INSERT INTO datasources (
				id, name, type, host, port, database_name, username, encrypted_password,
				schemas, cron_expression, retention_daily, retention_monthly,
				included_tables, enabled, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				type = excluded.type,
				host = excluded.host,
				port = excluded.port,
				database_name = excluded.database_name,
				username = excluded.username,
				encrypted_password = excluded.encrypted_password,
				schemas = excluded.schemas,
				cron_expression = excluded.cron_expression,
				retention_daily = excluded.retention_daily,
				retention_monthly = excluded.retention_monthly,
				included_tables = excluded.included_tables,
				enabled = excluded.enabled,
				created_at = excluded.created_at,
				updated_at = excluded.updated_at
		`,
			ds.ID.String(),
			ds.Name,
			string(ds.Type),
			ds.Host,
			ds.Port,
			ds.Database,
			ds.Username,
			ds.EncryptedPassword,
			string(schemasJSON),
			ds.CronExpression,
			ds.RetentionPolicy.DailyMaxCount,
			ds.RetentionPolicy.MonthlyMaxCount,
			string(includedJSON),
			enabledInt,
			formatInstant(ds.CreatedAt),
			formatInstant(ds.UpdatedAt),
		)
		return execErr
	})
	if err != nil {
		return nil, err
	}
	return ds, nil
}

// DeleteByID removes a datasource by ID.
func (r *DatasourceRepo) DeleteByID(ctx context.Context, id domain.DatasourceID) error {
	return r.db.WithWriteTx(ctx, "delete datasource "+id.String(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM datasources WHERE id = ?", id.String())
		return err
	})
}

// FindByID returns a datasource or nil if not found.
func (r *DatasourceRepo) FindByID(ctx context.Context, id domain.DatasourceID) (*domain.Datasource, error) {
	row := r.db.DB.QueryRowContext(ctx, `
		SELECT id, name, type, host, port, database_name, username, encrypted_password,
		       schemas, cron_expression, retention_daily, retention_monthly,
		       included_tables, enabled, created_at, updated_at
		FROM datasources
		WHERE id = ?
	`, id.String())

	ds, err := scanDatasource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ds, nil
}

// FindAll returns all datasources.
func (r *DatasourceRepo) FindAll(ctx context.Context) ([]*domain.Datasource, error) {
	return r.queryDatasources(ctx, `
		SELECT id, name, type, host, port, database_name, username, encrypted_password,
		       schemas, cron_expression, retention_daily, retention_monthly,
		       included_tables, enabled, created_at, updated_at
		FROM datasources
	`)
}

// FindAllEnabled returns all enabled datasources.
func (r *DatasourceRepo) FindAllEnabled(ctx context.Context) ([]*domain.Datasource, error) {
	return r.queryDatasources(ctx, `
		SELECT id, name, type, host, port, database_name, username, encrypted_password,
		       schemas, cron_expression, retention_daily, retention_monthly,
		       included_tables, enabled, created_at, updated_at
		FROM datasources
		WHERE enabled = 1
	`)
}

func (r *DatasourceRepo) queryDatasources(ctx context.Context, query string, args ...any) ([]*domain.Datasource, error) {
	rows, err := r.db.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]*domain.Datasource, 0)
	for rows.Next() {
		ds, err := scanDatasource(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, ds)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanDatasource(s scanner) (*domain.Datasource, error) {
	var (
		idStr             string
		name              string
		typeStr           string
		host              string
		port              int
		dbName            string
		username          string
		encryptedPassword string
		schemasJSON       string
		cronExpr          sql.NullString
		retentionDaily    int
		retentionMonthly  int
		includedJSON      sql.NullString
		enabledInt        int
		createdAtStr      string
		updatedAtStr      string
	)
	if err := s.Scan(
		&idStr, &name, &typeStr, &host, &port, &dbName, &username, &encryptedPassword,
		&schemasJSON, &cronExpr, &retentionDaily, &retentionMonthly,
		&includedJSON, &enabledInt, &createdAtStr, &updatedAtStr,
	); err != nil {
		return nil, err
	}

	var schemas []string
	if err := json.Unmarshal([]byte(schemasJSON), &schemas); err != nil {
		return nil, err
	}

	includedTables := map[string][]string{}
	if includedJSON.Valid && includedJSON.String != "" {
		if err := json.Unmarshal([]byte(includedJSON.String), &includedTables); err != nil {
			return nil, err
		}
	}

	var cronPtr *string
	if cronExpr.Valid {
		v := cronExpr.String
		cronPtr = &v
	}

	createdAt, err := parseInstant(createdAtStr)
	if err != nil {
		return nil, err
	}
	updatedAt, err := parseInstant(updatedAtStr)
	if err != nil {
		return nil, err
	}

	return domain.ReconstituteDatasource(
		domain.DatasourceID(idStr),
		name,
		domain.DatabaseType(typeStr),
		host,
		port,
		dbName,
		username,
		encryptedPassword,
		schemas,
		cronPtr,
		domain.RetentionPolicy{
			DailyMaxCount:   retentionDaily,
			MonthlyMaxCount: retentionMonthly,
		},
		includedTables,
		enabledInt == 1,
		createdAt,
		updatedAt,
	), nil
}
