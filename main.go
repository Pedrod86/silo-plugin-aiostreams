// Command plugin is the AIOStreams plugin for Silo: search, pick a stream
// from your own AIOStreams setup, and play it.
package main

import (
	"bytes"
	"context"
	_ "embed"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/runtime"
	"google.golang.org/protobuf/types/known/structpb"

	"silo-plugin-aiostreams/aio"
	"silo-plugin-aiostreams/web"
)

// version is set at build time with -ldflags "-X main.version=...".
var version string

//go:embed manifest.json
var manifestJSON []byte

type state struct {
	client *aio.Client
	access string
}

var current atomic.Pointer[state]

func load() *state {
	if s := current.Load(); s != nil {
		return s
	}
	current.CompareAndSwap(nil, build(nil))
	return current.Load()
}

func configure(_ context.Context, entries []*pluginv1.ConfigEntry) error {
	current.Store(build(entries))
	return nil
}

func build(entries []*pluginv1.ConfigEntry) *state {
	cfg := map[string]string{}
	for _, e := range entries {
		cfg[strings.TrimSpace(e.GetKey())] = configString(e.GetValue())
	}
	access := "admins"
	if strings.EqualFold(cfg["access"], "everyone") {
		access = "everyone"
	}
	return &state{client: aio.New(cfg["manifest_url"]), access: access}
}

func configString(s *structpb.Struct) string {
	if s == nil {
		return ""
	}
	if v, ok := s.GetFields()["value"]; ok {
		switch x := v.AsInterface().(type) {
		case string:
			return strings.TrimSpace(x)
		case bool:
			return strconv.FormatBool(x)
		case float64:
			return strconv.FormatFloat(x, 'f', -1, 64)
		}
	}
	return ""
}

// ---------- http_routes.v1 ----------

type routesServer struct {
	pluginv1.UnimplementedHttpRoutesServer
	handler http.Handler
}

// Handle replays the host's request against the stdlib handler.
func (s routesServer) Handle(ctx context.Context, req *pluginv1.HandleHTTPRequest) (*pluginv1.HandleHTTPResponse, error) {
	vals := url.Values{}
	for k, v := range req.GetQuery().GetFields() {
		switch x := v.AsInterface().(type) {
		case string:
			vals.Set(k, x)
		case bool:
			vals.Set(k, strconv.FormatBool(x))
		case float64:
			vals.Set(k, strconv.FormatFloat(x, 'f', -1, 64))
		case []any:
			for _, e := range x {
				if str, ok := e.(string); ok {
					vals.Add(k, str)
				}
			}
		}
	}
	path := req.GetPath()
	if p, q, ok := strings.Cut(path, "?"); ok { // some hosts pass the raw query in path
		path = p
		if extra, err := url.ParseQuery(q); err == nil {
			for k, v := range extra {
				if !vals.Has(k) {
					vals[k] = v
				}
			}
		}
	}
	method := req.GetMethod()
	if method == "" {
		method = http.MethodGet
	}
	u := &url.URL{Path: path, RawQuery: vals.Encode()}
	hr := httptest.NewRequest(method, u.String(), bytes.NewReader(req.GetBody())).WithContext(ctx)
	for k, v := range req.GetHeaders() {
		hr.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, hr)
	res := rec.Result()
	body, _ := io.ReadAll(res.Body)
	headers := map[string]string{}
	for k, v := range res.Header {
		headers[k] = strings.Join(v, ", ")
	}
	return &pluginv1.HandleHTTPResponse{StatusCode: int32(res.StatusCode), Headers: headers, Body: body}, nil
}

func main() {
	h := &web.Handler{
		Client: func() *aio.Client { return load().client },
		Access: func() string { return load().access },
		Users:  &hostUsers{},
	}
	runtime.ServeManifestWithOptions(manifestJSON, version,
		runtime.CapabilityServers{HttpRoutes: routesServer{handler: h}},
		runtime.WithConfigure(configure),
	)
}
