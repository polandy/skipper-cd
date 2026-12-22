package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEndingWith_CancelsOpenRequestsWhenServingEnds(t *testing.T) {
	serveCtx, endServing := context.WithCancel(context.Background())
	var got error
	h := endingWith(serveCtx, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		endServing()
		<-r.Context().Done()
		got = context.Cause(r.Context())
	}))

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if !errors.Is(got, context.Canceled) {
		t.Errorf("request context cause = %v, want context.Canceled", got)
	}
}
