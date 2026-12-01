package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientPeerPrefersTheProxyForwardedAddress(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		forward string
		want    string
	}{
		{"no proxy", "192.0.2.10:4321", "", "192.0.2.10"},
		{"proxy replaced the header", "127.0.0.1:5000", "203.0.113.7", "203.0.113.7"},
		// A proxy appends, so the rightmost entry is the one it saw; anything to
		// its left is what the client sent and can be forged.
		{"proxy appended, client lied", "127.0.0.1:5000", "1.2.3.4, 203.0.113.7", "203.0.113.7"},
		{"junk header falls back", "127.0.0.1:5000", "not-an-address", "127.0.0.1"},
		{"no port", "192.0.2.10", "", "192.0.2.10"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.RemoteAddr = c.remote
		if c.forward != "" {
			req.Header.Set("X-Forwarded-For", c.forward)
		}
		if got := clientPeer(req); got != c.want {
			t.Fatalf("%s: clientPeer = %q, want %q", c.name, got, c.want)
		}
	}
}

// One stranger's bad keys must not spend another customer's budget: behind the
// TLS proxy the deploy guide describes, every customer shares r.RemoteAddr, and
// twenty anonymous bad keys used to lock all of them out for five minutes.
func TestAuthFailuresAreChargedToTheForwardedClient(t *testing.T) {
	h := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	})
	body := `{"model":"test/model","messages":[{"role":"user","content":"hi"}]}`

	call := func(key, forwarded string) int {
		req := httptest.NewRequest(http.MethodPost, chatPath, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:5000" // the proxy, for everybody
		req.Header.Set("X-Forwarded-For", forwarded)
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		h.srv.handleChat(rec, req)
		return rec.Code
	}

	if code := call(testKey, "203.0.113.7"); code != http.StatusOK {
		t.Fatalf("valid key before the flood: %d, want 200", code)
	}
	for i := 0; i < authThrottleLimit; i++ {
		if code := call("sk-garbage", "198.51.100.9"); code != http.StatusUnauthorized {
			t.Fatalf("flood request %d: %d, want 401", i+1, code)
		}
	}
	if code := call("sk-garbage", "198.51.100.9"); code != http.StatusTooManyRequests {
		t.Fatalf("flooding client after %d bad keys: %d, want 429", authThrottleLimit, code)
	}
	if code := call(testKey, "203.0.113.7"); code != http.StatusOK {
		t.Fatalf("a paying customer after another client's flood: %d, want 200", code)
	}
}
