package middleware

import (
	"net/http"
	"net/url"
	"strings"
)

// corsMaxAge is how long, in seconds, a browser may cache a preflight answer.
const corsMaxAge = "600"

// CORS lets the browser origins in allowed (scheme://host[:port], such as the
// web app's) call the API with credentials: the session cookies travel with
// their requests and they can read the responses. Preflight requests from an
// allowed origin are answered here; any other origin gets no CORS headers, so
// the browser keeps the response from it.
//
// CORS only governs what a page can read. The CrossOriginProtection that
// NewRouter wraps the routes in is what refuses state-changing requests from
// other origins.
func CORS(allowed []string) func(http.Handler) http.Handler {
	origins := make(map[string]bool, len(allowed))
	for _, o := range allowed {
		if o = NormalizeOrigin(o); o != "" {
			origins[o] = true
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			w.Header().Add("Vary", "Origin")
			if origin == "" || !origins[origin] {
				next.ServeHTTP(w, r)
				return
			}
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Access-Control-Allow-Credentials", "true")
			h.Set("Access-Control-Expose-Headers", "Retry-After")
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Add("Vary", "Access-Control-Request-Method")
				h.Add("Vary", "Access-Control-Request-Headers")
				h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE")
				h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
				h.Set("Access-Control-Max-Age", corsMaxAge)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// NormalizeOrigin reduces a URL such as "https://pixelpace.app/" to the
// origin a browser sends ("https://pixelpace.app"). It returns "" for a
// value that is not an absolute http(s) URL.
func NormalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

// OriginHost returns the host[:port] of an origin, as WebSocket origin
// patterns name it, or "" when the origin does not parse.
func OriginHost(origin string) string {
	o := NormalizeOrigin(origin)
	if o == "" {
		return ""
	}
	return strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
}
