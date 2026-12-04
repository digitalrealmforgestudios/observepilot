package agent_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The domain layer must not import SDKs or infrastructure (AGENTS.md §8.3).
var forbiddenDomainImports = []string{
	"github.com/docker/", "k8s.io/", "go.opentelemetry.io/", "github.com/jackc/", "github.com/jmoiron/",
	"github.com/redis/", "github.com/shirou/gopsutil", "google.golang.org/grpc", "github.com/labstack/echo",
	"/internal/agent/application", "/internal/agent/infrastructure", "/internal/agent/interfaces",
}

// Application must not depend on infrastructure.
var forbiddenApplicationImports = []string{
	"/internal/agent/infrastructure", "/internal/agent/interfaces", "github.com/docker/", "k8s.io/",
	"github.com/shirou/gopsutil", "go.opentelemetry.io/proto",
}

func checkImports(t *testing.T, dir string, forbidden []string) {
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
					t.Errorf("%s imports %s (forbidden by clean architecture rules)", path, p)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDomainHasNoInfrastructureDependencies(t *testing.T) {
	checkImports(t, "domain", forbiddenDomainImports)
}

func TestApplicationDoesNotImportInfrastructure(t *testing.T) {
	checkImports(t, "application", forbiddenApplicationImports)
}
