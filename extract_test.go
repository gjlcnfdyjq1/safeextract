package main

import (
	"archive/tar"
	"bytes"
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
