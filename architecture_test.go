package snaplake_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

func TestHexagonalArchitecture(t *testing.T) {
	fset := token.NewFileSet()

	checkDir := func(root string, forbiddenPrefixes []string) {
		t.Helper()
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, parseErr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if parseErr != nil {
				return parseErr
			}
			for _, imp := range f.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				for _, forbidden := range forbiddenPrefixes {
					if impPath == forbidden || strings.HasPrefix(impPath, forbidden+"/") {
						t.Errorf("%s imports forbidden package %q (rule: %s)", path, impPath, forbidden)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}

	t.Run("domain is isolated from application, adapter, and frameworks", func(t *testing.T) {
		checkDir("internal/domain", []string{
			"github.com/clroot/snaplake/internal/application",
			"github.com/clroot/snaplake/internal/adapter",
			"net/http",
			"database/sql",
			"modernc.org/sqlite",
			"github.com/duckdb/duckdb-go",
			"github.com/jackc/pgx",
			"github.com/go-sql-driver/mysql",
			"github.com/aws/aws-sdk-go-v2",
			"github.com/hirochachacha/go-smb2",
			"github.com/golang-jwt/jwt",
		})
	})

	t.Run("application does not depend on adapter or web/storage frameworks", func(t *testing.T) {
		checkDir("internal/application", []string{
			"github.com/clroot/snaplake/internal/adapter",
			"net/http",
			"modernc.org/sqlite",
			"github.com/duckdb/duckdb-go",
			"github.com/jackc/pgx",
			"github.com/go-sql-driver/mysql",
			"github.com/aws/aws-sdk-go-v2",
			"github.com/hirochachacha/go-smb2",
			"github.com/golang-jwt/jwt",
		})
	})

	t.Run("application/port does not depend on application/service or adapter", func(t *testing.T) {
		checkDir("internal/application/port", []string{
			"github.com/clroot/snaplake/internal/application/service",
			"github.com/clroot/snaplake/internal/adapter",
		})
	})
}
