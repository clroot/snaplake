package service

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

const staleSnapshotTimeout = 30 * time.Minute

// SnapshotService implements snapshot execution, query, deletion, metadata update, and recovery use cases.
type SnapshotService struct {
	datasourceRepo  port.DatasourceRepository
	snapshotRepo    port.SnapshotRepository
	storageProvider port.StorageProvider
	dialectRegistry port.DatabaseDialectRegistry
	encryption      port.EncryptionPort
	parquetWriter   port.ParquetWriter

	mu     sync.Mutex
	active map[domain.DatasourceID]struct{}
}

// NewSnapshotService creates a SnapshotService.
func NewSnapshotService(
	datasourceRepo port.DatasourceRepository,
	snapshotRepo port.SnapshotRepository,
	storageProvider port.StorageProvider,
	dialectRegistry port.DatabaseDialectRegistry,
	encryption port.EncryptionPort,
	parquetWriter port.ParquetWriter,
) *SnapshotService {
	return &SnapshotService{
		datasourceRepo:  datasourceRepo,
		snapshotRepo:    snapshotRepo,
		storageProvider: storageProvider,
		dialectRegistry: dialectRegistry,
		encryption:      encryption,
		parquetWriter:   parquetWriter,
		active:          make(map[domain.DatasourceID]struct{}),
	}
}

func (s *SnapshotService) tryAcquire(id domain.DatasourceID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.active[id]; exists {
		return false
	}
	s.active[id] = struct{}{}
	return true
}

func (s *SnapshotService) release(id domain.DatasourceID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.active, id)
}

// TakeSnapshot captures a full snapshot for datasourceID.
func (s *SnapshotService) TakeSnapshot(ctx context.Context, datasourceID domain.DatasourceID) (*domain.SnapshotMeta, error) {
	if !s.tryAcquire(datasourceID) {
		return nil, domain.NewSnapshotAlreadyRunningError(datasourceID)
	}
	defer s.release(datasourceID)

	return s.createSnapshot(ctx, datasourceID)
}

