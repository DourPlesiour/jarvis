package plugins

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jarvis/internal/testutil"
	"jarvis/internal/winx"
)

func mk(t *testing.T, p string) {
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte("bin-"+filepath.Base(p)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanClassifiesAndFindsDuplicates(t *testing.T) {
	e := testutil.New(t)
	pf := e.Programs
	cf := filepath.Join(pf, "Common Files")
	sys := winx.SystemDirs{ProgramFiles: pf, CommonFiles: cf, ProgramData: filepath.Join(e.Root, "ProgramData"), AppData: filepath.Join(e.Home, "AppData", "Roaming")}
	media := filepath.Join(pf, "Adobe", "Common", "Plug-ins", "7.0", "MediaCore")
	ae := filepath.Join(pf, "Adobe", "Adobe After Effects 2025", "Support Files")
	mk(t, filepath.Join(media, "RedGiant", "Magic Bullet Looks.aex"))
	mk(t, filepath.Join(media, "RedGiant", "MBL_support.dll"))
	mk(t, filepath.Join(ae, "Plug-ins", "Third Party", "Magic Bullet Looks.aex")) // duplicate install
	mk(t, filepath.Join(ae, "Scripts", "ScriptUI Panels", "Duik.jsxbin"))
	mk(t, filepath.Join(cf, "OFX", "Plugins", "Sapphire.ofx.bundle", "Contents", "Win64", "Sapphire.ofx"))
	os.WriteFile(filepath.Join(cf, "OFX", "Plugins", "Sapphire.ofx.bundle", "Contents", "Info.plist"),
		[]byte("<plist><dict><key>CFBundleShortVersionString</key><string>2025.0</string></dict></plist>"), 0o644)
	cep := filepath.Join(cf, "Adobe", "CEP", "extensions", "com.vendor.panel")
	os.MkdirAll(filepath.Join(cep, "CSXS"), 0o755)
	os.WriteFile(filepath.Join(cep, "CSXS", "manifest.xml"), []byte(`<ExtensionManifest ExtensionBundleId="com.vendor.panel" ExtensionBundleName="Motion Bro" ExtensionBundleVersion="4.1.0"><ExecutionEnvironment><HostList><Host Name="AEFT" Version="[18.0,99.9]"/><Host Name="PPRO" Version="[18.0,99.9]"/></HostList></ExecutionEnvironment></ExtensionManifest>`), 0o644)
	mk(t, filepath.Join(sys.ProgramData, "Blackmagic Design", "DaVinci Resolve", "Support", "LUT", "Film", "Kodak.cube"))
	mk(t, filepath.Join(cf, "VST3", "FabFilter Pro-Q 3.vst3"))

	m := New(e.DB, sys, e.Documents)
	m.VersionOf = func(p string) winx.VersionInfo {
		if strings.HasSuffix(p, ".aex") {
			return winx.VersionInfo{FileVersion: "5.0.1.0", CompanyName: "Maxon"}
		}
		return winx.VersionInfo{}
	}
	if err := m.AddLocation(filepath.Join(e.Root, "nope"), ""); err == nil {
		t.Fatal("missing custom location must be rejected")
	}
	scan, err := m.RunScan(context.Background(), true, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, items, _ := m.Latest()
	byName := map[string][]Plugin{}
	for _, it := range items {
		byName[it.Name] = append(byName[it.Name], it)
	}
	if len(byName["Magic Bullet Looks"]) != 2 || byName["Magic Bullet Looks"][0].Status != "duplicate" || scan.Duplicates != 2 {
		t.Fatalf("duplicates not detected: %+v", byName["Magic Bullet Looks"])
	}
	if mb := byName["Magic Bullet Looks"][0]; mb.Kind != "plugin" || mb.Version != "5.0.1.0" || mb.Vendor != "Maxon" {
		t.Fatalf("aex wrong: %+v", mb)
	}
	if d := byName["Duik"]; len(d) != 1 || d[0].Kind != "script" {
		t.Fatalf("script wrong: %+v", d)
	}
	if s := byName["Sapphire"]; len(s) != 1 || s[0].Kind != "plugin" || s[0].Version != "2025.0" || !strings.Contains(s[0].Format, "OpenFX") {
		t.Fatalf("ofx wrong: %+v (%v)", s, byName)
	}
	if x := byName["Motion Bro"]; len(x) != 1 || x[0].Kind != "extension" || x[0].Version != "4.1.0" || x[0].Host != "After Effects, Premiere Pro" {
		t.Fatalf("cep wrong: %+v", x)
	}
	if l := byName["Kodak"]; len(l) != 1 || l[0].Kind != "lut" {
		t.Fatalf("lut wrong: %+v", l)
	}
	if v := byName["FabFilter Pro-Q 3"]; len(v) != 1 || v[0].Kind != "plugin" {
		t.Fatalf("vst3 wrong: %+v", v)
	}
	if d := byName["MBL_support"]; len(d) != 1 || d[0].Kind != "dependency" {
		t.Fatalf("dependency wrong: %+v", d)
	}
	out := filepath.Join(e.Root, "plugins.csv")
	if err := ExportCSV(out, items); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if !strings.Contains(string(b), "Magic Bullet Looks") || !strings.HasPrefix(string(b), "\xef\xbb\xbfName") {
		t.Fatal("csv export wrong")
	}
	// discovery finds a plug-in folder outside known locations
	mk(t, filepath.Join(pf, "Boris FX", "Continuum", "Plugins", "BCC.aex"))
	sug, _ := m.Discover(context.Background(), nil)
	found := false
	for _, s := range sug {
		if strings.HasSuffix(s.Path, filepath.Join("Continuum", "Plugins")) {
			found = true
		}
	}
	if !found {
		t.Fatalf("discover missed custom folder: %+v", sug)
	}
}
