package plans

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/Futurolan/futuroplan/internal/inventory"
	"github.com/Futurolan/futuroplan/internal/store"
)

// Library holds the files of the plans, next to the database.
type Library struct {
	db       *store.Store
	uploads  string
	versions string
	wake     chan struct{}
	changed  func()

	mu     sync.Mutex
	steps  map[string]string  // what is being done, by directory
	cancel context.CancelFunc // of the running conversion
	now    string             // directory of the running conversion
}

// Open prepares the directories. changed is called when a conversion moves on.
func Open(db *store.Store, dir string, changed func()) (*Library, error) {
	l := &Library{
		db: db, uploads: filepath.Join(dir, "uploads"), versions: filepath.Join(dir, "plans"),
		wake: make(chan struct{}, 1), changed: changed, steps: map[string]string{},
	}
	return l, errors.Join(os.MkdirAll(l.uploads, 0o700), os.MkdirAll(l.versions, 0o700))
}

// Upload is a file received, whose pages are not chosen yet.
type Upload struct {
	Token string `json:"token"`
	Kind  string `json:"kind"`
	Pages []Page `json:"pages"`
}

var token = regexp.MustCompile(`^[0-9a-f]{32}$`)

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// Receive stores a file and lists its pages.
func (l *Library) Receive(ctx context.Context, r io.Reader) (Upload, error) {
	u := Upload{Token: newToken()}
	dir := filepath.Join(l.uploads, u.Token)
	err := func() error {
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(dir, sourceName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- internal path
		if err != nil {
			return err
		}
		if _, err := io.Copy(f, r); err != nil {
			return errors.Join(err, f.Close())
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
		u.Kind, u.Pages, err = inspect(ctx, dir)
		return err
	}()
	if err != nil {
		_ = os.RemoveAll(dir)
	}
	return u, err
}

var errUploadGone = inventory.Refuse("Ce fichier n'est plus disponible. Envoie-le à nouveau.")

// Thumbnail returns the path of a small PNG image of a page.
func (l *Library) Thumbnail(ctx context.Context, name string, page int) (string, error) {
	dir := filepath.Join(l.uploads, name)
	if !token.MatchString(name) || page < 1 || page > maxPages {
		return "", errUploadGone
	}
	kind, err := kindOf(filepath.Join(dir, sourceName))
	if errors.Is(err, os.ErrNotExist) {
		return "", errUploadGone
	}
	if err != nil {
		return "", err
	}
	out := fmt.Sprintf("page-%d", page)
	path := filepath.Join(dir, out+".png")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if kind == Image {
		_, err = run(ctx, dir, "vipsthumbnail", sourceName, "--size", "480x480>", "-o", out+".png")
	} else {
		p := strconv.Itoa(page)
		_, err = run(ctx, dir, "pdftoppm", "-png", "-singlefile", "-f", p, "-l", p, "-scale-to", "480", sourceName, out)
	}
	return path, err
}

// Take gives its own directory to a page of an upload, ready to be converted.
func (l *Library) Take(ctx context.Context, name string, page int) (store.PlanSource, error) {
	src := store.PlanSource{Files: newToken(), Page: page}
	if !token.MatchString(name) {
		return src, errUploadGone
	}
	from := filepath.Join(l.uploads, name)
	kind, pages, err := inspect(ctx, from)
	if errors.Is(err, os.ErrNotExist) {
		return src, errUploadGone
	}
	if err != nil {
		return src, err
	}
	found := false
	for _, p := range pages {
		found = found || p.Number == page
	}
	if !found {
		return src, inventory.Refuse("Cette page n'existe pas dans le fichier.")
	}
	src.Kind = kind
	dir := filepath.Join(l.versions, src.Files)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return src, err
	}
	return src, os.Link(filepath.Join(from, sourceName), filepath.Join(dir, sourceName))
}

// Remove deletes the files of a version that is no longer in the database.
func (l *Library) Remove(files string) {
	l.mu.Lock()
	if l.now == files {
		l.cancel()
	}
	l.mu.Unlock()
	if token.MatchString(files) {
		if err := os.RemoveAll(filepath.Join(l.versions, files)); err != nil {
			slog.Warn("remove plan files", "error", err)
		}
	}
}

var tileName = regexp.MustCompile(`^\d{1,5}$`)

// Tile returns the path of a tile, or an empty text for an impossible name.
func (l *Library) Tile(files, render, z, y, x string) string {
	if !token.MatchString(files) || render != Light && render != Dark && render != Original {
		return ""
	}
	for _, n := range []string{z, y, x} {
		if !tileName.MatchString(n) {
			return ""
		}
	}
	return filepath.Join(l.versions, files, render, z, y, x+".webp")
}

// Steps tells what is being done for the versions being converted.
func (l *Library) Steps() map[string]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[string]string{}
	for k, v := range l.steps {
		out[k] = v
	}
	return out
}

