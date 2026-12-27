package winx

import (
	"strings"
	"testing"
	"time"
)

func TestMacToolOutput(t *testing.T) {
	ps := parsePS(`    1  12345   1:02.50 Sun Dec 27 08:00:01 2026     /sbin/launchd
  812 204800  61:00.00 Sun Dec  7 09:30:00 2026     /Applications/Google Chrome.app/Contents/MacOS/Google Chrome
  900    100 1-00:00:01 Sun Dec 27 09:30:00 2026     (zombie)
broken line
`)
	if len(ps) != 3 {
		t.Fatalf("got %d processes: %+v", len(ps), ps)
	}
	c := ps[1]
	if c.PID != 812 || c.Name != "Google Chrome" || c.Path != "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" || c.Memory != 204800*1024 || c.CPUTime != 3660*1e7 {
		t.Fatalf("chrome: %+v", c)
	}
	if ps[0].CPUTime != 625*1e6 || ps[2].CPUTime != 86401*1e7 || ps[2].Path != "" {
		t.Fatalf("times: %+v", ps)
	}
	if got := parseVMStat("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free:                               10.\nPages active:                            500.\nPages inactive:                           20.\nPages speculative:                         1.\nPages purgeable:                           2.\n"); got != 33*16384 {
		t.Fatalf("memory %d", got)
	}
	if got := parseBootTime("{ sec = 1798300000, usec = 5 } Sun Dec 27 08:00:00 2026"); got.Unix() != 1798300000 {
		t.Fatalf("boot %v", got)
	}
	if got := parseIdle(`    | |   "HIDIdleTime" = 4500000000`); got != 4500*time.Millisecond {
		t.Fatalf("idle %v", got)
	}
	if !parseDisplayAwake("Assertion status system-wide:\n   PreventUserIdleDisplaySleep    1\n") || parseDisplayAwake("   PreventUserIdleDisplaySleep    0\n") {
		t.Fatal("display")
	}
}

func TestPropertyLists(t *testing.T) {
	doc := `<plist><dict><key>CFBundleName</key> <string>Tom &amp; Co</string><key>Flag</key><true/><key>CFBundleShortVersionString</key>
	<string>2.1</string></dict></plist>`
	if plistValue(doc, "CFBundleName") != "Tom & Co" || plistValue(doc, "CFBundleShortVersionString") != "2.1" || plistValue(doc, "Flag") != "" || plistValue(doc, "None") != "" {
		t.Fatal("values")
	}
	p := loginPlist("app.x", []string{"/Applications/A & B.app/x", "--background"})
	if !strings.Contains(p, "<string>/Applications/A &amp; B.app/x</string>") || plistValue(p, "Label") != "app.x" {
		t.Fatal(p)
	}
}

func TestMacWords(t *testing.T) {
	if got := macWords.Replace("Items go to the Windows Recycle Bin on this PC. Windows Settings"); got != "Items go to the Trash on this Mac. System Settings" {
		t.Fatal(got)
	}
}

func TestOpenArgs(t *testing.T) {
	has := func(p string) bool { return strings.HasPrefix(p, "/files/") }
	for _, c := range []struct{ target, args, want string }{
		{"/a.txt", "", "/a.txt"},
		{"/Applications/X.app", `"/files/my film.mov" `, "-a|/Applications/X.app|/files/my film.mov"},
		{"/Applications/X.app", "/files/a", "-a|/Applications/X.app|/files/a"},
		{"/Applications/X.app", "--flag 1", "-a|/Applications/X.app|--args|--flag|1"},
	} {
		if got := strings.Join(OpenArgs(c.target, c.args, has), "|"); got != c.want {
			t.Errorf("%q: %s", c.args, got)
		}
	}
	if got := FilterExts([]Filter{{"Sheets", "*.csv;*.xlsx"}}); strings.Join(got, ",") != "csv,xlsx" {
		t.Error(got)
	}
	if FilterExts([]Filter{{"Sheets", "*.csv"}, {"All", "*.*"}}) != nil {
		t.Error("any file")
	}
}
