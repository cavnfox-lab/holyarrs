package database

import (
	"context"
	"database/sql"
	"log"
)

// repairHomelabHistory undoes the migration numbers an earlier homelab
// build used before upstream took those numbers: there ask_four_k was 163
// and invite_media_account 164, and upstream now has other steps at both
// and these two at 167 and 169. Their rows go, and the invite columns go
// too, so the upstream steps from 163 on all run (ask_four_k skips anyone
// who has it). A database without those rows is left alone.
func repairHomelabHistory(w *writer) error {
	var n int
	if err := w.db.QueryRow("SELECT count(*) FROM schema_migrations WHERE version = 164 AND name = '0164_invite_media_account.sql'").Scan(&n); err != nil || n == 0 {
		return err
	}
	log.Printf("store: renumbering two migrations of an earlier homelab build")
	return w.doUncapped(context.Background(), func(tx *sql.Tx) error {
		for _, col := range []string{"media_libraries", "media_server_id"} {
			var has int
			if err := tx.QueryRow("SELECT count(*) FROM pragma_table_info('invites') WHERE name = ?", col).Scan(&has); err != nil {
				return err
			}
			if has > 0 {
				if _, err := tx.Exec("ALTER TABLE invites DROP COLUMN " + col); err != nil {
					return err
				}
			}
		}
		_, err := tx.Exec("DELETE FROM schema_migrations WHERE (version = 163 AND name = '0163_ask_four_k.sql') OR (version = 164 AND name = '0164_invite_media_account.sql')")
		return err
	})
}
