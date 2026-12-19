package metadata

import (
	"net/http"
	"testing"
)

// Both picture roots are the server's own store.
func TestOwnPictureBothRoots(t *testing.T) {
	s := &Service{base: "https://api.holyarrs.com"}
	for u, want := range map[string]bool{
		"https://api.holyarrs.com/v1/img/movie/12/500.webp":           true,
		"https://api.holyarrs.com/metadata/img/movie/12/500.webp?v=3": true,
		"https://api.holyarrs.com/metadata/v1/img/movie/12/500.webp":  true,
		"https://api.holyarrs.com/metadata/other/movie/12/500.webp":   false,
		"https://elsewhere.example/metadata/img/movie/12/500.webp":    false,
	} {
		if got := s.ownPicture(u) != ""; got != want {
			t.Errorf("ownPicture(%s) = %v, want %v", u, got, want)
		}
	}
}

// An explicit :443 on the default server still goes to /metadata/v1/.
func TestRootPathExplicitPort(t *testing.T) {
	var seen []string
	p := &RootPath{Next: record(200, nil, &seen)}
	for _, base := range []string{"https://api.holyarrs.com:443", "https://API.holyarrs.com"} {
		req, _ := http.NewRequest("GET", base+"/v1/control", http.NoBody)
		if _, err := p.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
	}
	req, _ := http.NewRequest("GET", "https://other.example/v1/control", http.NoBody)
	p.RoundTrip(req)
	want := []string{"GET /metadata/v1/control", "GET /metadata/v1/control", "GET /v1/control"}
	if len(seen) != 3 || seen[0] != want[0] || seen[1] != want[1] || seen[2] != want[2] {
		t.Fatalf("sent %v", seen)
	}
}