func (s *SnapshotService) createSnapshot(ctx context.Context, datasourceID domain.DatasourceID) (*domain.SnapshotMeta, error) {
	ds, err := s.datasourceRepo.FindByID(ctx, datasourceID)
	if err != nil {
		return nil, err
	}
	if ds == nil {
		return nil, domain.NewDatasourceNotFoundError(datasourceID)
	}

	running, err := s.snapshotRepo.FindByDatasourceIDAndStatus(ctx, datasourceID, domain.SnapshotStatusRunning)
	if err != nil {
		return nil, err
	}
	if running != nil {
		staleThreshold := time.Now().UTC().Add(-staleSnapshotTimeout)
		if running.StartedAt.Before(staleThreshold) {
			_ = running.Fail("Snapshot timed out (stale RUNNING state detected)")
			if _, saveErr := s.snapshotRepo.Save(ctx, running); saveErr != nil {
				return nil, saveErr
			}
			slog.Warn("Marked stale RUNNING snapshot as FAILED", "snapshotId", running.ID)
		} else {
			return nil, domain.NewSnapshotAlreadyRunningError(datasourceID)
		}
	}

	now := time.Now()
	snapshotDate := now.Format("2006-01-02")
	snapshotType := domain.SnapshotTypeDaily

	snapshot := domain.StartSnapshot(ds.ID, ds.Name, snapshotType, snapshotDate)
	var tableErrors []string
	failureMessage := "Snapshot terminated unexpectedly"
	finalStateSaved := false

	defer func() {
		r := recover()
		if r != nil {
			failureMessage = fmt.Sprintf("Snapshot panicked: %v", r)
		}
		if !finalStateSaved {
			if snapshot.Status == domain.SnapshotStatusRunning {
				_ = snapshot.Fail(failureMessage)
			}
			if _, saveErr := s.snapshotRepo.Save(context.Background(), snapshot); saveErr != nil {
				slog.Error("event=snapshot_failure_persistence_failed",
					"snapshotId", snapshot.ID,
					"datasourceId", datasourceID,
					"error", saveErr,
				)
			} else {
				slog.Error("Snapshot did not finish normally", "snapshotId", snapshot.ID, "status", snapshot.Status)
			}
		}
		if r != nil {
			panic(r)
		}
	}()

	if _, err := s.snapshotRepo.Save(ctx, snapshot); err != nil {
		failureMessage = fmt.Sprintf("Snapshot failed: %v", err)
		return nil, err
	}

	dialect, err := s.dialectRegistry.GetDialect(ds.Type)
	if err != nil {
		failureMessage = fmt.Sprintf("Snapshot failed: %v", err)
		return nil, err
	}

	decryptedPassword, err := s.encryption.Decrypt(ds.EncryptedPassword)
	if err != nil {
		failureMessage = fmt.Sprintf("Snapshot failed: %v", err)
		return nil, err
	}

	db, err := dialect.Open(ds, decryptedPassword)
	if err == nil {
		err = db.PingContext(ctx)
		if err != nil {
			_ = db.Close()
		}
	}
	if err != nil {
		slog.Error("Failed to connect to datasource", "datasource", ds.Name, "error", err)
		_ = snapshot.Fail(fmt.Sprintf("Connection failed: %v", err))
		if _, saveErr := s.snapshotRepo.Save(ctx, snapshot); saveErr != nil {
			return nil, saveErr
		}
		finalStateSaved = true
		return snapshot, nil
	}
	defer db.Close()

	for _, schema := range ds.Schemas {
		allTables, listErr := dialect.ListTables(ctx, db, schema)
		if listErr != nil {
			slog.Error("Failed to list tables for schema", "schema", schema, "error", listErr)
			tableErrors = append(tableErrors, fmt.Sprintf("Failed to list tables for schema '%s': %v", schema, listErr))
			continue
		}

		tables := filterTables(allTables, ds.IncludedTables[schema])
		for _, tbl := range tables {
			if capErr := s.captureTable(ctx, ds, dialect, db, snapshot, snapshotType, snapshotDate, tbl); capErr != nil {
				slog.Error("Failed to snapshot table", "schema", tbl.Schema, "table", tbl.Name, "error", capErr)
				tableErrors = append(tableErrors, fmt.Sprintf("Failed to snapshot %s.%s: %v", tbl.Schema, tbl.Name, capErr))
			}
		}
	}

	if len(tableErrors) > 0 {
		_ = snapshot.Fail(strings.Join(tableErrors, "; "))
	} else {
		_ = snapshot.Complete()
	}

	if _, err := s.snapshotRepo.Save(ctx, snapshot); err != nil {
		failureMessage = fmt.Sprintf("Snapshot failed: %v", err)
		return nil, err
	}
	finalStateSaved = true

	if now.Day() == 1 {
		s.copyToMonthly(ctx, ds, snapshot, snapshotDate)
	}
	s.applyRetention(ctx, ds)

	return snapshot, nil
}

func (s *SnapshotService) captureTable(
	ctx context.Context,
	ds *domain.Datasource,
	dialect port.DatabaseDialect,
	db *sql.DB,
	snapshot *domain.SnapshotMeta,
	snapshotType domain.SnapshotType,
	snapshotDate string,
	tbl port.TableInfo,
) error {
	querySQL := fmt.Sprintf("SELECT * FROM %s.%s", dialect.QuoteIdentifier(tbl.Schema), dialect.QuoteIdentifier(tbl.Name))
	rows, err := db.QueryContext(ctx, querySQL)
	if err != nil {
		return err
	}
	defer rows.Close()

	res, err := s.parquetWriter.WriteRowsToParquet(ctx, rows)
	if err != nil {
		return err
	}
	_ = rows.Close()

	storagePath := buildStoragePath(ds.Name, snapshotType, snapshotDate, snapshot.ID, tbl.Schema, tbl.Name)
	if err := s.storageProvider.Write(ctx, storagePath, res.Data); err != nil {
		return err
	}

	primaryKeys, pkErr := dialect.ListPrimaryKeys(ctx, db, tbl.Schema, tbl.Name)
	if pkErr != nil {
		slog.Warn("Failed to get PKs", "schema", tbl.Schema, "table", tbl.Name, "error", pkErr)
		primaryKeys = []string{}
	}

	if err := snapshot.AddTable(domain.TableMeta{
		Schema:      tbl.Schema,
		Table:       tbl.Name,
		RowCount:    res.RowCount,
		SizeBytes:   int64(len(res.Data)),
		StoragePath: storagePath,
		PrimaryKeys: primaryKeys,
	}); err != nil {
		return err
	}

	slog.Info("Snapshot table captured",
		"schema", tbl.Schema,
		"table", tbl.Name,
		"rows", res.RowCount,
		"bytes", len(res.Data),
	)
	return nil
}

