// Package s3fake is an S3 server for tests: the object requests Butter makes,
// in memory, without authentication.
package s3fake

import (
	"encoding/xml"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Server serves every bucket, addressed by path.
type Server struct {
	server *httptest.Server

	mu      sync.Mutex
	objects map[string]object // by "bucket/key"
}

type object struct {
	body        []byte
	contentType string
}

func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{objects: map[string]object{}}
	s.server = httptest.NewServer(s)
	t.Cleanup(s.server.Close)
	return s
}

func (s *Server) URL() string { return s.server.URL }

// Keys returns the keys of bucket that start with prefix, sorted.
func (s *Server) Keys(bucket, prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, path := range slices.Sorted(maps.Keys(s.objects)) {
		if key, ok := strings.CutPrefix(path, bucket+"/"); ok && strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == http.MethodPut:
		s.objects[path] = object{body: body, contentType: r.Header.Get("Content-Type")}
	case r.Method == http.MethodPost && r.URL.Query().Has("delete"):
		var request struct {
			Object []struct{ Key string }
		}
		if err := xml.Unmarshal(body, &request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, o := range request.Object {
			delete(s.objects, strings.TrimSuffix(path, "/")+"/"+o.Key)
		}
		_, _ = io.WriteString(w, `<DeleteResult/>`)
	case r.Method == http.MethodDelete:
		delete(s.objects, path)
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet || r.Method == http.MethodHead:
		o, ok := s.objects[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code></Error>`)
			}
			return
		}
		w.Header().Set("Content-Type", o.contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(o.body)))
		if r.Method == http.MethodGet {
			_, _ = w.Write(o.body)
		}
	default:
		http.Error(w, "not supported by s3fake", http.StatusNotImplemented)
	}
}
