package web

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// Validation helpers

func checkNotBlank(fields map[string]string, field, val string) {
	if strings.TrimSpace(val) == "" {
		fields[field] = "must not be blank"
	}
}

func checkMinLen(fields map[string]string, field, val string, min int) {
	if utf8.RuneCountInString(val) < min {
		fields[field] = fmt.Sprintf("size must be at least %d", min)
	}
}

func checkMaxLen(fields map[string]string, field, val string, max int) {
	if utf8.RuneCountInString(val) > max {
		fields[field] = fmt.Sprintf("size must be at most %d", max)
	}
}

func validationResult(fields map[string]string) error {
	if len(fields) > 0 {
		return domain.NewValidationError(fields)
	}
	return nil
}

// Auth DTOs

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (r *LoginRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "username", r.Username)
	checkNotBlank(fields, "password", r.Password)
	checkMinLen(fields, "password", r.Password, 4)
	return validationResult(fields)
}

type LoginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (r *ChangePasswordRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "currentPassword", r.CurrentPassword)
	checkNotBlank(fields, "newPassword", r.NewPassword)
	checkMinLen(fields, "newPassword", r.NewPassword, 4)
	return validationResult(fields)
}

// Setup DTOs

type InitializeRequest struct {
	AdminUsername string  `json:"adminUsername"`
	AdminPassword string  `json:"adminPassword"`
	StorageType   string  `json:"storageType"`
	LocalPath     *string `json:"localPath"`
	S3Bucket      *string `json:"s3Bucket"`
	S3Region      *string `json:"s3Region"`
	S3Endpoint    *string `json:"s3Endpoint"`
	S3AccessKey   *string `json:"s3AccessKey"`
	S3SecretKey   *string `json:"s3SecretKey"`
	SMBHost       *string `json:"smbHost"`
	SMBPort       *int    `json:"smbPort"`
	SMBShare      *string `json:"smbShare"`
	SMBPath       *string `json:"smbPath"`
	SMBDomain     *string `json:"smbDomain"`
	SMBUsername   *string `json:"smbUsername"`
	SMBPassword   *string `json:"smbPassword"`
}

func (r *InitializeRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "adminUsername", r.AdminUsername)
	checkNotBlank(fields, "adminPassword", r.AdminPassword)
	checkMinLen(fields, "adminPassword", r.AdminPassword, 4)
	checkNotBlank(fields, "storageType", r.StorageType)
	return validationResult(fields)
}

type SetupStatusResponse struct {
	Initialized bool `json:"initialized"`
}

type TestStorageRequest struct {
	StorageType string  `json:"storageType"`
	LocalPath   *string `json:"localPath"`
	S3Bucket    *string `json:"s3Bucket"`
	S3Region    *string `json:"s3Region"`
	S3Endpoint  *string `json:"s3Endpoint"`
	S3AccessKey *string `json:"s3AccessKey"`
	S3SecretKey *string `json:"s3SecretKey"`
	SMBHost     *string `json:"smbHost"`
	SMBPort     *int    `json:"smbPort"`
	SMBShare    *string `json:"smbShare"`
	SMBPath     *string `json:"smbPath"`
	SMBDomain   *string `json:"smbDomain"`
	SMBUsername *string `json:"smbUsername"`
	SMBPassword *string `json:"smbPassword"`
}

func (r *TestStorageRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "storageType", r.StorageType)
	return validationResult(fields)
}

// Datasource DTOs

type RegisterDatasourceRequest struct {
	Name             string              `json:"name"`
	Type             string              `json:"type"`
	Host             string              `json:"host"`
	Port             int                 `json:"port"`
	Database         string              `json:"database"`
	Username         string              `json:"username"`
	Password         string              `json:"password"`
	Schemas          []string            `json:"schemas"`
	CronExpression   *string             `json:"cronExpression"`
	RetentionDaily   *int                `json:"retentionDaily"`
	RetentionMonthly *int                `json:"retentionMonthly"`
	IncludedTables   map[string][]string `json:"includedTables"`
}

