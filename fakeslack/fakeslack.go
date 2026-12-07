// Package fakeslack is for tests only: an httptest server that answers the Slack Web API methods
// the connector calls, and records each request.
package fakeslack

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/slack-go/slack"
)

// Token is the bot token tests give slack-go. The fake accepts any token.
const Token = "xoxb-fake-s3cr3t"

// TeamID and UserID are what auth.test answers.
const (
	TeamID = "T0FAKE"
	UserID = "U0BOT"
)

// ViewID is the ID views.open answers.
const ViewID = "V0FAKE"

// Scopes are the scopes auth.test reports in its X-OAuth-Scopes header, as Slack does, unless
// SetScopes changes them.
const Scopes = "chat:write"

// Call is one request the fake received.
type Call struct {
	Method string     // the API method, such as chat.postMessage
	Form   url.Values // the form fields, for a form request
	JSON   string     // the body, for a JSON request (views.open)
	Auth   string     // the Authorization header
}

// Server is a fake Slack Web API.
type Server struct {
	srv    *httptest.Server
	mu     sync.Mutex
	calls  []Call
	fail   map[string]string // method -> Slack error for its next call
	fault  map[string]int    // method -> HTTP status for its next call
	scopes string            // auth.test's X-OAuth-Scopes header
	ts     int
}

// Start starts a fake Slack and stops it when the test ends.
func Start(t *testing.T) *Server {
	t.Helper()
	s := &Server{fail: map[string]string{}, fault: map[string]int{}, scopes: Scopes}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

// Options are the slack-go options that send a client's calls to the fake.
func (s *Server) Options() []slack.Option {
	return []slack.Option{slack.OptionAPIURL(s.srv.URL + "/api/")}
}

// FailNext makes the next call to method answer ok:false with slackErr, such as channel_not_found.
func (s *Server) FailNext(method, slackErr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[method] = slackErr
}

// FaultNext makes the next call to method answer with the HTTP status, such as 500, instead of
// Slack's JSON.
func (s *Server) FaultNext(method string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fault[method] = status
}

// SetScopes sets the scopes auth.test reports in its X-OAuth-Scopes header, comma-separated as
// Slack sends them. "" sends no header.
func (s *Server) SetScopes(scopes string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scopes = scopes
}

// Calls returns the requests received so far, auth.test included.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// CallsTo returns the requests received for method.
func (s *Server) CallsTo(method string) []Call {
	var out []Call
	for _, c := range s.Calls() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	call := Call{Method: method, Auth: r.Header.Get("Authorization")}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		call.JSON = string(body)
	} else {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		call.Form = r.PostForm
	}

	s.mu.Lock()
	s.calls = append(s.calls, call)
	slackErr, failing := s.fail[method]
	delete(s.fail, method)
	status, faulting := s.fault[method]
	delete(s.fault, method)
	scopes := s.scopes
	s.ts++
	ts := fmt.Sprintf("1700000000.%06d", s.ts)
	s.mu.Unlock()

	if faulting {
		http.Error(w, http.StatusText(status), status)
		return
	}
	var resp map[string]any
	switch {
	case failing:
		resp = map[string]any{"ok": false, "error": slackErr}
	case method == "auth.test":
		resp = map[string]any{"ok": true, "team": "Fake", "team_id": TeamID, "user": "bot", "user_id": UserID}
		if scopes != "" {
			w.Header().Set("X-OAuth-Scopes", scopes)
		}
	case method == "views.open":
		resp = map[string]any{"ok": true, "view": map[string]any{"id": ViewID}}
	case method == "assistant.threads.setStatus":
		resp = map[string]any{"ok": true}
	case strings.HasPrefix(method, "chat."):
		// chat.startStream and chat.postMessage make a new message; the others answer with the
		// message's own ts.
		if r.PostForm.Has("ts") {
			ts = r.PostForm.Get("ts")
		}
		resp = map[string]any{"ok": true, "channel": r.PostForm.Get("channel"), "ts": ts}
	default:
		resp = map[string]any{"ok": false, "error": "unknown_method"}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
