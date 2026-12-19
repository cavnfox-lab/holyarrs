package metadata

import (
	"net/http"
	"net/url"
	"strings"
)

// api.holyarrs.com reads by root: /metadata/v1/... is the metadata server,
// /addons/... the add-on store. RootPath sends every call to the default
// server (reads, the install count, pictures) under /metadata/v1/ instead
// of /v1/. There is no fallback: /metadata/v1/ is the only path the server
// answers from 1.4.7, and a breaking change gets a new /metadata/v2/. Code
// above keeps writing /v1/ addresses, so the switch lives in this one place.
type RootPath struct {
	Next http.RoundTripper
	// Host is the server the switch applies to (default: DefaultServiceURL).
	Host string
}

func (p *RootPath) RoundTrip(req *http.Request) (*http.Response, error) {
	next := p.Next
	if next == nil {
		next = http.DefaultTransport
	}
	host := p.Host
	if host == "" {
		host = DefaultServiceURL
	} else if !strings.Contains(host, "://") {
		host = "https://" + host
	}
	want := ""
	if u, err := url.Parse(host); err == nil {
		want = u.Hostname()
	}
	// Hostname, not Host, so an explicit :443 still counts.
	rest, ok := strings.CutPrefix(req.URL.Path, "/v1/")
	if !strings.EqualFold(req.URL.Hostname(), want) || !ok {
		return next.RoundTrip(req)
	}
	alt := req.Clone(req.Context())
	alt.URL.Path = "/metadata/v1/" + rest
	alt.URL.RawPath = ""
	return next.RoundTrip(alt)
}
