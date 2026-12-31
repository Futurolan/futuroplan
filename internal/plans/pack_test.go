package plans

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPack(t *testing.T) {
	from, _ := library(t)
	to, _ := library(t)
	const files = "0123456789abcdef0123456789abcdef"
	tile := filepath.Join(files, Dark, "3", "2", "1.webp")
	for _, name := range []string{tile, filepath.Join(files, "source.pdf")} {
		if err := os.MkdirAll(filepath.Join(from.versions, filepath.Dir(name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(from.versions, name), []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, render := range []string{Light, Original} {
		if err := os.MkdirAll(filepath.Join(from.versions, files, render), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	f, err := from.Pack(files)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := to.Unpack(files, f); err != nil || !to.Has(files) {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(to.versions, tile)); err != nil || string(data) != "content" {
		t.Errorf("%q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(to.versions, files, "source.pdf")); err == nil {
		t.Error("the source file was sent")
	}
}

func TestUnpackRefusals(t *testing.T) {
	l, _ := library(t)
	const files = "0123456789abcdef0123456789abcdef"
	for _, name := range []string{"", "../../x.webp", "dark/1/2/../../../x.webp", "/dark/1/2/3.webp", "dark/1/2/3.html"} {
		var b bytes.Buffer
		w := tar.NewWriter(&b)
		if name != "" {
			_ = w.WriteHeader(&tar.Header{Name: name, Mode: 0o600})
		}
		_ = w.Close()
		if err := l.Unpack(files, &b); err == nil || l.Has(files) {
			t.Errorf("%q accepted", name)
		}
	}
	if l.Unpack("../x", &bytes.Buffer{}) == nil {
		t.Error("name accepted")
	}
	left, _ := filepath.Glob(filepath.Join(l.uploads, "*"))
	if len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}
