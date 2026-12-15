# Silly CLI Utils

A collection of small command-line utilities written in Go.

## Install

Install a utility straight from GitHub, without cloning this repository
(needs Go; the binary lands in `~/go/bin`):

```bash
go install github.com/vsiva/cli/cmd/xtree@latest
```

## Layout

- `cmd/<name>/` holds one utility each.
- `internal/` holds code shared between utilities.

Build everything into `bin/`:

```bash
go build -o bin/ ./cmd/...
```

Or install every utility from the checkout into `~/go/bin`:

```bash
go install ./cmd/...
```

Run the tests:

```bash
go test ./...
```

## xtree

Prints a directory tree like `tree`, with every level sorted by size, largest
first. A folder's size is the total of everything inside it. Sizes are byte
lengths as shown by `ls -lh`. Dotfiles are always included and symlinks are
not followed.

```bash
go run ./cmd/xtree ~/projects --depth 1
```

```
[9.3G]  /Users/me/projects
├── [6.2G]  kotlin
├── [2.1G]  heapdive
├── [351M]  leakcanary
└── [8.0K]  .DS_Store

3 directories, 1 file, 9.3G total
```

| Flag | Meaning |
|---|---|
| `--top N` | Show only the N largest files and folders in the whole tree (plus the root). |
| `--depth N` | Show at most N levels below the root. Folder sizes still count everything inside. |
| `--json` | Print the tree as JSON, with sizes in bytes. |
| `--serve` | Start the web view instead of printing. |
| `--port N` | Port for `--serve` (default 8787, 0 picks a free one). |

With no path, xtree uses the current directory. When `--top` and `--depth`
are combined, `--top` picks only from the entries `--depth` leaves visible.

### Web view

```bash
go run ./cmd/xtree --serve ~/projects
```

Then open http://127.0.0.1:8787. Press Ctrl-C in the terminal to stop it.

- **Views**: switch between Tree, Treemap and Icicle in the header.
- **Tree**: the CLI output with a size bar per row. Click a folder to expand it.
- **Treemap and Icicle**: click a folder to zoom in; use the breadcrumb at the
  top left to go back up. Hover to see the full path and size.
- **Change folder…**: browse to a different root folder.
- **Top**: same meaning as `--top`.
- **Depth**: how many levels the treemap and icicle draw.
- **Rescan**: the first load of a folder scans the disk and later views reuse
  that scan; press this to scan again.
- **Theme**: light by default, with a dark toggle.

The server listens on 127.0.0.1 only and refuses requests addressed to any
other host name, because it can list any folder you can read.

## License

Apache License 2.0. See [LICENSE](LICENSE).
