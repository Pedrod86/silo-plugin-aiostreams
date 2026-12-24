package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"silo-plugin-aiostreams/aio"
)

func fake(t *testing.T) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := r.URL.Path; {
		case strings.HasSuffix(p, "/manifest.json"):
			w.Write([]byte(`{"catalogs":[{"type":"movie","id":"top","name":"Top"},{"type":"movie","id":"s","name":"S","extra":[{"name":"search","isRequired":true}]}]}`))
		case p == "/stremio/u/SECRET/stream/series/tt1:1:2.json":
			w.Write([]byte(`{"streams":[{"name":"1080p","description":"a","url":"https://cdn.example/a.mkv","behaviorHints":{"videoSize":10}},{"name":"T","infoHash":"abc"},{"name":"Err","description":"addon failed","externalUrl":"https://x"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

func get(h *Handler, path, role string) (int, string) {
	r := httptest.NewRequest("GET", path, nil)
	r.Header.Set("X-Silo-User-Id", "5")
	r.Header.Set("X-Silo-User-Role", role)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestHandler(t *testing.T) {
	s := fake(t)
	c := aio.New(s.URL + "/stremio/u/SECRET/manifest.json")
	h := &Handler{Client: func() *aio.Client { return c }, Access: func() string { return "admins" }}

	if code, _ := get(h, "/aiostreams/api/state", "user"); code != 403 {
		t.Fatalf("non-admin got %d", code)
	}
	code, body := get(h, "/aiostreams/api/state", "admin")
	if code != 200 || !strings.Contains(body, `"Top"`) || strings.Contains(body, `"S"`) || strings.Contains(body, "SECRET") {
		t.Fatal(code, body)
	}
	code, body = get(h, "/aiostreams/api/streams?type=series&id=tt1%3A1%3A2", "admin")
	for _, want := range []string{"cdn.example/a.mkv", "addon failed", "1 torrent-only"} {
		if code != 200 || !strings.Contains(body, want) {
			t.Fatal(code, want, body)
		}
	}
	if code, _ = get(h, "/aiostreams/api/streams?type=series&id=..%2F..", "admin"); code != 400 {
		t.Fatal("path id accepted", code)
	}
	if code, _ = get(h, "/aiostreams/playlist.m3u?u=file%3A%2F%2F%2Fetc", "admin"); code != 400 {
		t.Fatal("non-http link accepted", code)
	}
	s.Close()
	code, body = get(h, "/aiostreams/api/streams?type=movie&id=tt1", "admin")
	if code != 502 || strings.Contains(body, "SECRET") {
		t.Fatal(code, body)
	}
}

func TestManifestURL(t *testing.T) {
	for in, ok := range map[string]bool{
		"stremio://host/stremio/u/p/manifest.json":       true,
		"http://10.0.0.2:3000/stremio/u/p/manifest.json": true,
		"https://host/stremio/configure":                 false,
		"":                                               false,
	} {
		if aio.New(in).Configured() != ok {
			t.Error(in)
		}
	}
}
