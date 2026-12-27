// Package fsops executes journaled, undoable file operations. Every batch is
// written to the database before the first file is touched; every action is
// re-checked by the Safety Guard immediately before it runs; nothing is ever
// overwritten; and cross-drive moves are copy → verify (SHA-256) → remove.
package fsops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"jarvis/internal/safety"
	"jarvis/internal/store"
	"jarvis/internal/winx"
)

// Action kinds.
const (
	KindMove       = "move"
	KindRename     = "rename"
	KindRecycle    = "recycle"
	KindQuarantine = "quarantine"
	KindRemoveDir  = "rmdir"
)

// Action is one planned change.
type Action struct {
	Kind       string `json:"kind"`
	Src        string `json:"src"`
	Dst        string `json:"dst"`
	Size       int64  `json:"size"`
	AutoUnique bool   `json:"autoUnique"` // if the destination appears meanwhile, pick "name (1).ext"
}

// RunOptions describes a batch.
type RunOptions struct {
	OpKind        string // organize | rename | cleanup | ...
	Title         string
	Mode          safety.Mode
	Source        string // manual | scheduled
	Details       map[string]any
	QuarantineDir string
	Progress      func(done, total int, current string)
}

// Executor runs batches one at a time.
type Executor struct {
	DB    *store.DB
	Guard *safety.Guard
	mu    sync.Mutex
}

// ErrBusy is returned when another batch is running.
var ErrBusy = errors.New("another file operation is still running")

// Result summarises a finished batch.
type Result struct {
	Operation *store.Operation `json:"operation"`
	Items     []store.Item     `json:"items"`
}

// Run executes the actions. It always returns the recorded operation, even
// when individual items fail.
func (e *Executor) Run(ctx context.Context, actions []Action, opt RunOptions) (*Result, error) {
	if !e.mu.TryLock() {
		return nil, ErrBusy
	}
	defer e.mu.Unlock()
	if len(actions) == 0 {
		return nil, errors.New("nothing to do")
	}
	items := make([]store.Item, len(actions))
	undoable := false
	for i, a := range actions {
		items[i] = store.Item{Action: a.Kind, Src: a.Src, Dst: a.Dst, Size: a.Size}
		if a.Kind != KindRecycle {
			undoable = true
		}
	}
	details := map[string]any{}
	for k, v := range opt.Details {
		details[k] = v
	}
	op := &store.Operation{Kind: opt.OpKind, Title: opt.Title, Undoable: undoable, Source: opt.Source, Details: details}
	if err := e.DB.CreateOperation(op, items); err != nil {
		return nil, fmt.Errorf("could not write the operation journal, so nothing was changed: %w", err)
	}
	var created []string
	var bytes int64
	for i := range actions {
		a := actions[i]
		it := &items[i]
		if opt.Progress != nil {
			opt.Progress(i, len(actions), a.Src)
		}
		if ctx.Err() != nil {
			it.Status, it.Error = store.ItemSkipped, "Cancelled before this item ran"
			e.DB.UpdateItem(it)
			continue
		}
		dirs, err := e.execOne(&a, opt, op.ID, i)
		created = append(created, dirs...)
		it.Dst = a.Dst
		if err != nil {
			var skip *skipError
			if errors.As(err, &skip) {
				it.Status = store.ItemSkipped
			} else {
				it.Status = store.ItemFailed
			}
			it.Error = err.Error()
		} else {
			it.Status = store.ItemDone
			bytes += a.Size
		}
		e.DB.UpdateItem(it)
	}
	if opt.Progress != nil {
		opt.Progress(len(actions), len(actions), "")
	}
	if len(created) > 0 {
		details["createdDirs"] = created
		e.DB.SetOperationDetails(op.ID, details)
	}
	fin, err := e.DB.FinishOperation(op.ID, bytes)
	if err != nil {
		return nil, err
	}
	return &Result{Operation: fin, Items: items}, nil
}