func (l *Library) step(files, text string) {
	l.mu.Lock()
	if text == "" {
		delete(l.steps, files)
	} else {
		l.steps[files] = text
	}
	l.mu.Unlock()
	l.changed()
}

// Wake tells that a version is waiting to be converted.
func (l *Library) Wake() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Run converts the waiting versions one at a time, until ctx ends. Those
// interrupted by a stop start again.
func (l *Library) Run(ctx context.Context) {
	l.clean(ctx)
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	for {
		l.convertAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-daily.C:
			l.clean(ctx)
		case <-l.wake:
		}
	}
}

func (l *Library) convertAll(ctx context.Context) {
	done := map[int64]bool{} // a result that cannot be stored must not loop
	for ctx.Err() == nil {
		list, err := l.db.VersionsToConvert(ctx)
		if err != nil {
			slog.Error("list plans to convert", "error", err)
			return
		}
		next := -1
		for i, v := range list { // newest first
			if !done[v.ID] {
				next = i
			}
		}
		if next < 0 {
			return
		}
		v := list[next]
		done[v.ID] = true
		l.convertOne(ctx, v)
	}
}

func (l *Library) convertOne(ctx context.Context, v store.PlanVersion) {
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	l.mu.Lock()
	l.now, l.cancel = v.Files, cancel
	l.mu.Unlock()
	start := time.Now()
	image, err := l.convert(work, v.PlanSource)
	l.mu.Lock()
	l.now = ""
	l.mu.Unlock()
	if ctx.Err() != nil {
		return // stopped: starts again next time
	}
	result := &image
	if err != nil {
		slog.Error("plan conversion failed", "version", v.ID, "error", err)
		result = nil
	} else {
		slog.Info("plan converted", "version", v.ID, "duration", time.Since(start).Round(time.Millisecond))
	}
	if err := l.db.FinishVersion(ctx, v.ID, result); err != nil && !errors.Is(err, store.ErrNotFound) {
		slog.Error("store plan conversion", "error", err)
	}
	l.step(v.Files, "")
}

const (
	tileSize = 256
	// Resolution of the PDF plans. Halved until the image is reasonable: the
	// displayed size of the tiles then stays the same.
	dpi            = 400
	maxRenderWidth = 14000
)

