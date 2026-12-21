package sources

import (
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
)

// saveSearchSettings writes the search settings and the two schedules they
// drive in one transaction.
func saveSearchSettings(tx *sql.Tx, in SearchSettings, by domain.Actor, now time.Time) error {
	feedOn, feedEvery := in.FeedCheckMinutes > 0, in.FeedCheckMinutes*60
	if !feedOn {
		feedEvery = 15 * 60 // off keeps the default interval for when it is turned on again
	}
	if err := jobs.SetScheduleEveryTx(tx, jobs.KindFeedCheck, feedEvery, feedOn, by, now); err != nil {
		return err
	}
	if err := jobs.SetScheduleEnabledTx(tx, jobs.KindSearchMissing, in.MissingSearchCount > 0, by, now); err != nil {
		return err
	}
	for k, v := range map[string]string{SettingMissingCount: strconv.Itoa(max(in.MissingSearchCount, 0)),
		SettingMissingBetter: strconv.FormatBool(in.MissingSearchBetter), "try_next_downloader": strconv.FormatBool(in.TryNextDownloader),
		SettingMissingShows: strconv.FormatBool(in.MissingSearchShows), SettingPackUpgrade: in.SeasonPackUpgrade,
		SettingPackPrefer: in.SeasonPackPrefer, SettingMultiSeason: strconv.FormatBool(in.MultiSeasonPacks),
		SettingMissingMusic: strconv.FormatBool(in.MissingSearchMusic), SettingDiscography: strconv.FormatBool(in.MusicDiscographyPacks),
		SettingTrackTolerance: strconv.Itoa(in.AlbumTrackTolerance), SettingExtraFiles: strconv.Itoa(in.AlbumExtraFiles),
		SettingArtistSearchCap: strconv.Itoa(in.ArtistSearchCap),
		SettingRefuseEarly:     strconv.FormatBool(in.RefuseEarlyReleases), SettingEarlyGrace: strconv.Itoa(in.EarlyReleaseGraceHours),
		SettingRefuseTiny: strconv.FormatBool(in.RefuseTinyReleases), "import_min_video_mb": strconv.Itoa(in.ImportMinVideoMB),
		"import_min_track_kb": strconv.Itoa(in.ImportMinTrackKB), SettingImportFloors: strconv.FormatBool(in.ImportSizeFloors),
		SettingHoldUnknown: strconv.FormatBool(in.HoldUnknownReleases), SettingTurnDownAudio: strconv.FormatBool(in.TurnDownWrongAudio),
		SettingNameShowsAudio: strconv.FormatBool(in.NameShowsAudio),
		SettingEpisodeMinutes: strconv.Itoa(in.EpisodeDefaultMinutes), SettingMinimumAge: strconv.Itoa(in.MinimumAgeMinutes),
		SettingRetention: strconv.Itoa(in.RetentionDays), SettingMaximumSize: strconv.Itoa(in.MaximumSizeMB),
		SettingUpgradeFloorMB: strconv.Itoa(in.UpgradeSearchMinFreeMB), SettingRetryDays: strconv.Itoa(in.MissingSearchRetryDays),
		SettingTrustedSources: trustedList(in.TrustedSources)} {
		if k == SettingMissingCount && in.MissingSearchCount == 0 {
			continue // off keeps the last count for when it is turned on again
		}
		if err := database.PutSetting(tx, searchSettingsGroup, k, v, by, now); err != nil {
			return err
		}
	}
	return nil
}

// trustedList writes Source ids as one setting: sorted, no repeats, no id below 1.
func trustedList(ids []int64) string {
	ids = slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return id <= 0 })
	slices.Sort(ids)
	parts := []string{}
	for _, id := range slices.Compact(ids) {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}
