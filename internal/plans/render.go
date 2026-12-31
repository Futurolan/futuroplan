package plans

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Renders of a plan, produced at import. The first two are grey, so that only
// the states of the devices have colours.
const (
	Light    = "light"
	Dark     = "dark"
	Original = "original"
)

type rgb [3]byte

// A palette gives the colour of each grey level, from the lines (0) to the
// background (255).
type palette [256]rgb

// strength multiplies the ink, up to that of the lines.
func newPalette(lines, background rgb, strength float64) *palette {
	var p palette
	for i := range p {
		g := 255 - min(255, int(float64(255-i)*strength))
		for c := range 3 {
			p[i][c] = byte((int(lines[c])*(255-g) + int(background[c])*g + 127) / 255) // #nosec G115 -- between two bytes
		}
	}
	return &p
}

const (
	overviewStrength = 2.5
	// The overview starts two levels below the full resolution.
	overviewLevels = 2
)

var (
	lightPalette = newPalette(rgb{0x8a, 0x91, 0x9b}, rgb{0xff, 0xff, 0xff}, 1)
	darkPalette  = newPalette(rgb{0x8b, 0x95, 0xa3}, rgb{0x14, 0x18, 0x1f}, 1)

	// Seen from afar, thin lines are averaged with the background around them
	// until they vanish: the overview strengthens them.
	lightOverview = newPalette(rgb{0x8a, 0x91, 0x9b}, rgb{0xff, 0xff, 0xff}, overviewStrength)
	darkOverview  = newPalette(rgb{0x8b, 0x95, 0xa3}, rgb{0x14, 0x18, 0x1f}, overviewStrength)
)

// grey mixes the darkest channel (60 %) and the luminance (40 %), so that text
// in a light colour stays readable.
func grey(r, g, b byte) byte {
	luminance := (2126*int(r) + 7152*int(g) + 722*int(b)) / 10000
	return byte((6*int(min(r, g, b)) + 4*luminance + 5) / 10) // #nosec G115 -- at most 255
}

// tint writes the grey renders of a binary PPM image, line by line: a plan
// takes 90 MB, too much to be held in memory.
func tint(dir, in string, outs map[string]*palette) (err error) {
	src, err := os.Open(filepath.Join(dir, in)) // #nosec G304 -- internal path
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	r := bufio.NewReaderSize(src, 1<<20)
	w, h, err := readPPMHeader(r)
	if err != nil {
		return err
	}
	type output struct {
		*bufio.Writer
		p *palette
	}
	var list []output
	for name, p := range outs {
		f, err := os.Create(filepath.Join(dir, name)) // #nosec G304 -- internal path
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		b := bufio.NewWriterSize(f, 1<<20)
		if _, err := fmt.Fprintf(b, "P6\n%d %d\n255\n", w, h); err != nil {
			return err
		}
		list = append(list, output{b, p})
	}
	line := make([]byte, 3*w)
	tinted := make([]byte, 3*w)
	greys := make([]byte, w)
	for range h {
		if _, err := io.ReadFull(r, line); err != nil {
			return err
		}
		for i := range greys {
			greys[i] = grey(line[3*i], line[3*i+1], line[3*i+2])
		}
		for _, o := range list {
			for i, g := range greys {
				copy(tinted[3*i:], o.p[g][:])
			}
			if _, err := o.Write(tinted); err != nil {
				return err
			}
		}
	}
	for _, o := range list {
		if err := o.Flush(); err != nil {
			return err
		}
	}
	return nil
}

func readPPMHeader(r *bufio.Reader) (w, h int, err error) {
	var magic string
	var depth int
	// Neither Poppler nor libvips writes comments after the first line, which
	// libvips fills with one.
	if _, err := fmt.Fscan(r, &magic); err != nil {
		return 0, 0, err
	}
	for {
		b, err := r.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		if b == '#' {
			if _, err := r.ReadString('\n'); err != nil {
				return 0, 0, err
			}
		} else if b >= '0' && b <= '9' {
			if err := r.UnreadByte(); err != nil {
				return 0, 0, err
			}
			break
		}
	}
	if _, err := fmt.Fscan(r, &w, &h, &depth); err != nil {
		return 0, 0, err
	}
	if _, err := r.ReadByte(); err != nil { // single separator
		return 0, 0, err
	}
	if magic != "P6" || depth != 255 || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("unexpected image: %s %dx%d, depth %d", magic, w, h, depth)
	}
	return w, h, nil
}
