package database

import (
	"context"
	"database/sql"
	"testing"
)

// A database the earlier homelab build left at 164 (ask_four_k at 163,
// invite_media_account at 164) takes every upstream step from 163 on.
func TestHomelabHistoryRepaired(t *testing.T) {
	dir := t.TempDir()
	old, err := Open(dir, Options{MainMigrations: upTo(t, 162)})
	if err != nil {
		t.Fatal(err)
	}
	err = old.Write(context.Background(), func(tx *sql.Tx) error {
		for _, q := range []string{
			"ALTER TABLE invites ADD COLUMN media_server_id INTEGER NOT NULL DEFAULT 0",
			"ALTER TABLE invites ADD COLUMN media_libraries TEXT",
			"INSERT INTO schema_migrations(version, name, applied_at) VALUES (163, '0163_ask_four_k.sql', 't'), (164, '0164_invite_media_account.sql', 't')",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = old.Close()
	s, err := Open(dir, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var cols, owned, max, sub int
	db := s.Read()
	_ = db.QueryRow("SELECT count(*) FROM pragma_table_info('invites') WHERE name IN ('media_server_id', 'media_libraries')").Scan(&cols)
	_ = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name = 'media_server_owned'").Scan(&owned)
	_ = db.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&max)
	_ = db.QueryRow("SELECT count(*) FROM schema_migrations WHERE version = 163 AND name = '0163_subtitle_transcribed.sql'").Scan(&sub)
	if cols != 2 || owned != 1 || max < 169 || sub != 1 {
		t.Fatalf("invite columns %d, owned table %d, version %d, 163 subtitle_transcribed %d", cols, owned, max, sub)
	}
}
