package domain

import "github.com/google/uuid"

// UserID uniquely identifies a User.
type UserID string

// NewUserID generates a new random UUID-based UserID.
func NewUserID() UserID {
	return UserID(uuid.NewString())
}

// String returns the string value of UserID.
func (id UserID) String() string {
	return string(id)
}

// DatasourceID uniquely identifies a Datasource.
type DatasourceID string

// NewDatasourceID generates a new random UUID-based DatasourceID.
func NewDatasourceID() DatasourceID {
	return DatasourceID(uuid.NewString())
}

// String returns the string value of DatasourceID.
func (id DatasourceID) String() string {
	return string(id)
}

// SnapshotID uniquely identifies a SnapshotMeta.
type SnapshotID string

// NewSnapshotID generates a new random UUID-based SnapshotID.
func NewSnapshotID() SnapshotID {
	return SnapshotID(uuid.NewString())
}

// String returns the string value of SnapshotID.
func (id SnapshotID) String() string {
	return string(id)
}
