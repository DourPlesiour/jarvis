package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"jarvis/internal/config"
	"jarvis/internal/store"
)

// runUpdateCheck is run by the updater with the newly installed Jarvis.exe.
// Opening the database applies any new migrations (store.Open saves a copy of
// the database first); then the integrity is checked. The result is printed
// as JSON. Exit code 0 means the new version is ready to use.
func runUpdateCheck(dataDir string) int {
	type result struct {
		App            string `json:"app"`
		Version        string `json:"version"`
		Schema         int    `json:"schema"`
		ExpectedSchema int    `json:"expectedSchema"`
		Integrity      string `json:"integrity"`
		DataDir        string `json:"dataDir"`
		PreUpgrade     string `json:"preUpgradeBackup"`
		OK             bool   `json:"ok"`
		Error          string `json:"error"`
	}
	start := time.Now().Add(-2 * time.Second)
	paths := config.ResolvePaths(dataDir)
	r := result{App: config.AppName, Version: config.Version, ExpectedSchema: store.LatestSchema(), DataDir: paths.DataDir}
	out := func(code int) int {
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return code
	}
	if err := paths.EnsureDirs(); err != nil {
		r.Error = err.Error()
		return out(2)
	}
	db, err := store.Open(paths.DBPath)
	if err != nil {
		r.Error = err.Error()
		return out(2)
	}
	defer db.Close()
	r.Schema = db.SchemaVersion()
	if r.Schema > r.ExpectedSchema {
		r.Error = fmt.Sprintf("the data was written by a newer Jarvis (schema %d, this version understands %d)", r.Schema, r.ExpectedSchema)
		return out(2)
	}
	res, err := db.IntegrityCheck()
	if err != nil {
		r.Error = err.Error()
		return out(2)
	}
	r.Integrity = res
	if m, _ := filepath.Glob(filepath.Join(paths.DataDir, store.PreMigrationBackups, "pre-upgrade-*.db")); len(m) > 0 {
		sort.Strings(m)
		if fi, err := os.Stat(m[len(m)-1]); err == nil && fi.ModTime().After(start) {
			r.PreUpgrade = m[len(m)-1]
		}
	}
	if res != "ok" {
		r.Error = "integrity check: " + res
		return out(2)
	}
	r.OK = true
	return out(0)
}
