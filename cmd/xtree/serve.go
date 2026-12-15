package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

//go:embed web/index.html
var indexHTML []byte

// view is the part of a scanned tree sent to the browser.
type view struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"` // dir, file, symlink, other, or "more" for grouped entries
	Size     int64   `json:"size"`
	Count    int     `json:"count,omitempty"` // entries grouped into a "more" node
	More     bool    `json:"more,omitempty"`  // folder has children that were not sent
	Children []*view `json:"children,omitempty"`
}

type server struct {
	root   string // folder shown when the page first loads
	stderr io.Writer

	mu     sync.Mutex
	cached *node // the most recent scan
}

// serve runs the web UI on localhost until the process is stopped.
func serve(root string, port int, stdout, stderr io.Writer) int {
	abs, err := filepath.Abs(root)
	if err == nil {
		var info os.FileInfo
		if info, err = os.Stat(abs); err == nil && !info.IsDir() {
			err = fmt.Errorf("%s: not a directory", abs)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "xtree: %v\n", err)
		return 1
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		fmt.Fprintf(stderr, "xtree: %v\n", err)
		return 1
	}
	s := &server{root: abs, stderr: stderr}
	fmt.Fprintf(stdout, "xtree: serving %s at http://%s (Ctrl-C to stop)\n", abs, ln.Addr())
	if err := http.Serve(ln, s.handler()); err != nil {
		fmt.Fprintf(stderr, "xtree: %v\n", err)
		return 1
	}
	return 0
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/info", s.handleInfo)
	mux.HandleFunc("GET /api/dirs", s.handleDirs)
	mux.HandleFunc("GET /api/tree", s.handleTree)

	// The server lists the local filesystem, so only answer requests that
	// were addressed to localhost. This stops other websites from reaching
	// it through a DNS name that points at 127.0.0.1.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		switch strings.Trim(host, "[]") {
		case "localhost", "127.0.0.1", "::1":
			mux.ServeHTTP(w, r)
		default:
			http.Error(w, "forbidden", http.StatusForbidden)
		}
	})
}

func (s *server) handleInfo(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	writeJSON(w, http.StatusOK, map[string]string{"root": s.root, "home": home})
}

// handleDirs lists the folders inside ?path= for the folder picker.
func (s *server) handleDirs(w http.ResponseWriter, r *http.Request) {
	path, err := s.resolve(r.URL.Query().Get("path"))
	if err != nil {
		writeError(w, err)
		return
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		writeError(w, err)
		return
	}
	dirs := []string{}
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return strings.ToLower(dirs[i]) < strings.ToLower(dirs[j]) })
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "parent": filepath.Dir(path), "dirs": dirs})
}

// handleTree returns the scanned tree under ?path=.
//
//	depth    levels below path to send (default 1, or unlimited with top)
//	top      only the N largest entries, as with the --top flag
//	limit    at most N children per folder; the rest become one "more" node
//	minfrac  children smaller than this fraction of path's size join "more"
//	refresh  rescan the disk instead of using the cached scan
func (s *server) handleTree(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	path, err := s.resolve(q.Get("path"))
	if err != nil {
		writeError(w, err)
		return
	}
	num := func(name string) int {
		n, _ := strconv.Atoi(q.Get(name))
		return max(n, 0)
	}
	top, limit := num("top"), num("limit")
	depth := num("depth")
	if !q.Has("depth") && top == 0 {
		depth = 1
	}
	minfrac, _ := strconv.ParseFloat(q.Get("minfrac"), 64)

	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.tree(path, q.Has("refresh"))
	if err != nil {
		writeError(w, err)
		return
	}
	var keep map[*node]bool
	if top > 0 {
		keep = topSet(n, top, depth)
		limit, minfrac = 0, 0
	}
	if depth == 0 {
		depth = -1
	}
	min := int64(minfrac * float64(n.Size))
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "tree": buildView(n, depth, limit, min, keep)})
}

// resolve turns a path from the browser into a clean absolute one. An empty
// path means the startup folder and a leading ~ means the home folder.
func (s *server) resolve(path string) (string, error) {
	if path == "" {
		return s.root, nil
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s: not an absolute path", path)
	}
	return filepath.Clean(path), nil
}

// tree returns the scanned node for path, reusing the cached scan when path
// is inside it. Callers must hold s.mu.
func (s *server) tree(path string, refresh bool) (*node, error) {
	if s.cached != nil && !refresh {
		if n := find(s.cached, path); n != nil {
			return n, nil
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s: not a directory", path)
	}
	warn := func(err error) { fmt.Fprintf(s.stderr, "xtree: %v\n", err) }
	s.cached = scan(path, path, info, 0, warn)
	return s.cached, nil
}

// find returns the node for path inside the tree rooted at root, or nil.
func find(root *node, path string) *node {
	rel, err := filepath.Rel(root.path, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil
	}
	n := root
	if rel == "." {
		return n
	}
next:
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		for _, c := range n.Children {
			if c.Name == name {
				n = c
				continue next
			}
		}
		return nil
	}
	if n.Type != "dir" {
		return nil
	}
	return n
}

// buildView copies n for the browser, depth levels down (negative =
// unlimited). With keep set, only those entries are copied. Otherwise each
// folder sends at most limit children (0 = all) of at least min bytes and
// groups the rest into one "more" node.
func buildView(n *node, depth, limit int, min int64, keep map[*node]bool) *view {
	v := &view{Name: n.Name, Type: n.Type, Size: n.Size}
	if depth == 0 {
		v.More = len(n.Children) > 0
		return v
	}
	var rest int64
	restCount := 0
	for i, c := range n.Children {
		switch {
		case keep != nil:
			if keep[c] {
				v.Children = append(v.Children, buildView(c, depth-1, limit, min, keep))
			}
		case (limit > 0 && i >= limit) || c.Size < min:
			rest += c.Size
			restCount++
		default:
			v.Children = append(v.Children, buildView(c, depth-1, limit, min, keep))
		}
	}
	if restCount > 0 {
		v.Children = append(v.Children, &view{Name: fmt.Sprintf("%d more", restCount), Type: "more", Size: rest, Count: restCount})
	}
	return v
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, os.ErrNotExist) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
