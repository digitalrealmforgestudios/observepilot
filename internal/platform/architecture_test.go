package platform_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Domain must not depend on Echo, PostgreSQL, Redis or telemetry databases;
// application must not depend on infrastructure or delivery (AGENTS.md §14.3).
func check(t *testing.T, dir string, forbidden []string) {
	t.Helper()
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			for _, bad := range forbidden {
				if strings.Contains(p, bad) {
					t.Errorf("%s imports %s", path, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlatformLayering(t *testing.T) {
	infra := []string{"github.com/labstack/echo", "github.com/jackc/", "github.com/jmoiron/", "github.com/redis/", "google.golang.org/grpc",
		"/platform/infrastructure", "/platform/delivery"}
	check(t, "domain", append(infra, "/platform/application", "go.opentelemetry.io/"))
	check(t, "application", infra)
}