func (r *RegisterDatasourceRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "name", r.Name)
	checkMaxLen(fields, "name", r.Name, 100)
	checkNotBlank(fields, "type", r.Type)
	checkNotBlank(fields, "host", r.Host)
	if r.Port < 1 || r.Port > 65535 {
		fields["port"] = "must be between 1 and 65535"
	}
	checkNotBlank(fields, "database", r.Database)
	checkNotBlank(fields, "username", r.Username)
	checkNotBlank(fields, "password", r.Password)
	if len(r.Schemas) == 0 {
		fields["schemas"] = "must not be empty"
	}
	if r.RetentionDaily != nil && *r.RetentionDaily < 0 {
		fields["retentionDaily"] = "must be greater than or equal to 0"
	}
	if r.RetentionMonthly != nil && *r.RetentionMonthly < 0 {
		fields["retentionMonthly"] = "must be greater than or equal to 0"
	}
	return validationResult(fields)
}

type UpdateDatasourceRequest struct {
	Name             string              `json:"name"`
	Type             string              `json:"type"`
	Host             string              `json:"host"`
	Port             int                 `json:"port"`
	Database         string              `json:"database"`
	Username         string              `json:"username"`
	Password         *string             `json:"password"`
	Schemas          []string            `json:"schemas"`
	CronExpression   *string             `json:"cronExpression"`
	RetentionDaily   *int                `json:"retentionDaily"`
	RetentionMonthly *int                `json:"retentionMonthly"`
	IncludedTables   map[string][]string `json:"includedTables"`
}

func (r *UpdateDatasourceRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "name", r.Name)
	checkMaxLen(fields, "name", r.Name, 100)
	checkNotBlank(fields, "type", r.Type)
	checkNotBlank(fields, "host", r.Host)
	if r.Port < 1 || r.Port > 65535 {
		fields["port"] = "must be between 1 and 65535"
	}
	checkNotBlank(fields, "database", r.Database)
	checkNotBlank(fields, "username", r.Username)
	if len(r.Schemas) == 0 {
		fields["schemas"] = "must not be empty"
	}
	if r.RetentionDaily != nil && *r.RetentionDaily < 0 {
		fields["retentionDaily"] = "must be greater than or equal to 0"
	}
	if r.RetentionMonthly != nil && *r.RetentionMonthly < 0 {
		fields["retentionMonthly"] = "must be greater than or equal to 0"
	}
	return validationResult(fields)
}

type DatasourceResponse struct {
	ID               string              `json:"id"`
	Name             string              `json:"name"`
	Type             string              `json:"type"`
	Host             string              `json:"host"`
	Port             int                 `json:"port"`
	Database         string              `json:"database"`
	Username         string              `json:"username"`
	Schemas          []string            `json:"schemas"`
	CronExpression   *string             `json:"cronExpression"`
	RetentionDaily   int                 `json:"retentionDaily"`
	RetentionMonthly int                 `json:"retentionMonthly"`
	IncludedTables   map[string][]string `json:"includedTables"`
	Enabled          bool                `json:"enabled"`
	CreatedAt        time.Time           `json:"createdAt"`
	UpdatedAt        time.Time           `json:"updatedAt"`
}

func toDatasourceResponse(ds *domain.Datasource) DatasourceResponse {
	schemas := ds.Schemas
	if schemas == nil {
		schemas = []string{}
	}
	included := ds.IncludedTables
	if included == nil {
		included = map[string][]string{}
	}
	return DatasourceResponse{
		ID:               ds.ID.String(),
		Name:             ds.Name,
		Type:             string(ds.Type),
		Host:             ds.Host,
		Port:             ds.Port,
		Database:         ds.Database,
		Username:         ds.Username,
		Schemas:          schemas,
		CronExpression:   ds.CronExpression,
		RetentionDaily:   ds.RetentionPolicy.DailyMaxCount,
		RetentionMonthly: ds.RetentionPolicy.MonthlyMaxCount,
		IncludedTables:   included,
		Enabled:          ds.Enabled,
		CreatedAt:        ds.CreatedAt,
		UpdatedAt:        ds.UpdatedAt,
	}
}

type ConnectionTestResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// Snapshot DTOs

type TableMetaResponse struct {
	Schema      string `json:"schema"`
	Table       string `json:"table"`
	RowCount    int64  `json:"rowCount"`
	SizeBytes   int64  `json:"sizeBytes"`
	StoragePath string `json:"storagePath"`
}

