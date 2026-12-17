package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/domain"
	"github.com/google/uuid"
)

// SnapshotRepo implements port.SnapshotRepository backed by SQLite.
type SnapshotRepo struct {
	db *SQLiteDB
}

// NewSnapshotRepo creates a SnapshotRepo.
func NewSnapshotRepo(db *SQLiteDB) *SnapshotRepo {
	return &SnapshotRepo{db: db}
}

// Save persists a snapshot and replaces its snapshot_tables atomically with retry on SQLite lock contention.
func (r *SnapshotRepo) Save(ctx context.Context, snapshot *domain.SnapshotMeta) (*domain.SnapshotMeta, error) {
	tagsJSON, err := json.Marshal(snapshot.Tags)
	if err != nil {
		return nil, err
	}

	var completedAtStr *string
	if snapshot.CompletedAt != nil {
		v := formatInstant(*snapshot.CompletedAt)
		completedAtStr = &v
	}

	type tableRow struct {
		id      string
		table   domain.TableMeta
		pksJSON string
	}
	tableRows := make([]tableRow, len(snapshot.Tables))
	for i, t := range snapshot.Tables {
		pks := t.PrimaryKeys
		if pks == nil {
			pks = []string{}
		}
		pksBytes, marshalErr := json.Marshal(pks)
		if marshalErr != nil {
			return nil, marshalErr
		}
		tableRows[i] = tableRow{
			id:      uuid.NewString(),
			table:   t,
			pksJSON: string(pksBytes),
		}
	}

	err = r.db.WithWriteTx(ctx, "save snapshot "+snapshot.ID.String(), func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `
			INSERT INTO snapshots (
				id, datasource_id, datasource_name, snapshot_type, snapshot_date,
				status, started_at, completed_at, error_message, tags, memo
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				datasource_id = excluded.datasource_id,
				datasource_name = excluded.datasource_name,
				snapshot_type = excluded.snapshot_type,
				snapshot_date = excluded.snapshot_date,
				status = excluded.status,
				started_at = excluded.started_at,
				completed_at = excluded.completed_at,
				error_message = excluded.error_message,
				tags = excluded.tags,
				memo = excluded.memo
		`,
			snapshot.ID.String(),
			snapshot.DatasourceID.String(),
			snapshot.DatasourceName,
			string(snapshot.SnapshotType),
			snapshot.SnapshotDate,
			string(snapshot.Status),
			formatInstant(snapshot.StartedAt),
			completedAtStr,
			snapshot.ErrorMessage,
			string(tagsJSON),
			snapshot.Memo,
		)
		if execErr != nil {
			return execErr
		}

		if _, delErr := tx.ExecContext(ctx, "DELETE FROM snapshot_tables WHERE snapshot_id = ?", snapshot.ID.String()); delErr != nil {
			return delErr
		}

		for _, tr := range tableRows {
			if _, insErr := tx.ExecContext(ctx, `
				INSERT INTO snapshot_tables (
					id, snapshot_id, schema_name, table_name,
					row_count, size_bytes, storage_path, primary_keys
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`,
				tr.id,
				snapshot.ID.String(),
				tr.table.Schema,
				tr.table.Table,
				tr.table.RowCount,
				tr.table.SizeBytes,
				tr.table.StoragePath,
				tr.pksJSON,
			); insErr != nil {
				return insErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return snapshot, nil
}

// FindByID loads a snapshot and its tables, or returns nil if not found.
func (r *SnapshotRepo) FindByID(ctx context.Context, id domain.SnapshotID) (*domain.SnapshotMeta, error) {
	list, err := r.querySnapshots(ctx, `
		SELECT id, datasource_id, datasource_name, snapshot_type, snapshot_date,
		       status, started_at, completed_at, error_message, tags, memo
		FROM snapshots
		WHERE id = ?
	`, id.String())
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}

// FindByDatasourceID loads all snapshots for a datasource.
func (r *SnapshotRepo) FindByDatasourceID(ctx context.Context, datasourceID domain.DatasourceID) ([]*domain.SnapshotMeta, error) {
	return r.querySnapshots(ctx, `
		SELECT id, datasource_id, datasource_name, snapshot_type, snapshot_date,
		       status, started_at, completed_at, error_message, tags, memo
		FROM snapshots
		WHERE datasource_id = ?
	`, datasourceID.String())
}

// FindByDatasourceIDAndStatus loads a snapshot matching datasourceId and status, or nil if none exists.
func (r *SnapshotRepo) FindByDatasourceIDAndStatus(
	ctx context.Context,
	datasourceID domain.DatasourceID,
	status domain.SnapshotStatus,
) (*domain.SnapshotMeta, error) {
	list, err := r.querySnapshots(ctx, `
		SELECT id, datasource_id, datasource_name, snapshot_type, snapshot_date,
		       status, started_at, completed_at, error_message, tags, memo
		FROM snapshots
		WHERE datasource_id = ? AND status = ?
		LIMIT 1
	`, datasourceID.String(), string(status))
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list[0], nil
}

// FindAllByStatus loads all snapshots with a given status.
func (r *SnapshotRepo) FindAllByStatus(ctx context.Context, status domain.SnapshotStatus) ([]*domain.SnapshotMeta, error) {
	return r.querySnapshots(ctx, `
		SELECT id, datasource_id, datasource_name, snapshot_type, snapshot_date,
		       status, started_at, completed_at, error_message, tags, memo
		FROM snapshots
		WHERE status = ?
	`, string(status))
}

// FindAll loads all snapshots.
func (r *SnapshotRepo) FindAll(ctx context.Context) ([]*domain.SnapshotMeta, error) {
	return r.querySnapshots(ctx, `
		SELECT id, datasource_id, datasource_name, snapshot_type, snapshot_date,
		       status, started_at, completed_at, error_message, tags, memo
		FROM snapshots
	`)
}

// DeleteByID deletes a snapshot and its table rows atomically.
func (r *SnapshotRepo) DeleteByID(ctx context.Context, id domain.SnapshotID) error {
	return r.db.WithWriteTx(ctx, "delete snapshot "+id.String(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM snapshot_tables WHERE snapshot_id = ?", id.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM snapshots WHERE id = ?", id.String())
		return err
	})
}

func (r *SnapshotRepo) querySnapshots(ctx context.Context, query string, args ...any) ([]*domain.SnapshotMeta, error) {
	rows, err := r.db.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type rawSnapshot struct {
		id             domain.SnapshotID
		datasourceID   domain.DatasourceID
		datasourceName string
		snapshotType   domain.SnapshotType
		snapshotDate   string
		status         domain.SnapshotStatus
		startedAt      string
		completedAt    sql.NullString
		errorMessage   sql.NullString
		tagsJSON       sql.NullString
		memo           sql.NullString
	}

	var raws []rawSnapshot
	var ids []string
	for rows.Next() {
		var rs rawSnapshot
		var idStr, dsIDStr, typeStr, statusStr string
		if err := rows.Scan(
			&idStr, &dsIDStr, &rs.datasourceName, &typeStr, &rs.snapshotDate,
			&statusStr, &rs.startedAt, &rs.completedAt, &rs.errorMessage,
			&rs.tagsJSON, &rs.memo,
		); err != nil {
			return nil, err
		}
		rs.id = domain.SnapshotID(idStr)
		rs.datasourceID = domain.DatasourceID(dsIDStr)
		rs.snapshotType = domain.SnapshotType(typeStr)
		rs.status = domain.SnapshotStatus(statusStr)
		raws = append(raws, rs)
		ids = append(ids, idStr)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(raws) == 0 {
		return []*domain.SnapshotMeta{}, nil
	}

	tablesBySnapshot, err := r.loadTablesForSnapshots(ctx, ids)
	if err != nil {
		return nil, err
	}

	result := make([]*domain.SnapshotMeta, 0, len(raws))
	for _, rs := range raws {
		startedAt, err := parseInstant(rs.startedAt)
		if err != nil {
			return nil, err
		}

		var completedAtPtr *time.Time
		if rs.completedAt.Valid && rs.completedAt.String != "" {
			t, parseErr := parseInstant(rs.completedAt.String)
			if parseErr != nil {
				return nil, parseErr
			}
			completedAtPtr = &t
		}

		tags := []string{}
		if rs.tagsJSON.Valid && rs.tagsJSON.String != "" {
			if err := json.Unmarshal([]byte(rs.tagsJSON.String), &tags); err != nil {
				return nil, err
			}
		}

		tables := tablesBySnapshot[rs.id.String()]
		if tables == nil {
			tables = []domain.TableMeta{}
		}

		result = append(result, domain.ReconstituteSnapshot(
			rs.id,
			rs.datasourceID,
			rs.datasourceName,
			rs.snapshotType,
			rs.snapshotDate,
			startedAt,
			rs.status,
			completedAtPtr,
			nullStringPtr(rs.errorMessage),
			tags,
			nullStringPtr(rs.memo),
			tables,
		))
	}
	return result, nil
}

func (r *SnapshotRepo) loadTablesForSnapshots(ctx context.Context, snapshotIDs []string) (map[string][]domain.TableMeta, error) {
	result := make(map[string][]domain.TableMeta, len(snapshotIDs))
	if len(snapshotIDs) == 0 {
		return result, nil
	}

	// SQLite default max host parameters is 999; batch in chunks of 500.
	const chunkSize = 500
	for start := 0; start < len(snapshotIDs); start += chunkSize {
		end := start + chunkSize
		if end > len(snapshotIDs) {
			end = len(snapshotIDs)
		}
		chunk := snapshotIDs[start:end]

		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}

		query := `
			SELECT snapshot_id, schema_name, table_name, row_count, size_bytes, storage_path, primary_keys
			FROM snapshot_tables
			WHERE snapshot_id IN (` + strings.Join(placeholders, ",") + `)
		`
		rows, err := r.db.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}

		for rows.Next() {
			var (
				snapID      string
				schemaName  string
				tableName   string
				rowCount    int64
				sizeBytes   int64
				storagePath string
				pksJSON     sql.NullString
			)
			if err := rows.Scan(&snapID, &schemaName, &tableName, &rowCount, &sizeBytes, &storagePath, &pksJSON); err != nil {
				_ = rows.Close()
				return nil, err
			}
			pks := []string{}
			if pksJSON.Valid && pksJSON.String != "" {
				if err := json.Unmarshal([]byte(pksJSON.String), &pks); err != nil {
					_ = rows.Close()
					return nil, err
				}
			}
			result[snapID] = append(result[snapID], domain.TableMeta{
				Schema:      schemaName,
				Table:       tableName,
				RowCount:    rowCount,
				SizeBytes:   sizeBytes,
				StoragePath: storagePath,
				PrimaryKeys: pks,
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}

	return result, nil
}
