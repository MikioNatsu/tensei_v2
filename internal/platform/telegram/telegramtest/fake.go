// Package telegramtest is a fake Bot API server for tests: it records every
// call, serves queued updates to getUpdates, and can refuse chats as blocked.
package telegramtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Call is one recorded Bot API request.
type Call struct {
	Method string
	Params map[string]any
}

// Str returns a string parameter ("" when missing).
func (c Call) Str(key string) string {
	s, _ := c.Params[key].(string)
	return s
}

// Chat returns the chat_id parameter.
func (c Call) Chat() int64 {
	f, _ := c.Params["chat_id"].(float64)
	return int64(f)
}

// Buttons flattens the reply_markup keyboard to "text|url-or-data" strings.
func (c Call) Buttons() []string {
	var out []string
	kb, _ := c.Params["reply_markup"].(map[string]any)
	rows, _ := kb["inline_keyboard"].([]any)
	for _, r := range rows {
		for _, b := range r.([]any) {
			m := b.(map[string]any)
			target, _ := m["url"].(string)
			if target == "" {
				target, _ = m["callback_data"].(string)
			}
			out = append(out, m["text"].(string)+"|"+target)
		}
	}
	return out
}

// Server is the fake API. Point telegram.New(token, s.URL) at it.
type Server struct {
	URL string

	mu      sync.Mutex
	calls   []Call
	blocked map[int64]bool
	slow    map[int64]bool
	nextMsg int64
	srv     *httptest.Server
}

func New(t testing.TB) *Server {
	s := &Server{blocked: map[int64]bool{}, slow: map[int64]bool{}, nextMsg: 100}
	s.srv = httptest.NewServer(http.HandlerFunc(s.serve))
	s.URL = s.srv.URL
	t.Cleanup(s.srv.Close)
	return s
}

// Block makes every send to chat fail as "bot was blocked by the user".
func (s *Server) Block(chat int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocked[chat] = true
}

// Unblock lets sends to chat through again.
func (s *Server) Unblock(chat int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.blocked, chat)
}

// Throttle makes every send to chat fail with 429 Too Many Requests.
func (s *Server) Throttle(chat int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.slow[chat] = true
}

// Calls returns the recorded calls to method ("" = all), and forgets nothing.
func (s *Server) Calls(method string) []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Call
	for _, c := range s.calls {
		if method == "" || c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

// Last returns the latest call to method; ok is false when there is none.
func (s *Server) Last(method string) (Call, bool) {
	calls := s.Calls(method)
	if len(calls) == 0 {
		return Call{}, false
	}
	return calls[len(calls)-1], true
}

// Reset forgets the recorded calls.
func (s *Server) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(r.URL.Path, "/")
	method := parts[len(parts)-1]
	params := map[string]any{}
	_ = json.NewDecoder(r.Body).Decode(&params)
	c := Call{Method: method, Params: params}

	s.mu.Lock()
	s.calls = append(s.calls, c)
	blocked, slow := s.blocked[c.Chat()], s.slow[c.Chat()]
	s.nextMsg++
	id := s.nextMsg
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if blocked && strings.HasPrefix(method, "send") {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`))
		return
	}
	if slow && strings.HasPrefix(method, "send") {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests: retry after 3","parameters":{"retry_after":3}}`))
		return
	}
	var result any = true
	switch {
	case method == "getUpdates":
		result = []any{}
	case method == "getMe":
		result = map[string]any{"id": 1, "is_bot": true, "first_name": "Tensei", "username": "tensei_test_bot"}
	case strings.HasPrefix(method, "send"):
		result = map[string]any{"message_id": id, "chat": map[string]any{"id": c.Chat(), "type": "private"}, "date": 0}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
}
