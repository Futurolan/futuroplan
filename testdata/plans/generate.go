//go:build ignore

// Generates the fictional plans used by the tests: go run testdata/plans/generate.go
//
// Like the real ones, they are A3 pages stored upright with a rotation of 270
// degrees. Everything here is invented.
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type page struct {
	width, height float64 // as displayed
	title         string
	rows          int
}

// draw works in displayed coordinates, origin at the top left.
func draw(p page) string {
	var b strings.Builder
	// From displayed (x right, y down) to the stored page, turned by 270°.
	fmt.Fprintf(&b, "0 -1 -1 0 %g %g cm\n", p.height, p.width)
	rect := func(x, y, w, h float64, op string) { fmt.Fprintf(&b, "%g %g %g %g re %s\n", x, y, w, h, op) }
	b.WriteString("1.5 w 0 0 0 RG\n")
	rect(20, 20, p.width-40, p.height-40, "S") // walls
	b.WriteString("0.5 w\n")
	for r := range p.rows {
		y := 90 + float64(r)*29
		for c := range 24 {
			rect(80+float64(c)*18, y, 18, 10, "S")
			rect(620+float64(c)*18, y, 18, 10, "S")
		}
	}
	b.WriteString("1 0 0 rg\n")
	rect(40, 60, 12, 12, "f") // power
	b.WriteString("0 0.6 0 rg\n")
	rect(40, 90, 12, 12, "f")
	b.WriteString("0 0.3 1 rg\n")
	rect(40, 120, 12, 12, "f") // network
	// The text is mirrored by the transformation: turned back here.
	fmt.Fprintf(&b, "0 g BT /F1 22 Tf 1 0 0 -1 80 60 Tm (%s) Tj ET\n", p.title)
	return b.String()
}

func write(name string, pages ...page) {
	var out bytes.Buffer
	var offsets []int
	object := func(body string) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	out.WriteString("%PDF-1.4\n")
	object("<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+2*i))
	}
	object(fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(pages), strings.Join(kids, " ")))
	object("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i, p := range pages {
		object(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %g %g] /Rotate 270 /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>",
			p.height, p.width, 5+2*i))
		s := draw(p)
		object(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(s), s))
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, start)
	if err := os.WriteFile(filepath.Join("testdata", "plans", name), out.Bytes(), 0o600); err != nil {
		log.Fatal(err)
	}
}

func main() {
	write("halls-v1.pdf", page{1191, 842, "HALLS 1 ET 2 - PLAN FICTIF V1", 20}, page{1191, 842, "MEZZANINE - PLAN FICTIF V1", 8})
	// Extended to the right and to the bottom, same origin and same scale.
	write("halls-v2.pdf", page{1400, 900, "HALLS 1 ET 2 - PLAN FICTIF V2", 23})
}