type skipError struct{ msg string }

func (s *skipError) Error() string { return s.msg }

func skipf(format string, a ...any) error { return &skipError{fmt.Sprintf(format, a...)} }

func (e *Executor) check(action, p string, m safety.Mode) error {
	if e.Guard == nil {
		return nil
	}
	d := e.Guard.Check(action, p, m)
	if !d.Allowed {
		return skipf("%s", d.Message)
	}
	return nil
}

func (e *Executor) execOne(a *Action, opt RunOptions, opID int64, seq int) (created []string, err error) {
	fi, err := os.Lstat(a.Src)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, skipf("The file no longer exists at its original location")
		}
		return nil, err
	}
	switch a.Kind {
	case KindMove, KindRename:
		act := safety.ActMove
		if a.Kind == KindRename {
			act = safety.ActRename
		}
		if err := e.check(act, a.Src, opt.Mode); err != nil {
			return nil, err
		}
		// judge the destination by the new file's own path (Documents itself is
		// protected from being moved, but files may be written inside it)
		if err := e.check(safety.ActWriteInto, a.Dst, writeMode(opt.Mode)); err != nil {
			return nil, err
		}
		if err := validName(filepath.Base(a.Dst)); err != nil {
			return nil, err
		}
		created, err = ensureDir(filepath.Dir(a.Dst))
		if err != nil {
			return created, err
		}
		if exists(a.Dst) && !samePath(a.Src, a.Dst) {
			if !a.AutoUnique {
				return created, skipf("A file named %q already exists there; nothing was overwritten", filepath.Base(a.Dst))
			}
			a.Dst = UniquePath(a.Dst)
		}
		return created, MoveNoOverwrite(a.Src, a.Dst, fi)
	case KindQuarantine:
		if err := e.check(safety.ActQuarantine, a.Src, opt.Mode); err != nil {
			return nil, err
		}
		if opt.QuarantineDir == "" {
			return nil, errors.New("no quarantine folder configured")
		}
		dir := filepath.Join(opt.QuarantineDir, fmt.Sprintf("op-%06d", opID))
		created, err = ensureDir(dir)
		if err != nil {
			return created, err
		}
		a.Dst = UniquePath(filepath.Join(dir, fmt.Sprintf("%04d_%s", seq, filepath.Base(a.Src))))
		return created, MoveNoOverwrite(a.Src, a.Dst, fi)
	case KindRecycle:
		if err := e.check(safety.ActRecycle, a.Src, opt.Mode); err != nil {
			return nil, err
		}
		return nil, winx.RecycleFiles([]string{a.Src})
	case KindRemoveDir:
		if err := e.check(safety.ActRemoveDir, a.Src, opt.Mode); err != nil {
			return nil, err
		}
		if !fi.IsDir() {
			return nil, skipf("Not a folder")
		}
		ents, err := os.ReadDir(a.Src)
		if err != nil {
			return nil, err
		}
		if len(ents) > 0 {
			return nil, skipf("The folder is no longer empty")
		}
		return nil, os.Remove(a.Src)
	}
	return nil, fmt.Errorf("unknown action %q", a.Kind)
}

// writeMode keeps the caller's acknowledgements when checking destinations.
func writeMode(m safety.Mode) safety.Mode { return m }

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func ensureDir(dir string) ([]string, error) {
	var created []string
	var missing []string
	for d := dir; d != "" && !exists(d); d = filepath.Dir(d) {
		missing = append(missing, d)
		if filepath.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil && !os.IsExist(err) {
			return created, err
		}
		created = append(created, missing[i])
	}
	return created, nil
}

