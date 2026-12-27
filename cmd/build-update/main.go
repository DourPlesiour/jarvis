// Command build-update creates the update package that the setup program embeds.
//
//	go run ./cmd/build-update -exe build/out/Jarvis.exe -version 1.1.0
//
// It writes cmd/jarvis-setup/payload/update.zip; then build the setup program with
// GOOS=windows go build -o build/out/Jarvis-Setup-<version>.exe ./cmd/jarvis-setup
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"jarvis/internal/store"
	"jarvis/internal/updater"
)

func main() {
	exe := flag.String("exe", "build/out/Jarvis.exe", "the new Jarvis.exe")
	version := flag.String("version", "", "version of the new Jarvis.exe (required)")
	minFrom := flag.String("min-from", "1.0.0", "oldest installed version this update can upgrade")
	out := flag.String("out", "cmd/jarvis-setup/payload/update.zip", "output package")
	flag.Parse()
	if *version == "" {
		fmt.Fprintln(os.Stderr, "-version is required")
		os.Exit(1)
	}
	files := []updater.PackFile{
		{Name: "Jarvis.exe", Path: *exe, Exec: true},
		{Name: "docs/USER_GUIDE.md", Path: "docs/USER_GUIDE.md"},
		{Name: "docs/KNOWN_LIMITATIONS.md", Path: "docs/KNOWN_LIMITATIONS.md"},
		{Name: "docs/FINANCE.md", Path: "docs/FINANCE.md"},
		{Name: "docs/UPDATING.md", Path: "docs/UPDATING.md"},
		{Name: "THIRD_PARTY_NOTICES.md", Path: "THIRD_PARTY_NOTICES.md"},
		{Name: "LICENSE", Path: "LICENSE"},
	}
	for _, f := range files {
		if _, err := os.Stat(f.Path); err != nil {
			fmt.Fprintln(os.Stderr, "missing:", f.Path)
			os.Exit(1)
		}
	}
	m := updater.Manifest{App: "Jarvis", Version: *version, MinFromVersion: *minFrom, Schema: store.LatestSchema(),
		AppID: "{6F1C2B7A-3E44-4C59-9C1B-7D2A9E1F4A10}",
		Notes: []string{"New look with smooth movement, in light and dark", "Share entries between Personal and Business", "Library, eye breaks, work timer and optional pro finance tools"}}
	b, err := updater.BuildPackage(m, files)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.MkdirAll(filepath.Dir(*out), 0o755)
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("update package %s: Jarvis %s, schema %d, %d files, %.1f MB\n", *out, *version, m.Schema, len(files), float64(len(b))/1e6)
}
