package ui

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strings"
)

const gzipEncoding = "gzip"

// staticAsset serves a fixed payload, gzipped once at construction so no request pays compression.
type staticAsset struct {
	contentType string
	plain       []byte
	gzip        []byte
}

func newStaticAsset(contentType string, data []byte) staticAsset {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(data); err != nil {
		panic(err) // bytes.Buffer.Write never returns an error
	}
	if err := gw.Close(); err != nil {
		panic(err) // flushing gzip.Writer into a bytes.Buffer never errors
	}
	return staticAsset{contentType: contentType, plain: data, gzip: buf.Bytes()}
}

// ServeHTTP serves the gzipped body when accepted, always with Vary: Accept-Encoding; callers set Cache-Control first.
func (a staticAsset) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", a.contentType)
	w.Header().Set("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		w.Header().Set("Content-Encoding", gzipEncoding)
		_, _ = w.Write(a.gzip)
		return
	}
	_, _ = w.Write(a.plain)
}

// acceptsGzip ignores q-values: only gzip or identity is offered, and no realistic client sends "gzip;q=0".
func acceptsGzip(r *http.Request) bool {
	for enc := range strings.SplitSeq(r.Header.Get("Accept-Encoding"), ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(enc), ";")
		if strings.EqualFold(name, gzipEncoding) {
			return true
		}
	}
	return false
}
