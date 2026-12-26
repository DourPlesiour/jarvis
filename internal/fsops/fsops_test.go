package fsops

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"jarvis/internal/config"
	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

type fixture struct {
	root, downloads, docs, windows, programs, quarantine string
	db                                                   *store.DB
	ex                                                   *Executor
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{root: root,
		downloads:  filepath.Join(root, "Users", "me", "Downloads"),
		docs:       filepath.Join(root, "Users", "me", "Documents"),
		windows:    filepath.Join(root, "Windows"),
		programs:   filepath.Join(root, "Program Files"),
		quarantine: filepath.Join(root, "Users", "me", "AppData", "Local", "Jarvis", "Quarantine"),
	}
	for _, d := range []string{f.downloads, f.docs, f.windows, f.programs} {
		os.MkdirAll(d, 0o755)
	}
	db, err := store.Open(filepath.Join(root, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	f.db = db
	env := safety.Env{
		Sys: winx.SystemDirs{SystemRoot: f.windows, ProgramFiles: f.programs, UserProfile: filepath.Join(root, "Users", "me"),
			UsersRoot: filepath.Join(root, "Users"), LocalAppData: filepath.Join(root, "Users", "me", "AppData", "Local")},
		Known:          config.Known{Home: filepath.Join(root, "Users", "me"), Downloads: f.downloads, Documents: f.docs},
		QuarantineDirs: []string{f.quarantine},
	}
	g := safety.NewGuard(env, func() bool { return true })
	f.ex = &Executor{DB: db, Guard: g}
	return f
}

func write(t *testing.T, p, content string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	return string(b)
}

func TestMoveNoOverwriteAndUndo(t *testing.T) {
	f := newFixture(t)
	a := filepath.Join(f.downloads, "photo.jpg")
	write(t, a, "new photo")
	existing := filepath.Join(f.downloads, "Images", "photo.jpg")
	write(t, existing, "OLD photo - must survive")

	res, err := f.ex.Run(context.Background(), []Action{{Kind: KindMove, Src: a, Dst: existing, AutoUnique: true}},
		RunOptions{OpKind: "organize", Title: "test", Mode: safety.Mode{Feature: "organizer"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Operation.Status != store.OpCompleted {
		t.Fatalf("status %s: %+v", res.Operation.Status, res.Items)
	}
	if read(t, existing) != "OLD photo - must survive" {
		t.Fatal("existing file was overwritten")
	}
	moved := filepath.Join(f.downloads, "Images", "photo (1).jpg")
	if read(t, moved) != "new photo" {
		t.Fatal("file not moved to unique name")
	}
	u, err := f.ex.Undo(res.Operation.ID)
	if err != nil || u.Restored != 1 {
		t.Fatalf("undo: %v %+v", err, u)
	}
	if read(t, a) != "new photo" {
		t.Fatal("undo did not restore")
	}
	if _, err := f.ex.Undo(res.Operation.ID); err == nil {
		t.Fatal("double undo should fail")
	}
}

func TestRenameConflictIsSkippedNotOverwritten(t *testing.T) {
	f := newFixture(t)
	a := filepath.Join(f.docs, "a.txt")
	b := filepath.Join(f.docs, "b.txt")
	write(t, a, "A")
	write(t, b, "B")
	res, err := f.ex.Run(context.Background(), []Action{{Kind: KindRename, Src: a, Dst: b}}, RunOptions{OpKind: "rename", Mode: safety.Mode{Feature: "renamer"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Items[0].Status != store.ItemSkipped || read(t, b) != "B" || read(t, a) != "A" {
		t.Fatalf("conflict handling wrong: %+v", res.Items[0])
	}
}

func TestBlockedPathsAreSkipped(t *testing.T) {
	f := newFixture(t)
	sys := filepath.Join(f.windows, "System32", "kernel.dll")
	write(t, sys, "SYS")
	prog := filepath.Join(f.programs, "App", "app.exe")
	write(t, prog, "APP")
	res, err := f.ex.Run(context.Background(), []Action{
		{Kind: KindRecycle, Src: sys},
		{Kind: KindQuarantine, Src: prog},
		{Kind: KindMove, Src: filepath.Join(f.docs, "missing.txt"), Dst: filepath.Join(f.docs, "x.txt")},
	}, RunOptions{OpKind: "cleanup", Mode: safety.Mode{Feature: "cleanup", AckLevel4: true}, QuarantineDir: f.quarantine})
	if err != nil {
		t.Fatal(err)
	}
	for i, it := range res.Items {
		if it.Status != store.ItemSkipped {
			t.Errorf("item %d should be skipped: %+v", i, it)
		}
	}
	if read(t, sys) != "SYS" || read(t, prog) != "APP" {
		t.Fatal("protected files were modified")
	}
	// moving INTO a Level 1 folder is also blocked
	p := filepath.Join(f.docs, "evil.txt")
	write(t, p, "x")
	res, _ = f.ex.Run(context.Background(), []Action{{Kind: KindMove, Src: p, Dst: filepath.Join(f.windows, "evil.txt")}},
		RunOptions{OpKind: "organize", Mode: safety.Mode{Feature: "organizer", AckLevel2: true, AckLevel4: true}})
	if res.Items[0].Status != store.ItemSkipped {
		t.Fatalf("move into Windows folder must be blocked: %+v", res.Items[0])
	}
}

func TestQuarantineAndRmdirUndo(t *testing.T) {
	f := newFixture(t)
	file := filepath.Join(f.downloads, "old-installer.exe")
	write(t, file, "installer")
	empty := filepath.Join(f.docs, "Empty", "Nested")
	os.MkdirAll(empty, 0o755)
	res, err := f.ex.Run(context.Background(), []Action{
		{Kind: KindQuarantine, Src: file, Size: 9},
		{Kind: KindRemoveDir, Src: empty},
		{Kind: KindRemoveDir, Src: filepath.Dir(empty)},
	}, RunOptions{OpKind: "cleanup", Mode: safety.Mode{Feature: "cleanup"}, QuarantineDir: f.quarantine})
	if err != nil {
		t.Fatal(err)
	}
	if res.Operation.Succeeded != 3 {
		t.Fatalf("expected 3 done: %+v", res.Items)
	}
	if exists(file) || exists(filepath.Dir(empty)) {
		t.Fatal("cleanup did not run")
	}
	if !exists(res.Items[0].Dst) {
		t.Fatal("quarantined file missing")
	}
	u, err := f.ex.Undo(res.Operation.ID)
	if err != nil || u.Restored != 3 {
		t.Fatalf("undo %v %+v", err, u)
	}
	if read(t, file) != "installer" || !exists(empty) {
		t.Fatal("undo incomplete")
	}
}

func TestUndoDoesNotOverwriteOccupiedOriginal(t *testing.T) {
	f := newFixture(t)
	a := filepath.Join(f.docs, "report.docx")
	write(t, a, "v1")
	dst := filepath.Join(f.docs, "Documents", "report.docx")
	res, _ := f.ex.Run(context.Background(), []Action{{Kind: KindMove, Src: a, Dst: dst}}, RunOptions{OpKind: "organize", Mode: safety.Mode{Feature: "organizer"}})
	write(t, a, "v2 created later")
	u, err := f.ex.Undo(res.Operation.ID)
	if err != nil || u.Skipped != 1 || u.Restored != 0 {
		t.Fatalf("expected skip: %v %+v", err, u)
	}
	if read(t, a) != "v2 created later" || read(t, dst) != "v1" {
		t.Fatal("undo overwrote a file")
	}
}

func TestInterruptedRecovery(t *testing.T) {
	f := newFixture(t)
	op := &store.Operation{Kind: "organize", Title: "crash", Undoable: true}
	items := []store.Item{{Action: KindMove, Src: "a", Dst: "b"}, {Action: KindMove, Src: "c", Dst: "d"}}
	if err := f.db.CreateOperation(op, items); err != nil {
		t.Fatal(err)
	}
	items[0].Status = store.ItemDone
	f.db.UpdateItem(&items[0])
	n, err := f.db.RecoverInterrupted()
	if err != nil || n != 1 {
		t.Fatalf("recover %d %v", n, err)
	}
	got, _ := f.db.GetOperation(op.ID)
	if got.Status != store.OpInterrupted || got.Succeeded != 1 || got.Skipped != 1 {
		t.Fatalf("bad recovery state %+v", got)
	}
}

func TestNameProblem(t *testing.T) {
	bad := []string{"", "a:b", "CON", "con.txt", "x.", "x ", "a|b", "lpt1.doc"}
	for _, n := range bad {
		if NameProblem(n) == "" {
			t.Errorf("%q should be invalid", n)
		}
	}
	for _, n := range []string{"ok.txt", "Résumé 2026.pdf", "console.log", ".gitignore"} {
		if p := NameProblem(n); p != "" {
			t.Errorf("%q should be valid: %s", n, p)
		}
	}
}

func TestUniquePath(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "a.txt")
	if UniquePath(p) != p {
		t.Fatal()
	}
	write(t, p, "x")
	write(t, filepath.Join(d, "a (1).txt"), "x")
	if got := UniquePath(p); got != filepath.Join(d, "a (2).txt") {
		t.Fatal(got)
	}
}
