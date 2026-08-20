# safeextract

A small tar extractor that refuses to write outside the directory you hand it.
I wrote it while learning Go, mostly to understand `archive/tar` and how path
traversal bugs end up in real unpackers.

## Quick start

```sh
go build -o safeextract .
./safeextract bundle.tar --dir out/
```

A tiny sample archive to try it on:

```sh
tar -cf bundle.tar -C fixtures site.conf zones/example.zone
```

```text
4 files, 2 dirs, 0 links, 1 skipped, 913 bytes -> out/
```

## Flags

| Flag | Default | What it does |
| --- | --- | --- |
| `--dir` | `.` | Destination directory, created if missing |
| `--overwrite` | off | Replace files that already exist |
| `--verbose` | off | Print each entry as it is handled |
| `--max-entries` | `10000` | Stop after this many entries |
| `--max-bytes` | `268435456` | Total uncompressed bytes allowed |

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Archive unpacked |
| `1` | Extraction stopped: unsafe path, size limit, io error |
| `2` | Bad usage, for example no archive given |

## What gets rejected

- absolute names such as `/etc/passwd` or `C:/windows`
- parent traversal such as `../x` or `a/../../x`
- symlinks and hardlinks whose target leaves `--dir`
- entries past `--max-entries` or `--max-bytes`

Only files, directories and links are written; other entry types are skipped
and counted in the summary line.

## Tests

```sh
go test ./...
```

The name checks are a table in `extract_test.go`, so adding another hostile
name is usually a one-line change.
