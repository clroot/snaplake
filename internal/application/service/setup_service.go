package service

import (
	"context"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

// SetupService implements InitializeSystemUseCase and GetSetupStatusUseCase.
type SetupService struct {
	userRepo          port.UserRepository
	storageConfigRepo port.StorageConfigRepository
	passwordHasher    port.PasswordHasher
}

// NewSetupService creates a SetupService.
func NewSetupService(
	userRepo port.UserRepository,
	storageConfigRepo port.StorageConfigRepository,
	passwordHasher port.PasswordHasher,
) *SetupService {
	return &SetupService{
		userRepo:          userRepo,
		storageConfigRepo: storageConfigRepo,
		passwordHasher:    passwordHasher,
	}
}

// Initialize creates the initial admin user and storage configuration.
func (s *SetupService) Initialize(ctx context.Context, cmd port.InitializeSystemCommand) error {
	exists, err := s.userRepo.ExistsAny(ctx)
	if err != nil {
		return err
	}
	if exists {
		return domain.NewSystemAlreadyInitializedError()
	}

	storageCfg, err := buildStorageConfigFromCommand(
		cmd.StorageType,
		cmd.LocalPath,
		cmd.S3Bucket, cmd.S3Region, cmd.S3Endpoint, cmd.S3AccessKey, cmd.S3SecretKey,
		cmd.SMBHost, cmd.SMBPort, cmd.SMBShare, cmd.SMBPath, cmd.SMBDomain, cmd.SMBUsername, cmd.SMBPassword,
	)
	if err != nil {
		return err
	}

	hash, err := s.passwordHasher.Hash(cmd.AdminPassword)
	if err != nil {
		return err
	}

	user, err := domain.NewUser(cmd.AdminUsername, hash)
	if err != nil {
		return err
	}

	if _, err := s.userRepo.Save(ctx, user); err != nil {
		return err
	}
	if _, err := s.storageConfigRepo.Save(ctx, storageCfg); err != nil {
		return err
	}
	return nil
}

// GetStatus returns whether the system has already been initialized.
func (s *SetupService) GetStatus(ctx context.Context) (*port.SetupStatus, error) {
	initialized, err := s.userRepo.ExistsAny(ctx)
	if err != nil {
		return nil, err
	}
	return &port.SetupStatus{Initialized: initialized}, nil
}

func buildStorageConfigFromCommand(
	storageType domain.StorageType,
	localPath *string,
	s3Bucket, s3Region, s3Endpoint, s3AccessKey, s3SecretKey *string,
	smbHost *string,
	smbPort *int,
	smbShare, smbPath, smbDomain, smbUsername, smbPassword *string,
) (*domain.StorageConfig, error) {
	switch storageType {
	case domain.StorageTypeLocal:
		if localPath == nil {
			return nil, domain.NewBadRequestError("Local path is required for LOCAL storage")
		}
		return domain.NewLocalStorageConfig(*localPath)

	case domain.StorageTypeS3:
		if s3Bucket == nil {
			return nil, domain.NewBadRequestError("S3 bucket is required for S3 storage")
		}
		if s3Region == nil {
			return nil, domain.NewBadRequestError("S3 region is required for S3 storage")
		}
		return domain.NewS3StorageConfig(*s3Bucket, *s3Region, s3Endpoint, s3AccessKey, s3SecretKey)

	case domain.StorageTypeSMB:
		if smbHost == nil {
			return nil, domain.NewBadRequestError("SMB host is required for SMB storage")
		}
		if smbShare == nil {
			return nil, domain.NewBadRequestError("SMB share is required for SMB storage")
		}
		return domain.NewSMBStorageConfig(*smbHost, *smbShare, smbPort, smbPath, smbDomain, smbUsername, smbPassword)

	default:
		return nil, domain.NewBadRequestError("Invalid storage type: " + string(storageType))
	}
}
