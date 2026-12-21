package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireSameOrigin(t *testing.T) {
	handler := RequireSameOrigin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	for _, tc := range []struct {
		method, host, origin string
		want                 int
	}{
		{"POST", "prescott-birdnet.local", "http://prescott-birdnet.local", 200},
		{"POST", "localhost:8080", "http://localhost:3000", 200},
		{"POST", "[fd7a::1]:80", "http://[fd7a::1]", 200},
		{"POST", "192.168.1.169", "", 200},
		{"POST", "192.168.1.169", "https://evil.example", 403},
		{"DELETE", "192.168.1.169", "https://evil.example", 403},
		{"PUT", "192.168.1.169", "null", 403},
		{"GET", "192.168.1.169", "https://evil.example", 200},
	} {
		r := httptest.NewRequest(tc.method, "/", nil)
		r.Host = tc.host
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s from %q to %q: got %d, want %d", tc.method, tc.origin, tc.host, w.Code, tc.want)
		}
	}
}
