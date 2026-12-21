package api

import (
	"net/http"
	"net/url"
)

// RequireSameOrigin rejects changes sent by other websites. The web app has no
// login by default, so without this any page open in a visitor's browser could
// shut down the Pi or delete recordings.
//
// Ports are ignored so the Vite dev server works. Requests without an Origin
// header, such as curl or the ML service, are not from a web page and pass.
func RequireSameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Hostname() == "" || u.Hostname() != hostname(r.Host) {
					writeError(w, http.StatusForbidden, "Cross-site request refused")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func hostname(hostport string) string {
	return (&url.URL{Host: hostport}).Hostname()
}
