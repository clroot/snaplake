package domain

import "fmt"

// Error codes matching the API error contract.
const (
	ErrCodeSystemAlreadyInitialized  = "SYSTEM_ALREADY_INITIALIZED"
	ErrCodeDatasourceNotFound        = "DATASOURCE_NOT_FOUND"
	ErrCodeSnapshotNotFound          = "SNAPSHOT_NOT_FOUND"
	ErrCodeSnapshotAlreadyRunning    = "SNAPSHOT_ALREADY_RUNNING"
	ErrCodeDatasourceConnectionFailed = "DATASOURCE_CONNECTION_FAILED"
	ErrCodeStorageConnectionFailed   = "STORAGE_CONNECTION_FAILED"
	ErrCodeInvalidCredentials        = "INVALID_CREDENTIALS"
	ErrCodeQueryExecutionFailed      = "QUERY_EXECUTION_FAILED"
	ErrCodeBadRequest                = "BAD_REQUEST"
	ErrCodeValidationError           = "VALIDATION_ERROR"
)

// DomainError represents a domain-level error with a machine-readable code.
type DomainError struct {
	Code    string
	Message string
}

func (e *DomainError) Error() string {
	return e.Message
}

// NewSystemAlreadyInitializedError creates a SYSTEM_ALREADY_INITIALIZED error.
func NewSystemAlreadyInitializedError() *DomainError {
	return &DomainError{
		Code:    ErrCodeSystemAlreadyInitialized,
		Message: "System has already been initialized",
	}
}

// NewDatasourceNotFoundError creates a DATASOURCE_NOT_FOUND error.
func NewDatasourceNotFoundError(id DatasourceID) *DomainError {
	return &DomainError{
		Code:    ErrCodeDatasourceNotFound,
		Message: fmt.Sprintf("Datasource not found: %s", id),
	}
}

// NewSnapshotNotFoundError creates a SNAPSHOT_NOT_FOUND error.
func NewSnapshotNotFoundError(id SnapshotID) *DomainError {
	return &DomainError{
		Code:    ErrCodeSnapshotNotFound,
		Message: fmt.Sprintf("Snapshot not found: %s", id),
	}
}

// NewSnapshotAlreadyRunningError creates a SNAPSHOT_ALREADY_RUNNING error.
func NewSnapshotAlreadyRunningError(id DatasourceID) *DomainError {
	return &DomainError{
		Code:    ErrCodeSnapshotAlreadyRunning,
		Message: fmt.Sprintf("A snapshot is already running for datasource: %s", id),
	}
}

// NewDatasourceConnectionFailedError creates a DATASOURCE_CONNECTION_FAILED error.
func NewDatasourceConnectionFailedError(name, cause string) *DomainError {
	return &DomainError{
		Code:    ErrCodeDatasourceConnectionFailed,
		Message: fmt.Sprintf("Failed to connect to datasource '%s': %s", name, cause),
	}
}

// NewStorageConnectionFailedError creates a STORAGE_CONNECTION_FAILED error.
func NewStorageConnectionFailedError(cause string) *DomainError {
	return &DomainError{
		Code:    ErrCodeStorageConnectionFailed,
		Message: fmt.Sprintf("Failed to connect to storage: %s", cause),
	}
}

// NewInvalidCredentialsError creates an INVALID_CREDENTIALS error.
func NewInvalidCredentialsError() *DomainError {
	return &DomainError{
		Code:    ErrCodeInvalidCredentials,
		Message: "Invalid username or password",
	}
}

// NewQueryExecutionFailedError creates a QUERY_EXECUTION_FAILED error.
func NewQueryExecutionFailedError(cause string) *DomainError {
	return &DomainError{
		Code:    ErrCodeQueryExecutionFailed,
		Message: cause,
	}
}

// BadRequestError represents invalid input or illegal argument errors mapped to HTTP 400.
type BadRequestError struct {
	Message string
}

func (e *BadRequestError) Error() string {
	return e.Message
}

// NewBadRequestError creates a BadRequestError with the given message.
func NewBadRequestError(message string) *BadRequestError {
	return &BadRequestError{Message: message}
}

// ValidationError represents field-level request validation failures mapped to HTTP 400.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return "입력값이 올바르지 않습니다"
}

// NewValidationError creates a ValidationError from field error messages.
func NewValidationError(fields map[string]string) *ValidationError {
	return &ValidationError{Fields: fields}
}
