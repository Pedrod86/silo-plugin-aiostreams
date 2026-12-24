// Package web serves the AIOStreams page and its JSON API.
package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"silo-plugin-aiostreams/aio"
)

//go:embed index.html
var indexHTML []byte

// Prefix is the path segment every route lives under.
const Prefix = "/aiostreams"

type Handler struct {
	Client func() *aio.Client
	// Access is "admins" or "everyone".
	Access func() string
}

// allowed uses the viewer headers Silo sets from its own session.
func (h *Handler) allowed(r *http.Request) bool {
	if h.Access() == "everyone" {
		return true
	}
	id := strings.TrimSpace(r.Header.Get("X-Silo-User-Id"))
	// Hosts that predate viewer headers send no ID.
	return id == "" || id == "0" || strings.EqualFold(r.Header.Get("X-Silo-User-Role"), "admin")
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if i := strings.Index(p, Prefix); i >= 0 {
		p = p[i+len(Prefix):]
	}
	p = "/" + strings.Trim(p, "/")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if !h.allowed(r) {
		fail(w, http.StatusForbidden, "AIOStreams is only available to Silo admins")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 55*time.Second)
	defer cancel()
	c, q := h.Client(), r.URL.Query()
	typ, id := q.Get("type"), q.Get("id")

	var out any
	var err error
	switch p {
	case "/", "/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(indexHTML)
		return
	case "/api/state":
		cats := []aio.Catalog{}
		problem := ""
		if c.Configured() {
			if got, e := c.Catalogs(ctx); e != nil {
				problem = e.Error()
			} else {
				cats = got
			}
		}
		out = map[string]any{"configured": c.Configured(), "catalogs": cats, "error": problem}
	case "/api/search":
		var m []aio.Meta
		if s := strings.TrimSpace(q.Get("q")); s != "" {
			m, err = c.Search(ctx, s)
		}
		out = map[string]any{"metas": m}
	case "/api/catalog", "/api/meta", "/api/streams":
		if !validPart(typ) || !validPart(id) {
			fail(w, http.StatusBadRequest, "bad type or id")
			return
		}
		switch p {
		case "/api/catalog":
			var m []aio.Meta
			m, err = c.Catalog(ctx, typ, id)
			out = map[string]any{"metas": m}
		case "/api/meta":
			out, err = c.Meta(ctx, typ, id)
		default:
			var s []aio.Stream
			var notes []string
			s, notes, err = c.Streams(ctx, typ, id)
			out = map[string]any{"streams": s, "notes": notes}
		}
	case "/api/resolve": // for the Silo+ native player
		u := q.Get("u")
		if !isHTTP(u) {
			fail(w, http.StatusBadRequest, "bad link")
			return
		}
		out = map[string]string{"url": u}
	case "/playlist.m3u":
		u := q.Get("u")
		if !isHTTP(u) || strings.ContainsAny(u, "\r\n") {
			fail(w, http.StatusBadRequest, "bad link")
			return
		}
		name := strings.NewReplacer("\r", " ", "\n", " ").Replace(q.Get("name"))
		w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="aiostreams.m3u"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1,"+name+"\n"+u+"\n")
		return
	default:
		fail(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		fail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// validPart keeps IDs from changing which AIOStreams route is called.
func validPart(s string) bool {
	return s != "" && s != "." && s != ".." && len(s) < 300 && !strings.ContainsAny(s, "/\\?#")
}

func isHTTP(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
