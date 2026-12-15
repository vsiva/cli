package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
)

func testServer(t *testing.T) (base, root string) {
	t.Helper()
	fixture(t)
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer((&server{root: root, stderr: io.Discard}).handler())
	t.Cleanup(ts.Close)
	return ts.URL, root
}

func getJSON(t *testing.T, rawURL string, out any) {
	t.Helper()
	resp, err := http.Get(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("%s: status %d: %s", rawURL, resp.StatusCode, body)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatal(err)
	}
}

type treeResp struct {
	Path string
	Tree view
}

func names(v view) []string {
	var out []string
	for _, c := range v.Children {
		out = append(out, c.Name)
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestServeTree(t *testing.T) {
	base, root := testServer(t)

	// Default: one level, folders flagged as having more inside.
	var got treeResp
	getJSON(t, base+"/api/tree", &got)
	if got.Path != root || got.Tree.Size != 5015 || !equal(names(got.Tree), []string{"a", "b", ".tiny"}) {
		t.Fatalf("unexpected tree: %+v", got)
	}
	if a := got.Tree.Children[0]; !a.More || len(a.Children) != 0 {
		t.Errorf("a should be unexpanded with more=true: %+v", a)
	}

	// A subfolder, served from the cached scan.
	got = treeResp{}
	getJSON(t, base+"/api/tree?path="+url.QueryEscape(root+"/a"), &got)
	if got.Tree.Size != 3010 || !equal(names(got.Tree), []string{"big", "small"}) {
		t.Errorf("unexpected subtree: %+v", got.Tree)
	}

	// limit groups the smaller entries.
	got = treeResp{}
	getJSON(t, base+"/api/tree?limit=1", &got)
	if !equal(names(got.Tree), []string{"a", "2 more"}) {
		t.Fatalf("unexpected children: %v", names(got.Tree))
	}
	if more := got.Tree.Children[1]; more.Type != "more" || more.Size != 2005 || more.Count != 2 {
		t.Errorf("unexpected more node: %+v", more)
	}

	// top matches the CLI: a and a/big only.
	got = treeResp{}
	getJSON(t, base+"/api/tree?top=2", &got)
	if !equal(names(got.Tree), []string{"a"}) || !equal(names(*got.Tree.Children[0]), []string{"big"}) {
		t.Errorf("unexpected top tree: %+v", got.Tree)
	}
}

func TestServeDirs(t *testing.T) {
	base, root := testServer(t)
	var got struct {
		Path, Parent string
		Dirs         []string
	}
	getJSON(t, base+"/api/dirs", &got)
	if got.Path != root || !equal(got.Dirs, []string{"a", "b"}) {
		t.Errorf("unexpected dirs: %+v", got)
	}
}

func TestServeRejectsOtherHosts(t *testing.T) {
	base, _ := testServer(t)
	req, _ := http.NewRequest("GET", base+"/api/info", nil)
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("status = %d, want 403", resp.StatusCode)
	}
}
