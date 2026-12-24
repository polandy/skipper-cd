package updatenotes

import "net/http"

// Handler serves the record of the {stack} and {service} of the path as JSON.
func Handler(store *Store) http.Handler { return http.NotFoundHandler() }
