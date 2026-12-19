package library

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// /metadata/img links are treated the same as /v1/img ones.
func TestMetadataImgRoot(t *testing.T) {
	for u, want := range map[string]bool{
		"https://api.holyarrs.com/v1/img/movie/1/500.webp":           true,
		"https://api.holyarrs.com/metadata/img/movie/1/500.webp":     true,
		"https://api.holyarrs.com/metadata/img/movie/1/500.webp?v=2": false,
	} {
		if got := StableArtworkURL(u); got != want {
			t.Errorf("StableArtworkURL(%s) = %v", u, got)
		}
	}
	if !isArtistPhotoURL("https://api.holyarrs.com/metadata/img/artist/9/500.webp") || !isArtistPhotoURL("https://api.holyarrs.com/v1/img/artist/9/500.webp") {
		t.Error("artist photo under a picture root not seen")
	}
	if isArtistPhotoURL("https://api.holyarrs.com/metadata/img/logo/9/500.webp") {
		t.Error("logo counted as artist photo")
	}
	own := metadata.DefaultServiceURL
	c := &ArtworkCache{Allowed: PictureSources(own), Server: own}
	if got := c.rehome("https://old.example/metadata/img/person/287/500.webp?v=2"); got != own+"/metadata/img/person/287/500.webp?v=2" {
		t.Errorf("rehome = %s", got)
	}
}
