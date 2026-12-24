// Package aio talks to an AIOStreams instance through its Stremio addon URL,
// and to Cinemeta for title search.
package aio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Cinemeta is Stremio's public title database.
const Cinemeta = "https://v3-cinemeta.strem.io"

type Client struct {
	base     string // manifest URL without /manifest.json; holds credentials
	Cinemeta string
	HTTP     *http.Client
}

// New accepts the install link in https://, http:// or stremio:// form.
func New(manifestURL string) *Client {
	s := strings.TrimSpace(manifestURL)
	if rest, ok := strings.CutPrefix(s, "stremio://"); ok {
		s = "https://" + rest
	}
	base := ""
	if u, err := url.Parse(s); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
		if p, ok := strings.CutSuffix(u.EscapedPath(), "/manifest.json"); ok {
			base = u.Scheme + "://" + u.Host + p
		}
	}
	return &Client{base: base, Cinemeta: Cinemeta, HTTP: &http.Client{Timeout: 45 * time.Second}}
}

func (c *Client) Configured() bool { return c.base != "" }

var ErrNotConfigured = errors.New("paste your AIOStreams manifest URL into the plugin settings")

// getJSON never puts the URL in an error: it contains the user's password.
func (c *Client) getJSON(ctx context.Context, who, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fmt.Errorf("%s: invalid address", who)
	}
	req.Header.Set("Accept", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Timeout() {
			return fmt.Errorf("%s took too long to answer", who)
		}
		return fmt.Errorf("could not reach %s from the Silo server", who)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered HTTP %d", who, res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("%s sent an unreadable reply", who)
	}
	return nil
}

func (c *Client) addon(ctx context.Context, path string, out any) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	return c.getJSON(ctx, "AIOStreams", c.base+path, out)
}

// segment escapes one path segment the way Stremio clients do.
func segment(s string) string { return url.PathEscape(s) }

type Catalog struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Catalogs lists the catalogs that can be opened without any input.
func (c *Client) Catalogs(ctx context.Context) ([]Catalog, error) {
	var m struct {
		Catalogs []struct {
			Catalog
			Extra []struct {
				IsRequired bool `json:"isRequired"`
			} `json:"extra"`
		} `json:"catalogs"`
	}
	if err := c.addon(ctx, "/manifest.json", &m); err != nil {
		return nil, err
	}
	out := []Catalog{}
next:
	for _, cat := range m.Catalogs {
		for _, e := range cat.Extra {
			if e.IsRequired {
				continue next
			}
		}
		out = append(out, cat.Catalog)
	}
	return out, nil
}

type Meta struct {
	ID          string  `json:"id"`
	Type        string  `json:"type"`
	Name        string  `json:"name"`
	Poster      string  `json:"poster"`
	ReleaseInfo string  `json:"releaseInfo"`
	Description string  `json:"description"`
	Videos      []Video `json:"videos,omitempty"`
}

type Video struct {
	ID      string `json:"id"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Name    string `json:"name"`
	Title   string `json:"title"`
}

func (c *Client) Catalog(ctx context.Context, typ, id string) ([]Meta, error) {
	var r struct {
		Metas []Meta `json:"metas"`
	}
	err := c.addon(ctx, "/catalog/"+segment(typ)+"/"+segment(id)+".json", &r)
	return r.Metas, err
}

// Search returns movies and series matching q.
func (c *Client) Search(ctx context.Context, q string) ([]Meta, error) {
	types := []string{"movie", "series"}
	res := make([][]Meta, len(types))
	errs := make([]error, len(types))
	done := make(chan int)
	for i, t := range types {
		go func() {
			var r struct {
				Metas []Meta `json:"metas"`
			}
			errs[i] = c.getJSON(ctx, "Cinemeta", c.Cinemeta+"/catalog/"+t+"/top/search="+segment(q)+".json", &r)
			res[i] = r.Metas
			done <- i
		}()
	}
	for range types {
		<-done
	}
	out := []Meta{}
	// Interleave so the best movie and the best series both come first.
	for n := 0; n < 30; n++ {
		for i := range types {
			if n < len(res[i]) {
				out = append(out, res[i][n])
			}
		}
	}
	if len(out) == 0 {
		return out, errors.Join(errs...)
	}
	return out, nil
}

// Meta returns a title's details, including a series' episodes.
func (c *Client) Meta(ctx context.Context, typ, id string) (Meta, error) {
	var r struct {
		Meta Meta `json:"meta"`
	}
	path := "/meta/" + segment(typ) + "/" + segment(id) + ".json"
	var err error
	if strings.HasPrefix(id, "tt") && (typ == "movie" || typ == "series") {
		err = c.getJSON(ctx, "Cinemeta", c.Cinemeta+path, &r)
	}
	if r.Meta.ID == "" {
		err = c.addon(ctx, path, &r)
	}
	// Regular seasons first, specials (season 0) last.
	sort.SliceStable(r.Meta.Videos, func(i, j int) bool {
		a, b := r.Meta.Videos[i], r.Meta.Videos[j]
		if (a.Season == 0) != (b.Season == 0) {
			return b.Season == 0
		}
		if a.Season != b.Season {
			return a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
	return r.Meta, err
}

type Stream struct {
	Name     string `json:"name"`
	Details  string `json:"details"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
	// Headers means the source wants extra request headers, which browsers
	// can't send.
	Headers bool `json:"needs_headers"`
}

// Streams returns the playable streams, in AIOStreams' own order, and the
// text of entries that aren't playable (errors, statistics, torrent-only).
func (c *Client) Streams(ctx context.Context, typ, id string) ([]Stream, []string, error) {
	var r struct {
		Streams []struct {
			Name        string `json:"name"`
			Title       string `json:"title"`
			Description string `json:"description"`
			URL         string `json:"url"`
			InfoHash    string `json:"infoHash"`
			Hints       struct {
				Filename     string          `json:"filename"`
				VideoSize    float64         `json:"videoSize"`
				ProxyHeaders json.RawMessage `json:"proxyHeaders"`
			} `json:"behaviorHints"`
		} `json:"streams"`
	}
	if err := c.addon(ctx, "/stream/"+segment(typ)+"/"+segment(id)+".json", &r); err != nil {
		return nil, nil, err
	}
	out, notes, torrents := []Stream{}, []string{}, 0
	for _, s := range r.Streams {
		details := s.Description
		if details == "" {
			details = s.Title
		}
		lower := strings.ToLower(s.URL)
		if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			if s.InfoHash != "" {
				torrents++
			} else if t := strings.TrimSpace(s.Name + " " + details); t != "" {
				notes = append(notes, t)
			}
			continue
		}
		out = append(out, Stream{Name: s.Name, Details: details, Filename: s.Hints.Filename,
			Size: int64(s.Hints.VideoSize), URL: s.URL, Headers: len(s.Hints.ProxyHeaders) > 0})
	}
	if torrents > 0 {
		notes = append(notes, fmt.Sprintf("%d torrent-only results hidden. Add a debrid service in AIOStreams to play them.", torrents))
	}
	return out, notes, nil
}
