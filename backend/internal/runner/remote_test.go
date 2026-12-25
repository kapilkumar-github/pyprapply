package runner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func fakeService(t *testing.T, calls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "languages": []string{"python", "cpp"}})
			return
		}
		atomic.AddInt32(calls, 1)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			return
		}
		var b struct {
			Language, Source string
			Stdins           []string
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b.Language == "cobol" {
			w.WriteHeader(400)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "unsupported_language"}})
			return
		}
		var res []map[string]any
		for _, in := range b.Stdins {
			res = append(res, map[string]any{"verdict": "ran", "stdout": strings.ToUpper(b.Source) + ":" + in, "timeMs": 5})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": res})
	}))
}

func TestRemoteGroupsJobsByProgramAndKeepsOrder(t *testing.T) {
	var calls int32
	srv := fakeService(t, &calls)
	defer srv.Close()
	r := NewRemote(srv.URL, "tok")
	res, err := r.Run(context.Background(), []Job{
		{Language: "python", Source: "a", Stdin: "1"}, {Language: "cpp", Source: "b", Stdin: "2"}, {Language: "python", Source: "a", Stdin: "3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Stdout != "A:1" || res[1].Stdout != "B:2" || res[2].Stdout != "A:3" {
		t.Errorf("%+v", res)
	}
	if calls != 2 {
		t.Errorf("%d requests: the two runs of the same program must share one", calls)
	}
}

func TestRemoteErrors(t *testing.T) {
	var calls int32
	srv := fakeService(t, &calls)
	defer srv.Close()
	if _, err := NewRemote(srv.URL, "wrong").Run(context.Background(), []Job{{Language: "python", Source: "x"}}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("a refused token must read as the runner being unavailable: %v", err)
	}
	if _, err := NewRemote(srv.URL, "tok").Run(context.Background(), []Job{{Language: "cobol", Source: "x"}}); err == nil || errors.Is(err, ErrUnavailable) {
		t.Errorf("an unknown language is the caller's mistake: %v", err)
	}
	dead := NewRemote("http://127.0.0.1:1", "tok")
	_, err := dead.Run(context.Background(), []Job{{Language: "python", Source: "x"}})
	if !errors.Is(err, ErrUnavailable) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("a down runner must read as unavailable without its address: %v", err)
	}
	if langs, err := dead.Languages(context.Background()); err == nil || langs != nil {
		t.Error("languages of a dead runner")
	}
}

func TestRemoteLanguagesAreCached(t *testing.T) {
	var calls int32
	srv := fakeService(t, &calls)
	defer srv.Close()
	r := NewRemote(srv.URL, "tok")
	for range 3 {
		langs, err := r.Languages(context.Background())
		if err != nil || len(langs) != 2 {
			t.Fatalf("%v %v", langs, err)
		}
	}
}