func (l *Library) convert(ctx context.Context, src store.PlanSource) (store.PlanImage, error) {
	var out store.PlanImage
	dir := filepath.Join(l.versions, src.Files)
	temporary := []string{"color.ppm", "light.ppm", "dark.ppm", "small.ppm", "small-light.ppm", "small-dark.ppm", "flat.v", "rgb.v"}
	clean := func() {
		for _, t := range temporary {
			_ = os.Remove(filepath.Join(dir, t))
		}
	}
	defer clean()

	l.step(src.Files, "Lecture du fichier")
	var err error
	if src.Page == store.BlankPage {
		out, err = drawBlank(dir, "color.ppm")
	} else {
		out, err = draw(ctx, dir, src)
	}
	if err != nil {
		return out, err
	}

	l.step(src.Files, "Préparation des thèmes clair et sombre")
	if err := tint(dir, "color.ppm", map[string]*palette{"light.ppm": lightPalette, "dark.ppm": darkPalette}); err != nil {
		return out, err
	}
	w, h, err := imageSize(ctx, dir, "color.ppm")
	if err != nil {
		return out, err
	}
	out.MaxZoom = max(0, int(math.Ceil(math.Log2(float64(max(w, h))/tileSize))))

	overview := out.MaxZoom > overviewLevels
	if overview {
		factor := strconv.Itoa(1 << overviewLevels)
		if _, err := run(ctx, dir, "vips", "shrink", "color.ppm", "small.ppm", factor, factor, "--ceil"); err != nil {
			return out, err
		}
		if err := tint(dir, "small.ppm", map[string]*palette{"small-light.ppm": lightOverview, "small-dark.ppm": darkOverview}); err != nil {
			return out, err
		}
	}

	for i, r := range []struct{ render, file, background string }{
		{Light, "light.ppm", "255"}, {Dark, "dark.ppm", "20 24 31"}, {Original, "color.ppm", "255"},
	} {
		l.step(src.Files, fmt.Sprintf("Découpage en tuiles, rendu %d sur 3", i+1))
		if err := cut(ctx, dir, r.file, r.render, r.background); err != nil {
			return out, err
		}
		if !overview || r.render == Original {
			continue
		}
		small := "small-" + r.render
		if err := cut(ctx, dir, small+".ppm", small, r.background); err != nil {
			return out, err
		}
		for z := range out.MaxZoom - overviewLevels + 1 {
			level := filepath.Join(dir, r.render, strconv.Itoa(z))
			if err := errors.Join(os.RemoveAll(level), os.Rename(filepath.Join(dir, small, strconv.Itoa(z)), level)); err != nil {
				return out, err
			}
		}
		if err := os.RemoveAll(filepath.Join(dir, small)); err != nil {
			return out, err
		}
	}
	return out, nil
}

// draw writes the image of an imported page to color.ppm.
func draw(ctx context.Context, dir string, src store.PlanSource) (out store.PlanImage, err error) {
	_, pages, err := inspect(ctx, dir)
	if err != nil {
		return out, err
	}
	for _, p := range pages {
		if p.Number == src.Page {
			out.Width, out.Height = p.Width, p.Height
		}
	}
	if out.Width == 0 {
		return out, errors.New("page not found")
	}
	longest := max(out.Width, out.Height)
	if src.Kind == Image {
		out.Scale = 1
		// The last option puts transparent images on a white background.
		if _, err := run(ctx, dir, "vipsthumbnail", sourceName, "--size", "100000x100000>", "--export-profile", "srgb", "-o", "flat.v"); err != nil {
			return out, err
		}
		if _, err := run(ctx, dir, "vips", "flatten", "flat.v", "rgb.v", "--background", "255"); err != nil {
			return out, err
		}
		if _, err := run(ctx, dir, "vips", "colourspace", "rgb.v", "color.ppm", "srgb"); err != nil {
			return out, err
		}
	} else {
		resolution := float64(dpi)
		for longest*resolution/72 > maxRenderWidth {
			resolution /= 2
		}
		out.Scale = resolution / 72
		page := strconv.Itoa(src.Page)
		if _, err := run(ctx, dir, "pdftoppm", "-r", strconv.FormatFloat(resolution, 'f', -1, 64), "-singlefile",
			"-f", page, "-l", page, sourceName, "color"); err != nil {
			return out, err
		}
	}
	return out, nil
}

// cut writes the tiles of an image, over those of an interrupted conversion.
func cut(ctx context.Context, dir, file, out, background string) error {
	if err := os.RemoveAll(filepath.Join(dir, out)); err != nil {
		return err
	}
	_, err := run(ctx, dir, "vips", "dzsave", file, out, "--layout", "google", "--tile-size", strconv.Itoa(tileSize),
		"--suffix", ".webp[lossless]", "--skip-blanks", "-1", "--background", background)
	return err
}

// clean removes the old uploads and the files of no version. The latter wait
// 30 days: after a recovery, a plan may be missing from the database only.
func (l *Library) clean(ctx context.Context) {
	old := func(dir string, age time.Duration, keep map[string]bool) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			slog.Warn("clean plan files", "error", err)
			return
		}
		for _, e := range entries {
			info, err := e.Info()
			if err == nil && token.MatchString(e.Name()) && !keep[e.Name()] && time.Since(info.ModTime()) > age {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
	old(l.uploads, 24*time.Hour, nil)
	used, err := l.db.PlanFilesInUse(ctx)
	if err != nil {
		slog.Warn("clean plan files", "error", err)
		return
	}
	old(l.versions, 30*24*time.Hour, used)
}
