package service

import (
	"context"
	"strings"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// StorageSettingsService implements GetStorageSettingsUseCase, UpdateStorageSettingsUseCase, and TestStorageConnectionUseCase.
type StorageSettingsService struct {
	storageConfigRepo port.StorageConfigRepository
	storageManager    port.StorageManager
}

// NewStorageSettingsService creates a StorageSettingsService.
func NewStorageSettingsService(
	storageConfigRepo port.StorageConfigRepository,
	storageManager port.StorageManager,
) *StorageSettingsService {
	return &StorageSettingsService{
		storageConfigRepo: storageConfigRepo,
		storageManager:    storageManager,
	}
}

// GetSettings returns the persisted storage config, or nil if not configured.
func (s *StorageSettingsService) GetSettings(ctx context.Context) (*domain.StorageConfig, error) {
	return s.storageConfigRepo.Find(ctx)
}

// Update saves updated storage configuration, preserving existing secrets when omitted, and refreshes the storage manager.
func (s *StorageSettingsService) Update(ctx context.Context, cmd port.UpdateStorageSettingsCommand) (*domain.StorageConfig, error) {
	existing, err := s.storageConfigRepo.Find(ctx)
	if err != nil {
		return nil, err
	}

	var cfg *domain.StorageConfig
	switch cmd.StorageType {
	case domain.StorageTypeLocal:
		if cmd.LocalPath == nil {
			return nil, domain.NewBadRequestError("Local path is required for LOCAL storage")
		}
		cfg, err = domain.NewLocalStorageConfig(*cmd.LocalPath)

	case domain.StorageTypeS3:
		if cmd.S3Bucket == nil {
			return nil, domain.NewBadRequestError("S3 bucket is required for S3 storage")
		}
		if cmd.S3Region == nil {
			return nil, domain.NewBadRequestError("S3 region is required for S3 storage")
		}
		accessKey := nonBlankPtr(cmd.S3AccessKey)
		if accessKey == nil && existing != nil {
			accessKey = existing.S3AccessKey
		}
		secretKey := nonBlankPtr(cmd.S3SecretKey)
		if secretKey == nil && existing != nil {
			secretKey = existing.S3SecretKey
		}
		cfg, err = domain.NewS3StorageConfig(*cmd.S3Bucket, *cmd.S3Region, cmd.S3Endpoint, accessKey, secretKey)

	case domain.StorageTypeSMB:
		if cmd.SMBHost == nil {
			return nil, domain.NewBadRequestError("SMB host is required for SMB storage")
		}
		if cmd.SMBShare == nil {
			return nil, domain.NewBadRequestError("SMB share is required for SMB storage")
		}
		smbDomain := nonBlankTrimPtr(cmd.SMBDomain)
		smbUsername := nonBlankTrimPtr(cmd.SMBUsername)
		var smbPassword *string
		if smbUsername != nil {
			if cmd.SMBPassword != nil && *cmd.SMBPassword != "" {
				p := *cmd.SMBPassword
				smbPassword = &p
			} else if existing != nil &&
				existing.Type == domain.StorageTypeSMB &&
				strPtrEqual(existing.SMBUsername, smbUsername) &&
				strPtrEqual(existing.SMBDomain, smbDomain) {
				smbPassword = existing.SMBPassword
			}
		}
		cfg, err = domain.NewSMBStorageConfig(*cmd.SMBHost, *cmd.SMBShare, cmd.SMBPort, cmd.SMBPath, smbDomain, smbUsername, smbPassword)

	default:
		return nil, domain.NewBadRequestError("Invalid storage type: " + string(cmd.StorageType))
	}

	if err != nil {
		return nil, err
	}

	saved, err := s.storageConfigRepo.Save(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s.storageManager.Refresh()
	return saved, nil
}

// Test tests the active storage provider connection.
func (s *StorageSettingsService) Test(ctx context.Context) (bool, error) {
	return s.storageManager.TestConnection(ctx)
}

func nonBlankPtr(s *string) *string {
	if s == nil || strings.TrimSpace(*s) == "" {
		return nil
	}
	v := *s
	return &v
}

func nonBlankTrimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func strPtrEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
