package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestMasterPostsFile(t *testing.T) {
	var gotPath, gotType, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body) // test server
		gotPath, gotType, gotBody = r.URL.Path, r.Header.Get("Content-Type"), string(b)
		_, _ = io.WriteString(w, `{"customers":1,"parts":1,"components":2}`) // test server
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "master.json")
	if err := os.WriteFile(file, []byte(`{"customers":["c"],"parts":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run(context.Background(), []string{"master", "-url", srv.URL, "-file", file}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/v1/master" || gotType != "application/json" || gotBody != `{"customers":["c"],"parts":[]}` {
		t.Fatalf("posted %s %s %s", gotPath, gotType, gotBody)
	}
	if !strings.Contains(out.String(), `"components":2`) {
		t.Fatalf("output = %q", out.String())
	}
}

func TestReplaySendsOneRunID(t *testing.T) {
	var mu sync.Mutex
	ids := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ids[r.Header.Get("X-Run-ID")]++
		mu.Unlock()
		_, _ = io.WriteString(w, `{"request_id":"r","accepted":1,"duplicates":0,"soft_faults":0,"rejected":[]}`) // test server
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "lines.jsonl")
	lines := `{"xid":"a","machine_id":"p1"}` + "\n" + `{"xid":"b","machine_id":"p2"}` + "\n" + `{"xid":"c","machine_id":"p3"}` + "\n"
	if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"replay", "-url", srv.URL, "-file", file, "-batch", "1"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 {
		t.Fatalf("run ids = %v, want one id on every request", ids)
	}
	for id, n := range ids {
		if id == "" || n != 3 {
			t.Fatalf("run id %q on %d requests", id, n)
		}
	}
}

func TestTokenSentAsBearer(t *testing.T) {
	var got []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Header.Get("Authorization"))
		mu.Unlock()
		_, _ = io.WriteString(w, `{"request_id":"r1","accepted":1,"duplicates":0,"soft_faults":0,"rejected":[]}`) // test server
	}))
	defer srv.Close()
	args := []string{"send", "-url", srv.URL, "-token", "s3cret", "-type", "job_started", "-job", "job_1"}
	if err := run(context.Background(), args, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MES_INGEST_TOKEN", "fromenv")
	if err := run(context.Background(), append([]string{"send", "-url", srv.URL}, args[5:]...), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MES_INGEST_TOKEN", "")
	if err := run(context.Background(), append([]string{"send", "-url", srv.URL}, args[5:]...), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []string{"Bearer s3cret", "Bearer fromenv", ""}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("Authorization headers = %q, want %q", got, want)
	}
}
