package safety

import (
	"testing"

	"jarvis/internal/config"
	"jarvis/internal/winx"
)

func TestMacRules(t *testing.T) {
	h := "/Users/alex"
	known := config.Known{Home: h, Documents: h + "/Documents", Downloads: h + "/Downloads", Desktop: h + "/Desktop", Music: h + "/Music", Pictures: h + "/Pictures", Videos: h + "/Movies"}
	g := NewGuard(Env{Sys: winx.MacDirs(h, "/var/folders/ab/T"), Known: known,
		AppDirs:     []AppDir{{Path: "/Applications/Blender.app", Name: "Blender"}, {Path: h, Name: "Bogus"}},
		CacheDirs:   []string{h + "/Library/Caches/Google/Chrome"},
		JarvisDirs:  []string{h + "/Library/Application Support/Jarvis"},
		CustomRules: []Rule{{Path: h + "/Movies/Keep.fcpbundle", Level: Critical, Note: "keep"}, {Path: h + "/Documents/Tax", Level: Critical, Note: "tax"}}}, func() bool { return true })
	g.SetResolveFunc(func(string) string { return "" })
	g.SetMetaFunc(func(string, bool) winx.FileMeta { return winx.FileMeta{} })
	for p, want := range map[string]Level{
		"/":                                Critical,
		"/System/Library/Fonts/a.ttf":      Critical,
		"/usr/bin/ls":                      Critical,
		"/private/etc/hosts":               Critical,
		"/Library":                         Critical,
		"/Library/Audio/Plug-Ins/x":        Program,
		"/usr/local/bin/tool":              Program,
		"/opt/homebrew/bin/go":             Program,
		"/Applications":                    Critical,
		"/Applications/Blender.app":        Program,
		"/Applications/Other.app/Contents": Program,
		h:                                  Critical,
		h + "/Documents":                   Critical,
		h + "/Documents/a.pdf":             Personal,
		h + "/Documents/Tax/2026.pdf":      Critical,
		h + "/Movies/film.mov":             Personal,
		h + "/Movies/Film.fcpbundle":       Personal,
		h + "/Movies/Film.fcpbundle/a.mov": Program,
		h + "/Pictures/Photos Library.photoslibrary/originals/1.heic":   Program,
		h + "/Library/Preferences/x.plist":                              Program,
		h + "/Library/Keychains/login.keychain-db":                      Critical,
		h + "/Library/Caches/Google/Chrome/Default/x":                   Personal,
		h + "/Library/Mobile Documents/com~apple~CloudDocs/Work/a.docx": Personal,
		h + "/Library/CloudStorage/Dropbox/a.docx":                      Personal,
		h + "/Library/Application Support/Jarvis/jarvis.db":             Program,
		h + "/.ssh/id_ed25519":                                          Program,
		h + "/Projects/a.txt":                                           Personal,
		"/var/folders/ab/T/x.tmp":                                       Personal,
		"/private/var/folders/ab/T/x.tmp":                               Personal,
		"/Volumes/USB":                                                  Critical,
		"/Volumes/USB/film.mov":                                         Unknown,
		"/Volumes/USB/.Trashes/501/old.mov":                             Critical,
		"/Users/other/Documents/a":                                      Unknown,
		h + "/Movies/Keep.fcpbundle/a.mov":                              Critical,
	} {
		if v := g.Classify(p); v.Level != want {
			t.Errorf("%s: got %d (%s), want %d", p, v.Level, v.Reason, want)
		}
	}
}
