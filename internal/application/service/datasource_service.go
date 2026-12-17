package service

import (
	"context"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// DatasourceService implements all datasource management use cases.
type DatasourceService struct {
	repo            port.DatasourceRepository
	encryption      port.EncryptionPort
	dialectRegistry port.DatabaseDialectRegistry
	scheduler       port.SnapshotScheduler
}

// NewDatasourceService creates a DatasourceService.
func NewDatasourceService(
	repo port.DatasourceRepository,
	encryption port.EncryptionPort,
	dialectRegistry port.DatabaseDialectRegistry,
	scheduler port.SnapshotScheduler,
) *DatasourceService {
	return &DatasourceService{
		repo:            repo,
		encryption:      encryption,
		dialectRegistry: dialectRegistry,
		scheduler:       scheduler,
	}
}

// Register creates and schedules a new datasource.
func (s *DatasourceService) Register(ctx context.Context, cmd port.RegisterDatasourceCommand) (*domain.Datasource, error) {
	encrypted, err := s.encryption.Encrypt(cmd.Password)
	if err != nil {
		return nil, err
	}

	ds, err := domain.NewDatasource(
		cmd.Name,
		cmd.Type,
		cmd.Host,
		cmd.Port,
		cmd.Database,
		cmd.Username,
		encrypted,
		cmd.Schemas,
		cmd.CronExpression,
		cmd.RetentionPolicy,
		cmd.IncludedTables,
	)
	if err != nil {
		return nil, err
	}

	saved, err := s.repo.Save(ctx, ds)
	if err != nil {
		return nil, err
	}
	s.scheduler.Register(saved)
	return saved, nil
}

// Update updates an existing datasource and reschedules its cron trigger.
func (s *DatasourceService) Update(ctx context.Context, id domain.DatasourceID, cmd port.UpdateDatasourceCommand) (*domain.Datasource, error) {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, domain.NewDatasourceNotFoundError(id)
	}

	if err := domain.ValidateDatasourceFields(
		cmd.Name,
		cmd.Host,
		cmd.Port,
		cmd.Database,
		cmd.Username,
		cmd.Schemas,
		cmd.RetentionPolicy,
	); err != nil {
		return nil, err
	}

	encryptedPassword := existing.EncryptedPassword
	if cmd.Password != nil {
		encryptedPassword, err = s.encryption.Encrypt(*cmd.Password)
		if err != nil {
			return nil, err
		}
	}

	includedTables := cmd.IncludedTables
	if includedTables == nil {
		includedTables = map[string][]string{}
	}

	updated := domain.ReconstituteDatasource(
		existing.ID,
		cmd.Name,
		cmd.Type,
		cmd.Host,
		cmd.Port,
		cmd.Database,
		cmd.Username,
		encryptedPassword,
		cmd.Schemas,
		cmd.CronExpression,
		cmd.RetentionPolicy,
		includedTables,
		existing.Enabled,
		existing.CreatedAt,
		time.Now().UTC(),
	)

	saved, err := s.repo.Save(ctx, updated)
	if err != nil {
		return nil, err
	}
	s.scheduler.Reschedule(saved)
	return saved, nil
}

// Delete unregisters the datasource schedule and deletes it.
func (s *DatasourceService) Delete(ctx context.Context, id domain.DatasourceID) error {
	existing, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if existing == nil {
		return domain.NewDatasourceNotFoundError(id)
	}
	s.scheduler.Unregister(existing.ID)
	return s.repo.DeleteByID(ctx, existing.ID)
}

// GetByID retrieves a datasource by ID.
func (s *DatasourceService) GetByID(ctx context.Context, id domain.DatasourceID) (*domain.Datasource, error) {
	ds, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if ds == nil {
		return nil, domain.NewDatasourceNotFoundError(id)
	}
	return ds, nil
}

// GetAll retrieves all datasources.
func (s *DatasourceService) GetAll(ctx context.Context) ([]*domain.Datasource, error) {
	return s.repo.FindAll(ctx)
}

// Test tests connectivity to the datasource.
func (s *DatasourceService) Test(ctx context.Context, id domain.DatasourceID) (*port.ConnectionTestResult, error) {
	ds, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	dialect, err := s.dialectRegistry.GetDialect(ds.Type)
	if err != nil {
		return nil, err
	}
	decrypted, err := s.encryption.Decrypt(ds.EncryptedPassword)
	if err != nil {
		return nil, err
	}
	return dialect.TestConnection(ctx, ds, decrypted), nil
}

// ListTables lists tables grouped by schema for the datasource.
func (s *DatasourceService) ListTables(ctx context.Context, datasourceID domain.DatasourceID) (map[string][]string, error) {
	ds, err := s.GetByID(ctx, datasourceID)
	if err != nil {
		return nil, err
	}
	dialect, err := s.dialectRegistry.GetDialect(ds.Type)
	if err != nil {
		return nil, err
	}
	decrypted, err := s.encryption.Decrypt(ds.EncryptedPassword)
	if err != nil {
		return nil, err
	}

	db, err := dialect.Open(ds, decrypted)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	result := make(map[string][]string, len(ds.Schemas))
	for _, schema := range ds.Schemas {
		tables, err := dialect.ListTables(ctx, db, schema)
		if err != nil {
			return nil, err
		}
		names := make([]string, len(tables))
		for i, t := range tables {
			names[i] = t.Name
		}
		result[schema] = names
	}
	return result, nil
}