type SnapshotResponse struct {
	ID             string              `json:"id"`
	DatasourceID   string              `json:"datasourceId"`
	DatasourceName string              `json:"datasourceName"`
	SnapshotType   string              `json:"snapshotType"`
	SnapshotDate   string              `json:"snapshotDate"`
	Status         string              `json:"status"`
	StartedAt      time.Time           `json:"startedAt"`
	CompletedAt    *time.Time          `json:"completedAt"`
	ErrorMessage   *string             `json:"errorMessage"`
	Tags           []string            `json:"tags"`
	Memo           *string             `json:"memo"`
	Tables         []TableMetaResponse `json:"tables"`
}

func toSnapshotResponse(s *domain.SnapshotMeta) SnapshotResponse {
	tags := s.Tags
	if tags == nil {
		tags = []string{}
	}
	tables := make([]TableMetaResponse, len(s.Tables))
	for i, t := range s.Tables {
		tables[i] = TableMetaResponse{
			Schema:      t.Schema,
			Table:       t.Table,
			RowCount:    t.RowCount,
			SizeBytes:   t.SizeBytes,
			StoragePath: t.StoragePath,
		}
	}
	return SnapshotResponse{
		ID:             s.ID.String(),
		DatasourceID:   s.DatasourceID.String(),
		DatasourceName: s.DatasourceName,
		SnapshotType:   string(s.SnapshotType),
		SnapshotDate:   s.SnapshotDate,
		Status:         string(s.Status),
		StartedAt:      s.StartedAt,
		CompletedAt:    s.CompletedAt,
		ErrorMessage:   s.ErrorMessage,
		Tags:           tags,
		Memo:           s.Memo,
		Tables:         tables,
	}
}

type UpdateSnapshotMetadataRequest struct {
	Tags []string `json:"tags"`
	Memo *string  `json:"memo"`
}

// Query DTOs

type SnapshotEntryRequest struct {
	SnapshotID string `json:"snapshotId"`
	Alias      string `json:"alias"`
}

type SnapshotContextRequest struct {
	Snapshots []SnapshotEntryRequest `json:"snapshots"`
}

type ExecuteQueryRequest struct {
	SQL     string                  `json:"sql"`
	Limit   *int                    `json:"limit"`
	Offset  *int                    `json:"offset"`
	Context *SnapshotContextRequest `json:"context"`
}

func (r *ExecuteQueryRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "sql", r.SQL)
	if r.Limit != nil && (*r.Limit < 1 || *r.Limit > 1000) {
		fields["limit"] = "must be between 1 and 1000"
	}
	if r.Offset != nil && *r.Offset < 0 {
		fields["offset"] = "must be greater than or equal to 0"
	}
	return validationResult(fields)
}

type ColumnSchemaResponse struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type QueryResultResponse struct {
	Columns   []ColumnSchemaResponse `json:"columns"`
	Rows      [][]any                `json:"rows"`
	TotalRows int64                  `json:"totalRows"`
}

func toQueryResultResponse(r *port.QueryResult) QueryResultResponse {
	cols := make([]ColumnSchemaResponse, len(r.Columns))
	for i, c := range r.Columns {
		cols[i] = ColumnSchemaResponse{Name: c.Name, Type: c.Type}
	}
	rows := r.Rows
	if rows == nil {
		rows = [][]any{}
	}
	return QueryResultResponse{
		Columns:   cols,
		Rows:      rows,
		TotalRows: r.TotalRows,
	}
}

type SnapshotSchemaResponse struct {
	Tables map[string][]ColumnSchemaResponse `json:"tables"`
}

func toSnapshotSchemaResponse(schema map[string][]port.ColumnSchema) SnapshotSchemaResponse {
	tables := make(map[string][]ColumnSchemaResponse, len(schema))
	for name, cols := range schema {
		mapped := make([]ColumnSchemaResponse, len(cols))
		for i, c := range cols {
			mapped[i] = ColumnSchemaResponse{Name: c.Name, Type: c.Type}
		}
		tables[name] = mapped
	}
	return SnapshotSchemaResponse{Tables: tables}
}

