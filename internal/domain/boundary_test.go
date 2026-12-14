package domain_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const modulePrefix = "github.com/brian-nunez/private-ledger/"

func repoRoot(t *testing.T) string {
	t.Helper()

	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("get working dir: %v", err)
	}

	dir := wd
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not locate go.mod from %s", wd)
		}

		dir = parent
	}
}

func walkGoFiles(t *testing.T, root string, includeTests bool) []string {
	t.Helper()

	var files []string

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") {
			return nil
		}

		if !includeTests && strings.HasSuffix(path, "_test.go") {
			return nil
		}

		files = append(files, path)

		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}

	return files
}

func allowedPackageImports() map[string][]string {
	return map[string][]string{
		"internal/domain":              {},
		"internal/storage/sqlitevault": {},
		"internal/schema":              {"internal/domain"},
		"internal/verify":              {"internal/domain", "internal/schema"},
		"internal/ingest/adaptors":     {"internal/domain", "internal/schema"},
		"internal/ingest/adaptors/jsonv1": {
			"internal/domain",
			"internal/ingest/adaptors",
			"internal/schema",
		},
		"internal/ingest/adaptors/csv": {
			"internal/domain",
			"internal/ingest/adaptors",
			"internal/schema",
		},
		"internal/ingest": {
			"internal/domain",
			"internal/schema",
			"internal/verify",
			"internal/ingest/adaptors",
			"internal/ingest/adaptors/jsonv1",
			"internal/ingest/adaptors/csv",
		},
		"internal/ledger":    {"internal/domain"},
		"internal/export":    {"internal/domain", "internal/ledger"},
		"internal/analytics": {"internal/domain", "internal/ledger"},
		"internal/ledger/adaptors/sqlite": {
			"internal/domain",
			"internal/ledger",
			"internal/storage/sqlitevault",
		},
		"internal/controller": {
			"internal/analytics",
			"internal/domain",
			"internal/schema",
			"internal/verify",
			"internal/ingest",
			"internal/ingest/adaptors",
			"internal/ingest/adaptors/jsonv1",
			"internal/ingest/adaptors/csv",
			"internal/ledger",
			"internal/ledger/adaptors/sqlite",
			"internal/export",
			"internal/storage/sqlitevault",
		},
		"internal/httpapi": {"internal/controller", "internal/domain", "internal/ledger"},

		"web": {},
		"cmd/ledger": {
			"internal/httpapi",
			"internal/controller",
			"internal/domain",
			"internal/schema",
			"internal/verify",
			"internal/ingest",
			"internal/ledger",
		},
	}
}

func checkFileImports(
	t *testing.T,
	fset *token.FileSet,
	filePath string,
	pkgKey string,
	allowed []string,
	pureStdlib bool,
) {
	t.Helper()

	parsed, err := parser.ParseFile(fset, filePath, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse %s: %v", filePath, err)
	}

	for _, imp := range parsed.Imports {
		importPath, unquoteErr := strconv.Unquote(imp.Path.Value)
		if unquoteErr != nil {
			t.Fatalf("unquote import %s: %v", imp.Path.Value, unquoteErr)
		}

		if rest, isInternal := strings.CutPrefix(importPath, modulePrefix); isInternal {
			if !slices.Contains(allowed, rest) {
				t.Errorf("forbidden import: %s imports %s", pkgKey, rest)
			}

			continue
		}

		if pureStdlib && strings.Contains(importPath, ".") {
			t.Errorf("third-party import forbidden in pure package %s: %s", pkgKey, importPath)
		}
	}
}

func TestPackageArchitectureBoundaries(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	allowedMap := allowedPackageImports()
	pureStdlibPackages := map[string]bool{
		"internal/domain": true,
		"internal/schema": true,
		"internal/verify": true,
	}

	fset := token.NewFileSet()

	for _, filePath := range walkGoFiles(t, root, false) {
		relDir, err := filepath.Rel(root, filepath.Dir(filePath))
		if err != nil {
			t.Fatalf("rel path for %s: %v", filePath, err)
		}

		pkgKey := filepath.ToSlash(relDir)

		allowed, ok := allowedMap[pkgKey]
		if !ok {
			t.Errorf("unregistered production package %q (file %s)", pkgKey, filePath)

			continue
		}

		checkFileImports(t, fset, filePath, pkgKey, allowed, pureStdlibPackages[pkgKey])
	}
}

func TestCoreHasNoUserIO(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	internalDir := filepath.Join(root, "internal")
	fset := token.NewFileSet()

	for _, filePath := range walkGoFiles(t, internalDir, false) {
		parsed, err := parser.ParseFile(fset, filePath, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", filePath, err)
		}

		checkCoreImports(t, filePath, parsed)
		checkCoreSelectors(t, filePath, parsed)
	}
}

func checkCoreImports(t *testing.T, filePath string, parsed *ast.File) {
	t.Helper()

	for _, imp := range parsed.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatalf("unquote import in %s: %v", filePath, err)
		}

		if importPath == "flag" || importPath == "log" {
			t.Errorf("forbidden import %q in core package file %s", importPath, filePath)
		}
	}
}

func checkCoreSelectors(t *testing.T, filePath string, parsed *ast.File) {
	t.Helper()

	ast.Inspect(parsed, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		ident, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}

		checkForbiddenSelector(t, filePath, ident.Name, sel.Sel.Name)

		return true
	})
}

func checkForbiddenSelector(t *testing.T, filePath, pkgName, selName string) {
	t.Helper()

	switch pkgName {
	case "fmt":
		if strings.HasPrefix(selName, "Print") {
			t.Errorf("forbidden fmt.%s in %s", selName, filePath)
		}
	case "os":
		if selName == "Exit" || selName == "Stdin" || selName == "Stdout" || selName == "Stderr" {
			t.Errorf("forbidden os.%s in %s", selName, filePath)
		}
	case "log":
		t.Errorf("forbidden log.%s in %s", selName, filePath)
	}
}

func TestNoNolintDirectives(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	compactToken := "/" + "/nolint"
	spacedToken := "/" + "/ nolint"

	for _, filePath := range walkGoFiles(t, root, true) {
		data, err := os.ReadFile(filePath)
		if err != nil {
			t.Fatalf("read %s: %v", filePath, err)
		}

		content := string(data)
		if strings.Contains(content, compactToken) || strings.Contains(content, spacedToken) {
			t.Errorf("forbidden lint suppression directive in %s", filePath)
		}
	}
}
