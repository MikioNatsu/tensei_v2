package httpx

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestError(t *testing.T) {
	w := httptest.NewRecorder()
	Error(w, 403, "forbidden", "Not allowed.")
	if w.Code != 403 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("status %d, ct %q", w.Code, w.Header().Get("Content-Type"))
	}
	var b errorBody
	if err := json.Unmarshal(w.Body.Bytes(), &b); err != nil || b.Error.Code != "forbidden" {
		t.Fatalf("body %s", w.Body)
	}
}

func TestDecode(t *testing.T) {
	type in struct {
		A int `json:"a"`
	}
	cases := map[string]bool{
		`{"a":1}`:        true,
		`{"a":1,"b":2}`:  false, // unknown field
		`{"a":1}{"a":2}`: false, // two values
		`not json`:       false,
	}
	for body, ok := range cases {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		var v in
		if err := Decode(httptest.NewRecorder(), r, &v); (err == nil) != ok {
			t.Errorf("%s: err=%v", body, err)
		}
	}
}
