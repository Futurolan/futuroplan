// Package plans turns the PDF files and images of the halls into tiles that a
// phone can display.
package plans

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
)

// Kinds of files.
const (
	PDF   = "pdf"
	Image = "image"
)

// Page is one page of a file, with its size as displayed: PDF points once the
// rotation is applied, or pixels.
type Page struct {
	Number int     `json:"number"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

const (
	maxPages  = 50
	maxPixels = 120_000_000 // of an imported image
)

// sourceName is the name of the original file in its directory.
const sourceName = "source"

// kindOf recognises a file by its content, not by its name.
func kindOf(path string) (string, error) {
	f, err := os.Open(path) // #nosec G304 -- internal path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, 1024)
	n, _ := f.Read(head)
	head = head[:n]
	switch {
	case bytes.Contains(head, []byte("%PDF-")):
		return PDF, nil
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")), bytes.HasPrefix(head, []byte("\xff\xd8\xff")):
		return Image, nil
	}
	return "", inventory.Refuse("Format non pris en charge : choisis un PDF, un PNG ou un JPEG.")
}

// run executes a tool of Poppler or libvips. Its messages only matter when it
// fails: real plans cause warnings without any visible defect.
func run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- constant names, no shell
	cmd.Dir = dir
	// Large temporary files must not go to /tmp, which is in memory.
	cmd.Env = append(os.Environ(), "TMPDIR="+dir, "VIPS_CONCURRENCY=2", "LC_ALL=C")
	cmd.WaitDelay = 5 * time.Second
	var out, messages bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &messages
	if err := cmd.Run(); err != nil {
		text := messages.String()
		return nil, fmt.Errorf("%s: %w: %s", name, err, text[max(0, len(text)-500):])
	}
	return out.Bytes(), nil
}

var (
	pageCount = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)
	pageSize  = regexp.MustCompile(`(?m)^Page\s+(\d+) size:\s+([\d.]+) x ([\d.]+) pts`)
	pageRot   = regexp.MustCompile(`(?m)^Page\s+(\d+) rot:\s+(-?\d+)`)
)

func inspect(ctx context.Context, dir string) (kind string, pages []Page, err error) {
	kind, err = kindOf(filepath.Join(dir, sourceName))
	if err != nil {
		return "", nil, err
	}
	if kind == Image {
		w, h, err := imageSize(ctx, dir, sourceName)
		if err != nil {
			return "", nil, unreadable(ctx, err)
		}
		if w*h > maxPixels {
			return "", nil, inventory.Refuse("Image trop grande : %d x %d pixels.", w, h)
		}
		return kind, []Page{{1, float64(w), float64(h)}}, nil
	}
	out, err := run(ctx, dir, "pdfinfo", "-f", "1", "-l", strconv.Itoa(maxPages), sourceName)
	if err != nil {
		return "", nil, unreadable(ctx, err)
	}
	pages, err = parsePages(string(out))
	return kind, pages, err
}

// unreadable hides the failure of a tool behind a sentence for people.
func unreadable(ctx context.Context, err error) error {
	if ctx.Err() != nil || errors.Is(err, exec.ErrNotFound) {
		return err
	}
	return inventory.Refuse("Fichier illisible, protégé ou abîmé.")
}

func parsePages(info string) ([]Page, error) {
	if m := pageCount.FindStringSubmatch(info); m != nil {
		if n, _ := strconv.Atoi(m[1]); n > maxPages {
			return nil, inventory.Refuse("Ce PDF a %d pages. Exporte seulement celles des plans (%d au plus).", n, maxPages)
		}
	}
	rotated := map[string]bool{}
	for _, m := range pageRot.FindAllStringSubmatch(info, -1) {
		deg, _ := strconv.Atoi(m[2])
		rotated[m[1]] = deg%180 != 0
	}
	var pages []Page
	for _, m := range pageSize.FindAllStringSubmatch(info, -1) {
		n, err1 := strconv.Atoi(m[1])
		w, err2 := strconv.ParseFloat(m[2], 64)
		h, err3 := strconv.ParseFloat(m[3], 64)
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, err
		}
		if rotated[m[1]] {
			w, h = h, w
		}
		if w > 0 && h > 0 {
			pages = append(pages, Page{n, w, h})
		}
	}
	if len(pages) == 0 {
		return nil, inventory.Refuse("Ce PDF n'a aucune page lisible.")
	}
	return pages, nil
}

func imageSize(ctx context.Context, dir, name string) (w, h int, err error) {
	for _, f := range []struct {
		field string
		to    *int
	}{{"width", &w}, {"height", &h}} {
		out, err := run(ctx, dir, "vipsheader", "-f", f.field, name)
		if err != nil {
			return 0, 0, err
		}
		if *f.to, err = strconv.Atoi(strings.TrimSpace(string(out))); err != nil {
			return 0, 0, err
		}
	}
	// A photo may be stored sideways.
	if out, err := run(ctx, dir, "vipsheader", "-f", "orientation", name); err == nil {
		if o, _ := strconv.Atoi(strings.TrimSpace(string(out))); o >= 5 {
			w, h = h, w
		}
	}
	return w, h, nil
}
