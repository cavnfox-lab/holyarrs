package metadata

import "strings"

// pictureRoots are the roots the server has served stored pictures under:
// /metadata/v1/img/ (from 1.4.7), /metadata/img/ (1.4.6) and /v1/img/
// (older apps; links already stored may still use it). The app accepts all.
var pictureRoots = []string{"/metadata/v1/img/", "/metadata/img/", "/v1/img/"}

// CutPictureRoot cuts a picture root off the start of path and returns the
// rest ({kind}/{id}/{file}).
func CutPictureRoot(path string) (string, bool) {
	for _, r := range pictureRoots {
		if rest, ok := strings.CutPrefix(path, r); ok {
			return rest, true
		}
	}
	return "", false
}

// HasPictureRoot says path holds a picture root followed by sub (sub may be
// "" for any picture), anywhere in it, so a server under a sub-path counts.
func HasPictureRoot(path, sub string) bool {
	for _, r := range pictureRoots {
		if strings.Contains(path, r+sub) {
			return true
		}
	}
	return false
}
