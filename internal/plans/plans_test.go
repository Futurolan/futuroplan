package plans

import (
	"bufio"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Futurolan/futuroplan/internal/store"
	"github.com/Futurolan/futuroplan/migrations"
)

func library(t *testing.T) (*Library, *store.Store) {
	t.Helper()
	for _, tool := range []string{"pdftoppm", "vips"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("missing tool (packages poppler-utils and libvips-tools): %v", err)
		}
	}
	dir := t.TempDir()
	db, err := store.Open(context.Background(), dir, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	l, err := Open(db, dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	return l, db
}

func open(t *testing.T, name string) io.Reader {
	t.Helper()
	f, err := os.Open(filepath.Join("..", "..", "testdata", "plans", name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return f
}

// pixel reads a pixel of the full-size image, from its tile.
func pixel(t *testing.T, l *Library, files, render string, v store.PlanImage, x, y float64) color.RGBA {
	t.Helper()
	px, py := int(x*v.Scale), int(y*v.Scale)
	tile := l.Tile(files, render, strconv.Itoa(v.MaxZoom), strconv.Itoa(py/tileSize), strconv.Itoa(px/tileSize))
	out := filepath.Join(t.TempDir(), "tile.png")
	if b, err := exec.Command("vips", "copy", tile, out).CombinedOutput(); err != nil {
		t.Fatalf("read tile: %v %s", err, b)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return color.RGBAModel.Convert(img.At(px%tileSize, py%tileSize)).(color.RGBA)
}

func near(a, b color.RGBA) bool {
	d := func(x, y uint8) bool { return max(x, y)-min(x, y) <= 3 }
	return d(a.R, b.R) && d(a.G, b.G) && d(a.B, b.B)
}

func TestConvertRotatedPDF(t *testing.T) {
	l, _ := library(t)
	ctx := context.Background()
	u, err := l.Receive(ctx, open(t, "halls-v1.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if u.Kind != PDF || len(u.Pages) != 2 || u.Pages[0] != (Page{1, 1191, 842}) {
		t.Fatalf("pages: %+v", u)
	}
	if path, err := l.Thumbnail(ctx, u.Token, 2); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	src, err := l.Take(ctx, u.Token, 1)
	if err != nil {
		t.Fatal(err)
	}
	v, err := l.convert(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if v.Width != 1191 || v.Height != 842 || v.MaxZoom != 5 || v.Scale < 5.55 || v.Scale > 5.56 {
		t.Fatalf("image: %+v", v)
	}
	// The red, green and blue squares are at known displayed positions: the
	// rotation is applied, and one unit is one PDF point.
	background := map[string]color.RGBA{Light: {255, 255, 255, 255}, Dark: {20, 24, 31, 255}, Original: {255, 255, 255, 255}}
	for render, want := range background {
		if got := pixel(t, l, src.Files, render, v, 600, 30); !near(got, want) {
			t.Errorf("%s background: %v", render, got)
		}
	}
	for y, want := range map[float64]color.RGBA{66: {255, 0, 0, 255}, 96: {0, 153, 0, 255}, 126: {0, 77, 255, 255}} {
		if got := pixel(t, l, src.Files, Original, v, 46, y); !near(got, want) {
			t.Errorf("colour at y=%v: %v, want %v", y, got, want)
		}
		if got := pixel(t, l, src.Files, Light, v, 46, y); max(got.R, got.G, got.B)-min(got.R, got.G, got.B) > 25 {
			t.Errorf("the light render has colours: %v", got)
		}
	}
	// The overview has the same tiles as the levels it replaces.
	for _, render := range []string{Light, Dark, Original} {
		for z := range v.MaxZoom + 1 {
			tiles, err := filepath.Glob(filepath.Join(l.versions, src.Files, render, strconv.Itoa(z), "*", "*.webp"))
			reference, _ := filepath.Glob(filepath.Join(l.versions, src.Files, Original, strconv.Itoa(z), "*", "*.webp"))
			if err != nil || len(tiles) == 0 || len(tiles) != len(reference) {
				t.Errorf("%s level %d: %d tiles instead of %d, %v", render, z, len(tiles), len(reference), err)
			}
		}
	}
	entries, _ := os.ReadDir(filepath.Join(l.versions, src.Files))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".ppm") || strings.HasPrefix(e.Name(), "small") {
			t.Errorf("temporary file left: %s", e.Name())
		}
	}
}

func TestConvertTransparentImage(t *testing.T) {
	l, _ := library(t)
	ctx := context.Background()
	img := image.NewNRGBA(image.Rect(0, 0, 900, 300))
	img.Set(450, 100, color.NRGBA{255, 0, 0, 255})
	r, w := io.Pipe()
	go func() { _ = w.CloseWithError(png.Encode(w, img)) }()
	u, err := l.Receive(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	src, err := l.Take(ctx, u.Token, 1)
	if err != nil {
		t.Fatal(err)
	}
	v, err := l.convert(ctx, src)
	if err != nil {
		t.Fatal(err)
	}
	if v != (store.PlanImage{Width: 900, Height: 300, Scale: 1, MaxZoom: 2}) {
		t.Fatalf("image: %+v", v)
	}
	if got := pixel(t, l, src.Files, Original, v, 10, 10); !near(got, color.RGBA{255, 255, 255, 255}) {
		t.Errorf("transparent background: %v", got)
	}
	if got := pixel(t, l, src.Files, Original, v, 450, 100); !near(got, color.RGBA{255, 0, 0, 255}) {
		t.Errorf("red pixel: %v", got)
	}
}

func TestRefusedFiles(t *testing.T) {
	l, _ := library(t)
	for name, content := range map[string]string{"text": "hello", "broken PDF": "%PDF-1.4\nnothing", "broken PNG": "\x89PNG\r\n\x1a\nxx", "empty": ""} {
		if _, err := l.Receive(context.Background(), strings.NewReader(content)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if left, _ := os.ReadDir(l.uploads); len(left) != 0 {
		t.Errorf("refused files kept: %v", left)
	}
}

// The complete path of a plan: a stop in the middle, then the first version
// shown as soon as it is ready.
func TestRunConvertsWaitingVersions(t *testing.T) {
	l, db := library(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	by := store.Actor{Name: "edith", Role: store.Editor}
	if err := db.CreateEvent(ctx, store.NewEvent{Name: "LAN"}); err != nil {
		t.Fatal(err)
	}
	u, err := l.Receive(ctx, open(t, "halls-v2.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	src, err := l.Take(ctx, u.Token, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AddPlan(ctx, by, "Halls", src); err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(ctx)
	stop()
	l.Run(stopped)
	go l.Run(ctx)
	for ctx.Err() == nil {
		st, err := db.State(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if p := st.Plans[0]; p.VersionID != 0 {
			if v := p.Versions[0]; v.Status != "ready" || !v.Published || v.Width != 1400 {
				t.Fatalf("version: %+v", v)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the plan was never converted")
}

func TestTileNames(t *testing.T) {
	l, _ := library(t)
	good := strings.Repeat("a", 32)
	if l.Tile(good, Dark, "5", "0", "12") == "" {
		t.Error("valid tile refused")
	}
	for _, c := range [][5]string{{"..", Dark, "0", "0", "0"}, {good, "..", "0", "0", "0"}, {good, Dark, "..", "0", "0"}, {good, Dark, "0", "0", "-1"}, {good, "source", "0", "0", "0"}} {
		if p := l.Tile(c[0], c[1], c[2], c[3], c[4]); p != "" {
			t.Errorf("%v gives %s", c, p)
		}
	}
}

func TestOverviewStrengthensLines(t *testing.T) {
	const faint = 230 // a thin line seen from afar
	if lightOverview[faint][0] >= lightPalette[faint][0] || darkOverview[faint][0] <= darkPalette[faint][0] {
		t.Error("faint lines are not strengthened")
	}
	for _, g := range []int{0, 255} {
		if lightOverview[g] != lightPalette[g] || darkOverview[g] != darkPalette[g] {
			t.Errorf("grey %d must not change", g)
		}
	}
}

func TestGreyKeepsLightTextReadable(t *testing.T) {
	if grey(255, 255, 255) != 255 || grey(0, 0, 0) != 0 {
		t.Error("white and black must stay")
	}
	if g := grey(255, 255, 0); g > 110 { // yellow text on white
		t.Errorf("yellow becomes %d, almost white", g)
	}
	w, h, err := readPPMHeader(bufio.NewReader(strings.NewReader("P6\n#vips2ppm 2 3\n4 5\n255\nxxx")))
	if err != nil || w != 4 || h != 5 {
		t.Errorf("header: %d %d %v", w, h, err)
	}
}

func TestConvertBlank(t *testing.T) {
	l, _ := library(t)
	src := Blank()
	v, err := l.convert(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	if v.Width != blankWidth || v.Height != blankHeight || v.MaxZoom != 3 {
		t.Fatalf("image: %+v", v)
	}
	for render, want := range map[string][2]color.RGBA{
		Light:    {{255, 255, 255, 255}, {0x8a, 0x91, 0x9b, 255}},
		Dark:     {{20, 24, 31, 255}, {0x8b, 0x95, 0xa3, 255}},
		Original: {{255, 255, 255, 255}, {0, 0, 0, 255}},
	} {
		if got := pixel(t, l, src.Files, render, v, 600, 400); !near(got, want[0]) {
			t.Errorf("%s background: %v", render, got)
		}
		if got := pixel(t, l, src.Files, render, v, 1, 400); !near(got, want[1]) {
			t.Errorf("%s edge: %v", render, got)
		}
	}
	f, err := l.Pack(src.Files) // for the online instance
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
}
