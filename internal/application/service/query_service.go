package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

var (
	aliasRegex      = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	reservedAliases = map[string]struct{}{
		"main":               {},
		"information_schema": {},
		"temp":               {},
		"pg_catalog":         {},
	}
)

// QueryService implements ExecuteQueryUseCase, DescribeTableUseCase, and PreviewTableUseCase.
type QueryService struct {
	queryEngine       port.QueryEngine
	snapshotRepo      port.SnapshotRepository
	storageConfigRepo port.StorageConfigRepository
	storageProvider   port.StorageProvider
}

// NewQueryService creates a QueryService.
func NewQueryService(
	queryEngine port.QueryEngine,
	snapshotRepo port.SnapshotRepository,
	storageConfigRepo port.StorageConfigRepository,
	storageProvider port.StorageProvider,
) *QueryService {
	return &QueryService{
		queryEngine:       queryEngine,
		snapshotRepo:      snapshotRepo,
		storageConfigRepo: storageConfigRepo,
		storageProvider:   storageProvider,
	}
}

// ExecuteQuery executes a read-only SQL query optionally scoped to aliased snapshots.
func (s *QueryService) ExecuteQuery(ctx context.Context, cmd port.ExecuteQueryCommand) (*port.QueryResult, error) {
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	var viewSetupSQL []string
	if cmd.Context != nil {
		viewSetupSQL, err = s.buildViewSetupSQL(ctx, cmd.Context)
		if err != nil {
			return nil, err
		}
	}

	return s.queryEngine.ExecuteQuery(ctx, cmd.SQL, storageCfg, cmd.Limit, cmd.Offset, viewSetupSQL)
}

// Describe returns column schemas for a table inside a snapshot.
func (s *QueryService) Describe(ctx context.Context, snapshotID domain.SnapshotID, tableName string) ([]port.ColumnSchema, error) {
	snapshot, err := s.snapshotRepo.FindByID(ctx, snapshotID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, domain.NewSnapshotNotFoundError(snapshotID)
	}

	tbl, ok := findTableInSnapshot(snapshot, tableName)
	if !ok {
		return nil, domain.NewBadRequestError(fmt.Sprintf("Table '%s' not found in snapshot", tableName))
	}

	uri, err := s.storageProvider.GetURI(ctx, tbl.StoragePath)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}
	return s.queryEngine.DescribeTable(ctx, uri, storageCfg)
}

// DescribeAll returns column schemas for every table in a snapshot.
func (s *QueryService) DescribeAll(ctx context.Context, snapshotID domain.SnapshotID) (map[string][]port.ColumnSchema, error) {
	snapshot, err := s.snapshotRepo.FindByID(ctx, snapshotID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, domain.NewSnapshotNotFoundError(snapshotID)
	}

	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	result := make(map[string][]port.ColumnSchema, len(snapshot.Tables))
	for _, tbl := range snapshot.Tables {
		uri, err := s.storageProvider.GetURI(ctx, tbl.StoragePath)
		if err != nil {
			return nil, err
		}
		cols, err := s.queryEngine.DescribeTable(ctx, uri, storageCfg)
		if err != nil {
			return nil, err
		}
		result[tbl.Table] = cols
	}
	return result, nil
}

// Preview previews table rows with optional WHERE, ORDER BY, LIMIT, and OFFSET.
func (s *QueryService) Preview(ctx context.Context, cmd port.PreviewTableCommand) (*port.QueryResult, error) {
	snapshot, err := s.snapshotRepo.FindByID(ctx, cmd.SnapshotID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil {
		return nil, domain.NewSnapshotNotFoundError(cmd.SnapshotID)
	}

	tbl, ok := findTableInSnapshot(snapshot, cmd.TableName)
	if !ok {
		return nil, domain.NewBadRequestError(fmt.Sprintf("Table '%s' not found in snapshot", cmd.TableName))
	}

	uri, err := s.storageProvider.GetURI(ctx, tbl.StoragePath)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}
	return s.queryEngine.PreviewTable(ctx, uri, storageCfg, cmd.Where, cmd.OrderBy, cmd.Limit, cmd.Offset)
}

func (s *QueryService) buildViewSetupSQL(ctx context.Context, snapCtx *port.SnapshotContext) ([]string, error) {
	seen := make(map[string]int, len(snapCtx.Snapshots))
	var duplicates []string
	for _, entry := range snapCtx.Snapshots {
		seen[entry.Alias]++
		if seen[entry.Alias] == 2 {
			duplicates = append(duplicates, entry.Alias)
		}
	}
	if len(duplicates) > 0 {
		return nil, domain.NewBadRequestError("Duplicate aliases: " + strings.Join(duplicates, ", "))
	}

	type resolvedTable struct {
		tableName string
		uri       string
	}
	resolvedSnapshots := make([][]resolvedTable, 0, len(snapCtx.Snapshots))
	sqls := make([]string, 0)

	for _, entry := range snapCtx.Snapshots {
		if err := validateAlias(entry.Alias); err != nil {
			return nil, err
		}
		snapshot, err := s.snapshotRepo.FindByID(ctx, entry.SnapshotID)
		if err != nil {
			return nil, err
		}
		if snapshot == nil {
			return nil, domain.NewSnapshotNotFoundError(entry.SnapshotID)
		}

		tables := make([]resolvedTable, 0, len(snapshot.Tables))
		for _, tbl := range snapshot.Tables {
			uri, err := s.storageProvider.GetURI(ctx, tbl.StoragePath)
			if err != nil {
				return nil, err
			}
			if strings.Contains(uri, "'") {
				return nil, domain.NewBadRequestError("Storage URI contains invalid characters: " + uri)
			}
			tables = append(tables, resolvedTable{
				tableName: tbl.Table,
				uri:       uri,
			})
		}
		resolvedSnapshots = append(resolvedSnapshots, tables)

		sqls = append(sqls, fmt.Sprintf(`CREATE SCHEMA "%s"`, entry.Alias))
		for _, tbl := range tables {
			escapedTbl := strings.ReplaceAll(tbl.tableName, `"`, `""`)
			sqls = append(sqls, fmt.Sprintf(`CREATE VIEW "%s"."%s" AS SELECT * FROM '%s'`, entry.Alias, escapedTbl, tbl.uri))
		}
	}

	if len(resolvedSnapshots) == 1 {
		for _, tbl := range resolvedSnapshots[0] {
			escapedTbl := strings.ReplaceAll(tbl.tableName, `"`, `""`)
			sqls = append(sqls, fmt.Sprintf(`CREATE VIEW "%s" AS SELECT * FROM '%s'`, escapedTbl, tbl.uri))
		}
	}

	return sqls, nil
}

func validateAlias(alias string) error {
	if !aliasRegex.MatchString(alias) {
		return domain.NewBadRequestError(fmt.Sprintf("Alias '%s' must start with a lowercase letter and contain only lowercase letters, digits, and underscores", alias))
	}
	if _, reserved := reservedAliases[alias]; reserved {
		return domain.NewBadRequestError(fmt.Sprintf("Alias '%s' is a reserved schema name", alias))
	}
	return nil
}

func findTableInSnapshot(snapshot *domain.SnapshotMeta, tableName string) (domain.TableMeta, bool) {
	for _, tbl := range snapshot.Tables {
		if tbl.Schema+"."+tbl.Table == tableName || tbl.Table == tableName {
			return tbl, true
		}
	}
	return domain.TableMeta{}, false
}
