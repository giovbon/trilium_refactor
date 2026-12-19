package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

type routeParamsKey struct{}

type routeEntry struct {
	method   string
	pattern  string
	segments []string
	fallback bool
	handler  http.HandlerFunc
	score    int
}

type router struct {
	routes   []routeEntry
	notFound func(http.ResponseWriter, *http.Request) bool
}

func newRouter() *router { return &router{} }

func splitRoutePath(p string, escaped bool) ([]string, bool) {
	if escaped {
		if p == "/" {
			return []string{}, true
		}
		p = strings.TrimPrefix(p, "/")
		parts := strings.Split(p, "/")
		for i, part := range parts {
			decoded, err := url.PathUnescape(part)
			if err != nil {
				return nil, false
			}
			parts[i] = decoded
		}
		return parts, true
	}
	if p == "/" {
		return []string{}, true
	}
	p = strings.TrimPrefix(p, "/")
	return strings.Split(p, "/"), true
}

func (rt *router) add(method, pattern string, handler http.HandlerFunc) {
	if pattern == "/" {
		rt.routes = append(rt.routes, routeEntry{method: method, pattern: pattern, fallback: true, handler: handler})
		return
	}
	segs, _ := splitRoutePath(pattern, false)
	score := len(segs) * 100
	for _, seg := range segs {
		switch {
		case seg == "{$}":
			score += 1
		case strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}"):
			score += 10
		default:
			score += 1000
		}
	}
	rt.routes = append(rt.routes, routeEntry{
		method: method, pattern: pattern, segments: segs, handler: handler, score: score,
	})
}

func matchSegments(pattern, actual []string) (map[string]string, bool) {
	if len(pattern) != len(actual) {
		return nil, false
	}
	params := map[string]string{}
	for i, seg := range pattern {
		if seg == "{$}" {
			if actual[i] != "" {
				return nil, false
			}
			continue
		}
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			if actual[i] == "" {
				return nil, false
			}
			params[strings.TrimSuffix(strings.TrimPrefix(seg, "{"), "}")] = actual[i]
			continue
		}
		if seg != actual[i] {
			return nil, false
		}
	}
	return params, true
}

func (rt *router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actual, ok := splitRoutePath(r.URL.EscapedPath(), true)
	if !ok {
		http.NotFound(w, r)
		return
	}
	bestScore := -1
	var best *routeEntry
	var bestParams map[string]string
	var fallback *routeEntry
	for i := range rt.routes {
		entry := &rt.routes[i]
		if entry.method != r.Method {
			continue
		}
		if entry.fallback {
			if fallback == nil {
				fallback = entry
			}
			continue
		}
		params, matched := matchSegments(entry.segments, actual)
		if !matched {
			continue
		}
		if entry.score > bestScore {
			bestScore = entry.score
			best = entry
			bestParams = params
		}
	}
	if best == nil {
		if rt.notFound != nil && rt.notFound(w, r) {
			return
		}
		if fallback != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			best = fallback
			bestParams = map[string]string{}
		} else {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not found"}`))
			return
		}
	}
	ctx := context.WithValue(r.Context(), routeParamsKey{}, bestParams)
	best.handler(w, r.WithContext(ctx))
}

func pathParam(r *http.Request, name string) string {
	if params, ok := r.Context().Value(routeParamsKey{}).(map[string]string); ok {
		return params[name]
	}
	return ""
}
