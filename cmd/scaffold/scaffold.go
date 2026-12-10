package main

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const module = "github.com/ptapayan9/dataset"

//go:embed templates/*.tmpl
var templates embed.FS

var validName = regexp.MustCompile(`^[a-z][a-z0-9]*$`)

var (
	errInvalidName = errors.New("scaffold: domain and entity must match ^[a-z][a-z0-9]*$")
	errExists      = errors.New("scaffold: package already exists")
	errNoMarker    = errors.New("scaffold: marker comment not found")
)

type data struct {
	Module, Domain, Entity, Title string
}

// Generate writes a new entity package api/<domain>/<entity> (the six files),
// its model struct, and registers its handler in cmd/server. It returns the
// files written or changed.
func Generate(root, domain, entity string) ([]string, error) {
	if !validName.MatchString(domain) || !validName.MatchString(entity) || token.IsKeyword(domain) || token.IsKeyword(entity) {
		return nil, errInvalidName
	}
	pkgDir := filepath.Join(root, "api", domain, entity)
	d := data{Module: module, Domain: domain, Entity: entity, Title: strings.ToUpper(entity[:1]) + entity[1:]}
	routesFile := filepath.Join(root, "cmd/server/routes/routes.go")
	mainFile := filepath.Join(root, "cmd/server/main.go")
	targets := map[string]string{
		"handler.go.tmpl":      filepath.Join(pkgDir, entity+"handler.go"),
		"service.go.tmpl":      filepath.Join(pkgDir, entity+"service.go"),
		"store.go.tmpl":        filepath.Join(pkgDir, entity+"store.go"),
		"mock.go.tmpl":         filepath.Join(pkgDir, entity+"mock.go"),
		"handler_test.go.tmpl": filepath.Join(pkgDir, entity+"handler_test.go"),
		"service_test.go.tmpl": filepath.Join(pkgDir, entity+"service_test.go"),
		"model.go.tmpl":        filepath.Join(root, "model", entity+".go"),
	}
	// Check everything before writing anything, so a refusal leaves no trace.
	if err := checkFree(pkgDir, targets, d, routesFile, mainFile); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		return nil, err
	}
	var written []string
	for tmpl, dst := range targets {
		if err := render(tmpl, dst, d); err != nil {
			return written, err
		}
		written = append(written, dst)
	}

	importLine := fmt.Sprintf("\t%q\n", module+"/api/"+domain+"/"+entity)
	if err := insert(routesFile, importLine, map[string]string{
		"// scaffold:deps":     fmt.Sprintf("%s *%s.Handler", d.Title, entity),
		"// scaffold:register": fmt.Sprintf("{d.%s.Routes(), %q},", d.Title, module+"/api/"+domain+"/"+entity),
	}); err != nil {
		return written, err
	}
	if err := insert(mainFile, importLine, map[string]string{
		"// scaffold:deps-wire": fmt.Sprintf("%s: %s.NewHandler(%s.NewService()),", d.Title, entity, entity),
	}); err != nil {
		return written, err
	}
	return append(written, routesFile, mainFile), nil
}

// checkFree refuses an entity whose package, files, model, handler field or
// import name already exists (e.g. ENTITY=order would clobber model/order.go).
func checkFree(pkgDir string, targets map[string]string, d data, files ...string) error {
	if _, err := os.Stat(pkgDir); err == nil {
		return fmt.Errorf("%w: %s", errExists, pkgDir)
	}
	for _, dst := range targets {
		if _, err := os.Stat(dst); err == nil {
			return fmt.Errorf("%w: %s", errExists, dst)
		}
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		src := string(b)
		if strings.Contains(src, "\t"+d.Title+" ") || strings.Contains(src, "\t"+d.Title+":") {
			return fmt.Errorf("%w: field %s in %s", errExists, d.Title, f)
		}
		if strings.Contains(src, "/"+d.Entity+"\"\n") {
			return fmt.Errorf("%w: package name %s already imported in %s", errExists, d.Entity, f)
		}
	}
	return nil
}

func render(tmpl, dst string, d data) error {
	t, err := template.ParseFS(templates, "templates/"+tmpl)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return err
	}
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return fmt.Errorf("scaffold: %s: %w", tmpl, err)
	}
	return os.WriteFile(dst, src, 0o644)
}

// insert adds importLine to the file's import block and, for each marker,
// the given line just above it, then gofmts the file.
func insert(path, importLine string, at map[string]string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	s := string(b)
	i := strings.Index(s, "import (\n")
	if i < 0 {
		return fmt.Errorf("%w: import block in %s", errNoMarker, path)
	}
	s = s[:i+len("import (\n")] + importLine + s[i+len("import (\n"):]
	for marker, line := range at {
		j := strings.Index(s, marker)
		if j < 0 {
			return fmt.Errorf("%w: %s in %s", errNoMarker, marker, path)
		}
		s = s[:j] + line + "\n" + s[j:]
	}
	src, err := format.Source([]byte(s))
	if err != nil {
		return fmt.Errorf("scaffold: format %s: %w", path, err)
	}
	return os.WriteFile(path, src, 0o644)
}
