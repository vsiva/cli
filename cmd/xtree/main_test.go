package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fixture creates:
//
//	a/big 3000, a/small 10, b/mid 2000, .tiny 5
func fixture(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for name, size := range map[string]int{"a/big": 3000, "a/small": 10, "b/mid": 2000, ".tiny": 5} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
}

func xtree(t *testing.T, args ...string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	if code := run(args, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	return out.String()
}

func TestDefault(t *testing.T) {
	fixture(t)
	want := `[4.9K]  .
├── [2.9K]  a
│   ├── [2.9K]  big
│   └── [ 10B]  small
├── [2.0K]  b
│   └── [2.0K]  mid
└── [  5B]  .tiny

2 directories, 4 files, 4.9K total
`
	if got := xtree(t); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTop(t *testing.T) {
	fixture(t)
	want := `[4.9K]  .
└── [2.9K]  a
    └── [2.9K]  big

1 directory, 1 file, 4.9K total
`
	if got := xtree(t, ".", "--top", "2"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestDepth(t *testing.T) {
	fixture(t)
	want := `[4.9K]  .
├── [2.9K]  a
├── [2.0K]  b
└── [  5B]  .tiny

2 directories, 1 file, 4.9K total
`
	if got := xtree(t, "--depth", "1"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestJSON(t *testing.T) {
	fixture(t)
	var got node
	if err := json.Unmarshal([]byte(xtree(t, "--json", "--top", "3")), &got); err != nil {
		t.Fatal(err)
	}
	if got.Size != 5015 || got.Type != "dir" || len(got.Children) != 2 {
		t.Fatalf("unexpected root: %+v", got)
	}
	a, b := got.Children[0], got.Children[1]
	if a.Name != "a" || a.Size != 3010 || len(a.Children) != 1 || a.Children[0].Name != "big" {
		t.Errorf("unexpected a: %+v", a)
	}
	if b.Name != "b" || b.Size != 2000 || len(b.Children) != 0 {
		t.Errorf("unexpected b: %+v", b)
	}
}