// Compare DTOs

type CompareStatsRequest struct {
	LeftSnapshotID  string `json:"leftSnapshotId"`
	RightSnapshotID string `json:"rightSnapshotId"`
	TableName       string `json:"tableName"`
}

func (r *CompareStatsRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "leftSnapshotId", r.LeftSnapshotID)
	checkNotBlank(fields, "rightSnapshotId", r.RightSnapshotID)
	checkNotBlank(fields, "tableName", r.TableName)
	return validationResult(fields)
}

type CompareRowsRequest struct {
	LeftSnapshotID  string `json:"leftSnapshotId"`
	RightSnapshotID string `json:"rightSnapshotId"`
	TableName       string `json:"tableName"`
	Limit           *int   `json:"limit"`
	Offset          *int   `json:"offset"`
}

func (r *CompareRowsRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "leftSnapshotId", r.LeftSnapshotID)
	checkNotBlank(fields, "rightSnapshotId", r.RightSnapshotID)
	checkNotBlank(fields, "tableName", r.TableName)
	return validationResult(fields)
}

type CompareDiffRequest struct {
	LeftSnapshotID  string   `json:"leftSnapshotId"`
	RightSnapshotID string   `json:"rightSnapshotId"`
	TableName       string   `json:"tableName"`
	PrimaryKeys     []string `json:"primaryKeys"`
	Limit           *int     `json:"limit"`
	Offset          *int     `json:"offset"`
}

func (r *CompareDiffRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "leftSnapshotId", r.LeftSnapshotID)
	checkNotBlank(fields, "rightSnapshotId", r.RightSnapshotID)
	checkNotBlank(fields, "tableName", r.TableName)
	if len(r.PrimaryKeys) == 0 {
		fields["primaryKeys"] = "must not be empty"
	}
	return validationResult(fields)
}

type UnifiedDiffRequest struct {
	LeftSnapshotID  string `json:"leftSnapshotId"`
	RightSnapshotID string `json:"rightSnapshotId"`
	TableName       string `json:"tableName"`
	Limit           *int   `json:"limit"`
	Offset          *int   `json:"offset"`
}

func (r *UnifiedDiffRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "leftSnapshotId", r.LeftSnapshotID)
	checkNotBlank(fields, "rightSnapshotId", r.RightSnapshotID)
	checkNotBlank(fields, "tableName", r.TableName)
	return validationResult(fields)
}

type CompareSchemaRequest struct {
	LeftSnapshotID  string `json:"leftSnapshotId"`
	RightSnapshotID string `json:"rightSnapshotId"`
}

func (r *CompareSchemaRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "leftSnapshotId", r.LeftSnapshotID)
	checkNotBlank(fields, "rightSnapshotId", r.RightSnapshotID)
	return validationResult(fields)
}

type ColumnStatResponse struct {
	Column             string `json:"column"`
	LeftDistinctCount  int64  `json:"leftDistinctCount"`
	RightDistinctCount int64  `json:"rightDistinctCount"`
	LeftNullCount      int64  `json:"leftNullCount"`
	RightNullCount     int64  `json:"rightNullCount"`
}

type StatsResultResponse struct {
	LeftRowCount  int64                `json:"leftRowCount"`
	RightRowCount int64                `json:"rightRowCount"`
	ColumnStats   []ColumnStatResponse `json:"columnStats"`
}

func toStatsResultResponse(r *port.StatsResult) StatsResultResponse {
	stats := make([]ColumnStatResponse, len(r.ColumnStats))
	for i, cs := range r.ColumnStats {
		stats[i] = ColumnStatResponse{
			Column:             cs.Column,
			LeftDistinctCount:  cs.LeftDistinctCount,
			RightDistinctCount: cs.RightDistinctCount,
			LeftNullCount:      cs.LeftNullCount,
			RightNullCount:     cs.RightNullCount,
		}
	}
	return StatsResultResponse{
		LeftRowCount:  r.LeftRowCount,
		RightRowCount: r.RightRowCount,
		ColumnStats:   stats,
	}
}

type RowsCompareResultResponse struct {
	Added   QueryResultResponse `json:"added"`
	Removed QueryResultResponse `json:"removed"`
}

