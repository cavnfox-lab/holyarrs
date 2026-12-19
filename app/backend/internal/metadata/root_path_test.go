package metadata

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type rootRT func(*http.Request) (*http.Response, error)

func (f rootRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(code int) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}
}

// record answers code to every call and notes each "METHOD path" sent.
func record(code int, err error, seen *[]string) rootRT {
	return func(r *http.Request) (*http.Response, error) {
		*seen = append(*seen, r.Method+" "+r.URL.Path)
		if err != nil {
			return nil, err
		}
		return answer(code), nil
	}
}

func send(t *testing.T, p *RootPath, method, path string) (*http.Response, error) {
	t.Helper()
	req, _ := http.NewRequest(method, DefaultServiceURL+path, http.NoBody)
	return p.RoundTrip(req)
}

// Reads, pictures and the install count all go to /metadata/v1/, once each.
func TestRootPathSendsEveryCallToMetadata(t *testing.T) {
	var seen []string
	p := &RootPath{Next: record(200, nil, &seen)}
	for _, c := range [][2]string{{"GET", "/v1/movie/tmdb/603"}, {"GET", "/v1/img/movie/603/500.webp"}, {"GET", "/v1/art/movie/603"}, {"POST", "/v1/installations"}} {
		if resp, err := send(t, p, c[0], c[1]); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v: %v %v", c, resp, err)
		}
	}
	want := "GET /metadata/v1/movie/tmdb/603|GET /metadata/v1/img/movie/603/500.webp|GET /metadata/v1/art/movie/603|POST /metadata/v1/installations"
	if got := strings.Join(seen, "|"); got != want {
		t.Fatalf("sent %s", got)
	}
}

// No answer or failure ever sends the call again under /v1/: a 404, an
// auth or limit answer and a network error each make exactly one call, so
// an install is never counted twice.
func TestRootPathNeverFallsBackToV1(t *testing.T) {
	for _, code := range []int{404, 401, 403, 429, 500} {
		var seen []string
		resp, err := send(t, &RootPath{Next: record(code, nil, &seen)}, "POST", "/v1/installations")
		if err != nil || resp.StatusCode != code || len(seen) != 1 || seen[0] != "POST /metadata/v1/installations" {
			t.Fatalf("%d: %v %v %v", code, resp, err, seen)
		}
	}
	var seen []string
	if _, err := send(t, &RootPath{Next: record(0, errors.New("net down"), &seen)}, "GET", "/v1/control"); err == nil || len(seen) != 1 || seen[0] != "GET /metadata/v1/control" {
		t.Fatalf("network error: %v %v", err, seen)
	}
}

// Other hosts and paths outside /v1/ pass through untouched.
func TestRootPathLeavesOthersAlone(t *testing.T) {
	var seen []string
	p := &RootPath{Next: record(200, nil, &seen)}
	req, _ := http.NewRequest("GET", "https://image.tmdb.org/v1/x", nil)
	_, _ = p.RoundTrip(req)
	_, _ = send(t, p, "GET", "/healthz")
	if strings.Join(seen, "|") != "GET /v1/x|GET /healthz" {
		t.Fatalf("sent %v", seen)
	}
}

// The live client puts RootPath under the Gate, so every server call is renamed.
func TestHostedUsesRootPath(t *testing.T) {
	h, err := NewHosted(nil)
	if err != nil {
		t.Skip(err)
	}
	if _, ok := h.Gate.Next.(*RootPath); !ok {
		t.Fatalf("gate next %T", h.Gate.Next)
	}
}
