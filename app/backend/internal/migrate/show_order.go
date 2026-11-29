package migrate

import (
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/library"
)

// showOrder is the episode order a Sonarr series type means: an anime
// show goes by running number, a daily show by air day, a standard one by
// season and episode. A Sonarr backup keeps the type as a number (0
// standard, 1 daily, 2 anime), its API as a word. An unknown type gives
// "", which takes this server's default.
func showOrder(seriesType string) string {
	switch strings.ToLower(strings.TrimSpace(seriesType)) {
	case "anime", "2":
		return library.OrderAbsolute
	case "daily", "1":
		return library.OrderDaily
	case "standard", "0":
		return library.OrderAired
	}
	return ""
}
