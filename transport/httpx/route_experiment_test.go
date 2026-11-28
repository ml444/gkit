package httpx

import (
	"fmt"
	"github.com/gorilla/mux"
	"github.com/ml444/gkit/log"
	"io"
	"net/http"
	"net/http/httptest"
	pathpkg "path"
	"strings"
	"testing"
)

type experimentRoute struct {
	template, sample string
	handler          http.HandlerFunc
}

// This prototype supports only ordered GET Path routes constructed by this fixture.
// It does not model arbitrary host/query/header/custom matchers or middleware.
type staticIndexExperiment struct {
	fallback *mux.Router
	exact    map[string]*mux.Router
}

func newStaticIndexExperiment(specs []experimentRoute) *staticIndexExperiment {
	x := &staticIndexExperiment{fallback: mux.NewRouter(), exact: make(map[string]*mux.Router)}
	var earlier []*mux.Route
	for _, spec := range specs {
		route := x.fallback.HandleFunc(spec.template, spec.handler).Methods("GET")
		if !strings.Contains(spec.template, "{") {
			probe := httptest.NewRequest("GET", spec.sample, nil)
			safe := true
			for _, previous := range earlier {
				if previous.Match(probe, &mux.RouteMatch{}) {
					safe = false
					break
				}
			}
			if safe {
				shard := mux.NewRouter()
				shard.HandleFunc(spec.template, spec.handler).Methods("GET")
				x.exact[spec.template] = shard
			}
		}
		earlier = append(earlier, route)
	}
	return x
}
func (x *staticIndexExperiment) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" && r.URL.RawPath == "" && r.URL.Path == pathpkg.Clean(r.URL.Path) {
		if shard := x.exact[r.URL.Path]; shard != nil {
			shard.ServeHTTP(w, r)
			return
		}
	}
	x.fallback.ServeHTTP(w, r)
}
func TestStaticIndexExperimentPreservesFixtureSemantics(t *testing.T) {
	handler := func(w http.ResponseWriter, r *http.Request) {
		pattern, _ := mux.CurrentRoute(r).GetPathTemplate()
		_, _ = io.WriteString(w, pattern+"|"+mux.Vars(r)["id"])
	}
	for _, specs := range [][]experimentRoute{
		{{"/users/{id}", "/users/one", handler}, {"/users/me", "/users/me", handler}},
		{{"/users/me", "/users/me", handler}, {"/users/{id}", "/users/one", handler}},
	} {
		index := newStaticIndexExperiment(specs)
		for _, tc := range []struct{ method, path string }{{"GET", "/users/me"}, {"GET", "/users/one"}, {"POST", "/users/me"}, {"GET", "/missing"}, {"GET", "/users//me"}, {"GET", "/users/a%2Fb"}} {
			want, got := httptest.NewRecorder(), httptest.NewRecorder()
			index.fallback.ServeHTTP(want, httptest.NewRequest(tc.method, tc.path, nil))
			index.ServeHTTP(got, httptest.NewRequest(tc.method, tc.path, nil))
			if want.Code != got.Code || want.Body.String() != got.Body.String() || want.Header().Get("Location") != got.Header().Get("Location") {
				t.Fatalf("%+v: %d/%d %q/%q", tc, want.Code, got.Code, want.Body.String(), got.Body.String())
			}
		}
	}
}

type experimentSink struct{ header http.Header }

func (w *experimentSink) Header() http.Header       { return w.header }
func (*experimentSink) WriteHeader(int)             {}
func (*experimentSink) Write(p []byte) (int, error) { return len(p), nil }
func BenchmarkRouteExperiment(b *testing.B) {
	previous := log.GetLogger()
	log.SetLogger(log.NewNopLogger())
	defer log.SetLogger(previous)
	for _, n := range []int{32, 128, 1000} {
		for _, shape := range []string{"static", "mixed"} {
			specs := make([]experimentRoute, n)
			requests := make([]*http.Request, n)
			for i := range specs {
				template := fmt.Sprintf("/api/r%04d/items/fixed", i)
				sample := template
				if shape == "mixed" && i%2 == 1 {
					template = fmt.Sprintf("/api/r%04d/items/{id}", i)
					sample = fmt.Sprintf("/api/r%04d/items/value", i)
				}
				specs[i] = experimentRoute{template, sample, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }}
				requests[i] = httptest.NewRequest("GET", sample, nil)
			}
			index := newStaticIndexExperiment(specs)
			server := NewServer()
			for _, spec := range specs {
				server.GetRouter().GET(spec.template, spec.handler)
			}
			for _, distribution := range []string{"uniform", "hot-first"} {
				for _, implementation := range []struct {
					name    string
					handler http.Handler
				}{{"gkit", server}, {"mux", index.fallback}, {"index", index}} {
					b.Run(fmt.Sprintf("%d/%s/%s/%s", n, shape, distribution, implementation.name), func(b *testing.B) {
						sink := &experimentSink{make(http.Header)}
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							at := i % len(requests)
							if distribution == "hot-first" {
								if i%10 != 0 {
									at = 0
								} else {
									at = (i / 10) % len(requests)
								}
							}
							implementation.handler.ServeHTTP(sink, requests[at])
						}
					})
				}
			}
		}
	}
}
