// Package githubtest is a recording stand-in for the GitHub REST API.
package githubtest

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// Server answers each "METHOD path?query" with the registered status and body
// and records every request it receives, in order.
type Server struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	routes map[string]response
	calls  []string
}

type response struct {
	status int
	body   string
}

func New(t *testing.T) *Server {
	s := &Server{t: t, routes: map[string]response{}}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

// On registers the answer to a request line such as "GET user".
func (s *Server) On(line string, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routes[line] = response{status, body}
}

// Calls is every request line received, with its JSON body if it had one.
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	line := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/")
	if r.URL.RawQuery != "" {
		line += "?" + r.URL.RawQuery
	}
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	rec := line
	if len(body) > 0 {
		rec += " " + string(body)
	}
	s.calls = append(s.calls, rec)
	resp, ok := s.routes[line]
	s.mu.Unlock()
	if !ok {
		s.t.Errorf("githubtest: unexpected request %s", rec)
		http.Error(w, `{"message":"not registered"}`, http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(resp.status)
	fmt.Fprint(w, resp.body)
}

// Transport sends every request to the server, whatever host it names.
func (s *Server) Transport() http.RoundTripper {
	base, _ := url.Parse(s.srv.URL)
	return roundTripper(func(r *http.Request) (*http.Response, error) {
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = base.Scheme, base.Host
		return http.DefaultTransport.RoundTrip(r)
	})
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