type DiffSummaryResponse struct {
	Added   int64 `json:"added"`
	Removed int64 `json:"removed"`
	Changed int64 `json:"changed"`
}

type DiffRowResponse struct {
	DiffType       string `json:"diffType"`
	Values         []any  `json:"values,omitempty"`
	Left           []any  `json:"left,omitempty"`
	Right          []any  `json:"right,omitempty"`
	ChangedColumns []int  `json:"changedColumns,omitempty"`
}

type UnifiedDiffResponse struct {
	Columns     []ColumnSchemaResponse `json:"columns"`
	PrimaryKeys []string               `json:"primaryKeys"`
	Rows        []DiffRowResponse      `json:"rows"`
	TotalRows   int64                  `json:"totalRows"`
	Summary     DiffSummaryResponse    `json:"summary"`
}

func toUnifiedDiffResponse(r *port.UnifiedDiffResult) UnifiedDiffResponse {
	cols := make([]ColumnSchemaResponse, len(r.Columns))
	for i, c := range r.Columns {
		cols[i] = ColumnSchemaResponse{Name: c.Name, Type: c.Type}
	}
	pks := r.PrimaryKeys
	if pks == nil {
		pks = []string{}
	}
	rows := make([]DiffRowResponse, len(r.Rows))
	for i, row := range r.Rows {
		switch row.DiffType {
		case port.DiffTypeAdded:
			vals := row.Values
			if vals == nil {
				vals = []any{}
			}
			rows[i] = DiffRowResponse{DiffType: string(port.DiffTypeAdded), Values: vals}
		case port.DiffTypeRemoved:
			vals := row.Values
			if vals == nil {
				vals = []any{}
			}
			rows[i] = DiffRowResponse{DiffType: string(port.DiffTypeRemoved), Values: vals}
		case port.DiffTypeChanged:
			changedCols := row.ChangedColumns
			if changedCols == nil {
				changedCols = []int{}
			}
			rows[i] = DiffRowResponse{
				DiffType:       string(port.DiffTypeChanged),
				Left:           row.Left,
				Right:          row.Right,
				ChangedColumns: changedCols,
			}
		}
	}
	return UnifiedDiffResponse{
		Columns:     cols,
		PrimaryKeys: pks,
		Rows:        rows,
		TotalRows:   r.TotalRows,
		Summary: DiffSummaryResponse{
			Added:   r.Summary.Added,
			Removed: r.Summary.Removed,
			Changed: r.Summary.Changed,
		},
	}
}

type ColumnInfoResponse struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

type ColumnTypeChangeResponse struct {
	Name      string `json:"name"`
	LeftType  string `json:"leftType"`
	RightType string `json:"rightType"`
}

type TableSchemaChangeResponse struct {
	TableName          string                     `json:"tableName"`
	ColumnsAdded       []ColumnInfoResponse       `json:"columnsAdded"`
	ColumnsRemoved     []ColumnInfoResponse       `json:"columnsRemoved"`
	ColumnsTypeChanged []ColumnTypeChangeResponse `json:"columnsTypeChanged"`
}

type SchemaChangeResultResponse struct {
	TablesAdded     []string                    `json:"tablesAdded"`
	TablesRemoved   []string                    `json:"tablesRemoved"`
	TablesModified  []TableSchemaChangeResponse `json:"tablesModified"`
	TablesUnchanged []string                    `json:"tablesUnchanged"`
}