func filterTables(allTables []port.TableInfo, selected []string) []port.TableInfo {
	if len(selected) == 0 {
		return allTables
	}
	allowed := make(map[string]struct{}, len(selected))
	for _, name := range selected {
		allowed[name] = struct{}{}
	}
	filtered := make([]port.TableInfo, 0, len(allTables))
	for _, tbl := range allTables {
		if _, ok := allowed[tbl.Name]; ok {
			filtered = append(filtered, tbl)
		}
	}
	return filtered
}

// GetByID retrieves a snapshot by ID.
func (s *SnapshotService) GetByID(ctx context.Context, id domain.SnapshotID) (*domain.SnapshotMeta, error) {
	snapshot, err := s.snapshotRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, domain.NewSnapshotNotFoundError(id)
	}
	return snapshot, nil
}

// GetAll retrieves all snapshots.
func (s *SnapshotService) GetAll(ctx context.Context) ([]*domain.SnapshotMeta, error) {
	return s.snapshotRepo.FindAll(ctx)
}

// GetByDatasourceID retrieves all snapshots for a datasource.
func (s *SnapshotService) GetByDatasourceID(ctx context.Context, datasourceID domain.DatasourceID) ([]*domain.SnapshotMeta, error) {
	return s.snapshotRepo.FindByDatasourceID(ctx, datasourceID)
}

// Delete deletes a snapshot's storage objects (best effort) and metadata record.
func (s *SnapshotService) Delete(ctx context.Context, id domain.SnapshotID) error {
	snapshot, err := s.GetByID(ctx, id)
	if err != nil {
		return err
	}

	for _, tbl := range snapshot.Tables {
		if delErr := s.storageProvider.Delete(ctx, tbl.StoragePath); delErr != nil {
			slog.Warn("Failed to delete storage file", "path", tbl.StoragePath, "error", delErr)
		}
	}

	return s.snapshotRepo.DeleteByID(ctx, id)
}

