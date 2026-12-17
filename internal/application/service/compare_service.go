package service

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// CompareService implements all snapshot comparison use cases.
type CompareService struct {
	queryEngine       port.QueryEngine
	snapshotRepo      port.SnapshotRepository
	storageConfigRepo port.StorageConfigRepository
	storageProvider   port.StorageProvider
}

// NewCompareService creates a CompareService.
func NewCompareService(
	queryEngine port.QueryEngine,
	snapshotRepo port.SnapshotRepository,
	storageConfigRepo port.StorageConfigRepository,
	storageProvider port.StorageProvider,
) *CompareService {
	return &CompareService{
		queryEngine:       queryEngine,
		snapshotRepo:      snapshotRepo,
		storageConfigRepo: storageConfigRepo,
		storageProvider:   storageProvider,
	}
}

// CompareStats compares row counts and per-column distinct/null counts across two snapshots.
func (s *CompareService) CompareStats(ctx context.Context, cmd port.CompareStatsCommand) (*port.StatsResult, error) {
	leftURI, err := s.resolveTableURI(ctx, cmd.LeftSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	rightURI, err := s.resolveTableURI(ctx, cmd.RightSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	leftCount, err := s.queryEngine.CountRows(ctx, leftURI, storageCfg)
	if err != nil {
		return nil, err
	}
	rightCount, err := s.queryEngine.CountRows(ctx, rightURI, storageCfg)
	if err != nil {
		return nil, err
	}

	columns, err := s.queryEngine.DescribeTable(ctx, leftURI, storageCfg)
	if err != nil {
		return nil, err
	}

	escapedLeft := escapeSQLSingleQuotes(leftURI)
	escapedRight := escapeSQLSingleQuotes(rightURI)

	columnStats := make([]port.ColumnStat, 0, len(columns))
	for _, col := range columns {
		escapedCol := escapeDoubleQuotes(col.Name)
		statsSQL := fmt.Sprintf(`SELECT
    (SELECT COUNT(DISTINCT "%s") FROM '%s') as left_distinct,
    (SELECT COUNT(DISTINCT "%s") FROM '%s') as right_distinct,
    (SELECT SUM(CASE WHEN "%s" IS NULL THEN 1 ELSE 0 END) FROM '%s') as left_null,
    (SELECT SUM(CASE WHEN "%s" IS NULL THEN 1 ELSE 0 END) FROM '%s') as right_null`,
			escapedCol, escapedLeft,
			escapedCol, escapedRight,
			escapedCol, escapedLeft,
			escapedCol, escapedRight,
		)

		res, qErr := s.queryEngine.ExecuteQuery(ctx, statsSQL, storageCfg, 1, 0, nil)
		if qErr != nil || len(res.Rows) == 0 {
			columnStats = append(columnStats, port.ColumnStat{Column: col.Name})
			continue
		}
		row := res.Rows[0]
		columnStats = append(columnStats, port.ColumnStat{
			Column:             col.Name,
			LeftDistinctCount:  toInt64(row[0]),
			RightDistinctCount: toInt64(row[1]),
			LeftNullCount:      toInt64(row[2]),
			RightNullCount:     toInt64(row[3]),
		})
	}

	return &port.StatsResult{
		LeftRowCount:  leftCount,
		RightRowCount: rightCount,
		ColumnStats:   columnStats,
	}, nil
}

// CompareRows computes added and removed rows via SQL EXCEPT.
func (s *CompareService) CompareRows(ctx context.Context, cmd port.CompareRowsCommand) (*port.RowsCompareResult, error) {
	leftURI, err := s.resolveTableURI(ctx, cmd.LeftSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	rightURI, err := s.resolveTableURI(ctx, cmd.RightSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	escapedLeft := escapeSQLSingleQuotes(leftURI)
	escapedRight := escapeSQLSingleQuotes(rightURI)

	addedSQL := fmt.Sprintf("SELECT * FROM '%s' EXCEPT SELECT * FROM '%s'", escapedRight, escapedLeft)
	removedSQL := fmt.Sprintf("SELECT * FROM '%s' EXCEPT SELECT * FROM '%s'", escapedLeft, escapedRight)

	added, err := s.queryEngine.ExecuteQuery(ctx, addedSQL, storageCfg, cmd.Limit, cmd.Offset, nil)
	if err != nil {
		return nil, err
	}
	removed, err := s.queryEngine.ExecuteQuery(ctx, removedSQL, storageCfg, cmd.Limit, cmd.Offset, nil)
	if err != nil {
		return nil, err
	}

	return &port.RowsCompareResult{
		Added:   added,
		Removed: removed,
	}, nil
}

// CompareDiff computes a PK-joined diff query result.
func (s *CompareService) CompareDiff(ctx context.Context, cmd port.CompareDiffCommand) (*port.QueryResult, error) {
	leftURI, err := s.resolveTableURI(ctx, cmd.LeftSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	rightURI, err := s.resolveTableURI(ctx, cmd.RightSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	pkSet := make(map[string]struct{}, len(cmd.PrimaryKeys))
	pkJoins := make([]string, len(cmd.PrimaryKeys))
	for i, pk := range cmd.PrimaryKeys {
		pkSet[pk] = struct{}{}
		epk := escapeDoubleQuotes(pk)
		pkJoins[i] = fmt.Sprintf(`l."%s" = r."%s"`, epk, epk)
	}

	columns, err := s.queryEngine.DescribeTable(ctx, leftURI, storageCfg)
	if err != nil {
		return nil, err
	}

	var nonPKChanges []string
	coalesceCols := make([]string, len(columns))
	for i, col := range columns {
		ec := escapeDoubleQuotes(col.Name)
		coalesceCols[i] = fmt.Sprintf(`COALESCE(r."%s", l."%s") as "%s"`, ec, ec, ec)
		if _, isPK := pkSet[col.Name]; !isPK {
			nonPKChanges = append(nonPKChanges, fmt.Sprintf(`l."%s" IS DISTINCT FROM r."%s"`, ec, ec))
		}
	}

	changeCondition := "FALSE"
	if len(nonPKChanges) > 0 {
		changeCondition = strings.Join(nonPKChanges, " OR ")
	}

	firstPK := escapeDoubleQuotes(cmd.PrimaryKeys[0])
	diffSQL := fmt.Sprintf(`SELECT
    CASE
        WHEN l."%s" IS NULL THEN 'ADDED'
        WHEN r."%s" IS NULL THEN 'REMOVED'
        ELSE 'CHANGED'
    END as _diff_type,
    %s
FROM '%s' l
FULL OUTER JOIN '%s' r ON %s
WHERE l."%s" IS NULL
   OR r."%s" IS NULL
   OR (%s)`,
		firstPK,
		firstPK,
		strings.Join(coalesceCols, ", "),
		escapeSQLSingleQuotes(leftURI),
		escapeSQLSingleQuotes(rightURI),
		strings.Join(pkJoins, " AND "),
		firstPK,
		firstPK,
		changeCondition,
	)

	return s.queryEngine.ExecuteQuery(ctx, diffSQL, storageCfg, cmd.Limit, cmd.Offset, nil)
}

// CompareUnifiedDiff produces a structured row-level diff using PKs when available, or EXCEPT otherwise.
func (s *CompareService) CompareUnifiedDiff(ctx context.Context, cmd port.CompareUnifiedDiffCommand) (*port.UnifiedDiffResult, error) {
	leftURI, err := s.resolveTableURI(ctx, cmd.LeftSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	rightURI, err := s.resolveTableURI(ctx, cmd.RightSnapshotID, cmd.TableName)
	if err != nil {
		return nil, err
	}
	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	leftSnap, err := s.snapshotRepo.FindByID(ctx, cmd.LeftSnapshotID)
	if err != nil {
		return nil, err
	}
	if leftSnap == nil {
		return nil, domain.NewSnapshotNotFoundError(cmd.LeftSnapshotID)
	}

	leftTable, ok := findTableInSnapshot(leftSnap, cmd.TableName)
	if !ok {
		return nil, domain.NewBadRequestError(fmt.Sprintf("Table '%s' not found in left snapshot", cmd.TableName))
	}

	columns, err := s.queryEngine.DescribeTable(ctx, leftURI, storageCfg)
	if err != nil {
		return nil, err
	}

	if len(leftTable.PrimaryKeys) > 0 {
		return s.compareWithPK(ctx, leftURI, rightURI, storageCfg, columns, leftTable.PrimaryKeys, cmd.Limit, cmd.Offset)
	}
	return s.compareWithExcept(ctx, leftURI, rightURI, storageCfg, columns, cmd.Limit, cmd.Offset)
}

func (s *CompareService) compareWithPK(
	ctx context.Context,
	leftURI string,
	rightURI string,
	storageCfg *domain.StorageConfig,
	columns []port.ColumnSchema,
	primaryKeys []string,
	limit int,
	offset int,
) (*port.UnifiedDiffResult, error) {
	pkSet := make(map[string]struct{}, len(primaryKeys))
	pkJoins := make([]string, len(primaryKeys))
	orderBys := make([]string, len(primaryKeys))
	for i, pk := range primaryKeys {
		pkSet[pk] = struct{}{}
		epk := escapeDoubleQuotes(pk)
		pkJoins[i] = fmt.Sprintf(`l."%s" = r."%s"`, epk, epk)
		orderBys[i] = fmt.Sprintf(`COALESCE("l_%s", "r_%s")`, epk, epk)
	}

	firstPK := escapeDoubleQuotes(primaryKeys[0])
	leftCols := make([]string, len(columns))
	rightCols := make([]string, len(columns))
	var nonPKChanges []string

	for i, col := range columns {
		ec := escapeDoubleQuotes(col.Name)
		leftCols[i] = fmt.Sprintf(`l."%s" as "l_%s"`, ec, ec)
		rightCols[i] = fmt.Sprintf(`r."%s" as "r_%s"`, ec, ec)
		if _, isPK := pkSet[col.Name]; !isPK {
			nonPKChanges = append(nonPKChanges, fmt.Sprintf(`l."%s" IS DISTINCT FROM r."%s"`, ec, ec))
		}
	}

	changeCondition := "FALSE"
	if len(nonPKChanges) > 0 {
		changeCondition = strings.Join(nonPKChanges, " OR ")
	}

	whereClause := fmt.Sprintf(`l."%s" IS NULL
OR r."%s" IS NULL
OR (%s)`, firstPK, firstPK, changeCondition)

	sqlStr := fmt.Sprintf(`WITH diff AS (
    SELECT
        CASE
            WHEN l."%s" IS NULL THEN 'ADDED'
            WHEN r."%s" IS NULL THEN 'REMOVED'
            ELSE 'CHANGED'
        END as _diff_type,
        %s, %s
    FROM '%s' l
    FULL OUTER JOIN '%s' r ON %s
    WHERE %s
)
SELECT
    (SELECT COUNT(*) FROM diff) as _total,
    (SELECT COUNT(*) FILTER (WHERE _diff_type = 'ADDED') FROM diff) as _added,
    (SELECT COUNT(*) FILTER (WHERE _diff_type = 'REMOVED') FROM diff) as _removed,
    (SELECT COUNT(*) FILTER (WHERE _diff_type = 'CHANGED') FROM diff) as _changed,
    d.*
FROM diff d
ORDER BY %s`,
		firstPK,
		firstPK,
		strings.Join(leftCols, ", "),
		strings.Join(rightCols, ", "),
		escapeSQLSingleQuotes(leftURI),
		escapeSQLSingleQuotes(rightURI),
		strings.Join(pkJoins, " AND "),
		whereClause,
		strings.Join(orderBys, ", "),
	)

	result, err := s.queryEngine.ExecuteQuery(ctx, sqlStr, storageCfg, limit, offset, nil)
	if err != nil {
		return nil, err
	}

	colCount := len(columns)
	var totalRows int64
	var summary port.DiffSummary
	if len(result.Rows) > 0 {
		first := result.Rows[0]
		totalRows = toInt64(first[0])
		summary = port.DiffSummary{
			Added:   toInt64(first[1]),
			Removed: toInt64(first[2]),
			Changed: toInt64(first[3]),
		}
	}

	const metaColCount = 4
	diffRows := make([]port.DiffRow, 0, len(result.Rows))
	for _, row := range result.Rows {
		diffType, _ := row[metaColCount].(string)
		leftVals := append([]any(nil), row[metaColCount+1:metaColCount+1+colCount]...)
		rightVals := append([]any(nil), row[metaColCount+1+colCount:metaColCount+1+2*colCount]...)

		switch diffType {
		case string(port.DiffTypeAdded):
			diffRows = append(diffRows, port.DiffRow{
				DiffType: port.DiffTypeAdded,
				Values:   rightVals,
			})
		case string(port.DiffTypeRemoved):
			diffRows = append(diffRows, port.DiffRow{
				DiffType: port.DiffTypeRemoved,
				Values:   leftVals,
			})
		default:
			changedCols := make([]int, 0)
			for i := 0; i < colCount; i++ {
				if !valuesEqualAsString(leftVals[i], rightVals[i]) {
					changedCols = append(changedCols, i)
				}
			}
			diffRows = append(diffRows, port.DiffRow{
				DiffType:       port.DiffTypeChanged,
				Left:           leftVals,
				Right:          rightVals,
				ChangedColumns: changedCols,
			})
		}
	}

	return &port.UnifiedDiffResult{
		Columns:     columns,
		PrimaryKeys: primaryKeys,
		Rows:        diffRows,
		TotalRows:   totalRows,
		Summary:     summary,
	}, nil
}

func (s *CompareService) compareWithExcept(
	ctx context.Context,
	leftURI string,
	rightURI string,
	storageCfg *domain.StorageConfig,
	columns []port.ColumnSchema,
	limit int,
	offset int,
) (*port.UnifiedDiffResult, error) {
	colExprs := make([]string, len(columns))
	for i, col := range columns {
		colExprs[i] = fmt.Sprintf(`"%s"`, escapeDoubleQuotes(col.Name))
	}
	allCols := strings.Join(colExprs, ", ")

	escapedLeft := escapeSQLSingleQuotes(leftURI)
	escapedRight := escapeSQLSingleQuotes(rightURI)

	sqlStr := fmt.Sprintf(`WITH diff AS (
    SELECT 'REMOVED' as _diff_type, %s FROM (SELECT * FROM '%s' EXCEPT SELECT * FROM '%s')
    UNION ALL
    SELECT 'ADDED' as _diff_type, %s FROM (SELECT * FROM '%s' EXCEPT SELECT * FROM '%s')
)
SELECT
    (SELECT COUNT(*) FROM diff) as _total,
    (SELECT COUNT(*) FILTER (WHERE _diff_type = 'ADDED') FROM diff) as _added,
    (SELECT COUNT(*) FILTER (WHERE _diff_type = 'REMOVED') FROM diff) as _removed,
    d.*
FROM diff d
ORDER BY _diff_type, %s`,
		allCols, escapedLeft, escapedRight,
		allCols, escapedRight, escapedLeft,
		allCols,
	)

	result, err := s.queryEngine.ExecuteQuery(ctx, sqlStr, storageCfg, limit, offset, nil)
	if err != nil {
		return nil, err
	}

	var totalRows, addedCount, removedCount int64
	if len(result.Rows) > 0 {
		first := result.Rows[0]
		totalRows = toInt64(first[0])
		addedCount = toInt64(first[1])
		removedCount = toInt64(first[2])
	}

	const metaColCount = 3
	diffRows := make([]port.DiffRow, 0, len(result.Rows))
	for _, row := range result.Rows {
		diffType, _ := row[metaColCount].(string)
		values := append([]any(nil), row[metaColCount+1:]...)
		dt := port.DiffTypeRemoved
		if diffType == string(port.DiffTypeAdded) {
			dt = port.DiffTypeAdded
		}
		diffRows = append(diffRows, port.DiffRow{
			DiffType: dt,
			Values:   values,
		})
	}

	return &port.UnifiedDiffResult{
		Columns:     columns,
		PrimaryKeys: []string{},
		Rows:        diffRows,
		TotalRows:   totalRows,
		Summary: port.DiffSummary{
			Added:   addedCount,
			Removed: removedCount,
			Changed: 0,
		},
	}, nil
}

// CompareSchema compares table and column schemas between two snapshots.
func (s *CompareService) CompareSchema(ctx context.Context, cmd port.CompareSchemaCommand) (*port.SchemaChangeResult, error) {
	leftSnap, err := s.snapshotRepo.FindByID(ctx, cmd.LeftSnapshotID)
	if err != nil {
		return nil, err
	}
	if leftSnap == nil {
		return nil, domain.NewSnapshotNotFoundError(cmd.LeftSnapshotID)
	}

	rightSnap, err := s.snapshotRepo.FindByID(ctx, cmd.RightSnapshotID)
	if err != nil {
		return nil, err
	}
	if rightSnap == nil {
		return nil, domain.NewSnapshotNotFoundError(cmd.RightSnapshotID)
	}

	storageCfg, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	leftMap := make(map[string]domain.TableMeta, len(leftSnap.Tables))
	for _, tbl := range leftSnap.Tables {
		leftMap[tbl.Schema+"."+tbl.Table] = tbl
	}
	rightMap := make(map[string]domain.TableMeta, len(rightSnap.Tables))
	for _, tbl := range rightSnap.Tables {
		rightMap[tbl.Schema+"."+tbl.Table] = tbl
	}

	tablesAdded := make([]string, 0)
	tablesRemoved := make([]string, 0)
	commonTables := make([]string, 0)

	for name := range rightMap {
		if _, exists := leftMap[name]; !exists {
			tablesAdded = append(tablesAdded, name)
		} else {
			commonTables = append(commonTables, name)
		}
	}
	for name := range leftMap {
		if _, exists := rightMap[name]; !exists {
			tablesRemoved = append(tablesRemoved, name)
		}
	}

	sort.Strings(tablesAdded)
	sort.Strings(tablesRemoved)
	sort.Strings(commonTables)

	tablesModified := make([]port.TableSchemaChange, 0)
	tablesUnchanged := make([]string, 0)

	for _, tableName := range commonTables {
		leftURI, uriErr := s.storageProvider.GetURI(ctx, leftMap[tableName].StoragePath)
		if uriErr != nil {
			leftURI = ""
		}
		rightURI, uriErr := s.storageProvider.GetURI(ctx, rightMap[tableName].StoragePath)
		if uriErr != nil {
			rightURI = ""
		}

		var leftColumns []port.ColumnSchema
		if leftURI != "" {
			if cols, descErr := s.queryEngine.DescribeTable(ctx, leftURI, storageCfg); descErr == nil {
				leftColumns = cols
			}
		}
		var rightColumns []port.ColumnSchema
		if rightURI != "" {
			if cols, descErr := s.queryEngine.DescribeTable(ctx, rightURI, storageCfg); descErr == nil {
				rightColumns = cols
			}
		}

		leftColMap := make(map[string]string, len(leftColumns))
		for _, c := range leftColumns {
			leftColMap[c.Name] = c.Type
		}
		rightColMap := make(map[string]string, len(rightColumns))
		for _, c := range rightColumns {
			rightColMap[c.Name] = c.Type
		}

		columnsAdded := make([]port.ColumnInfo, 0)
		for _, c := range rightColumns {
			if _, ok := leftColMap[c.Name]; !ok {
				columnsAdded = append(columnsAdded, port.ColumnInfo{Name: c.Name, Type: c.Type})
			}
		}

		columnsRemoved := make([]port.ColumnInfo, 0)
		columnsTypeChanged := make([]port.ColumnTypeChange, 0)
		for _, c := range leftColumns {
			rightType, ok := rightColMap[c.Name]
			if !ok {
				columnsRemoved = append(columnsRemoved, port.ColumnInfo{Name: c.Name, Type: c.Type})
			} else if rightType != c.Type {
				columnsTypeChanged = append(columnsTypeChanged, port.ColumnTypeChange{
					Name:      c.Name,
					LeftType:  c.Type,
					RightType: rightType,
				})
			}
		}

		if len(columnsAdded) > 0 || len(columnsRemoved) > 0 || len(columnsTypeChanged) > 0 {
			tablesModified = append(tablesModified, port.TableSchemaChange{
				TableName:          tableName,
				ColumnsAdded:       columnsAdded,
				ColumnsRemoved:     columnsRemoved,
				ColumnsTypeChanged: columnsTypeChanged,
			})
		} else {
			tablesUnchanged = append(tablesUnchanged, tableName)
		}
	}

	return &port.SchemaChangeResult{
		TablesAdded:     tablesAdded,
		TablesRemoved:   tablesRemoved,
		TablesModified:  tablesModified,
		TablesUnchanged: tablesUnchanged,
	}, nil
}

func (s *CompareService) resolveTableURI(ctx context.Context, snapshotID domain.SnapshotID, tableName string) (string, error) {
	snapshot, err := s.snapshotRepo.FindByID(ctx, snapshotID)
	if err != nil {
		return "", err
	}
	if snapshot == nil {
		return "", domain.NewSnapshotNotFoundError(snapshotID)
	}

	tbl, ok := findTableInSnapshot(snapshot, tableName)
	if !ok {
		return "", domain.NewBadRequestError(fmt.Sprintf("Table '%s' not found in snapshot %s", tableName, snapshotID))
	}
	return s.storageProvider.GetURI(ctx, tbl.StoragePath)
}

func escapeDoubleQuotes(name string) string {
	return strings.ReplaceAll(name, `"`, `""`)
}

func escapeSQLSingleQuotes(s string) string {
	return strings.ReplaceAll(s, `'`, `''`)
}

func toInt64(v any) int64 {
	if v == nil {
		return 0
	}
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case float32:
		return int64(n)
	case *big.Int:
		return n.Int64()
	case string:
		parsed, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return 0
		}
		return parsed
	default:
		parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(n)), 10, 64)
		if err != nil {
			return 0
		}
		return parsed
	}
}

func valuesEqualAsString(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
