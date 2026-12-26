package renamer

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"jarvis/internal/testutil"
)

func TestPipelineAndPreview(t *testing.T) {
	e := testutil.New(t)
	d := filepath.Join(e.Videos, "Shoot")
	for _, n := range []string{"IMG_0010 (copy).MOV", "IMG_0002.MOV", "IMG_0001.MOV"} {
		testutil.Write(t, filepath.Join(d, n), n, time.Hour)
	}
	r := &Renamer{Guard: e.Guard, Exec: e.Exec}
	p, err := r.BuildPreview(Request{Folder: d, Filter: "*.mov", Options: Options{
		Find: "IMG_", Replace: "Bali ", RemoveBracketed: true, CollapseSpaces: true, Case: "title",
		Numbering: Numbering{Enabled: true, Position: "suffix", Start: 1, Step: 1, Pad: 3, Separator: " - "},
		Extension: "lower",
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Bali 0001 - 001.mov", "Bali 0002 - 002.mov", "Bali 0010 - 003.mov"}
	for i, it := range p.Items {
		if it.NewName != want[i] || it.Status != "ok" {
			t.Errorf("item %d: %q (%s) want %q", i, it.NewName, it.Status, want[i])
		}
	}
	if !p.CanApply {
		t.Fatal("should be applicable")
	}
	res, err := r.Apply(context.Background(), Request{Folder: d, Filter: "*.mov", Options: Options{
		Find: "IMG_", Replace: "Bali ", RemoveBracketed: true, CollapseSpaces: true, Case: "title",
		Numbering: Numbering{Enabled: true, Position: "suffix", Start: 1, Step: 1, Pad: 3, Separator: " - "}, Extension: "lower"}}, nil)
	if err != nil || res.Operation.Succeeded != 3 {
		t.Fatalf("apply: %v %+v", err, res)
	}
	if testutil.Read(t, filepath.Join(d, "Bali 0010 - 003.mov")) != "IMG_0010 (copy).MOV" {
		t.Fatal("content mismatch after rename")
	}
	if _, err := e.Exec.Undo(res.Operation.ID); err != nil {
		t.Fatal(err)
	}
	if !testutil.Exists(filepath.Join(d, "IMG_0010 (copy).MOV")) {
		t.Fatal("undo failed")
	}
}

func TestConflictsAndInvalid(t *testing.T) {
	e := testutil.New(t)
	d := e.Documents
	testutil.Write(t, filepath.Join(d, "a.txt"), "a", time.Hour)
	testutil.Write(t, filepath.Join(d, "b.txt"), "b", time.Hour)
	testutil.Write(t, filepath.Join(d, "keep.txt"), "keep", time.Hour)
	r := &Renamer{Guard: e.Guard, Exec: e.Exec}
	// everything -> same name
	p, _ := r.BuildPreview(Request{Paths: []string{filepath.Join(d, "a.txt"), filepath.Join(d, "b.txt")},
		Options: Options{Find: "^[ab]$", Replace: "x", UseRegex: true}})
	if p.Conflicts != 2 || p.CanApply {
		t.Fatalf("expected duplicate conflict: %+v", p)
	}
	// target exists on disk
	p, _ = r.BuildPreview(Request{Paths: []string{filepath.Join(d, "a.txt")}, Options: Options{Find: "a", Replace: "keep"}})
	if p.Conflicts != 1 {
		t.Fatalf("expected on-disk conflict: %+v", p.Items)
	}
	// invalid name
	p, _ = r.BuildPreview(Request{Paths: []string{filepath.Join(d, "a.txt")}, Options: Options{Find: "a", Replace: "CON"}})
	if p.Invalid != 1 {
		t.Fatalf("expected invalid: %+v", p.Items)
	}
	if _, err := r.Apply(context.Background(), Request{Paths: []string{filepath.Join(d, "a.txt")}, Options: Options{Find: "a", Replace: "keep"}}, nil); err == nil {
		t.Fatal("apply must refuse conflicts")
	}
	if testutil.Read(t, filepath.Join(d, "keep.txt")) != "keep" {
		t.Fatal("overwritten")
	}
}

func TestSwapUsesTwoPhases(t *testing.T) {
	e := testutil.New(t)
	d := e.Documents
	testutil.Write(t, filepath.Join(d, "1.txt"), "one", time.Hour)
	testutil.Write(t, filepath.Join(d, "2.txt"), "two", time.Hour)
	r := &Renamer{Guard: e.Guard, Exec: e.Exec}
	// numbering in reverse: 1->2, 2->1 by sorting by name and numbering start 2 step -1
	req := Request{Folder: d, Filter: "*.txt", Options: Options{Numbering: Numbering{Enabled: true, Position: "replace", Start: 2, Step: -1}}}
	p, err := r.BuildPreview(req)
	if err != nil || !p.CanApply {
		t.Fatalf("swap preview should be allowed: %v %+v", err, p.Items)
	}
	res, err := r.Apply(context.Background(), req, nil)
	if err != nil || res.Operation.Failed != 0 {
		t.Fatalf("swap failed: %v %+v", err, res.Items)
	}
	if testutil.Read(t, filepath.Join(d, "2.txt")) != "one" || testutil.Read(t, filepath.Join(d, "1.txt")) != "two" {
		for _, it := range res.Items {
			t.Logf("%+v", it)
		}
		for _, it := range p.Items {
			t.Logf("preview %s -> %s", it.OldName, it.NewName)
		}
		t.Fatal("swap result wrong")
	}
	if u, err := e.Exec.Undo(res.Operation.ID); err != nil || u.Failed+u.Skipped != 0 {
		t.Fatalf("undo swap: %v %+v", err, u)
	}
	if testutil.Read(t, filepath.Join(d, "1.txt")) != "one" {
		t.Fatal("swap undo wrong")
	}
}

func TestProtectedBlocked(t *testing.T) {
	e := testutil.New(t)
	p := filepath.Join(e.Windows, "system.ini")
	testutil.Write(t, p, "x", time.Hour)
	r := &Renamer{Guard: e.Guard, Exec: e.Exec}
	pv, _ := r.BuildPreview(Request{Paths: []string{p}, Options: Options{Prefix: "x"}})
	if pv.Blocked != 1 || pv.CanApply {
		t.Fatalf("must be blocked: %+v", pv.Items)
	}
}

func TestDateStampAndNatural(t *testing.T) {
	if !naturalLess("file2", "file10") || naturalLess("file10", "file2") {
		t.Fatal("natural sort broken")
	}
	if dateLayout("yyyy-MM-dd_HHmm") != "2006-01-02_1504" {
		t.Fatal(dateLayout("yyyy-MM-dd_HHmm"))
	}
}
