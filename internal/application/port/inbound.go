package port

import (
	"context"
	"time"

	"github.com/clroot/snaplake/internal/domain"
)

// Auth use cases

type LoginCommand struct {
	Username string
	Password string
}

type TokenResult struct {
	Token     string
	ExpiresAt time.Time
}

type LoginUseCase interface {
	Login(ctx context.Context, cmd LoginCommand) (*TokenResult, error)
}

type ChangePasswordCommand struct {
	Username        string
	CurrentPassword string
	NewPassword     string
}

type ChangePasswordUseCase interface {
	ChangePassword(ctx context.Context, cmd ChangePasswordCommand) error
}

// Setup use cases

type InitializeSystemCommand struct {
	AdminUsername string
	AdminPassword string
	StorageType   domain.StorageType
	LocalPath     *string
	S3Bucket      *string
	S3Region      *string
	S3Endpoint    *string
	S3AccessKey   *string
	S3SecretKey   *string
	SMBHost       *string
	SMBPort       *int
	SMBShare      *string
	SMBPath       *string
	SMBDomain     *string
	SMBUsername   *string
	SMBPassword   *string
}

type InitializeSystemUseCase interface {
	Initialize(ctx context.Context, cmd InitializeSystemCommand) error
}

type SetupStatus struct {
	Initialized bool
}

type GetSetupStatusUseCase interface {
	GetStatus(ctx context.Context) (*SetupStatus, error)
}

// Datasource use cases

type RegisterDatasourceCommand struct {
	Name            string
	Type            domain.DatabaseType
	Host            string
	Port            int
	Database        string
	Username        string
	Password        string
	Schemas         []string
	CronExpression  *string
	RetentionPolicy domain.RetentionPolicy
	IncludedTables  map[string][]string
}

type RegisterDatasourceUseCase interface {
	Register(ctx context.Context, cmd RegisterDatasourceCommand) (*domain.Datasource, error)
}

type UpdateDatasourceCommand struct {
	Name            string
	Type            domain.DatabaseType
	Host            string
	Port            int
	Database        string
	Username        string
	Password        *string
	Schemas         []string
	CronExpression  *string
	RetentionPolicy domain.RetentionPolicy
	IncludedTables  map[string][]string
}

type UpdateDatasourceUseCase interface {
	Update(ctx context.Context, id domain.DatasourceID, cmd UpdateDatasourceCommand) (*domain.Datasource, error)
}

type DeleteDatasourceUseCase interface {
	Delete(ctx context.Context, id domain.DatasourceID) error
}

type GetDatasourceUseCase interface {
	GetByID(ctx context.Context, id domain.DatasourceID) (*domain.Datasource, error)
	GetAll(ctx context.Context) ([]*domain.Datasource, error)
}

type TestDatasourceConnectionUseCase interface {
	Test(ctx context.Context, id domain.DatasourceID) (*ConnectionTestResult, error)
}

type ListDatasourceTablesUseCase interface {
	ListTables(ctx context.Context, datasourceID domain.DatasourceID) (map[string][]string, error)
}

// Snapshot use cases

type TakeSnapshotUseCase interface {
	TakeSnapshot(ctx context.Context, datasourceID domain.DatasourceID) (*domain.SnapshotMeta, error)
}

type GetSnapshotUseCase interface {
	GetByID(ctx context.Context, id domain.SnapshotID) (*domain.SnapshotMeta, error)
	GetAll(ctx context.Context) ([]*domain.SnapshotMeta, error)
	GetByDatasourceID(ctx context.Context, datasourceID domain.DatasourceID) ([]*domain.SnapshotMeta, error)
}

type DeleteSnapshotUseCase interface {
	Delete(ctx context.Context, id domain.SnapshotID) error
}

type RecoverOrphanedSnapshotsUseCase interface {
	RecoverAll(ctx context.Context) (int, error)
	RecoverStale(ctx context.Context) (int, error)
}

type UpdateSnapshotMetadataCommand struct {
	SnapshotID domain.SnapshotID
	Tags       []string
	Memo       *string
}

type UpdateSnapshotMetadataUseCase interface {
	UpdateMetadata(ctx context.Context, cmd UpdateSnapshotMetadataCommand) (*domain.SnapshotMeta, error)
}

// Query use cases

type AliasedSnapshot struct {
	SnapshotID domain.SnapshotID
	Alias      string
}

type SnapshotContext struct {
	Snapshots []AliasedSnapshot
}

type ExecuteQueryCommand struct {
	SQL     string
	Limit   int
	Offset  int
	Context *SnapshotContext
}

type ExecuteQueryUseCase interface {
	ExecuteQuery(ctx context.Context, cmd ExecuteQueryCommand) (*QueryResult, error)
}

