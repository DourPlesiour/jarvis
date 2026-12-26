package inventory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/testutil"
	"jarvis/internal/winx"
)

func TestScanDiffsAndEvidence(t *testing.T) {
	e := testutil.New(t)
	resolveDir := filepath.Join(e.Programs, "Blackmagic Design", "DaVinci Resolve")
	os.MkdirAll(resolveDir, 0o755)
	os.WriteFile(filepath.Join(resolveDir, "Resolve.exe"), []byte("x"), 0o644)
	entries := []winx.UninstallEntry{
		{Key: "HKLM\\AE", Name: "Adobe After Effects 2025", Version: "25.0", Publisher: "Adobe Inc."},
		{Key: "HKLM\\Resolve", Name: "DaVinci Resolve", Version: "19.0", Publisher: "Blackmagic Design", InstallLocation: resolveDir},
	}
	storeErr := error(nil)
	inv := &Inventory{DB: e.DB, Entries: func() []winx.UninstallEntry { return entries },
		StoreApps: func() ([]winx.UninstallEntry, error) {
			if storeErr != nil {
				return nil, storeErr
			}
			return []winx.UninstallEntry{{Key: "Store\\Calc", Name: "Windows Calculator", Source: "Microsoft Store"}}, nil
		},
		MSIEvents: func(int) ([]winx.InstallerEvent, error) {
			return []winx.InstallerEvent{{RecordID: "77", EventID: 1034, Time: time.Now().Add(-48 * time.Hour), Product: "Old Codec Pack", Version: "1.2", Removal: true}}, nil
		}}
	r, err := inv.Scan(context.Background(), true)
	if err != nil || !r.Baseline || r.Total != 3 || r.Added != 0 || r.InstallerEvents != 1 {
		t.Fatalf("baseline scan: %v %+v", err, r)
	}
	// second scan: Resolve removed, AE updated, new app installed; Store read fails
	entries = []winx.UninstallEntry{
		{Key: "HKLM\\AE", Name: "Adobe After Effects 2025", Version: "25.1", Publisher: "Adobe Inc."},
		{Key: "HKLM\\Topaz", Name: "Topaz Video AI", Version: "6.0", InstallDate: "2026-11-14"},
	}
	storeErr = errors.New("powershell blocked")
	r, err = inv.Scan(context.Background(), true)
	if err != nil || r.Added != 1 || r.Removed != 1 || r.Changed != 1 || r.InstallerEvents != 0 {
		t.Fatalf("diff scan: %v %+v", err, r)
	}
	evs, _ := inv.Events(50)
	var gotUninstall, gotMSI bool
	for _, ev := range evs {
		if ev.Event == "uninstalled" && ev.AppName == "DaVinci Resolve" {
			gotUninstall = true
			if ev.Confidence != "confirmed" || !contains(ev.Evidence, "still exists") {
				t.Errorf("uninstall evidence wrong: %+v", ev)
			}
		}
		if ev.Source == "Windows Installer log" {
			gotMSI = true
		}
		if ev.AppName == "Windows Calculator" && ev.Event == "uninstalled" {
			t.Error("store app must not be marked removed when the store read failed")
		}
	}
	if !gotUninstall || !gotMSI {
		t.Fatalf("missing events: %+v", evs)
	}
	// leftovers: Resolve folder belongs to a removed app => likely
	sys := winx.SystemDirs{ProgramFiles: filepath.Join(e.Programs, "Blackmagic Design")}
	lo, err := inv.FindLeftovers(context.Background(), sys, nil)
	if err != nil || len(lo) != 1 || lo[0].Confidence != "likely" || lo[0].RelatedApp != "DaVinci Resolve" {
		t.Fatalf("leftovers: %v %+v", err, lo)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}