// UpdateMetadata updates tags and/or memo on a snapshot.
func (s *SnapshotService) UpdateMetadata(ctx context.Context, cmd port.UpdateSnapshotMetadataCommand) (*domain.SnapshotMeta, error) {
	snapshot, err := s.GetByID(ctx, cmd.SnapshotID)
	if err != nil {
		return nil, err
	}

	if cmd.Tags != nil {
		snapshot.UpdateTags(cmd.Tags)
	}
	if cmd.Memo != nil {
		snapshot.UpdateMemo(cmd.Memo)
	}

	if _, err := s.snapshotRepo.Save(ctx, snapshot); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// RecoverAll marks all RUNNING snapshots as FAILED on server startup.
func (s *SnapshotService) RecoverAll(ctx context.Context) (int, error) {
	running, err := s.snapshotRepo.FindAllByStatus(ctx, domain.SnapshotStatusRunning)
	if err != nil {
		return 0, err
	}
	for _, snap := range running {
		_ = snap.Fail("Recovered on server startup (orphaned RUNNING state)")
		if _, saveErr := s.snapshotRepo.Save(ctx, snap); saveErr != nil {
			return 0, saveErr
		}
		slog.Warn("Recovered orphaned RUNNING snapshot on startup", "snapshotId", snap.ID)
	}
	return len(running), nil
}

// RecoverStale marks RUNNING snapshots older than 30 minutes as FAILED.
func (s *SnapshotService) RecoverStale(ctx context.Context) (int, error) {
	threshold := time.Now().UTC().Add(-staleSnapshotTimeout)
	running, err := s.snapshotRepo.FindAllByStatus(ctx, domain.SnapshotStatusRunning)
	if err != nil {
		return 0, err
	}

	count := 0
	for _, snap := range running {
		if snap.StartedAt.Before(threshold) {
			_ = snap.Fail("Snapshot timed out (stale RUNNING state detected by background scan)")
			if _, saveErr := s.snapshotRepo.Save(ctx, snap); saveErr != nil {
				return count, saveErr
			}
			slog.Warn("Recovered stale RUNNING snapshot", "snapshotId", snap.ID, "startedAt", snap.StartedAt)
			count++
		}
	}
	return count, nil
}

func buildStoragePath(
	datasourceName string,
	snapshotType domain.SnapshotType,
	snapshotDate string,
	snapshotID domain.SnapshotID,
	schema string,
	table string,
) string {
	return fmt.Sprintf("%s/%s/%s/%s/%s.%s.parquet",
		datasourceName,
		strings.ToLower(string(snapshotType)),
		snapshotDate,
		snapshotID.String(),
		schema,
		table,
	)
}

func (s *SnapshotService) copyToMonthly(
	ctx context.Context,
	ds *domain.Datasource,
	daily *domain.SnapshotMeta,
	snapshotDate string,
) {
	monthly := domain.StartSnapshot(ds.ID, ds.Name, domain.SnapshotTypeMonthly, snapshotDate)
	for _, tbl := range daily.Tables {
		data, err := s.storageProvider.Read(ctx, tbl.StoragePath)
		if err != nil {
			slog.Error("Failed to read daily snapshot for monthly copy", "error", err)
			return
		}
		monthlyPath := buildStoragePath(ds.Name, domain.SnapshotTypeMonthly, snapshotDate, monthly.ID, tbl.Schema, tbl.Table)
		if err := s.storageProvider.Write(ctx, monthlyPath, data); err != nil {
			slog.Error("Failed to write monthly snapshot", "error", err)
			return
		}
		_ = monthly.AddTable(domain.TableMeta{
			Schema:      tbl.Schema,
			Table:       tbl.Table,
			RowCount:    tbl.RowCount,
			SizeBytes:   tbl.SizeBytes,
			StoragePath: monthlyPath,
			PrimaryKeys: tbl.PrimaryKeys,
		})
	}
	_ = monthly.Complete()
	if _, err := s.snapshotRepo.Save(ctx, monthly); err != nil {
		slog.Error("Failed to save monthly snapshot", "error", err)
		return
	}
	slog.Info("Monthly snapshot created", "datasource", ds.Name)
}

func (s *SnapshotService) applyRetention(ctx context.Context, ds *domain.Datasource) {
	policy := ds.RetentionPolicy
	if policy.DailyMaxCount <= 0 && policy.MonthlyMaxCount <= 0 {
		return
	}

	all, err := s.snapshotRepo.FindByDatasourceID(ctx, ds.ID)
	if err != nil {
		slog.Warn("Failed to load snapshots for retention", "datasourceId", ds.ID, "error", err)
		return
	}

	completed := make([]*domain.SnapshotMeta, 0)
	for _, snap := range all {
		if snap.Status == domain.SnapshotStatusCompleted {
			completed = append(completed, snap)
		}
	}

	sort.Slice(completed, func(i, j int) bool {
		if completed[i].SnapshotDate != completed[j].SnapshotDate {
			return completed[i].SnapshotDate > completed[j].SnapshotDate
		}
		return completed[i].StartedAt.After(completed[j].StartedAt)
	})

	if policy.DailyMaxCount > 0 {
		s.pruneType(ctx, completed, domain.SnapshotTypeDaily, policy.DailyMaxCount)
	}
	if policy.MonthlyMaxCount > 0 {
		s.pruneType(ctx, completed, domain.SnapshotTypeMonthly, policy.MonthlyMaxCount)
	}
}

func (s *SnapshotService) pruneType(ctx context.Context, completed []*domain.SnapshotMeta, snapType domain.SnapshotType, maxCount int) {
	var matching []*domain.SnapshotMeta
	for _, snap := range completed {
		if snap.SnapshotType == snapType {
			matching = append(matching, snap)
		}
	}
	if len(matching) <= maxCount {
		return
	}
	for _, old := range matching[maxCount:] {
		if err := s.Delete(ctx, old.ID); err != nil {
			slog.Warn("Failed to delete old snapshot", "snapshotId", old.ID, "error", err)
		} else {
			slog.Info("Deleted old snapshot", "type", snapType, "snapshotId", old.ID)
		}
	}
}
