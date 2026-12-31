package plans

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
)

// The online instance receives the tiles of the plans, never their source file.

// Has tells whether the tiles of a version are here.
func (l *Library) Has(files string) bool {
	if !token.MatchString(files) {
		return false
	}
	_, err := os.Stat(filepath.Join(l.versions, files))
	return err == nil
}

// temporary opens a file that disappears when it is closed.
func (l *Library) temporary() (*os.File, error) {
	f, err := os.CreateTemp(l.uploads, "tiles-")
	if err != nil {
		return nil, err
	}
	return f, os.Remove(f.Name())
}

// Pack returns an archive of the tiles of a version, to be closed.
func (l *Library) Pack(files string) (_ *os.File, err error) {
	if !l.Has(files) {
		return nil, fs.ErrNotExist
	}
	f, err := l.temporary()
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
		}
	}()
	root := os.DirFS(filepath.Join(l.versions, files))
	w := tar.NewWriter(f)
	for _, render := range []string{Light, Dark, Original} {
		if err := fs.WalkDir(root, render, func(name string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !tilePath.MatchString(name) {
				return err
			}
			data, err := fs.ReadFile(root, name)
			if err != nil {
				return err
			}
			if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data))}); err != nil {
				return err
			}
			_, err = w.Write(data)
			return err
		}); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	_, err = f.Seek(0, io.SeekStart)
	return f, err
}

var tilePath = regexp.MustCompile(`^(` + Light + `|` + Dark + `|` + Original + `)/\d{1,5}/\d{1,5}/\d{1,5}\.webp$`)

const (
	maxPacked = 1 << 30
	maxTiles  = 200_000
)

// Receiver opens the file that gathers an archive before Unpack.
func (l *Library) Receiver() (*os.File, error) { return l.temporary() }

// Unpack stores the tiles of a version, all or nothing.
func (l *Library) Unpack(files string, r io.Reader) (err error) {
	if !token.MatchString(files) {
		return errors.New("unexpected name")
	}
	if l.Has(files) {
		return nil
	}
	dir, err := os.MkdirTemp(l.uploads, "tiles-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in := tar.NewReader(io.LimitReader(r, maxPacked))
	for n := 0; ; n++ {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			if n == 0 {
				return errors.New("no tile received")
			}
			break
		}
		if err != nil {
			return err
		}
		// Also keeps the files inside the directory.
		if n >= maxTiles || h.Typeflag != tar.TypeReg || !tilePath.MatchString(h.Name) {
			return fmt.Errorf("unexpected tile %q", h.Name)
		}
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(path.Dir(h.Name))), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(dir, filepath.FromSlash(h.Name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- checked above
		if err != nil {
			return err
		}
		_, err = io.Copy(f, in) // #nosec G110 -- bounded above
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return os.Rename(dir, filepath.Join(l.versions, files))
}

// Tidy removes what an interrupted reception left. Call it at startup only.
func (l *Library) Tidy() {
	left, _ := filepath.Glob(filepath.Join(l.uploads, "tiles-*"))
	for _, name := range left {
		_ = os.RemoveAll(name)
	}
}
