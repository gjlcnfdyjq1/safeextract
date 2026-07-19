package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

const usageText = `safeextract - unpack a tar archive without trusting its paths

usage:
  safeextract [flags] archive.tar

flags:
  --dir string        destination directory (default ".")
  --overwrite         replace files that already exist
  --verbose           log every entry that gets handled
  --max-entries int   stop after this many entries (default 10000)
  --max-bytes int     total uncompressed byte budget (default 268435456)

exit codes:
  0  archive unpacked
  1  extraction failed (unsafe path, size limit, io error)
  2  bad usage
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("safeextract", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usageText) }
	dir := fs.String("dir", ".", "destination directory")
	overwrite := fs.Bool("overwrite", false, "replace files that already exist")
	verbose := fs.Bool("verbose", false, "log every entry as it is handled")
	maxEntries := fs.Int("max-entries", DefaultMaxEntries, "stop after this many entries")
	maxBytes := fs.Int64("max-bytes", DefaultMaxBytes, "total uncompressed byte budget")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "expected exactly one archive path")
		fs.Usage()
		return 2
	}
	file, err := os.Open(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "open: %v\n", err)
		return 1
	}
	defer file.Close()
	ex := NewExtractor(Options{
		Dir:        *dir,
		Overwrite:  *overwrite,
		Verbose:    *verbose,
		MaxEntries: *maxEntries,
		MaxBytes:   *maxBytes,
	})
	stats, err := ex.Extract(file)
	if err != nil {
		fmt.Fprintf(stderr, "extract: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "%d files, %d dirs, %d links, %d skipped, %d bytes -> %s\n",
		stats.Files, stats.Dirs, stats.Links, stats.Skipped, stats.Bytes, *dir)
	return 0
}
