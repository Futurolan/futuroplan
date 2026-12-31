package plans

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Futurolan/futuroplan/internal/store"
)

// A blank plan is an ordinary one, with tiles made here instead of read from a
// file: the screens and the online instance show it like the others.

const (
	// An A3 page, like the usual plans: markers and zoom levels then suit both.
	blankWidth  = 1191
	blankHeight = 842
	// Nothing on it needs to be sharp.
	blankResolution = dpi / 4
	// The edge is drawn, since devices cannot be placed beyond it.
	blankEdge = 4 // pixels
)

// Blank returns the source of a new blank plan.
func Blank() store.PlanSource {
	return store.PlanSource{Files: newToken(), FileName: store.BlankName, Kind: PDF, Page: store.BlankPage}
}

// drawBlank writes the image of a blank plan.
func drawBlank(dir, name string) (out store.PlanImage, err error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return out, err
	}
	out = store.PlanImage{Width: blankWidth, Height: blankHeight, Scale: blankResolution / 72.0}
	w, h := int(out.Width*out.Scale), int(out.Height*out.Scale)
	f, err := os.Create(filepath.Join(dir, name)) // #nosec G304 -- internal path
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	b := bufio.NewWriter(f)
	_, _ = fmt.Fprintf(b, "P6\n%d %d\n255\n", w, h) // Flush returns the first error
	for y := range h {
		for x := range w {
			c := byte(255)
			if min(x, y, w-1-x, h-1-y) < blankEdge {
				c = 0
			}
			_, _ = b.Write([]byte{c, c, c})
		}
	}
	return out, b.Flush()
}
