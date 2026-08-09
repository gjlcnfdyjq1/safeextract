package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type tarEntry struct {
	hdr  tar.Header
	body string
}

func buildTar(t *testing.T, entries ...tarEntry) *bytes.Buffer {
	t.Helper()
	buf := &bytes.Buffer{}
	tw := tar.NewWriter(buf)
	for _, e := range entries {
		hdr := e.hdr
		hdr.Size = int64(len(e.body))
		if err := tw.WriteHeader(&hdr); err != nil {
			t.Fatalf("write header %q: %v", hdr.Name, err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatalf("write body %q: %v", hdr.Name, err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	return buf
}

func TestCleanName(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"plain file", "docs/readme.txt", "docs/readme.txt", false},
		{"nested", "a/b/c.txt", "a/b/c.txt", false},
		{"dot prefix", "./a.txt", "a.txt", false},
		{"double separator", "a//b.txt", "a/b.txt", false},
		{"root only", ".", "", false},
		{"empty", "", "", true},
		{"absolute", "/etc/passwd", "", true},
		{"parent", "../escape.txt", "", true},
		{"deep parent", "a/../../escape.txt", "", true},
		{"drive letter", "C:/windows", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CleanName(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("CleanName(%q) = %q, want error", tc.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("CleanName(%q) returned %v", tc.in, err)
			}
			if got != tc.want {
				t.Fatalf("CleanName(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestExtractWritesSafeEntries(t *testing.T) {
	dir := t.TempDir()
	archive := buildTar(t,
		tarEntry{hdr: tar.Header{Name: "zones/", Typeflag: tar.TypeDir, Mode: 0o755}},
		tarEntry{hdr: tar.Header{Name: "zones/example.zone", Typeflag: tar.TypeReg, Mode: 0o644}, body: "example.org A 192.0.2.10"},
	)
	stats, err := NewExtractor(Options{Dir: dir}).Extract(archive)
	if err != nil {
		t.Fatalf("Extract() returned %v", err)
	}
	if stats.Files != 1 || stats.Dirs != 1 {
		t.Fatalf("stats = %+v, want one file and one dir", stats)
	}
	got, err := os.ReadFile(filepath.Join(dir, "zones", "example.zone"))
	if err != nil {
		t.Fatalf("read extracted file: %v", err)
	}
	if string(got) != "example.org A 192.0.2.10" {
		t.Fatalf("content = %q", got)
	}
}

func TestExtractRejectsTraversal(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "out")
	archive := buildTar(t, tarEntry{hdr: tar.Header{Name: "../escape.txt", Typeflag: tar.TypeReg}, body: "nope"})
	_, err := NewExtractor(Options{Dir: dir}).Extract(archive)
	if !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Extract() error = %v, want ErrUnsafePath", err)
	}
	if _, statErr := os.Stat(filepath.Join(parent, "escape.txt")); statErr == nil {
		t.Fatal("archive escaped the destination directory")
	}
}

func TestExtractRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "zone.txt")
	if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	entry := tarEntry{hdr: tar.Header{Name: "zone.txt", Typeflag: tar.TypeReg}, body: "new"}
	if _, err := NewExtractor(Options{Dir: dir}).Extract(buildTar(t, entry)); !errors.Is(err, ErrExists) {
		t.Fatalf("Extract() error = %v, want ErrExists", err)
	}
	if _, err := NewExtractor(Options{Dir: dir, Overwrite: true}).Extract(buildTar(t, entry)); err != nil {
		t.Fatalf("overwrite Extract() returned %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(got) != "new" {
		t.Fatalf("content = %q, want new", got)
	}
}

func TestExtractStopsAtMaxEntries(t *testing.T) {
	dir := t.TempDir()
	archive := buildTar(t,
		tarEntry{hdr: tar.Header{Name: "a.txt", Typeflag: tar.TypeReg}, body: "a"},
		tarEntry{hdr: tar.Header{Name: "b.txt", Typeflag: tar.TypeReg}, body: "b"},
		tarEntry{hdr: tar.Header{Name: "c.txt", Typeflag: tar.TypeReg}, body: "c"},
	)
	if _, err := NewExtractor(Options{Dir: dir, MaxEntries: 2}).Extract(archive); !errors.Is(err, ErrTooManyItems) {
		t.Fatalf("Extract() error = %v, want ErrTooManyItems", err)
	}
}

func TestRunExtractsArchive(t *testing.T) {
	src := t.TempDir()
	dir := filepath.Join(src, "out")
	archivePath := filepath.Join(src, "bundle.tar")
	archive := buildTar(t, tarEntry{hdr: tar.Header{Name: "site.conf", Typeflag: tar.TypeReg}, body: "listen 8080"})
	if err := os.WriteFile(archivePath, archive.Bytes(), 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--dir", dir, archivePath}, &stdout, &stderr); code != 0 {
		t.Fatalf("run() = %d, stderr = %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "site.conf")); err != nil {
		t.Fatalf("expected extracted file: %v", err)
	}
	if code := run(nil, &stdout, &stderr); code != 2 {
		t.Fatalf("run(nil) = %d, want 2", code)
	}
}
