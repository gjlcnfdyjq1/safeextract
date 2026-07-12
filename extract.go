package main

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Limits applied when Options leaves a value at zero.
const (
	DefaultMaxEntries = 10000
	DefaultMaxBytes   = 256 << 20
)

// Errors surfaced by the extractor.
var (
	ErrUnsafePath   = errors.New("unsafe path in archive")
	ErrLinkEscape   = errors.New("link target escapes the destination")
	ErrEntryTooBig  = errors.New("entry exceeds size limit")
	ErrTooManyItems = errors.New("archive has too many entries")
	ErrExists       = errors.New("destination file already exists")
)

// Options controls a single extraction run.
type Options struct {
	Dir        string
	Overwrite  bool
	Verbose    bool
	MaxEntries int
	MaxBytes   int64
}

// Stats counts what a run produced.
type Stats struct {
	Files   int
	Dirs    int
	Links   int
	Skipped int
	Bytes   int64
}

func (o Options) withDefaults() Options {
	if o.MaxEntries <= 0 {
		o.MaxEntries = DefaultMaxEntries
	}
	if o.MaxBytes <= 0 {
		o.MaxBytes = DefaultMaxBytes
	}
	return o
}

// CleanName normalises an entry name and rejects anything that could
// resolve outside the destination directory.
func CleanName(name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("%w: empty name", ErrUnsafePath)
	}
	if strings.IndexByte(name, 0) >= 0 {
		return "", fmt.Errorf("%w: %q contains a NUL byte", ErrUnsafePath, name)
	}
	if strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("%w: %q is absolute", ErrUnsafePath, name)
	}
	if len(name) > 1 && name[1] == ':' {
		return "", fmt.Errorf("%w: %q looks like a drive path", ErrUnsafePath, name)
	}
	cleaned := path.Clean(name)
	if cleaned == "." {
		return "", nil
	}
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("%w: %q climbs out of the destination", ErrUnsafePath, name)
	}
	return cleaned, nil
}

// resolve joins a cleaned entry name onto dir and double-checks the result.
func resolve(dir, cleaned string) (string, error) {
	target := filepath.Join(dir, filepath.FromSlash(cleaned))
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrUnsafePath, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q escapes %s", ErrUnsafePath, cleaned, dir)
	}
	return target, nil
}

// Extractor walks a tar stream and writes the safe entries under Options.Dir.
type Extractor struct {
	opts  Options
	stats Stats
}

// NewExtractor prepares an extractor with the default limits filled in.
func NewExtractor(opts Options) *Extractor {
	return &Extractor{opts: opts.withDefaults()}
}

// Stats returns the counters collected so far.
func (e *Extractor) Stats() Stats { return e.stats }

// Extract reads every header from r and stops at the first problem.
func (e *Extractor) Extract(r io.Reader) (Stats, error) {
	if e.opts.Dir == "" {
		return e.stats, errors.New("destination directory is required")
	}
	if err := os.MkdirAll(e.opts.Dir, 0o755); err != nil {
		return e.stats, err
	}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return e.stats, err
		}
		if e.stats.Files+e.stats.Dirs+e.stats.Links >= e.opts.MaxEntries {
			return e.stats, ErrTooManyItems
		}
		if err := e.handle(tr, hdr); err != nil {
			return e.stats, err
		}
	}
	return e.stats, nil
}

func (e *Extractor) handle(r io.Reader, hdr *tar.Header) error {
	name, err := CleanName(hdr.Name)
	if err != nil {
		return err
	}
	if name == "" {
		return nil
	}
	target, err := resolve(e.opts.Dir, name)
	if err != nil {
		return err
	}
	switch hdr.Typeflag {
	case tar.TypeDir:
		return e.makeDir(target)
	case tar.TypeReg:
		return e.writeFile(r, hdr, target)
	case tar.TypeSymlink, tar.TypeLink:
		return e.makeLink(hdr, name, target)
	default:
		e.stats.Skipped++
		e.logf("skip %s: unsupported type %q", name, hdr.Typeflag)
		return nil
	}
}

func (e *Extractor) makeDir(target string) error {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	e.stats.Dirs++
	e.logf("dir  %s", filepath.ToSlash(target))
	return nil
}

func (e *Extractor) writeFile(r io.Reader, hdr *tar.Header, target string) error {
	if hdr.Size > e.opts.MaxBytes-e.stats.Bytes {
		return fmt.Errorf("%w: %s needs %d bytes", ErrEntryTooBig, hdr.Name, hdr.Size)
	}
	if !e.opts.Overwrite {
		if _, err := os.Lstat(target); err == nil {
			return fmt.Errorf("%w: %s", ErrExists, filepath.ToSlash(target))
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if hdr.Mode&0o111 != 0 {
		mode = 0o755
	}
	file, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(file, io.LimitReader(r, hdr.Size))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if written != hdr.Size {
		return fmt.Errorf("short read on %s: %d of %d bytes", hdr.Name, written, hdr.Size)
	}
	e.stats.Files++
	e.stats.Bytes += written
	e.logf("file %s (%d bytes)", filepath.ToSlash(target), written)
	return nil
}

func (e *Extractor) makeLink(hdr *tar.Header, name, target string) error {
	linkName, err := CleanName(hdr.Linkname)
	if err != nil {
		return err
	}
	if linkName == "" {
		return fmt.Errorf("%w: %s has an empty target", ErrLinkEscape, name)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	_ = os.Remove(target)
	if hdr.Typeflag == tar.TypeLink {
		source, err := resolve(e.opts.Dir, linkName)
		if err != nil {
			return err
		}
		if err := os.Link(source, target); err != nil {
			return err
		}
	} else if err := os.Symlink(filepath.FromSlash(linkName), target); err != nil {
		return err
	}
	e.stats.Links++
	e.logf("link %s -> %s", filepath.ToSlash(target), linkName)
	return nil
}

func (e *Extractor) logf(format string, args ...any) {
	if !e.opts.Verbose {
		return
	}
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}
