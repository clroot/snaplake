package domain

import (
	"fmt"
	"strings"
	"time"
)

// DatabaseType represents supported external database engines.
type DatabaseType string

const (
	DatabaseTypePostgreSQL DatabaseType = "POSTGRESQL"
	DatabaseTypeMySQL      DatabaseType = "MYSQL"
)

// ParseDatabaseType parses a case-insensitive database type string.
func ParseDatabaseType(raw string) (DatabaseType, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case string(DatabaseTypePostgreSQL):
		return DatabaseTypePostgreSQL, nil
	case string(DatabaseTypeMySQL):
		return DatabaseTypeMySQL, nil
	default:
		return "", NewBadRequestError(fmt.Sprintf("Invalid database type: %s", raw))
	}
}

// RetentionPolicy configures how many daily/monthly snapshots are kept per datasource.
type RetentionPolicy struct {
	DailyMaxCount   int
	MonthlyMaxCount int
}

// NewRetentionPolicy validates and constructs a RetentionPolicy.
func NewRetentionPolicy(dailyMaxCount, monthlyMaxCount int) (RetentionPolicy, error) {
	if dailyMaxCount < 0 {
		return RetentionPolicy{}, NewBadRequestError("dailyMaxCount must be non-negative")
	}
	if monthlyMaxCount < 0 {
		return RetentionPolicy{}, NewBadRequestError("monthlyMaxCount must be non-negative")
	}
	return RetentionPolicy{
		DailyMaxCount:   dailyMaxCount,
		MonthlyMaxCount: monthlyMaxCount,
	}, nil
}

// Datasource represents a configured database connection for snapshotting.
type Datasource struct {
	ID                DatasourceID
	Name              string
	Type              DatabaseType
	Host              string
	Port              int
	Database          string
	Username          string
	EncryptedPassword string
	Schemas           []string
	CronExpression    *string
	RetentionPolicy   RetentionPolicy
	IncludedTables    map[string][]string
	Enabled           bool
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ValidateDatasourceFields validates datasource configuration invariants.
func ValidateDatasourceFields(
	name string,
	host string,
	port int,
	database string,
	username string,
	schemas []string,
	policy RetentionPolicy,
) error {
	if strings.TrimSpace(name) == "" {
		return NewBadRequestError("Datasource name must not be blank")
	}
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, `\`) {
		return NewBadRequestError(`Datasource name must not contain path characters (/, \, ..)`)
	}
	if strings.TrimSpace(host) == "" {
		return NewBadRequestError("Host must not be blank")
	}
	if port < 1 || port > 65535 {
		return NewBadRequestError("Port must be between 1 and 65535")
	}
	if strings.TrimSpace(database) == "" {
		return NewBadRequestError("Database name must not be blank")
	}
	if strings.TrimSpace(username) == "" {
		return NewBadRequestError("Username must not be blank")
	}
	if len(schemas) == 0 {
		return NewBadRequestError("At least one schema is required")
	}
	if policy.DailyMaxCount < 0 {
		return NewBadRequestError("dailyMaxCount must be non-negative")
	}
	if policy.MonthlyMaxCount < 0 {
		return NewBadRequestError("monthlyMaxCount must be non-negative")
	}
	return nil
}

// NewDatasource validates and creates a new enabled Datasource.
func NewDatasource(
	name string,
	dbType DatabaseType,
	host string,
	port int,
	database string,
	username string,
	encryptedPassword string,
	schemas []string,
	cronExpression *string,
	retentionPolicy RetentionPolicy,
	includedTables map[string][]string,
) (*Datasource, error) {
	if err := ValidateDatasourceFields(name, host, port, database, username, schemas, retentionPolicy); err != nil {
		return nil, err
	}
	if includedTables == nil {
		includedTables = map[string][]string{}
	}
	now := time.Now().UTC()
	return &Datasource{
		ID:                NewDatasourceID(),
		Name:              strings.TrimSpace(name),
		Type:              dbType,
		Host:              strings.TrimSpace(host),
		Port:              port,
		Database:          strings.TrimSpace(database),
		Username:          strings.TrimSpace(username),
		EncryptedPassword: encryptedPassword,
		Schemas:           append([]string(nil), schemas...),
		CronExpression:    cronExpression,
		RetentionPolicy:   retentionPolicy,
		IncludedTables:    cloneIncludedTables(includedTables),
		Enabled:           true,
		CreatedAt:         now,
		UpdatedAt:         now,
	}, nil
}

// ReconstituteDatasource rebuilds a Datasource from persisted storage.
func ReconstituteDatasource(
	id DatasourceID,
	name string,
	dbType DatabaseType,
	host string,
	port int,
	database string,
	username string,
	encryptedPassword string,
	schemas []string,
	cronExpression *string,
	retentionPolicy RetentionPolicy,
	includedTables map[string][]string,
	enabled bool,
	createdAt time.Time,
	updatedAt time.Time,
) *Datasource {
	if schemas == nil {
		schemas = []string{}
	}
	if includedTables == nil {
		includedTables = map[string][]string{}
	}
	return &Datasource{
		ID:                id,
		Name:              name,
		Type:              dbType,
		Host:              host,
		Port:              port,
		Database:          database,
		Username:          username,
		EncryptedPassword: encryptedPassword,
		Schemas:           schemas,
		CronExpression:    cronExpression,
		RetentionPolicy:   retentionPolicy,
		IncludedTables:    includedTables,
		Enabled:           enabled,
		CreatedAt:         createdAt,
		UpdatedAt:         updatedAt,
	}
}

// Disable marks the datasource as disabled.
func (d *Datasource) Disable() {
	d.Enabled = false
	d.UpdatedAt = time.Now().UTC()
}

// Enable marks the datasource as enabled.
func (d *Datasource) Enable() {
	d.Enabled = true
	d.UpdatedAt = time.Now().UTC()
}

func cloneIncludedTables(src map[string][]string) map[string][]string {
	dst := make(map[string][]string, len(src))
	for k, v := range src {
		cp := make([]string, len(v))
		copy(cp, v)
		dst[k] = cp
	}
	return dst
}
