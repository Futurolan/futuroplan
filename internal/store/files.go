package store

import (
	"io"
	"os"
	"path/filepath"
)

// WriteFileAtomic replaces a file so that a power cut leaves either the old or
// the new content, never a mix.
func WriteFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	return publish(f, tmp, path, err)
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	return publish(out, tmp, dst, err)
}

// publish closes a temporary file and gives it its final name, or removes it
// when a previous step failed.
func publish(f *os.File, tmp, dst string, err error) error {
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return syncDir(filepath.Dir(dst))
}

// syncDir makes renames and deletions in a directory survive a power cut.
func syncDir(dir string) error {
	d, err := os.Open(dir) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return d.Sync()
}
