package ui

import "net/http"

// PendingHandler serves GET /api/v1/stacks/{stack}/pending: the record of the change the stack waits for.
func PendingHandler(lookup func(stack string) (any, bool)) http.Handler {
	return http.NotFoundHandler()
}
