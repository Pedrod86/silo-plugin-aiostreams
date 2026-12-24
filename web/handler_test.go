package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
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
	h := &Handler{Client: func() *aio.Client { return c }, Access: func() string { return "admins" }, Users: &memUsers{}}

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

type memUsers struct{ l []User }

func (m *memUsers) List(context.Context) ([]User, error) { return slices.Clone(m.l), nil }
func (m *memUsers) Update(_ context.Context, f func([]User) []User) error {
	m.l = f(slices.Clone(m.l))
	return nil
}

func TestChosenUsers(t *testing.T) {
	m := &memUsers{}
	h := &Handler{Client: func() *aio.Client { return aio.New("") }, Access: func() string { return "admins" }, Users: m}
	do := func(method, path, id, name, role, ctype, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Silo-User-Id", id)
		r.Header.Set("X-Silo-User-Name", name)
		r.Header.Set("X-Silo-User-Role", role)
		r.Header.Set("Content-Type", ctype)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	state := func(id, name string) int { return do("GET", "/aiostreams/api/state", id, name, "user", "", "") }
	admin := func(body string) int {
		return do("POST", "/aiostreams/api/access", "1", "boss", "admin", "application/json", body)
	}

	if state("7", "Sam") != 403 || len(m.l) != 1 || m.l[0].Allowed {
		t.Fatal("new visitor should be recorded without access", m.l)
	}
	if do("POST", "/aiostreams/api/access", "7", "Sam", "user", "application/json", `{"id":7,"allowed":true}`) != 403 {
		t.Fatal("a user granted themselves access")
	}
	if do("POST", "/aiostreams/api/access", "1", "boss", "admin", "text/plain", `{"id":7,"allowed":true}`) != 415 {
		t.Fatal("non-JSON accepted")
	}
	if admin(`{"name":"sam","allowed":true}`) != 200 || state("7", "Sam") != 200 || len(m.l) != 1 {
		t.Fatal("tick by name", m.l)
	}
	if admin(`{"id":7,"allowed":false}`) != 200 || state("7", "Sam") != 403 {
		t.Fatal("revoke", m.l)
	}
	if admin(`{"name":"jo","allowed":true}`) != 200 || state("9", "Jo") != 200 || m.l[1].ID != 9 {
		t.Fatal("added in advance", m.l)
	}
	if state("10", "jo") != 403 {
		t.Fatal("name reused by another account got access")
	}
}