func toSchemaChangeResultResponse(r *port.SchemaChangeResult) SchemaChangeResultResponse {
	added := r.TablesAdded
	if added == nil {
		added = []string{}
	}
	removed := r.TablesRemoved
	if removed == nil {
		removed = []string{}
	}
	unchanged := r.TablesUnchanged
	if unchanged == nil {
		unchanged = []string{}
	}
	modified := make([]TableSchemaChangeResponse, len(r.TablesModified))
	for i, m := range r.TablesModified {
		ca := make([]ColumnInfoResponse, len(m.ColumnsAdded))
		for j, c := range m.ColumnsAdded {
			ca[j] = ColumnInfoResponse{Name: c.Name, Type: c.Type}
		}
		cr := make([]ColumnInfoResponse, len(m.ColumnsRemoved))
		for j, c := range m.ColumnsRemoved {
			cr[j] = ColumnInfoResponse{Name: c.Name, Type: c.Type}
		}
		cc := make([]ColumnTypeChangeResponse, len(m.ColumnsTypeChanged))
		for j, c := range m.ColumnsTypeChanged {
			cc[j] = ColumnTypeChangeResponse{Name: c.Name, LeftType: c.LeftType, RightType: c.RightType}
		}
		modified[i] = TableSchemaChangeResponse{
			TableName:          m.TableName,
			ColumnsAdded:       ca,
			ColumnsRemoved:     cr,
			ColumnsTypeChanged: cc,
		}
	}
	return SchemaChangeResultResponse{
		TablesAdded:     added,
		TablesRemoved:   removed,
		TablesModified:  modified,
		TablesUnchanged: unchanged,
	}
}

// Storage DTOs

type StorageSettingsResponse struct {
	Type        string  `json:"type"`
	LocalPath   *string `json:"localPath"`
	S3Bucket    *string `json:"s3Bucket"`
	S3Region    *string `json:"s3Region"`
	S3Endpoint  *string `json:"s3Endpoint"`
	S3AccessKey *string `json:"s3AccessKey"`
	S3SecretKey *string `json:"s3SecretKey"`
	SMBHost     *string `json:"smbHost"`
	SMBPort     *int    `json:"smbPort"`
	SMBShare    *string `json:"smbShare"`
	SMBPath     *string `json:"smbPath"`
	SMBDomain   *string `json:"smbDomain"`
	SMBUsername *string `json:"smbUsername"`
	SMBPassword *string `json:"smbPassword"`
}

func toStorageSettingsResponse(cfg *domain.StorageConfig) StorageSettingsResponse {
	return StorageSettingsResponse{
		Type:        string(cfg.Type),
		LocalPath:   cfg.LocalPath,
		S3Bucket:    cfg.S3Bucket,
		S3Region:    cfg.S3Region,
		S3Endpoint:  cfg.S3Endpoint,
		S3AccessKey: maskSecretPtr(cfg.S3AccessKey),
		S3SecretKey: maskSecretPtr(cfg.S3SecretKey),
		SMBHost:     cfg.SMBHost,
		SMBPort:     cfg.SMBPort,
		SMBShare:    cfg.SMBShare,
		SMBPath:     cfg.SMBPath,
		SMBDomain:   cfg.SMBDomain,
		SMBUsername: cfg.SMBUsername,
		SMBPassword: maskSecretPtr(cfg.SMBPassword),
	}
}

func maskSecretPtr(s *string) *string {
	if s == nil {
		return nil
	}
	runes := []rune(*s)
	if len(runes) <= 4 {
		masked := "****"
		return &masked
	}
	masked := string(runes[:2]) + strings.Repeat("*", len(runes)-4) + string(runes[len(runes)-2:])
	return &masked
}

type UpdateStorageSettingsRequest struct {
	StorageType string  `json:"storageType"`
	LocalPath   *string `json:"localPath"`
	S3Bucket    *string `json:"s3Bucket"`
	S3Region    *string `json:"s3Region"`
	S3Endpoint  *string `json:"s3Endpoint"`
	S3AccessKey *string `json:"s3AccessKey"`
	S3SecretKey *string `json:"s3SecretKey"`
	SMBHost     *string `json:"smbHost"`
	SMBPort     *int    `json:"smbPort"`
	SMBShare    *string `json:"smbShare"`
	SMBPath     *string `json:"smbPath"`
	SMBDomain   *string `json:"smbDomain"`
	SMBUsername *string `json:"smbUsername"`
	SMBPassword *string `json:"smbPassword"`
}

func (r *UpdateStorageSettingsRequest) Validate() error {
	fields := map[string]string{}
	checkNotBlank(fields, "storageType", r.StorageType)
	return validationResult(fields)
}

type StorageTestResponse struct {
	Success bool `json:"success"`
}

type StorageCacheResponse struct {
	Enabled        bool  `json:"enabled"`
	FileCount      int64 `json:"fileCount"`
	TotalSizeBytes int64 `json:"totalSizeBytes"`
}

func defaultInt(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}
