package icons

import "net/http"

// iconCSP blocks scripts, fetches and embeds in a served icon but lets inline SVG styles render.
const iconCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// StackLocator maps a stack name to its icon inputs; ok is false for an unknown stack.
type StackLocator func(stackName string) (req Request, ok bool)

// Handler serves GET /api/icons/{stack}; any failure is a 404 so the UI shows a monogram.
func Handler(svc *Service, locate StackLocator) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req, ok := locate(r.PathValue("stack"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		res, err := svc.Resolve(r.Context(), req)
		if err != nil {
			// A transient error is not cached, so the next request retries.
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", res.ContentType)
		// A repo icon.svg is pusher-controlled; opened directly its scripts would run same-origin.
		w.Header().Set("Content-Security-Policy", iconCSP)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		// Long cache; the refresh control busts it with a query parameter.
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(res.Data)
	})
}

// RefreshHandler serves POST /api/icons/refresh, clearing the icon cache.
func RefreshHandler(svc *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := svc.ClearCache(); err != nil {
			http.Error(w, "failed to clear icon cache", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
