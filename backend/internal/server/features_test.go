package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLegacyGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	call := func(f Features, method, path string) int {
		rec := httptest.NewRecorder()
		legacyGuard(f, ok).ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		return rec.Code
	}
	open, retired := Features{Legacy: true}, Features{Legacy: false}
	cases := []struct {
		f      Features
		method string
		path   string
		want   int
	}{
		{open, "POST", "/api/workspaces", 200},
		{open, "DELETE", "/api/tracked-jobs/1", 200},
		{retired, "POST", "/api/workspaces", 410},
		{retired, "PUT", "/api/workspaces/1/design/2", 410},
		{retired, "POST", "/api/tracked-jobs", 410},
		{retired, "POST", "/api/job-analyses", 410},
		{retired, "POST", "/api/ext/jobs", 410},
		{retired, "GET", "/api/workspaces", 200},     // reads keep working
		{retired, "GET", "/api/tracked-jobs/1", 200}, // so people can still see what they have
		{retired, "POST", "/api/resumes", 200},       // resumes are not retired
		{retired, "POST", "/api/interviews", 200},
		{retired, "GET", "/api/me/export", 200},
	}
	for _, c := range cases {
		if got := call(c.f, c.method, c.path); got != c.want {
			t.Errorf("%v %s %s: got %d, want %d", c.f.Legacy, c.method, c.path, got, c.want)
		}
	}
}
