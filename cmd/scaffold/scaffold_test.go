package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../.."

// copyRepo copies what the server build needs into a temp dir.
func copyRepo(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	for _, p := range []string{"go.mod", "go.sum", "db", "lib", "model", "api", "cmd/server"} {
		src := filepath.Join(repoRoot, p)
		err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			dst := filepath.Join(tmp, rel)
			if info.IsDir() {
				return os.MkdirAll(dst, 0o755)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, b, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return tmp
}

func run(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "MES_REQUIRE_DB=") // the widget's service test may skip without a DB
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestGenerateCompilesAndRegisters(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a copy of the repo")
	}
	tmp := copyRepo(t)
	files, err := Generate(tmp, "quality", "widget")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"widgethandler.go", "widgetservice.go", "widgetstore.go", "widgetmock.go", "widgethandler_test.go", "widgetservice_test.go"} {
		if _, err := os.Stat(filepath.Join(tmp, "api/quality/widget", want)); err != nil {
			t.Errorf("missing %s: %v", want, err)
		}
	}
	if len(files) != 9 { // six package files, model/widget.go, routes.go and main.go
		t.Errorf("files = %v", files)
	}
	run(t, tmp, "build", "./...")
	run(t, tmp, "vet", "./...")
	run(t, tmp, "test", "./cmd/server/routes/", "./api/quality/widget/")

	if _, err := Generate(tmp, "quality", "widget"); err == nil {
		t.Error("generating an existing entity must fail")
	}
	for _, bad := range [][2]string{{"quality", "Bad_Name"}, {"Quality", "gadget"}, {"quality", ""}} {
		if _, err := Generate(tmp, bad[0], bad[1]); err == nil {
			t.Errorf("Generate(%q, %q) must fail", bad[0], bad[1])
		}
	}
}

func TestGenerateRefusesCollisionsWithoutWriting(t *testing.T) {
	tmp := copyRepo(t)
	before := snapshot(t, tmp)
	for _, tc := range [][2]string{
		{"sales", "order"},   // model/order.go and routes Deps.Order already exist
		{"quality", "type"},  // Go keyword
		{"quality", "fault"}, // existing package name in another domain is fine only if nothing collides; here api/quality/fault exists
	} {
		if _, err := Generate(tmp, tc[0], tc[1]); err == nil {
			t.Errorf("Generate(%q, %q) must fail", tc[0], tc[1])
		}
	}
	if after := snapshot(t, tmp); after != before {
		t.Fatal("a refused Generate must not write or change any file")
	}
}

// snapshot is every file path with its size and content hash, as one string.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %x\n", path, sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
