package safety

import (
	"testing"

	"jarvis/internal/config"
	"jarvis/internal/winx"
)

func testGuard(meta map[string]winx.FileMeta) *Guard {
	sys := winx.SystemDirs{
		SystemDrive: `C:`, SystemRoot: `C:\Windows`, ProgramFiles: `C:\Program Files`, ProgramFilesX86: `C:\Program Files (x86)`,
		ProgramData: `C:\ProgramData`, CommonFiles: `C:\Program Files\Common Files`, CommonFilesX86: `C:\Program Files (x86)\Common Files`,
		UserProfile: `C:\Users\Alex`, UsersRoot: `C:\Users`, AppData: `C:\Users\Alex\AppData\Roaming`,
		LocalAppData: `C:\Users\Alex\AppData\Local`, Temp: `C:\Users\Alex\AppData\Local\Temp`, PublicDir: `C:\Users\Public`,
	}
	known := config.Known{Home: `C:\Users\Alex`, Documents: `C:\Users\Alex\Documents`, Downloads: `C:\Users\Alex\Downloads`,
		Desktop: `C:\Users\Alex\Desktop`, Music: `C:\Users\Alex\Music`, Pictures: `C:\Users\Alex\Pictures`, Videos: `C:\Users\Alex\Videos`}
	env := Env{Sys: sys, Known: known,
		AppDirs: []AppDir{
			{Path: `C:\Program Files\Adobe\Adobe After Effects 2025`, Name: "Adobe After Effects 2025"},
			{Path: `C:\Users\Alex\AppData\Local\Programs\Microsoft VS Code`, Name: "Visual Studio Code"},
			{Path: `C:\Users\Alex`, Name: "Bogus app with profile as install dir"},
			{Path: `D:\`, Name: "Bogus root"},
		},
		CacheDirs:     []string{`C:\Users\Alex\AppData\Roaming\Adobe\Common\Media Cache Files`},
		PersonalRoots: []string{`D:\Projects`},
		CustomRules:   []Rule{{Path: `C:\Users\Alex\Documents\Tax`, Level: Critical, Note: "Never touch tax records"}},
		Exclusions:    []string{`C:\Users\Alex\Documents\Private`},
	}
	g := NewGuard(env, func() bool { return true })
	g.SetResolveFunc(func(string) string { return "" })
	g.SetMetaFunc(func(p string, _ bool) winx.FileMeta {
		if m, ok := meta[p]; ok {
			return m
		}
		return winx.FileMeta{}
	})
	return g
}

func TestClassifyLevels(t *testing.T) {
	g := testGuard(map[string]winx.FileMeta{
		`C:\Users\Alex\Downloads\installer-owned.dll`: {Exists: true, OwnedByTrustedInstall: true},
		`C:\Users\Alex\Documents\desktop.ini`:         {Exists: true, System: true, Hidden: true},
		`C:\Users\Alex\Desktop\LinkToSomewhere`:       {Exists: true, Reparse: true},
	})
	cases := []struct {
		path string
		want Level
	}{
		{`C:\Windows\System32\kernel32.dll`, Critical},
		{`c:\windows\winsxs\amd64_x`, Critical},
		{`C:\WINDOWS\System32\..\explorer.exe`, Critical},
		{`C:\Users\Alex\Downloads\..\..\..\Windows\System32\drivers\etc\hosts`, Critical},
		{`\\?\C:\Windows\Boot\EFI\bootmgfw.efi`, Critical},
		{`C:\pagefile.sys`, Critical},
		{`C:\`, Critical},
		{`D:\`, Critical},
		{`C:\Boot\BCD`, Critical},
		{`C:\Recovery\WindowsRE\winre.wim`, Critical},
		{`D:\System Volume Information\x`, Critical},
		{`E:\$Recycle.Bin\S-1-5-21\file`, Critical},
		{`C:\Users\Alex\Downloads`, Critical}, // the known folder itself
		{`C:\Program Files`, Critical},        // the folder itself
		{`C:\Users\Alex\AppData\Local\Microsoft\Windows\UsrClass.dat`, Critical},
		{`C:\Users\Alex\Downloads\installer-owned.dll`, Critical}, // TrustedInstaller owner
		{`C:\Users\Alex\Documents\Tax\2025.pdf`, Critical},        // custom rule
		{`C:\Users\Alex\Documents\file.txt:secret`, Critical},     // alternate data stream
		{`C:\Program Files\Adobe\Adobe After Effects 2025\Support Files\AfterFX.exe`, Program},
		{`C:\Program Files (x86)\Steam\steam.exe`, Program},
		{`C:\ProgramData\Blackmagic Design\DaVinci Resolve\Support\LUT\x.cube`, Program},
		{`C:\Users\Alex\AppData\Roaming\Adobe\After Effects\24.0\prefs.txt`, Program},
		{`C:\Users\Alex\AppData\Local\Programs\Microsoft VS Code\Code.exe`, Program},
		{`D:\Program Files\Something\app.exe`, Program},
		{`D:\SteamLibrary\steamapps\common\Game\game.exe`, Program},
		{`C:\Users\Alex\Downloads\video.mp4`, Personal},
		{`C:\Users\Alex\Documents\Projects\edit.prproj`, Personal},
		{`C:\Users\Alex\Videos\Raw\clip.mov`, Personal},
		{`C:\Users\Alex\AppData\Local\Temp\tmp123.tmp`, Personal},
		{`C:\Users\Alex\AppData\Roaming\Adobe\Common\Media Cache Files\a.cfa`, Personal},
		{`C:\Users\Alex\SomeFolder\notes.txt`, Personal},
		{`D:\Projects\Client\cut.mp4`, Personal},
		{`D:\Random\thing.bin`, Unknown},
		{`\\nas\share\movie.mkv`, Unknown},
		{`C:\Users\Alex\Documents\desktop.ini`, Unknown},   // system attribute
		{`C:\Users\Alex\Desktop\LinkToSomewhere`, Unknown}, // junction
	}
	for _, c := range cases {
		v := g.Classify(c.path)
		if v.Level != c.want {
			t.Errorf("Classify(%q) = L%d (%s), want L%d", c.path, v.Level, v.Reason, c.want)
		}
	}
}

func TestAppAssociation(t *testing.T) {
	g := testGuard(nil)
	v := g.Classify(`C:\Program Files\Adobe\Adobe After Effects 2025\Support Files\Plug-ins\x.aex`)
	if v.App != "Adobe After Effects 2025" {
		t.Errorf("app = %q", v.App)
	}
	v = g.Classify(`C:\Program Files\VideoLAN\VLC\vlc.exe`)
	if v.App != "Videolan" {
		t.Errorf("guessed app = %q", v.App)
	}
}

func TestCheckPolicy(t *testing.T) {
	g := testGuard(nil)
	sys := `C:\Windows\System32\drivers\etc\hosts`
	for _, m := range []Mode{{}, {AckLevel2: true, AckLevel4: true}, {Feature: "cleanup", AckLevel2: true, AckLevel4: true}} {
		if d := g.Check(ActRecycle, sys, m); d.Allowed {
			t.Fatalf("Level 1 must never be allowed: %+v", d)
		}
	}
	prog := `C:\Program Files\Adobe\Adobe After Effects 2025\x.dll`
	if d := g.Check(ActRecycle, prog, Mode{Feature: "cleanup"}); d.Allowed || d.Needs != "level2" {
		t.Fatalf("Level 2 without ack should need level2: %+v", d)
	}
	if d := g.Check(ActRecycle, prog, Mode{Feature: "cleanup", AckLevel2: true}); !d.Allowed {
		t.Fatalf("Level 2 with ack should be allowed in cleanup: %+v", d)
	}
	if d := g.Check(ActMove, prog, Mode{Feature: "organizer", AckLevel2: true}); d.Allowed {
		t.Fatalf("organizer must never move program files")
	}
	if d := g.Check(ActRecycle, prog, Mode{Feature: "cleanup", Automatic: true, AckLevel2: true}); d.Allowed {
		t.Fatalf("automatic ops must never touch Level 2")
	}
	pers := `C:\Users\Alex\Downloads\a.zip`
	if d := g.Check(ActMove, pers, Mode{Feature: "organizer", Automatic: true}); !d.Allowed {
		t.Fatalf("automatic organize of personal files should be allowed: %+v", d)
	}
	unk := `D:\Random\x.bin`
	if d := g.Check(ActMove, unk, Mode{Feature: "organizer"}); d.Allowed || d.Needs != "level4" {
		t.Fatalf("Level 4 needs explicit approval: %+v", d)
	}
	if d := g.Check(ActMove, unk, Mode{Feature: "organizer", Automatic: true, AckLevel4: true}); d.Allowed {
		t.Fatalf("Level 4 never automatic")
	}
	if d := g.Check(ActMove, `C:\Users\Alex\Documents\Private\diary.txt`, Mode{AckLevel2: true, AckLevel4: true}); d.Allowed {
		t.Fatalf("excluded paths must be blocked")
	}
	if d := g.Check(ActWriteInto, `C:\Program Files\NewFolder`, Mode{Feature: "transfer"}); d.Allowed {
		t.Fatalf("transfers must not write into program folders")
	}
}

func TestScanInto(t *testing.T) {
	g := testGuard(map[string]winx.FileMeta{`C:\Users\Alex\Documents\Junction`: {Exists: true, Reparse: true}})
	if ok, _ := g.CanScanInto(`C:\Windows`); ok {
		t.Error("must not scan C:\\Windows")
	}
	if ok, _ := g.CanScanInto(`C:\Users\Alex\Documents\Junction`); ok {
		t.Error("must not follow junctions")
	}
	if ok, _ := g.CanScanInto(`C:\Users\Alex\Documents\Private`); ok {
		t.Error("must not scan exclusions")
	}
	if ok, _ := g.CanScanInto(`C:\Program Files\Adobe`); !ok {
		t.Error("read-only scans of program folders are allowed (plugin manager)")
	}
}

func TestNorm(t *testing.T) {
	cases := map[string]string{
		`C:\Windows\`:               "c:/windows",
		`c:`:                        "c:/",
		`\\?\C:\Users\X`:            "c:/users/x",
		`\\?\UNC\server\share\f`:    "//server/share/f",
		`C:\a\.\b\..\c`:             "c:/a/c",
		`\\server\share\..\..\..\x`: "//x",
	}
	for in, want := range cases {
		if got := Norm(in); got != want {
			t.Errorf("Norm(%q)=%q want %q", in, got, want)
		}
	}
}