// UniquePath returns p, or "name (1).ext", "name (2).ext", … if p exists.
func UniquePath(p string) string {
	if !exists(p) {
		return p
	}
	dir, base := filepath.Split(p)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if ext == base { // ".gitignore" style
		stem, ext = base, ""
	}
	for i := 1; i < 100000; i++ {
		c := filepath.Join(dir, stem+" ("+strconv.Itoa(i)+")"+ext)
		if !exists(c) {
			return c
		}
	}
	return filepath.Join(dir, stem+" ("+strconv.FormatInt(time.Now().UnixNano(), 10)+")"+ext)
}

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// validName checks a single file name against Windows rules.
func validName(name string) error {
	if msg := NameProblem(name); msg != "" {
		return skipf("%s", msg)
	}
	return nil
}

// NameProblem returns why a file name is invalid on Windows ("" if valid).
func NameProblem(name string) string {
	if strings.TrimSpace(name) == "" {
		return "The new name is empty"
	}
	if strings.ContainsAny(name, `<>:"/\|?*`) {
		return `Names can't contain < > : " / \ | ? *`
	}
	for _, r := range name {
		if r < 32 {
			return "Names can't contain control characters"
		}
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return "Names can't end with a dot or a space"
	}
	stem := strings.ToLower(name)
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	if reserved[strings.TrimSpace(stem)] {
		return fmt.Sprintf("%q is a reserved Windows name", name)
	}
	if len([]rune(name)) > 255 {
		return "The name is longer than 255 characters"
	}
	return ""
}

// MoveNoOverwrite moves src to dst without ever replacing an existing file.
// Same-volume moves are atomic renames; cross-volume moves copy, verify the
// SHA-256 of the copy, then remove the original.
func MoveNoOverwrite(src, dst string, fi fs.FileInfo) error {
	if samePath(src, dst) {
		if src == dst {
			return nil
		}
		// case-only rename on a case-insensitive filesystem
		tmp := dst + ".jarvis-case-" + strconv.FormatInt(time.Now().UnixNano(), 36)
		if err := renameNoReplace(src, tmp); err != nil {
			return err
		}
		if err := renameNoReplace(tmp, dst); err != nil {
			renameNoReplace(tmp, src)
			return err
		}
		return nil
	}
	if winx.SameVolume(src, filepath.Dir(dst)) {
		return renameNoReplace(src, dst)
	}
	if fi.IsDir() {
		return skipf("Moving folders between drives isn't supported; move its files instead")
	}
	return copyVerifyRemove(src, dst, fi)
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, f, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyVerifyRemove(src, dst string, fi fs.FileInfo) error {
	part := dst + ".jarvis-part"
	if exists(part) {
		os.Remove(part)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		in.Close()
		return err
	}
	h := sha256.New()
	_, err = io.CopyBuffer(io.MultiWriter(out, h), in, make([]byte, 1<<20))
	in.Close()
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(part)
		return fmt.Errorf("copy failed: %w", err)
	}
	srcSum := hex.EncodeToString(h.Sum(nil))
	dstSum, err := hashFile(part)
	if err != nil || dstSum != srcSum {
		os.Remove(part)
		return errors.New("the copy did not match the original (SHA-256 check failed); the original was kept")
	}
	os.Chtimes(part, time.Now(), fi.ModTime())
	if err := renameNoReplace(part, dst); err != nil {
		os.Remove(part)
		return err
	}
	if err := os.Remove(src); err != nil {
		os.Remove(dst)
		return fmt.Errorf("the original couldn't be removed (it may be in use), so the copy was discarded: %w", err)
	}
	return nil
}

// ------------------------------------------------------------------- undo

// UndoResult summarises an undo.
type UndoResult struct {
	Restored int      `json:"restored"`
	Skipped  int      `json:"skipped"`
	Failed   int      `json:"failed"`
	Messages []string `json:"messages"`
}

