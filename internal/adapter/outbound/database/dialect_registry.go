package database

import (
	"fmt"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// DialectRegistry maps domain.DatabaseType to DatabaseDialect implementations.
type DialectRegistry struct {
	dialects map[domain.DatabaseType]port.DatabaseDialect
}

// NewDialectRegistry builds a DialectRegistry from the given dialects.
func NewDialectRegistry(dialects ...port.DatabaseDialect) *DialectRegistry {
	m := make(map[domain.DatabaseType]port.DatabaseDialect, len(dialects))
	for _, d := range dialects {
		m[d.Type()] = d
	}
	return &DialectRegistry{dialects: m}
}

// GetDialect returns the dialect for dbType or an error if unsupported.
func (r *DialectRegistry) GetDialect(dbType domain.DatabaseType) (port.DatabaseDialect, error) {
	d, ok := r.dialects[dbType]
	if !ok {
		return nil, fmt.Errorf("no dialect found for database type: %s", dbType)
	}
	return d, nil
}
