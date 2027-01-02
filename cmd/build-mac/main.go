// Command build-mac makes the Mac version of Jarvis on any computer: it builds
// the program for Apple and Intel chips, joins both into one app and zips it.
//
//	go run ./cmd/build-mac -version 6.0.0 -out build/out/Jarvis-6.0.0-Mac.zip
//
// The app is signed "ad hoc" (no Apple developer account), so macOS asks once
// before it opens a downloaded copy.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const bundleID = "app.jarvis.pccontrol"

func main() {
	version := flag.String("version", "", "version, for example 6.0.0")
	out := flag.String("out", "", "zip file to write")
	flag.Parse()
	if *version == "" || *out == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := build(*version, *out); err != nil {
		fmt.Fprintln(os.Stderr, "build-mac:", err)
		os.Exit(1)
	}
}

func build(version, out string) error {
	tmp, err := os.MkdirTemp("", "jarvis-mac-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	plist := infoPlist(version)
	icon, err := icns("assets")
	if err != nil {
		return err
	}
	res := map[string][]byte{"Resources/Jarvis.icns": icon}
	seal := codeResources(res)
	var parts [][]byte
	for _, arch := range []string{"amd64", "arm64"} {
		bin := filepath.Join(tmp, arch)
		cmd := exec.Command("go", "build", "-mod=vendor", "-trimpath", "-ldflags", "-s -w -X jarvis/internal/config.Version="+version, "-o", bin, "./cmd/jarvis")
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH="+arch, "CGO_ENABLED=0")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", arch, err)
		}
		b, err := os.ReadFile(bin)
		if err != nil {
			return err
		}
		if b, err = sign(b, bundleID, plist, seal); err != nil {
			return fmt.Errorf("sign %s: %w", arch, err)
		}
		if err := verify(b, plist, seal); err != nil {
			return fmt.Errorf("check %s: %w", arch, err)
		}
		parts = append(parts, b)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	now := time.Now()
	add := func(name string, mode os.FileMode, data []byte) {
		if err != nil {
			return
		}
		h := &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now}
		h.SetMode(mode)
		w, e := z.CreateHeader(h)
		if e == nil {
			_, e = w.Write(data)
		}
		err = e
	}
	app := "Jarvis.app/Contents/"
	for _, d := range []string{"Jarvis.app/", app, app + "MacOS/", app + "Resources/", app + "_CodeSignature/"} {
		add(d, 0o755|os.ModeDir, nil)
	}
	add(app+"Info.plist", 0o644, plist)
	add(app+"PkgInfo", 0o644, []byte("APPL????"))
	add(app+"MacOS/Jarvis", 0o755, universal(parts))
	for name, data := range res {
		add(app+name, 0o644, data)
	}
	add(app+"_CodeSignature/CodeResources", 0o644, seal)
	add("How to open Jarvis.txt", 0o644, []byte(strings.TrimLeft(readme, "\n")))
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	fmt.Println("wrote", out)
	return nil
}

// universal joins the builds for both kinds of chip into one program.
func universal(parts [][]byte) []byte {
	const align = 14 // 16 KB, the page size of Apple chips
	type arch struct{ cpu, sub, off, size, align uint32 }
	var out bytes.Buffer
	binary.Write(&out, binary.BigEndian, []uint32{0xcafebabe, uint32(len(parts))})
	off := uint32(1 << align)
	for _, p := range parts {
		binary.Write(&out, binary.BigEndian, arch{binary.LittleEndian.Uint32(p[4:]), binary.LittleEndian.Uint32(p[8:]), off, uint32(len(p)), align})
		off = (off + uint32(len(p)) + 1<<align - 1) &^ (1<<align - 1)
	}
	for _, p := range parts {
		out.Write(make([]byte, (1<<align-out.Len()%(1<<align))%(1<<align)))
		out.Write(p)
	}
	return out.Bytes()
}

// icns packs the PNG icons into a Mac icon file.
func icns(dir string) ([]byte, error) {
	var body bytes.Buffer
	for _, i := range []struct{ kind, file string }{{"ic11", "jarvis-32.png"}, {"ic12", "jarvis-64.png"}, {"ic08", "jarvis-256.png"}, {"ic09", "jarvis-512.png"}} {
		png, err := os.ReadFile(filepath.Join(dir, i.file))
		if err != nil {
			return nil, err
		}
		body.WriteString(i.kind)
		binary.Write(&body, binary.BigEndian, uint32(len(png)+8))
		body.Write(png)
	}
	out := binary.BigEndian.AppendUint32([]byte("icns"), uint32(body.Len()+8))
	return append(out, body.Bytes()...), nil
}

func infoPlist(version string) []byte {
	kv := [][2]string{
		{"CFBundleName", "Jarvis"}, {"CFBundleDisplayName", "Jarvis"}, {"CFBundleIdentifier", bundleID}, {"CFBundleExecutable", "Jarvis"},
		{"CFBundleIconFile", "Jarvis"}, {"CFBundlePackageType", "APPL"}, {"CFBundleInfoDictionaryVersion", "6.0"},
		{"CFBundleShortVersionString", version}, {"CFBundleVersion", version}, {"LSMinimumSystemVersion", "12.0"},
		{"LSApplicationCategoryType", "public.app-category.productivity"},
		{"NSAppleEventsUsageDescription", "Jarvis asks Finder to move files to the Trash."},
		{"NSLocalNetworkUsageDescription", "Jarvis sends files between this Mac and your phone on your own Wi-Fi."},
		{"NSDocumentsFolderUsageDescription", "Jarvis organises the folders you choose."},
		{"NSDownloadsFolderUsageDescription", "Jarvis organises the folders you choose."},
		{"NSDesktopFolderUsageDescription", "Jarvis organises the folders you choose."},
		{"NSRemovableVolumesUsageDescription", "Jarvis shows what uses space on your drives."},
	}
	var b strings.Builder
	b.WriteString(plistHead + "<dict>\n")
	for _, e := range kv {
		b.WriteString("\t<key>" + e[0] + "</key>\n\t<string>" + e[1] + "</string>\n")
	}
	b.WriteString("\t<key>LSUIElement</key>\n\t<true/>\n\t<key>NSHighResolutionCapable</key>\n\t<true/>\n</dict>\n</plist>\n")
	return []byte(b.String())
}

const plistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
`

const readme = `
Jarvis for Mac
==============

1. Drag Jarvis into your Applications folder.
2. Open it. The first time, macOS says it can't check the app, because it
   isn't registered with Apple. Click Done, then go to
   System Settings > Privacy & Security, scroll down and click Open Anyway.
   You only do this once.

Jarvis opens in its own window if you have Chrome, Edge or Brave, and in Safari
otherwise. It keeps working in the background; open it again to bring the
window back. To stop it: Settings > Quit Jarvis.

To update, quit Jarvis and replace the app with the new one. Your data stays
where it is: Library/Application Support/Jarvis in your home folder.

Works with macOS 12 or newer, on Apple and Intel chips.
`
