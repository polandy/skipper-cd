// Package e2e runs the real skipper binary against a local git origin and a stub
// docker on PATH. Guarded by the "e2e" build tag; run with:
//
//	go test -tags e2e ./e2e
//
// Scope and test catalog: docs/dev/e2e-tests.md.
package e2e
