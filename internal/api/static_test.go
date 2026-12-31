package api

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestStaticHandler(t *testing.T) {
	h := staticHandler(fstest.MapFS{
		"index.html":       {Data: []byte("<app>")},
		"assets/app-1.js":  {Data: []byte("js")},
		"favicon.svg":      {Data: []byte("<svg/>")},
		"assets/.keep/foo": {Data: []byte("x")},
	})
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/", "<app>", 200},
		{"/index.html", "<app>", 200},
		{"/utilisateurs", "<app>", 200},
		{"/assets/app-1.js", "js", 200},
		{"/favicon.svg", "<svg/>", 200},
		{"/assets/old.js", "404 page not found\n", 404},
		{"/../../etc/passwd", "<app>", 200},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", tc.path, nil))
		if rec.Code != tc.code || rec.Body.String() != tc.body {
			t.Errorf("%s: got %d %q, want %d %q", tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
		}
		// An old interface must not stay on the devices after an update.
		if got := rec.Header().Get("Cache-Control"); rec.Code == 200 && !strings.HasPrefix(tc.path, "/assets/") && got != "no-cache" {
			t.Errorf("%s: Cache-Control %q", tc.path, got)
		}
	}
}
