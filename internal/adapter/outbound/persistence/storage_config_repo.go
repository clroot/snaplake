package persistence

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/application/port"
	"github.com/clroot/snaplake/internal/domain"
)

const encryptedPrefix = "ENC:"

// StorageConfigRepo implements port.StorageConfigRepository backed by SQLite.
type StorageConfigRepo struct {
	db         *SQLiteDB
	encryption port.EncryptionPort
}

// NewStorageConfigRepo creates a StorageConfigRepo.
func NewStorageConfigRepo(db *SQLiteDB, encryption port.EncryptionPort) *StorageConfigRepo {
	return &StorageConfigRepo{db: db, encryption: encryption}
}

// Save upserts the singleton storage configuration (id = 1) with encrypted secrets.
func (r *StorageConfigRepo) Save(ctx context.Context, cfg *domain.StorageConfig) (*domain.StorageConfig, error) {
	encS3Access, err := r.encryptOptional(cfg.S3AccessKey)
	if err != nil {
		return nil, err
	}
	encS3Secret, err := r.encryptOptional(cfg.S3SecretKey)
	if err != nil {
		return nil, err
	}
	encSMBPass, err := r.encryptOptional(cfg.SMBPassword)
	if err != nil {
		return nil, err
	}

	now := formatInstant(time.Now().UTC())
	err = r.db.WithWriteTx(ctx, "save storage_config", func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `
			INSERT INTO storage_config (
				id, type, local_path,
				s3_bucket, s3_region, s3_endpoint, s3_access_key, s3_secret_key,
				updated_at,
				smb_host, smb_port, smb_share, smb_path, smb_domain, smb_username, smb_password
			) VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				type = excluded.type,
				local_path = excluded.local_path,
				s3_bucket = excluded.s3_bucket,
				s3_region = excluded.s3_region,
				s3_endpoint = excluded.s3_endpoint,
				s3_access_key = excluded.s3_access_key,
				s3_secret_key = excluded.s3_secret_key,
				updated_at = excluded.updated_at,
				smb_host = excluded.smb_host,
				smb_port = excluded.smb_port,
				smb_share = excluded.smb_share,
				smb_path = excluded.smb_path,
				smb_domain = excluded.smb_domain,
				smb_username = excluded.smb_username,
				smb_password = excluded.smb_password
		`,
			string(cfg.Type),
			cfg.LocalPath,
			cfg.S3Bucket,
			cfg.S3Region,
			cfg.S3Endpoint,
			encS3Access,
			encS3Secret,
			now,
			cfg.SMBHost,
			cfg.SMBPort,
			cfg.SMBShare,
			cfg.SMBPath,
			cfg.SMBDomain,
			cfg.SMBUsername,
			encSMBPass,
		)
		return execErr
	})
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

