package port

import (
	"context"
	"database/sql"
	"time"

	"github.com/clroot/snaplake/internal/domain"
)

// Persistence ports

type UserRepository interface {
	Save(ctx context.Context, user *domain.User) (*domain.User, error)
	FindByUsername(ctx context.Context, username string) (*domain.User, error)
	ExistsAny(ctx context.Context) (bool, error)
}

type DatasourceRepository interface {
	Save(ctx context.Context, ds *domain.Datasource) (*domain.Datasource, error)
	DeleteByID(ctx context.Context, id domain.DatasourceID) error
	FindByID(ctx context.Context, id domain.DatasourceID) (*domain.Datasource, error)
	FindAll(ctx context.Context) ([]*domain.Datasource, error)
	FindAllEnabled(ctx context.Context) ([]*domain.Datasource, error)
}

type StorageConfigRepository interface {
	Save(ctx context.Context, cfg *domain.StorageConfig) (*domain.StorageConfig, error)
	Find(ctx context.Context) (*domain.StorageConfig, error)
}

type SnapshotRepository interface {
	Save(ctx context.Context, snapshot *domain.SnapshotMeta) (*domain.SnapshotMeta, error)
	FindByID(ctx context.Context, id domain.SnapshotID) (*domain.SnapshotMeta, error)
	FindByDatasourceID(ctx context.Context, datasourceID domain.DatasourceID) ([]*domain.SnapshotMeta, error)
	FindByDatasourceIDAndStatus(ctx context.Context, datasourceID domain.DatasourceID, status domain.SnapshotStatus) (*domain.SnapshotMeta, error)
	FindAllByStatus(ctx context.Context, status domain.SnapshotStatus) ([]*domain.SnapshotMeta, error)
	FindAll(ctx context.Context) ([]*domain.SnapshotMeta, error)
	DeleteByID(ctx context.Context, id domain.SnapshotID) error
}

// Security & Crypto ports

type EncryptionPort interface {
	Encrypt(plainText string) (string, error)
	Decrypt(cipherText string) (string, error)
}

type PasswordHasher interface {
	Hash(password string) (string, error)
	Verify(password, encodedHash string) (bool, error)
}

type TokenProvider interface {
	GenerateToken(username string) (token string, expiresAt time.Time, err error)
	ValidateToken(token string) (username string, ok bool)
}

// External Database Dialect & Parquet ports

type TableInfo struct {
	Schema string
	Name   string
}

type ConnectionTestResult struct {
	Success bool
	Message string
}

type DatabaseDialect interface {
	Type() domain.DatabaseType
	Open(ds *domain.Datasource, decryptedPassword string) (*sql.DB, error)
	QuoteIdentifier(name string) string
	ListTables(ctx context.Context, db *sql.DB, schema string) ([]TableInfo, error)
	ListPrimaryKeys(ctx context.Context, db *sql.DB, schema, table string) ([]string, error)
	TestConnection(ctx context.Context, ds *domain.Datasource, decryptedPassword string) *ConnectionTestResult
}

type DatabaseDialectRegistry interface {
	GetDialect(dbType domain.DatabaseType) (DatabaseDialect, error)
}

type ParquetWriteResult struct {
	Data     []byte
	RowCount int64
}

type ParquetWriter interface {
	WriteRowsToParquet(ctx context.Context, rows *sql.Rows) (*ParquetWriteResult, error)
}

// Query engine ports

type ColumnSchema struct {
	Name string
	Type string
}

type QueryResult struct {
	Columns   []ColumnSchema
	Rows      [][]any
	TotalRows int64
}

type QueryEngine interface {
	ExecuteQuery(ctx context.Context, sqlStr string, storageConfig *domain.StorageConfig, limit, offset int, viewSetupSQL []string) (*QueryResult, error)
	DescribeTable(ctx context.Context, uri string, storageConfig *domain.StorageConfig) ([]ColumnSchema, error)
	CountRows(ctx context.Context, uri string, storageConfig *domain.StorageConfig) (int64, error)
	PreviewTable(ctx context.Context, uri string, storageConfig *domain.StorageConfig, where, orderBy *string, limit, offset int) (*QueryResult, error)
}

// Storage ports

type CacheInfo struct {
	FileCount      int64
	TotalSizeBytes int64
}

type StorageProvider interface {
	Write(ctx context.Context, path string, data []byte) error
	Read(ctx context.Context, path string) ([]byte, error)
	List(ctx context.Context, prefix string) ([]string, error)
	Delete(ctx context.Context, path string) error
	DeleteAll(ctx context.Context, prefix string) error
	Exists(ctx context.Context, path string) (bool, error)
	GetURI(ctx context.Context, path string) (string, error)
	TestConnection(ctx context.Context) (bool, error)
	DownloadToFile(ctx context.Context, path, destination string) error
}

type StorageManager interface {
	StorageProvider
	Refresh()
	ClearCache() error
	GetCacheInfo() (*CacheInfo, error)
	TestAdhocConfig(ctx context.Context, cfg *domain.StorageConfig) (bool, error)
}

// Scheduler ports

type ScheduledTaskInfo struct {
	DatasourceID      domain.DatasourceID
	DatasourceName    string
	CronExpression    string
	NextExecutionTime *time.Time
}

type SnapshotScheduler interface {
	Register(ds *domain.Datasource)
	Unregister(datasourceID domain.DatasourceID)
	Reschedule(ds *domain.Datasource)
	ListScheduled() []ScheduledTaskInfo
}
