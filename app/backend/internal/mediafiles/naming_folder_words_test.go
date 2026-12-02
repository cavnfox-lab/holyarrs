package mediafiles

import (
	"strings"
	"testing"
)

func TestCheckMovieFolder(t *testing.T) {
	for _, c := range []struct {
		pat string
		bad bool
	}{
		{"{title} ({year})", false},
		{"{title_year} {tmdb-{tmdb}}", false},
		{"{title} ({year}) {edition}", true},
		{"{title} {quality}", true},
		{"{title} {group}", true},
		{"{title} {video_codec}", true},
		{"{title} {quality_full:30}", true},
	} {
		s := NamingDefaults()
		s.FolderPattern = c.pat
		if got := s.CheckMovieFolder() != nil; got != c.bad {
			t.Errorf("%q: rejected=%v, want %v", c.pat, got, c.bad)
		}
	}
}

func TestCheckMovieFolderNamesEveryWord(t *testing.T) {
	s := NamingDefaults()
	s.FolderPattern = "{title} ({year}) {edition} {quality} {group} {video_codec}"
	err := s.CheckMovieFolder()
	if err == nil {
		t.Fatal("want an error")
	}
	for _, w := range []string{"{edition}", "{quality}", "{group}", "{video_codec}"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("message %q misses %s", err, w)
		}
	}
}
