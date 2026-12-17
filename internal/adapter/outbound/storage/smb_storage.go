package storage

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/clroot/snaplake/internal/domain"
	"github.com/hirochachacha/go-smb2"
)

const defaultSMBPort = 445

// SMBStorage implements port.StorageProvider using SMB2/3 via go-smb2.
type SMBStorage struct {
	host      string
	port      int
	shareName string
	basePath  string // forward-slash normalized relative base path (empty for share root)
	domain    string
	username  string
	password  string
}

// NewSMBStorage validates parameters and constructs an SMBStorage adapter.
func NewSMBStorage(
	host string,
	share string,
	port *int,
	basePath *string,
	smbDomain *string,
	username *string,
	password *string,
) (*SMBStorage, error) {
	normHost := strings.TrimSpace(host)
	normShare := strings.TrimSpace(share)
	if normHost == "" {
		return nil, domain.NewBadRequestError("SMB host must not be blank")
	}
	if normShare == "" {
		return nil, domain.NewBadRequestError("SMB share must not be blank")
	}
	if strings.Contains(normShare, "/") || strings.Contains(normShare, `\`) {
		return nil, domain.NewBadRequestError("SMB share must not contain path separators")
	}

	resolvedPort := defaultSMBPort
	if port != nil {
		if *port < 1 || *port > 65535 {
			return nil, domain.NewBadRequestError("SMB port must be between 1 and 65535")
		}
		resolvedPort = *port
	}

	normBase := ""
	if basePath != nil && strings.TrimSpace(*basePath) != "" {
		var err error
		normBase, err = normalizeSMBRelativePath(*basePath)
		if err != nil {
			return nil, err
		}
	}

	normUser := ""
	if username != nil {
		normUser = strings.TrimSpace(*username)
	}
	normDomain := ""
	if smbDomain != nil {
		normDomain = strings.TrimSpace(*smbDomain)
	}
	normPass := ""
	if normUser != "" && password != nil {
		normPass = *password
	}

	return &SMBStorage{
		host:      normHost,
		port:      resolvedPort,
		shareName: normShare,
		basePath:  normBase,
		domain:    normDomain,
		username:  normUser,
		password:  normPass,
	}, nil
}

func normalizeSMBRelativePath(raw string) (string, error) {
	replaced := strings.ReplaceAll(raw, `\`, "/")
	parts := make([]string, 0)
	for _, seg := range strings.Split(replaced, "/") {
		if seg == "" || seg == "." {
			continue
		}
		if strings.ContainsRune(seg, '\x00') || strings.ContainsRune(seg, ':') {
			return "", domain.NewBadRequestError(fmt.Sprintf("Invalid SMB path segment: %s", raw))
		}
		if seg == ".." {
			if len(parts) == 0 {
				return "", domain.NewBadRequestError(fmt.Sprintf("Path traversal detected: %s", raw))
			}
			parts = parts[:len(parts)-1]
			continue
		}
		parts = append(parts, seg)
	}
	return strings.Join(parts, "/"), nil
}

func (s *SMBStorage) resolvePath(relPath string) (string, error) {
	norm, err := normalizeSMBRelativePath(relPath)
	if err != nil {
		return "", err
	}
	if s.basePath == "" {
		return norm, nil
	}
	if norm == "" {
		return s.basePath, nil
	}
	return s.basePath + "/" + norm, nil
}

func (s *SMBStorage) withShare(ctx context.Context, fn func(share *smb2.Share) error) error {
	dialer := net.Dialer{Timeout: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(s.host, strconv.Itoa(s.port)))
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(60 * time.Second))

	user := s.username
	if user == "" {
		user = "Guest"
	}
	d := &smb2.Dialer{
		Initiator: &smb2.NTLMInitiator{
			User:     user,
			Password: s.password,
			Domain:   s.domain,
		},
	}

	session, err := d.Dial(conn)
	if err != nil {
		return err
	}
	defer func() { _ = session.Logoff() }()

	share, err := session.Mount(s.shareName)
	if err != nil {
		return err
	}
	defer func() { _ = share.Umount() }()

	return fn(share.WithContext(ctx))
}

// Write writes data to path on the SMB share.
func (s *SMBStorage) Write(ctx context.Context, relPath string, data []byte) error {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return err
	}
	return s.withShare(ctx, func(share *smb2.Share) error {
		dir := path.Dir(smbPath)
		if dir != "." && dir != "" {
			if mkErr := share.MkdirAll(dir, 0o755); mkErr != nil {
				return mkErr
			}
		}
		return share.WriteFile(smbPath, data, 0o644)
	})
}

// Read reads bytes from relPath on the SMB share.
func (s *SMBStorage) Read(ctx context.Context, relPath string) ([]byte, error) {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return nil, err
	}
	var out []byte
	err = s.withShare(ctx, func(share *smb2.Share) error {
		data, readErr := share.ReadFile(smbPath)
		out = data
		return readErr
	})
	return out, err
}

// List recursively lists file paths relative to basePath.
func (s *SMBStorage) List(ctx context.Context, prefix string) ([]string, error) {
	smbPath, err := s.resolvePath(prefix)
	if err != nil {
		return nil, err
	}
	var result []string
	err = s.withShare(ctx, func(share *smb2.Share) error {
		dir := smbPath
		if dir == "" {
			dir = "."
		}
		info, statErr := share.Stat(dir)
		if statErr != nil || !info.IsDir() {
			result = []string{}
			return nil
		}
		return s.listRecursive(share, smbPath, &result)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *SMBStorage) listRecursive(share *smb2.Share, dir string, out *[]string) error {
	target := dir
	if target == "" {
		target = "."
	}
	entries, err := share.ReadDir(target)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if name == "." || name == ".." {
			continue
		}
		full := name
		if dir != "" {
			full = dir + "/" + name
		}
		if entry.IsDir() {
			if err := s.listRecursive(share, full, out); err != nil {
				return err
			}
		} else {
			rel := full
			if s.basePath != "" {
				rel = strings.TrimPrefix(full, s.basePath+"/")
			}
			*out = append(*out, rel)
		}
	}
	return nil
}

// Delete removes the file at relPath if it exists.
func (s *SMBStorage) Delete(ctx context.Context, relPath string) error {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return err
	}
	return s.withShare(ctx, func(share *smb2.Share) error {
		err := share.Remove(smbPath)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	})
}

// DeleteAll recursively deletes prefix under the SMB share.
func (s *SMBStorage) DeleteAll(ctx context.Context, prefix string) error {
	smbPath, err := s.resolvePath(prefix)
	if err != nil {
		return err
	}
	if smbPath == "" {
		return domain.NewBadRequestError("Refusing to delete SMB share root")
	}
	return s.withShare(ctx, func(share *smb2.Share) error {
		err := share.RemoveAll(smbPath)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	})
}

// Exists checks whether relPath exists on the SMB share.
func (s *SMBStorage) Exists(ctx context.Context, relPath string) (bool, error) {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return false, err
	}
	var exists bool
	err = s.withShare(ctx, func(share *smb2.Share) error {
		target := smbPath
		if target == "" {
			target = "."
		}
		_, statErr := share.Stat(target)
		if statErr == nil {
			exists = true
			return nil
		}
		if os.IsNotExist(statErr) {
			exists = false
			return nil
		}
		return statErr
	})
	return exists, err
}

// GetURI returns smb://<host>[:port]/<share>/<path>.
func (s *SMBStorage) GetURI(_ context.Context, relPath string) (string, error) {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return "", err
	}
	authority := s.host
	if s.port != defaultSMBPort {
		authority = fmt.Sprintf("%s:%d", s.host, s.port)
	}
	if smbPath == "" {
		return fmt.Sprintf("smb://%s/%s", authority, s.shareName), nil
	}
	return fmt.Sprintf("smb://%s/%s/%s", authority, s.shareName, smbPath), nil
}

// TestConnection verifies SMB connectivity by listing the share root.
func (s *SMBStorage) TestConnection(ctx context.Context) (bool, error) {
	err := s.withShare(ctx, func(share *smb2.Share) error {
		_, err := share.ReadDir(".")
		return err
	})
	if err != nil {
		slog.Warn("SMB connection test failed", "host", s.host, "share", s.shareName, "error", err)
		return false, nil
	}
	return true, nil
}

// DownloadToFile streams the file at relPath directly to destination.
func (s *SMBStorage) DownloadToFile(ctx context.Context, relPath, destination string) error {
	smbPath, err := s.resolvePath(relPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	return s.withShare(ctx, func(share *smb2.Share) error {
		src, err := share.Open(smbPath)
		if err != nil {
			return err
		}
		defer src.Close()

		dst, err := os.Create(destination)
		if err != nil {
			return err
		}
		defer dst.Close()

		if _, err := io.Copy(dst, src); err != nil {
			return err
		}
		return dst.Close()
	})
}
