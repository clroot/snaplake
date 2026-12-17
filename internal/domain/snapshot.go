package domain

import "time"

// SnapshotType distinguishes daily and monthly snapshots.
type SnapshotType string

const (
	SnapshotTypeDaily   SnapshotType = "DAILY"
	SnapshotTypeMonthly SnapshotType = "MONTHLY"
)

// SnapshotStatus represents the execution state of a snapshot.
type SnapshotStatus string

const (
	SnapshotStatusRunning   SnapshotStatus = "RUNNING"
	SnapshotStatusCompleted SnapshotStatus = "COMPLETED"
	SnapshotStatusFailed    SnapshotStatus = "FAILED"
)

// TableMeta describes a captured table inside a snapshot.
type TableMeta struct {
	Schema      string
	Table       string
	RowCount    int64
	SizeBytes   int64
	StoragePath string
	PrimaryKeys []string
}

// SnapshotMeta represents metadata for a single snapshot run.
type SnapshotMeta struct {
	ID             SnapshotID
	DatasourceID   DatasourceID
	DatasourceName string
	SnapshotType   SnapshotType
	SnapshotDate   string // YYYY-MM-DD
	StartedAt      time.Time
	Status         SnapshotStatus
	CompletedAt    *time.Time
	ErrorMessage   *string
	Tags           []string
	Memo           *string
	Tables         []TableMeta
}

// StartSnapshot creates a new RUNNING snapshot for the given datasource and date.
func StartSnapshot(
	datasourceID DatasourceID,
	datasourceName string,
	snapshotType SnapshotType,
	snapshotDate string,
) *SnapshotMeta {
	return &SnapshotMeta{
		ID:             NewSnapshotID(),
		DatasourceID:   datasourceID,
		DatasourceName: datasourceName,
		SnapshotType:   snapshotType,
		SnapshotDate:   snapshotDate,
		StartedAt:      time.Now().UTC(),
		Status:         SnapshotStatusRunning,
		Tags:           []string{},
		Tables:         []TableMeta{},
	}
}

// ReconstituteSnapshot rebuilds a SnapshotMeta from persisted storage.
func ReconstituteSnapshot(
	id SnapshotID,
	datasourceID DatasourceID,
	datasourceName string,
	snapshotType SnapshotType,
	snapshotDate string,
	startedAt time.Time,
	status SnapshotStatus,
	completedAt *time.Time,
	errorMessage *string,
	tags []string,
	memo *string,
	tables []TableMeta,
) *SnapshotMeta {
	if tags == nil {
		tags = []string{}
	}
	if tables == nil {
		tables = []TableMeta{}
	}
	return &SnapshotMeta{
		ID:             id,
		DatasourceID:   datasourceID,
		DatasourceName: datasourceName,
		SnapshotType:   snapshotType,
		SnapshotDate:   snapshotDate,
		StartedAt:      startedAt,
		Status:         status,
		CompletedAt:    completedAt,
		ErrorMessage:   errorMessage,
		Tags:           tags,
		Memo:           memo,
		Tables:         tables,
	}
}

// AddTable appends captured table metadata to a RUNNING snapshot.
func (s *SnapshotMeta) AddTable(table TableMeta) error {
	if s.Status != SnapshotStatusRunning {
		return NewBadRequestError("Cannot add tables to a non-running snapshot")
	}
	if table.PrimaryKeys == nil {
		table.PrimaryKeys = []string{}
	}
	s.Tables = append(s.Tables, table)
	return nil
}

// Complete marks a RUNNING snapshot as COMPLETED.
func (s *SnapshotMeta) Complete() error {
	if s.Status != SnapshotStatusRunning {
		return NewBadRequestError("Only RUNNING snapshots can be completed")
	}
	now := time.Now().UTC()
	s.Status = SnapshotStatusCompleted
	s.CompletedAt = &now
	return nil
}

// Fail marks a RUNNING snapshot as FAILED with an error message.
func (s *SnapshotMeta) Fail(message string) error {
	if s.Status != SnapshotStatusRunning {
		return NewBadRequestError("Only RUNNING snapshots can be marked as failed")
	}
	now := time.Now().UTC()
	s.Status = SnapshotStatusFailed
	s.CompletedAt = &now
	s.ErrorMessage = &message
	return nil
}

// UpdateTags replaces the snapshot tags.
func (s *SnapshotMeta) UpdateTags(tags []string) {
	if tags == nil {
		s.Tags = []string{}
		return
	}
	cp := make([]string, len(tags))
	copy(cp, tags)
	s.Tags = cp
}

// UpdateMemo updates the snapshot memo.
func (s *SnapshotMeta) UpdateMemo(memo *string) {
	s.Memo = memo
}