// Find returns the persisted storage config or nil if none exists.
func (r *StorageConfigRepo) Find(ctx context.Context) (*domain.StorageConfig, error) {
	var (
		typeStr     string
		localPath   sql.NullString
		s3Bucket    sql.NullString
		s3Region    sql.NullString
		s3Endpoint  sql.NullString
		s3AccessKey sql.NullString
		s3SecretKey sql.NullString
		smbHost     sql.NullString
		smbPort     sql.NullInt64
		smbShare    sql.NullString
		smbPath     sql.NullString
		smbDomain   sql.NullString
		smbUsername sql.NullString
		smbPassword sql.NullString
	)

	err := r.db.DB.QueryRowContext(ctx, `
		SELECT type, local_path,
		       s3_bucket, s3_region, s3_endpoint, s3_access_key, s3_secret_key,
		       smb_host, smb_port, smb_share, smb_path, smb_domain, smb_username, smb_password
		FROM storage_config
		WHERE id = 1
	`).Scan(
		&typeStr, &localPath,
		&s3Bucket, &s3Region, &s3Endpoint, &s3AccessKey, &s3SecretKey,
		&smbHost, &smbPort, &smbShare, &smbPath, &smbDomain, &smbUsername, &smbPassword,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	decAccess, err := r.decryptIfNeeded(nullStringPtr(s3AccessKey))
	if err != nil {
		return nil, err
	}
	decSecret, err := r.decryptIfNeeded(nullStringPtr(s3SecretKey))
	if err != nil {
		return nil, err
	}
	decSMBPass, err := r.decryptIfNeeded(nullStringPtr(smbPassword))
	if err != nil {
		return nil, err
	}

	var portPtr *int
	if smbPort.Valid {
		v := int(smbPort.Int64)
		portPtr = &v
	}

	return domain.ReconstituteStorageConfig(
		domain.StorageType(typeStr),
		nullStringPtr(localPath),
		nullStringPtr(s3Bucket),
		nullStringPtr(s3Region),
		nullStringPtr(s3Endpoint),
		decAccess,
		decSecret,
		nullStringPtr(smbHost),
		portPtr,
		nullStringPtr(smbShare),
		nullStringPtr(smbPath),
		nullStringPtr(smbDomain),
		nullStringPtr(smbUsername),
		decSMBPass,
	), nil
}

// MigratePlaintextSecrets encrypts any legacy unencrypted S3/SMB secret fields in place.
func (r *StorageConfigRepo) MigratePlaintextSecrets(ctx context.Context) error {
	var (
		s3AccessKey sql.NullString
		s3SecretKey sql.NullString
		smbPassword sql.NullString
	)
	err := r.db.DB.QueryRowContext(ctx, `
		SELECT s3_access_key, s3_secret_key, smb_password
		FROM storage_config
		WHERE id = 1
	`).Scan(&s3AccessKey, &s3SecretKey, &smbPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	updated := false
	newAccess := nullStringPtr(s3AccessKey)
	if newAccess != nil && !strings.HasPrefix(*newAccess, encryptedPrefix) {
		enc, encErr := r.encryptOptional(newAccess)
		if encErr != nil {
			return encErr
		}
		newAccess = enc
		updated = true
	}

	newSecret := nullStringPtr(s3SecretKey)
	if newSecret != nil && !strings.HasPrefix(*newSecret, encryptedPrefix) {
		enc, encErr := r.encryptOptional(newSecret)
		if encErr != nil {
			return encErr
		}
		newSecret = enc
		updated = true
	}

	newSMBPass := nullStringPtr(smbPassword)
	if newSMBPass != nil && !strings.HasPrefix(*newSMBPass, encryptedPrefix) {
		enc, encErr := r.encryptOptional(newSMBPass)
		if encErr != nil {
			return encErr
		}
		newSMBPass = enc
		updated = true
	}

	if !updated {
		return nil
	}

	return r.db.WithWriteTx(ctx, "migrate storage_config secrets", func(tx *sql.Tx) error {
		_, execErr := tx.ExecContext(ctx, `
			UPDATE storage_config
			SET s3_access_key = ?, s3_secret_key = ?, smb_password = ?
			WHERE id = 1
		`, newAccess, newSecret, newSMBPass)
		return execErr
	})
}

func (r *StorageConfigRepo) encryptOptional(val *string) (*string, error) {
	if val == nil {
		return nil, nil
	}
	enc, err := r.encryption.Encrypt(*val)
	if err != nil {
		return nil, err
	}
	res := encryptedPrefix + enc
	return &res, nil
}

func (r *StorageConfigRepo) decryptIfNeeded(val *string) (*string, error) {
	if val == nil {
		return nil, nil
	}
	if strings.HasPrefix(*val, encryptedPrefix) {
		dec, err := r.encryption.Decrypt(strings.TrimPrefix(*val, encryptedPrefix))
		if err != nil {
			return nil, err
		}
		return &dec, nil
	}
	return val, nil
}

func nullStringPtr(ns sql.NullString) *string {
	if !ns.Valid {
		return nil
	}
	v := ns.String
	return &v
}
