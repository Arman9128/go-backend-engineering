package httpapi

import "net/http"

func validateOrigin(allowedOrigin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if allowedOrigin == "" {
			writeJSON(w, http.StatusServiceUnavailable, errorResponse{
				Error: "authentication temporarily unavailable",
			})
			return
		}

		origins := r.Header.Values("Origin")
		if len(origins) != 1 || origins[0] != allowedOrigin {
			writeJSON(w, http.StatusForbidden, errorResponse{
				Error: "invalid request origin",
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}
