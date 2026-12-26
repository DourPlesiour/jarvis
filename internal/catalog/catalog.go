// Package catalog maps file extensions to categories (Images, Videos,
// Creative Projects, …) and holds helpers shared by the organizer, cleanup
// and storage analyzer.
package catalog

import (
	"path/filepath"
	"strings"
)

var lookup = func() map[string]string {
	m := map[string]string{}
	for cat, exts := range extensionsByCategory {
		for _, e := range exts {
			m[e] = cat
		}
	}
	return m
}()

// Category returns the category for a file name based on its final extension.
func Category(name string) string {
	ext := Ext(name)
	if ext == "" {
		return "Unknown"
	}
	if c, ok := lookup[ext]; ok {
		return c
	}
	return "Unknown"
}

// Ext returns the lower-case extension without the dot ("" if none).
func Ext(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	i := strings.LastIndexByte(base, '.')
	if i <= 0 || i == len(base)-1 {
		return ""
	}
	return strings.ToLower(base[i+1:])
}

// Count returns how many extensions are recognised.
func Count() int { return len(lookup) }

// Extensions returns the extensions in a category.
func Extensions(category string) []string { return extensionsByCategory[category] }

// IsInstaller reports whether a file looks like a software installer or disk image.
func IsInstaller(name string) bool {
	switch Ext(name) {
	case "exe", "msi", "msix", "msixbundle", "appx", "appxbundle", "iso", "dmg", "appinstaller":
		return true
	}
	return false
}

// IsArchive reports whether a file is a compressed archive.
func IsArchive(name string) bool { return Category(name) == "Archives" }

// ProtectedNames are files the organizer and renamer never touch even in
// personal folders because Windows or Explorer manage them.
var ProtectedNames = map[string]bool{
	"desktop.ini": true, "thumbs.db": true, "ehthumbs.db": true, "iconcache.db": true, "ntuser.dat": true,
	"ntuser.dat.log": true, "ntuser.ini": true, "pagefile.sys": true, "hiberfil.sys": true, "swapfile.sys": true,
	"bootmgr": true, "autorun.inf": true, ".ds_store": true, "folder.jpg": false,
}

// IsProtectedName reports whether a base name is Windows-managed.
func IsProtectedName(name string) bool {
	return ProtectedNames[strings.ToLower(filepath.Base(name))]
}
