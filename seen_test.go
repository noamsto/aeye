package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func seenFixture(t *testing.T, lines ...string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("AEYE_DIR", dir)
	t.Setenv("AEYE_OWNER", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	t.Setenv("AEYE_SESSION_ID", "")
	if err := os.MkdirAll(filepath.Join(dir, "images"), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath("k1"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	return dir
}

func TestStartIndex(t *testing.T) {
	imgs := []imageEntry{
		{Path: "/a.png", Source: "image"},
		{Path: "/b.png", Source: "image"},
		{Path: "/c.png", Source: "d2", Name: "flow"},
	}
	cases := []struct {
		name, start string
		want        int
		ok          bool
	}{
		{"by key", "/b.png", 1, true},
		{"by diagram key", "d2:flow", 2, true},
		{"by index", "2", 2, true},
		{"unknown key", "/nope.png", 0, false},
		{"index out of range", "3", 0, false},
		{"negative index", "-1", 0, false},
		{"empty", "", 0, false},
	}
	for _, c := range cases {
		got, ok := startIndex(imgs, c.start)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: startIndex(%q) = %d,%v; want %d,%v", c.name, c.start, got, ok, c.want, c.ok)
		}
	}
}

func TestWritePosition(t *testing.T) {
	m := galleryModel{images: []imageEntry{{Path: "/a.png"}, {Path: "/b.png"}}, cursor: 1}
	var buf bytes.Buffer
	writePosition(&buf, m)
	if got := buf.String(); got != "/b.png\n" {
		t.Errorf("position = %q, want %q", got, "/b.png\n")
	}
	buf.Reset()
	writePosition(&buf, galleryModel{})
	if buf.Len() != 0 {
		t.Errorf("empty carousel printed %q, want nothing", buf.String())
	}
}

func TestUnseenCountBeforeAndAfterDisplay(t *testing.T) {
	seenFixture(t,
		`{"path":"/a.png","source":"image","mtime":1}`,
		`{"path":"/b.png","source":"image","mtime":2}`,
		`{"path":"/b.png","source":"image","mtime":3}`, // re-capture: same image
	)
	if got := unseenCount("k1"); got != 2 {
		t.Fatalf("before display: unseen = %d, want 2", got)
	}
	m := galleryModel{pane: "k1", seen: readSeen("k1"), ready: true, visible: true,
		images: parseManifest(mustRead(t, manifestPath("k1")))}
	m.markSeen()
	if got := unseenCount("k1"); got != 1 {
		t.Fatalf("after displaying one: unseen = %d, want 1", got)
	}
	m.markSeen() // idempotent
	m.cursor = 1
	m.markSeen()
	if got := unseenCount("k1"); got != 0 {
		t.Fatalf("after displaying all: unseen = %d, want 0", got)
	}
}

func TestMarkSeenIgnoresHiddenOrNotReady(t *testing.T) {
	seenFixture(t, `{"path":"/a.png","source":"image","mtime":1}`)
	imgs := []imageEntry{{Path: "/a.png", Source: "image"}}
	for _, m := range []galleryModel{
		{pane: "k1", seen: map[string]bool{}, images: imgs, visible: true},
		{pane: "k1", seen: map[string]bool{}, images: imgs, ready: true},
	} {
		m.markSeen()
	}
	if got := unseenCount("k1"); got != 1 {
		t.Errorf("unseen = %d, want 1", got)
	}
}

func TestUnseenWithoutManifest(t *testing.T) {
	t.Setenv("AEYE_DIR", t.TempDir())
	var buf bytes.Buffer
	runUnseen("missing", &buf)
	if buf.String() != "0\n" {
		t.Errorf("output = %q, want %q", buf.String(), "0\n")
	}
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // test fixture path
	if err != nil {
		t.Fatal(err)
	}
	return b
}
