package app

import (
	"log"

	"github.com/egoist/mygo"

	"netease-music-mygo/internal/diag"
	"netease-music-mygo/internal/store"
)

func migrateRecords() {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Printf("migration: %v", err)
		return
	}
	report := store.Migrate(dir, store.Dir(dir))
	store.Use(dir, report)
	ok := 0
	for name, file := range report.Files {
		if file.Reason != "" {
			log.Printf("migration: %s: %s", name, file.Reason)
		} else if file.Migrated {
			ok++
		}
	}
	log.Printf("migration: %d/%d files verified, error: %v", ok, len(report.Files), report.Err)
	diag.Note("migration: %d/%d files verified, error: %t", ok, len(report.Files), report.Err != nil)
}
