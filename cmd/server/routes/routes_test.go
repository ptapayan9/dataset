package routes_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/ptapayan9/dataset/cmd/server/routes"
	"github.com/ptapayan9/dataset/lib/route"
)

const (
	module  = "github.com/ptapayan9/dataset"
	apiRoot = "../../../api"
)

// packagesWithRoutes finds every api package declaring a Routes() method.
func packagesWithRoutes(t *testing.T) []string {
	t.Helper()
	var pkgs []string
	err := filepath.WalkDir(apiRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		parsed, err := parser.ParseDir(token.NewFileSet(), path, func(fi fs.FileInfo) bool {
			return !strings.HasSuffix(fi.Name(), "_test.go")
		}, 0)
		if err != nil {
			return err
		}
		for _, p := range parsed {
			for _, f := range p.Files {
				for _, decl := range f.Decls {
					if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil && fn.Name.Name == "Routes" {
						rel, _ := filepath.Rel(apiRoot, path) // path is under apiRoot by construction
						pkgs = append(pkgs, module+"/api/"+filepath.ToSlash(rel))
						return nil
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(pkgs)
	return pkgs
}

func TestEveryRoutesPackageRegistered(t *testing.T) {
	registered := map[string]bool{}
	for _, e := range routes.Registered(routes.Deps{}) {
		registered[e.Package] = true
	}
	var missing []string
	for _, pkg := range packagesWithRoutes(t) {
		if !registered[pkg] {
			missing = append(missing, pkg)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("api packages with Routes() not registered in cmd/server/routes: %v", missing)
	}
	if len(registered) < 5 {
		t.Fatalf("only %d packages registered", len(registered))
	}
}

// noDBRoutes are read routes that deliberately need no database.
var noDBRoutes = map[string]bool{"/v1/analytics/service": true, "/v1/benchmark/live": true}

func TestIngestRouteHasNoRequestTx(t *testing.T) {
	found := false
	for _, rs := range routes.All(routes.Registered(routes.Deps{})) {
		for _, rt := range rs {
			switch {
			case rt.Method == http.MethodPost && rt.Pattern == "/v1/plc/events":
				found = true
				if rt.Tx != route.TxNone {
					t.Fatal("ingest must not get a request-wide transaction")
				}
			case rt.Method == http.MethodGet && noDBRoutes[rt.Pattern]:
				if rt.Tx != route.TxNone {
					t.Errorf("%s must not open a transaction (health must work with the DB down)", rt.Pattern)
				}
			case rt.Method == http.MethodGet && strings.HasPrefix(rt.Pattern, "/v1/"):
				if rt.Tx != route.TxRead {
					t.Errorf("%s %s must be TxRead", rt.Method, rt.Pattern)
				}
			}
		}
	}
	if !found {
		t.Fatal("ingest route not registered")
	}
}

func TestNoDuplicatePatterns(t *testing.T) {
	seen := map[string]bool{}
	for _, rs := range routes.All(routes.Registered(routes.Deps{})) {
		for _, rt := range rs {
			key := rt.Method + " " + rt.Pattern
			if seen[key] {
				t.Errorf("duplicate route %s", key)
			}
			seen[key] = true
		}
	}
	if len(seen) < 7 { // the 7 MES-1 endpoints; scaffolded entities add more
		t.Fatalf("routes = %d, want at least 7", len(seen))
	}
}
