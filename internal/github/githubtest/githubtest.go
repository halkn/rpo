// Package githubtest is a recording stand-in for the GitHub REST API. It
// answers in memory, so the tests run where opening a port is not allowed.
package githubtest

import (
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// Server answers each "METHOD path?query" with the registered status and body
// and records every request it receives, in order.
type Server struct {
	t      *testing.T
	mu     sync.Mutex
	routes map[string]response
	calls  []string
}

type response struct {
	status int
	body   string
}

func New(t *testing.T) *Server {
	return &Server{t: t, routes: map[string]response{}}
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

// Transport answers every request itself, whatever host it names.
func (s *Server) Transport() http.RoundTripper { return roundTripper(s.answer) }

func (s *Server) answer(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer func() { _ = r.Body.Close() }()
	}
	// A real transport does not send a request that is already canceled.
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	line := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/")
	if r.URL.RawQuery != "" {
		line += "?" + r.URL.RawQuery
	}
	rec := line
	if r.Body != nil {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if len(body) > 0 {
			rec += " " + string(body)
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, rec)
	resp, ok := s.routes[line]
	s.mu.Unlock()
	if !ok {
		s.t.Errorf("githubtest: unexpected request %s", rec)
		resp = response{http.StatusNotFound, `{"message":"not registered"}`}
	}
	return &http.Response{
		StatusCode:    resp.status,
		Header:        http.Header{"Content-Type": {"application/json"}},
		Body:          io.NopCloser(strings.NewReader(resp.body)),
		ContentLength: int64(len(resp.body)),
		Request:       r,
	}, nil
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
