package main

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"4096": 4096, "512k": 512 << 10, "100M": 100 << 20, "100MB": 100 << 20,
		"100MiB": 100 << 20, "1.5G": 3 << 29, "2T": 2 << 40,
	}
	for in, want := range cases {
		got, err := parseSize(in)
		if err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "M", "-1", "abc"} {
		if _, err := parseSize(bad); err == nil {
			t.Errorf("parseSize(%q) should fail", bad)
		}
	}
}

func TestParseArgsInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	n := fs.Int("n", 0, "")
	y := fs.Bool("y", false, "")
	pos := parseArgs(fs, []string{"cache", "-n", "3", "trash", "-y"})
	if !reflect.DeepEqual(pos, []string{"cache", "trash"}) || *n != 3 || !*y {
		t.Fatalf("pos=%v n=%d y=%v", pos, *n, *y)
	}
}

func TestDupesRefine(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := write("a", "same content")
	b := write("b", "same content")
	c := write("c", "diff content") // same size, different bytes
	groups := [][]dupFile{{{a, 12, 0}, {b, 12, 0}, {c, 12, 0}}}
	groups = refine(refine(groups, 4, 2), -1, 2)
	if len(groups) != 1 || len(groups[0]) != 2 {
		t.Fatalf("got %v", groups)
	}
	if wasted(groups[0]) != 12 {
		t.Fatalf("wasted = %d", wasted(groups[0]))
	}
}

func TestScannerCountsTree(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub/deep"), 0o755)
	os.WriteFile(filepath.Join(dir, "sub/deep/f"), make([]byte, 64<<10), 0o644)
	os.WriteFile(filepath.Join(dir, "g"), make([]byte, 8<<10), 0o644)
	s, err := newScanner(dir, false, 4)
	if err != nil {
		t.Fatal(err)
	}
	s.maxDepth = 2
	root := &node{}
	total, files := s.run(dir, root)
	if files != 2 || total < 72<<10 {
		t.Fatalf("files=%d total=%d", files, total)
	}
	if len(root.children) != 1 || root.children[0].name != "sub" || len(root.children[0].children) != 1 {
		t.Fatalf("tree = %+v", root.children)
	}
}
