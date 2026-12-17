package domain

import (
	"fmt"
	"strings"
)

// StorageType identifies supported snapshot storage backends.
type StorageType string

const (
	StorageTypeLocal StorageType = "LOCAL"
	StorageTypeS3    StorageType = "S3"
	StorageTypeSMB   StorageType = "SMB"
)

// ParseStorageType parses a case-insensitive storage type string.
func ParseStorageType(raw string) (StorageType, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case string(StorageTypeLocal):
		return StorageTypeLocal, nil
	case string(StorageTypeS3):
		return StorageTypeS3, nil
	case string(StorageTypeSMB):
		return StorageTypeSMB, nil
	default:
		return "", NewBadRequestError(fmt.Sprintf("Invalid storage type: %s", raw))
	}
}

// StorageConfig holds settings for local, S3, or SMB storage.
type StorageConfig struct {
	Type        StorageType
	LocalPath   *string
	S3Bucket    *string
	S3Region    *string
	S3Endpoint  *string
	S3AccessKey *string
	S3SecretKey *string
	SMBHost     *string
	SMBPort     *int
	SMBShare    *string
	SMBPath     *string
	SMBDomain   *string
	SMBUsername *string
	SMBPassword *string
}

// NewLocalStorageConfig creates a validated LOCAL StorageConfig.
func NewLocalStorageConfig(path string) (*StorageConfig, error) {
	if strings.TrimSpace(path) == "" {
		return nil, NewBadRequestError("Local path must not be blank")
	}
	return &StorageConfig{
		Type:      StorageTypeLocal,
		LocalPath: &path,
	}, nil
}

// NewS3StorageConfig creates a validated S3 StorageConfig.
func NewS3StorageConfig(bucket, region string, endpoint, accessKey, secretKey *string) (*StorageConfig, error) {
	if strings.TrimSpace(bucket) == "" {
		return nil, NewBadRequestError("S3 bucket must not be blank")
	}
	if strings.TrimSpace(region) == "" {
		return nil, NewBadRequestError("S3 region must not be blank")
	}
	return &StorageConfig{
		Type:        StorageTypeS3,
		S3Bucket:    &bucket,
		S3Region:    &region,
		S3Endpoint:  endpoint,
		S3AccessKey: accessKey,
		S3SecretKey: secretKey,
	}, nil
}

// NewSMBStorageConfig creates a validated SMB StorageConfig matching Kotlin normalization rules.
func NewSMBStorageConfig(
	host string,
	share string,
	port *int,
	path *string,
	domain *string,
	username *string,
	password *string,
) (*StorageConfig, error) {
	normalizedHost := strings.TrimSpace(host)
	normalizedShare := strings.TrimSpace(share)
	normalizedPath := trimToNil(path)
	normalizedDomain := trimToNil(domain)
	normalizedUsername := trimToNil(username)

	if normalizedHost == "" {
		return nil, NewBadRequestError("SMB host must not be blank")
	}
	if normalizedShare == "" {
		return nil, NewBadRequestError("SMB share must not be blank")
	}
	if strings.Contains(normalizedShare, "/") || strings.Contains(normalizedShare, `\`) {
		return nil, NewBadRequestError("SMB share must not contain path separators")
	}
	if port != nil && (*port < 1 || *port > 65535) {
		return nil, NewBadRequestError("SMB port must be between 1 and 65535")
	}
	if normalizedPath != nil {
		segments := strings.FieldsFunc(*normalizedPath, func(r rune) bool {
			return r == '/' || r == '\\'
		})
		for _, seg := range segments {
			if seg == ".." {
				return nil, NewBadRequestError("SMB path must not contain path traversal segments")
			}
		}
	}

	var normalizedPassword *string
	if normalizedUsername != nil && password != nil && *password != "" {
		pw := *password
		normalizedPassword = &pw
	}

	return &StorageConfig{
		Type:        StorageTypeSMB,
		SMBHost:     &normalizedHost,
		SMBPort:     port,
		SMBShare:    &normalizedShare,
		SMBPath:     normalizedPath,
		SMBDomain:   normalizedDomain,
		SMBUsername: normalizedUsername,
		SMBPassword: normalizedPassword,
	}, nil
}

// ReconstituteStorageConfig rebuilds a StorageConfig from persisted storage.
func ReconstituteStorageConfig(
	storageType StorageType,
	localPath *string,
	s3Bucket *string,
	s3Region *string,
	s3Endpoint *string,
	s3AccessKey *string,
	s3SecretKey *string,
	smbHost *string,
	smbPort *int,
	smbShare *string,
	smbPath *string,
	smbDomain *string,
	smbUsername *string,
	smbPassword *string,
) *StorageConfig {
	return &StorageConfig{
		Type:        storageType,
		LocalPath:   localPath,
		S3Bucket:    s3Bucket,
		S3Region:    s3Region,
		S3Endpoint:  s3Endpoint,
		S3AccessKey: s3AccessKey,
		S3SecretKey: s3SecretKey,
		SMBHost:     smbHost,
		SMBPort:     smbPort,
		SMBShare:    smbShare,
		SMBPath:     smbPath,
		SMBDomain:   smbDomain,
		SMBUsername: smbUsername,
		SMBPassword: smbPassword,
	}
}

func trimToNil(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