// Undo reverses an operation's completed items in reverse order. Files are
// only moved back if their original location is free; nothing is overwritten.
func (e *Executor) Undo(opID int64) (*UndoResult, error) {
	if !e.mu.TryLock() {
		return nil, ErrBusy
	}
	defer e.mu.Unlock()
	op, err := e.DB.GetOperation(opID)
	if err != nil {
		return nil, fmt.Errorf("operation not found")
	}
	if !op.Undoable {
		return nil, errors.New(winx.Local("this operation can't be undone (items sent to the Recycle Bin can be restored from the Recycle Bin)"))
	}
	if op.Status == store.OpUndone {
		return nil, errors.New("this operation has already been undone")
	}
	if op.Status == store.OpRunning {
		return nil, errors.New("this operation is still running")
	}
	items, err := e.DB.ListItems(opID)
	if err != nil {
		return nil, err
	}
	res := &UndoResult{}
	note := func(it *store.Item, status, msg string) {
		it.Status, it.Error = status, msg
		e.DB.UpdateItem(it)
		switch status {
		case store.ItemUndone:
			res.Restored++
		case store.ItemUndoSkipped:
			res.Skipped++
			res.Messages = append(res.Messages, filepath.Base(it.Src)+": "+msg)
		default:
			res.Failed++
			res.Messages = append(res.Messages, filepath.Base(it.Src)+": "+msg)
		}
	}
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if it.Status != store.ItemDone {
			continue
		}
		switch it.Action {
		case KindMove, KindRename, KindQuarantine:
			if e.Guard != nil {
				if v := e.Guard.Classify(it.Src); v.Level == safety.Critical {
					note(it, store.ItemUndoSkipped, "Original location is now protected")
					continue
				}
			}
			fi, err := os.Lstat(it.Dst)
			if err != nil {
				note(it, store.ItemUndoSkipped, "The file is no longer where Jarvis put it")
				continue
			}
			if exists(it.Src) && !samePath(it.Src, it.Dst) {
				note(it, store.ItemUndoSkipped, "Another file now occupies the original location; nothing was overwritten")
				continue
			}
			if _, err := ensureDir(filepath.Dir(it.Src)); err != nil {
				note(it, store.ItemUndoFailed, err.Error())
				continue
			}
			if err := MoveNoOverwrite(it.Dst, it.Src, fi); err != nil {
				note(it, store.ItemUndoFailed, err.Error())
				continue
			}
			note(it, store.ItemUndone, "")
		case KindRemoveDir:
			if err := os.MkdirAll(it.Src, 0o755); err != nil {
				note(it, store.ItemUndoFailed, err.Error())
			} else {
				note(it, store.ItemUndone, "")
			}
		case KindRecycle:
			note(it, store.ItemUndoSkipped, winx.Local("Restore this item from the Windows Recycle Bin"))
		}
	}
	// remove folders this operation created, if they are now empty (deepest first)
	if dirs, ok := op.Details["createdDirs"].([]any); ok {
		for i := len(dirs) - 1; i >= 0; i-- {
			if d, ok := dirs[i].(string); ok {
				if ents, err := os.ReadDir(d); err == nil && len(ents) == 0 {
					os.Remove(d)
				}
			}
		}
	}
	status := store.OpUndone
	if res.Skipped > 0 || res.Failed > 0 {
		status = store.OpPartiallyUndone
		if res.Restored == 0 {
			status = op.Status
		}
	}
	if res.Restored > 0 {
		e.DB.SetOperationStatus(opID, status, true)
	}
	op.Details["undo"] = res
	e.DB.SetOperationDetails(opID, op.Details)
	rec := &store.Operation{Kind: "undo", Title: "Undo: " + op.Title, UndoOf: opID,
		Details: map[string]any{"restored": res.Restored, "skipped": res.Skipped, "failed": res.Failed}}
	if err := e.DB.CreateOperation(rec, nil); err == nil {
		e.DB.FinishOperation(rec.ID, 0)
		e.DB.Exec(`UPDATE operations SET total=?, succeeded=?, skipped=?, failed=? WHERE id=?`, res.Restored+res.Skipped+res.Failed, res.Restored, res.Skipped, res.Failed, rec.ID)
	}
	return res, nil
}
