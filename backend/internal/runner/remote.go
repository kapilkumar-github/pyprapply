package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Verdicts only a remote, compiling runner gives.
const (
	CompileError = "compile_error"
	MemoryLimit  = "memory_limit"
	OutputLimit  = "output_limit"
)

// AllLanguages is everything the code runner service can offer. Which of them a given service really has comes from Remote.Languages.
var AllLanguages = []string{"nodejs", "typescript", "python", "java", "cpp", "go"}

// Remote runs jobs on the code runner service (cmd/runner) over HTTP. The API never starts a program itself and never needs the Docker socket.
type Remote struct {
	URL    string
	Token  string
	Client *http.Client

	mu       sync.Mutex
	langs    []string
	langsAt  time.Time
	langsErr error
}

func NewRemote(url, token string) *Remote {
	return &Remote{URL: strings.TrimRight(url, "/"), Token: token, Client: &http.Client{Timeout: 150 * time.Second}}
}

type remoteResp struct {
	Compile *struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	} `json:"compile"`
	Results []struct {
		Verdict string `json:"verdict"`
		Stdout  string `json:"stdout"`
		Stderr  string `json:"stderr"`
		TimeMs  int    `json:"timeMs"`
	} `json:"results"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Run sends jobs that share a language and source as one request, so a compiled program is built once, and returns the results in order.
func (r *Remote) Run(ctx context.Context, jobs []Job) ([]Result, error) {
	out := make([]Result, len(jobs))
	type group struct {
		lang, src string
		idx       []int
	}
	var groups []*group
	byKey := map[string]*group{}
	for i, j := range jobs {
		k := j.Language + "\x00" + j.Source
		g := byKey[k]
		if g == nil {
			g = &group{lang: j.Language, src: j.Source}
			byKey[k] = g
			groups = append(groups, g)
		}
		g.idx = append(g.idx, i)
	}
	for _, g := range groups {
		for start := 0; start < len(g.idx); start += 40 { // the service takes up to 40 inputs at a time
			chunk := g.idx[start:min(start+40, len(g.idx))]
			stdins := make([]string, len(chunk))
			for k, i := range chunk {
				stdins[k] = jobs[i].Stdin
			}
			resp, err := r.call(ctx, g.lang, g.src, stdins)
			if err != nil {
				return nil, err
			}
			if len(resp.Results) != len(chunk) {
				return nil, fmt.Errorf("%w: the runner answered %d results for %d inputs", ErrUnavailable, len(resp.Results), len(chunk))
			}
			for k, i := range chunk {
				x := resp.Results[k]
				out[i] = Result{Verdict: x.Verdict, Stdout: x.Stdout, Stderr: x.Stderr, TimeMs: x.TimeMs}
			}
		}
	}
	return out, nil
}

func (r *Remote) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.URL+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	return r.Client.Do(req)
}

func (r *Remote) call(ctx context.Context, lang, src string, stdins []string) (remoteResp, error) {
	var out remoteResp
	res, err := r.do(ctx, http.MethodPost, "/run", map[string]any{"language": lang, "source": src, "stdins": stdins})
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, fmt.Errorf("%w: %s", ErrUnavailable, shortErr(err))
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	_ = json.Unmarshal(body, &out)
	switch {
	case res.StatusCode == http.StatusOK:
		return out, nil
	case res.StatusCode == http.StatusBadRequest && out.Error != nil && out.Error.Code == "unsupported_language":
		return out, errors.New("unsupported language")
	default:
		msg := res.Status
		if out.Error != nil {
			msg = out.Error.Code
		}
		return out, fmt.Errorf("%w: the runner answered %s", ErrUnavailable, msg)
	}
}

// shortErr keeps an error to its cause, with no address in it.
func shortErr(err error) string {
	var ne interface{ Unwrap() error }
	for errors.As(err, &ne) && ne.Unwrap() != nil {
		err = ne.Unwrap()
	}
	return err.Error()
}

// Languages asks the service what it can run. The answer is kept for a minute, and an error is kept for ten seconds so a down service isn't asked on every page load.
func (r *Remote) Languages(ctx context.Context) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if age := time.Since(r.langsAt); r.langs != nil && age < time.Minute || r.langsErr != nil && age < 10*time.Second {
		return r.langs, r.langsErr
	}
	r.langsAt, r.langs, r.langsErr = time.Now(), nil, nil
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := r.do(cctx, http.MethodGet, "/healthz", nil)
	if err != nil {
		r.langsErr = fmt.Errorf("%w: %s", ErrUnavailable, shortErr(err))
		return nil, r.langsErr
	}
	defer res.Body.Close()
	var h struct {
		Status    string   `json:"status"`
		Languages []string `json:"languages"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&h)
	if res.StatusCode != http.StatusOK || h.Status != "ok" {
		r.langsErr = fmt.Errorf("%w: the runner is not healthy", ErrUnavailable)
		return nil, r.langsErr
	}
	r.langs = h.Languages
	return r.langs, nil
}
