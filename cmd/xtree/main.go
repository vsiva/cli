// Command xtree prints a directory tree with every level sorted by size,
// largest first.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/vsiva/cli/internal/humansize"
)

type node struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Size     int64   `json:"size"`
	Children []*node `json:"children,omitempty"`

	path  string
	depth int
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("xtree", flag.ContinueOnError)
	flags.SetOutput(stderr)
	top := flags.Int("top", 0, "show only the `N` largest files/folders in the whole tree (0 = all)")
	depth := flags.Int("depth", 0, "show at most `N` levels below the root (0 = unlimited)")
	asJSON := flags.Bool("json", false, "print the tree as JSON, with sizes in bytes")
	web := flags.Bool("serve", false, "start a local web server that visualizes the tree")
	port := flags.Int("port", 8787, "port for --serve (0 = pick a free one)")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "usage: xtree [--top N] [--depth N] [--json] [path]\n       xtree --serve [--port N] [path]")
		flags.PrintDefaults()
	}

	// The flag package stops at the first positional argument; keep parsing
	// so flags may come before or after the path.
	var paths []string
	rest := args
	for {
		if err := flags.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		if flags.NArg() == 0 {
			break
		}
		paths = append(paths, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	if len(paths) > 1 || *top < 0 || *depth < 0 {
		flags.Usage()
		return 2
	}
	root := "."
	if len(paths) == 1 {
		root = paths[0]
	}

	if *web {
		return serve(root, *port, stdout, stderr)
	}

	info, err := os.Stat(root)
	if err != nil {
		fmt.Fprintf(stderr, "xtree: %v\n", err)
		return 1
	}
	failed := false
	warn := func(err error) {
		failed = true
		fmt.Fprintf(stderr, "xtree: %v\n", err)
	}
	tree := scan(root, root, info, 0, warn)
	limitDepth(tree, *depth)
	limitTop(tree, *top)

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(tree); err != nil {
			fmt.Fprintf(stderr, "xtree: %v\n", err)
			return 1
		}
	} else {
		render(stdout, tree)
	}
	if failed {
		return 1
	}
	return 0
}

// scan builds the tree under path. A folder's size is the sum of everything
// inside it; anything else reports its own size as `ls -l` would. Symlinks
// are not followed.
func scan(path, name string, info fs.FileInfo, depth int, warn func(error)) *node {
	n := &node{Name: name, Type: typeOf(info.Mode()), Size: info.Size(), path: path, depth: depth}
	if !info.IsDir() {
		return n
	}
	n.Size = 0
	entries, err := os.ReadDir(path)
	if err != nil {
		warn(err)
	}
	for _, e := range entries {
		ci, err := e.Info()
		if err != nil {
			warn(err)
			continue
		}
		c := scan(filepath.Join(path, e.Name()), e.Name(), ci, depth+1, warn)
		n.Size += c.Size
		n.Children = append(n.Children, c)
	}
	sort.Slice(n.Children, func(i, j int) bool {
		a, b := n.Children[i], n.Children[j]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Name < b.Name
	})
	return n
}

func typeOf(m fs.FileMode) string {
	switch {
	case m.IsDir():
		return "dir"
	case m&fs.ModeSymlink != 0:
		return "symlink"
	case m.IsRegular():
		return "file"
	default:
		return "other"
	}
}

// limitDepth hides everything more than max levels below the root. Sizes
// still include the hidden entries.
func limitDepth(n *node, max int) {
	if max == 0 {
		return
	}
	if n.depth >= max {
		n.Children = nil
		return
	}
	for _, c := range n.Children {
		limitDepth(c, max)
	}
}

// limitTop keeps only the top largest entries below the root.
func limitTop(root *node, top int) {
	if top == 0 {
		return
	}
	keep := topSet(root, top, 0)
	var prune func(*node)
	prune = func(n *node) {
		kept := n.Children[:0]
		for _, c := range n.Children {
			if keep[c] {
				prune(c)
				kept = append(kept, c)
			}
		}
		n.Children = kept
	}
	prune(root)
}

// topSet returns the top largest entries below root, looking at most
// maxDepth levels down (0 = unlimited). A folder is never smaller than
// anything inside it, and ties go to the shallower entry, so every entry in
// the set has its parents in the set too.
func topSet(root *node, top, maxDepth int) map[*node]bool {
	var all []*node
	var collect func(n *node, level int)
	collect = func(n *node, level int) {
		if maxDepth > 0 && level >= maxDepth {
			return
		}
		for _, c := range n.Children {
			all = append(all, c)
			collect(c, level+1)
		}
	}
	collect(root, 0)
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		return a.path < b.path
	})
	if len(all) > top {
		all = all[:top]
	}
	keep := make(map[*node]bool, len(all))
	for _, n := range all {
		keep[n] = true
	}
	return keep
}

func render(w io.Writer, root *node) {
	width := 0
	dirs, files := 0, 0
	var measure func(*node)
	measure = func(n *node) {
		if l := len(humansize.Format(n.Size)); l > width {
			width = l
		}
		for _, c := range n.Children {
			if c.Type == "dir" {
				dirs++
			} else {
				files++
			}
			measure(c)
		}
	}
	measure(root)

	label := func(n *node) string {
		s := fmt.Sprintf("[%*s]  %s", width, humansize.Format(n.Size), n.Name)
		if n.Type == "symlink" {
			if target, err := os.Readlink(n.path); err == nil {
				s += " -> " + target
			}
		}
		return s
	}
	var walk func(n *node, prefix string)
	walk = func(n *node, prefix string) {
		for i, c := range n.Children {
			branch, indent := "├── ", "│   "
			if i == len(n.Children)-1 {
				branch, indent = "└── ", "    "
			}
			fmt.Fprintln(w, prefix+branch+label(c))
			walk(c, prefix+indent)
		}
	}
	fmt.Fprintln(w, label(root))
	walk(root, "")
	fmt.Fprintf(w, "\n%s, %s, %s total\n",
		plural(dirs, "directory", "directories"), plural(files, "file", "files"),
		humansize.Format(root.Size))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