type DescribeTableUseCase interface {
	Describe(ctx context.Context, snapshotID domain.SnapshotID, tableName string) ([]ColumnSchema, error)
	DescribeAll(ctx context.Context, snapshotID domain.SnapshotID) (map[string][]ColumnSchema, error)
}

type PreviewTableCommand struct {
	SnapshotID domain.SnapshotID
	TableName  string
	Where      *string
	OrderBy    *string
	Limit      int
	Offset     int
}

type PreviewTableUseCase interface {
	Preview(ctx context.Context, cmd PreviewTableCommand) (*QueryResult, error)
}

// Compare use cases

type ColumnStat struct {
	Column             string
	LeftDistinctCount  int64
	RightDistinctCount int64
	LeftNullCount      int64
	RightNullCount     int64
}

type StatsResult struct {
	LeftRowCount  int64
	RightRowCount int64
	ColumnStats   []ColumnStat
}

type CompareStatsCommand struct {
	LeftSnapshotID  domain.SnapshotID
	RightSnapshotID domain.SnapshotID
	TableName       string
}

type CompareStatsUseCase interface {
	CompareStats(ctx context.Context, cmd CompareStatsCommand) (*StatsResult, error)
}

type CompareRowsCommand struct {
	LeftSnapshotID  domain.SnapshotID
	RightSnapshotID domain.SnapshotID
	TableName       string
	Limit           int
	Offset          int
}

type RowsCompareResult struct {
	Added   *QueryResult
	Removed *QueryResult
}

type CompareRowsUseCase interface {
	CompareRows(ctx context.Context, cmd CompareRowsCommand) (*RowsCompareResult, error)
}

type CompareDiffCommand struct {
	LeftSnapshotID  domain.SnapshotID
	RightSnapshotID domain.SnapshotID
	TableName       string
	PrimaryKeys     []string
	Limit           int
	Offset          int
}

type CompareDiffUseCase interface {
	CompareDiff(ctx context.Context, cmd CompareDiffCommand) (*QueryResult, error)
}

type DiffType string

const (
	DiffTypeAdded   DiffType = "ADDED"
	DiffTypeRemoved DiffType = "REMOVED"
	DiffTypeChanged DiffType = "CHANGED"
)

type DiffRow struct {
	DiffType       DiffType
	Values         []any
	Left           []any
	Right          []any
	ChangedColumns []int
}

type DiffSummary struct {
	Added   int64
	Removed int64
	Changed int64
}

type UnifiedDiffResult struct {
	Columns     []ColumnSchema
	PrimaryKeys []string
	Rows        []DiffRow
	TotalRows   int64
	Summary     DiffSummary
}

type CompareUnifiedDiffCommand struct {
	LeftSnapshotID  domain.SnapshotID
	RightSnapshotID domain.SnapshotID
	TableName       string
	Limit           int
	Offset          int
}

type CompareUnifiedDiffUseCase interface {
	CompareUnifiedDiff(ctx context.Context, cmd CompareUnifiedDiffCommand) (*UnifiedDiffResult, error)
}

type ColumnInfo struct {
	Name string
	Type string
}

type ColumnTypeChange struct {
	Name      string
	LeftType  string
	RightType string
}

type TableSchemaChange struct {
	TableName          string
	ColumnsAdded       []ColumnInfo
	ColumnsRemoved     []ColumnInfo
	ColumnsTypeChanged []ColumnTypeChange
}

type SchemaChangeResult struct {
	TablesAdded     []string
	TablesRemoved   []string
	TablesModified  []TableSchemaChange
	TablesUnchanged []string
}

type CompareSchemaCommand struct {
	LeftSnapshotID  domain.SnapshotID
	RightSnapshotID domain.SnapshotID
}

type CompareSchemaUseCase interface {
	CompareSchema(ctx context.Context, cmd CompareSchemaCommand) (*SchemaChangeResult, error)
}

// Storage settings use cases

type GetStorageSettingsUseCase interface {
	GetSettings(ctx context.Context) (*domain.StorageConfig, error)
}

type UpdateStorageSettingsCommand struct {
	StorageType domain.StorageType
	LocalPath   *string
	S3Bucket    *string
	S3Region    *string
	S3Endpoint  *string
	S3AccessKey *string
	S3SecretKey *string
	SMBHost     *string
	SMBPort     *int
	SMBShare    *string
	SMBPath     *string
	SMBDomain   *string
	SMBUsername *string
	SMBPassword *string
}

type UpdateStorageSettingsUseCase interface {
	Update(ctx context.Context, cmd UpdateStorageSettingsCommand) (*domain.StorageConfig, error)
}

type TestStorageConnectionUseCase interface {
	Test(ctx context.Context) (bool, error)
}
