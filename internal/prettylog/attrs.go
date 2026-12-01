package prettylog

import "log/slog"

// attr is one flattened key/value pair; order matters for readable output.
type attr struct {
	key string
	val slog.Value
}

// collectAttrs flattens attrs in order, dot-prefixing grouped keys like internal/logbuf.
func collectAttrs(bound []slog.Attr, group string, r slog.Record) []attr {
	prefix := ""
	if group != "" {
		prefix = group + "."
	}
	out := make([]attr, 0, len(bound)+r.NumAttrs())
	for _, a := range bound {
		out = appendAttr(out, prefix, a)
	}
	r.Attrs(func(a slog.Attr) bool {
		out = appendAttr(out, prefix, a)
		return true
	})
	return out
}

func appendAttr(dst []attr, prefix string, a slog.Attr) []attr {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		for _, ga := range v.Group() {
			dst = appendAttr(dst, prefix+a.Key+".", ga)
		}
		return dst
	}
	return append(dst, attr{key: prefix + a.Key, val: v})
}

// find returns the value bound to key, if any.
func find(attrs []attr, key string) (slog.Value, bool) {
	for _, a := range attrs {
		if a.key == key {
			return a.val, true
		}
	}
	return slog.Value{}, false
}

func hasKey(attrs []attr, key string) bool {
	_, ok := find(attrs, key)
	return ok
}

// str returns the string form of key's value, or "" if absent.
func str(attrs []attr, key string) string {
	v, ok := find(attrs, key)
	if !ok {
		return ""
	}
	return v.String()
}

// strSlice returns key's []string value, or nil.
func strSlice(attrs []attr, key string) []string {
	v, ok := find(attrs, key)
	if !ok {
		return nil
	}
	s, _ := v.Any().([]string)
	return s
}

// intAttr returns key's int64 value, or 0 for an absent or non-integer kind.
func intAttr(attrs []attr, key string) int64 {
	v, ok := find(attrs, key)
	if !ok || v.Kind() != slog.KindInt64 {
		return 0
	}
	return v.Int64()
}
