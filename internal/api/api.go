// Package api serves the desktop interface and its JSON API on 127.0.0.1.
// Every API call must carry the per-launch secret token, and requests with an
// unexpected Host header are refused (protection against DNS rebinding).
package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"jarvis/internal/app"
	"jarvis/internal/backup"
	"jarvis/internal/catalog"
	"jarvis/internal/cleanup"
	"jarvis/internal/config"
	"jarvis/internal/finance"
	"jarvis/internal/fsops"
	"jarvis/internal/jobs"
	"jarvis/internal/launcher"
	"jarvis/internal/library"
	"jarvis/internal/organizer"
	"jarvis/internal/plugins"
	"jarvis/internal/renamer"
	"jarvis/internal/safety"
	"jarvis/internal/startup"
	"jarvis/internal/store"
	"jarvis/internal/transfer"
	"jarvis/internal/winx"
	"jarvis/internal/work"
)

//go:embed all:web
var webFS embed.FS

var goos = runtime.GOOS

// Server is the local UI server.
type Server struct {
	A     *app.App
	Token string
	Addr  string
	host  string
	srv   *http.Server
	// SetDarkTitleBar is provided by the Windows host.
	SetDarkTitleBar func(bool)
	// Quit ends Jarvis. Only set where there is no tray icon to do it (Mac).
	Quit func()
}

// New creates a server with a fresh random token.
func New(a *app.App) *Server {
	b := make([]byte, 32)
	rand.Read(b)
	return &Server{A: a, Token: hex.EncodeToString(b)}
}

// Start listens on 127.0.0.1 (random port unless JARVIS_PORT is set).
func (s *Server) Start() error {
	port := "0"
	if p := os.Getenv("JARVIS_PORT"); p != "" {
		port = p
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:"+port)
	if err != nil {
		return err
	}
	s.Addr = ln.Addr().String()
	s.host = s.Addr
	s.srv = &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}
	go s.srv.Serve(ln)
	return nil
}

// URL is the address the window should open.
func (s *Server) URL() string { return "http://" + s.Addr + "/#" + s.Token }

// Stop shuts the server down.
func (s *Server) Stop() {
	if s.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		s.srv.Shutdown(ctx)
		cancel()
	}
}

type ctxHandler func(w http.ResponseWriter, r *http.Request) (any, error)

type httpError struct {
	code int
	msg  string
}

func (e *httpError) Error() string { return e.msg }

func bad(format string, a ...any) error { return &httpError{400, fmt.Sprintf(format, a...)} }

func decode(r *http.Request, v any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(v); err != nil && err != io.EOF {
		return bad("invalid request: %v", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) h(fn ctxHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if p := recover(); p != nil {
				s.A.Log.Printf("panic in %s: %v\n%s", r.URL.Path, p, debug.Stack())
				writeJSON(w, 500, map[string]string{"error": fmt.Sprintf("Internal error: %v", p)})
			}
		}()
		v, err := fn(w, r)
		if err != nil {
			code := 500
			var he *httpError
			var we *work.Error
			if errors.As(err, &we) || finance.IsUserError(err) {
				code = 400
			} else if errors.As(err, &he) {
				code = he.code
			} else if errors.Is(err, winx.ErrCancelled) {
				writeJSON(w, 200, map[string]any{"cancelled": true})
				return
			} else if errors.Is(err, winx.ErrUnsupported) {
				code = 501
			} else if errors.Is(err, fsops.ErrBusy) {
				code = 409
			}
			writeJSON(w, code, map[string]string{"error": winx.Local(err.Error())})
			return
		}
		if v == errWritten {
			return
		}
		if v == nil {
			v = map[string]bool{"ok": true}
		}
		writeJSON(w, 200, v)
	}
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != s.host && r.Host != strings.Replace(s.host, "127.0.0.1", "localhost", 1) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			tok := r.Header.Get("X-Jarvis-Token")
			if tok == "" {
				tok = r.URL.Query().Get("t")
			}
			if subtle.ConstantTimeCompare([]byte(tok), []byte(s.Token)) != 1 {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorised"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func idParam(r *http.Request) int64 {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return n
}

func (s *Server) owner() uintptr {
	if s.A.OwnerHWND != nil {
		return s.A.OwnerHWND()
	}
	return 0
}

// startJob runs fn as a background job and returns the job descriptor.
func (s *Server) startJob(kind, title string, fn func(ctx context.Context, rep jobs.Reporter) (any, error)) (any, error) {
	j := s.A.Jobs.Start(kind, title, fn)
	return j, nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServer(http.FS(static)))
	H := func(pattern string, fn ctxHandler) { mux.HandleFunc(pattern, s.h(fn)) }

	// ---- core
	H("GET /api/bootstrap", s.bootstrap)
	H("GET /api/settings", func(w http.ResponseWriter, r *http.Request) (any, error) {
		set := s.A.Settings.Get()
		set.StartWithWindows = winx.RunAtLoginEnabled(config.AppName)
		return set, nil
	})
	H("PUT /api/settings", s.saveSettings)
	H("POST /api/settings/reset", func(w http.ResponseWriter, r *http.Request) (any, error) {
		d := s.A.Settings.Defaults()
		return s.A.Settings.Save(d)
	})
	H("GET /api/jobs/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		j, ok := s.A.Jobs.Get(r.PathValue("id"))
		if !ok {
			return nil, &httpError{404, "job not found (it may have finished long ago)"}
		}
		return j, nil
	})
	H("GET /api/jobs", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Jobs.Active(), nil })
	H("POST /api/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.A.Jobs.Cancel(r.PathValue("id"))
		return nil, nil
	})
	H("POST /api/dialog/folder", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Title, Initial string }
		decode(r, &b)
		p, err := winx.PickFolder(s.owner(), b.Title, b.Initial)
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": p}, nil
	})
	H("POST /api/dialog/files", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Title   string
			Multi   bool
			Filters [][2]string
		}
		decode(r, &b)
		var f []winx.Filter
		for _, x := range b.Filters {
			f = append(f, winx.Filter{Name: x[0], Pattern: x[1]})
		}
		ps, err := winx.PickFiles(s.owner(), b.Title, b.Multi, f)
		if err != nil {
			return nil, err
		}
		return map[string]any{"paths": ps}, nil
	})
	H("POST /api/shell/open", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		if strings.HasPrefix(strings.ToLower(b.Path), "http") || strings.HasPrefix(b.Path, "ms-settings:") {
			return nil, winx.ShellOpen(b.Path, "", "")
		}
		if _, err := os.Stat(b.Path); err != nil {
			return nil, bad("not found: %s", b.Path)
		}
		if fi, _ := os.Stat(b.Path); !fi.IsDir() {
			// files are revealed, never executed, from generic UI links
			return nil, winx.RevealInExplorer(b.Path)
		}
		return nil, winx.ShellOpen(b.Path, "", "")
	})
	H("POST /api/shell/reveal", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		return nil, winx.RevealInExplorer(b.Path)
	})
	H("POST /api/window/theme", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Dark bool }
		decode(r, &b)
		if s.SetDarkTitleBar != nil {
			s.SetDarkTitleBar(b.Dark)
		}
		return nil, nil
	})
	H("POST /api/app/quit", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if s.Quit == nil {
			return nil, bad("use the tray icon to exit Jarvis")
		}
		s.Quit()
		return nil, nil
	})
	H("GET /api/system", func(w http.ResponseWriter, r *http.Request) (any, error) { return winx.GetSystemInfo(), nil })
	H("POST /api/app/startwithwindows", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Enabled bool }
		decode(r, &b)
		if err := winx.SetRunAtLogin(config.AppName, s.A.RunAtLoginCommand(), b.Enabled); err != nil {
			return nil, err
		}
		return s.A.Settings.Update(func(st *config.Settings) { st.StartWithWindows = b.Enabled })
	})
	H("GET /api/db/check", func(w http.ResponseWriter, r *http.Request) (any, error) {
		res, err := s.A.DB.IntegrityCheck()
		return map[string]any{"result": res, "schema": s.A.DB.SchemaVersion(), "path": s.A.DB.Path}, err
	})
	H("POST /api/db/snapshot", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, s.A.SnapshotNow() })

	// ---- history & undo
	H("GET /api/history", func(w http.ResponseWriter, r *http.Request) (any, error) {
		lim, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		return s.A.DB.ListOperations(r.URL.Query().Get("kind"), lim)
	})
	H("GET /api/history/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		op, err := s.A.DB.GetOperation(idParam(r))
		if err != nil {
			return nil, &httpError{404, "not found"}
		}
		items, err := s.A.DB.ListItems(op.ID)
		return map[string]any{"operation": op, "items": items}, err
	})
	H("POST /api/history/{id}/undo", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := idParam(r)
		return s.startJob("undo", "Undo", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Exec.Undo(id)
		})
	})

	// ---- safety
	H("POST /api/safety/classify", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Paths []string }
		decode(r, &b)
		out := []safety.Verdict{}
		for _, p := range b.Paths {
			out = append(out, s.A.Guard.Classify(p))
		}
		return out, nil
	})
	H("GET /api/safety", s.safetyInfo)
	H("POST /api/safety/rule", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Path  string
			Level int
			Note  string
		}
		decode(r, &b)
		if b.Path == "" || b.Level < 1 || b.Level > 4 {
			return nil, bad("choose a folder and a protection level")
		}
		_, err := s.A.DB.Exec(`INSERT INTO protected_paths(path,level,note,created_at) VALUES(?,?,?,?) ON CONFLICT(path) DO UPDATE SET level=excluded.level, note=excluded.note`, filepath.Clean(b.Path), b.Level, b.Note, store.Now())
		s.A.RefreshGuard()
		return nil, err
	})
	H("DELETE /api/safety/rule/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if s.A.Settings.Get().SafetyLock {
			return nil, bad("Turn off the Permanent Safety Lock (Settings › Safety) before removing protections you added")
		}
		_, err := s.A.DB.Exec(`DELETE FROM protected_paths WHERE id=?`, idParam(r))
		s.A.RefreshGuard()
		return nil, err
	})
	H("POST /api/safety/exclusion", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path, Note string }
		decode(r, &b)
		if b.Path == "" {
			return nil, bad("choose a folder")
		}
		_, err := s.A.DB.Exec(`INSERT OR IGNORE INTO scan_exclusions(path,note,created_at) VALUES(?,?,?)`, filepath.Clean(b.Path), b.Note, store.Now())
		s.A.RefreshGuard()
		return nil, err
	})
	H("DELETE /api/safety/exclusion/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		_, err := s.A.DB.Exec(`DELETE FROM scan_exclusions WHERE id=?`, idParam(r))
		s.A.RefreshGuard()
		return nil, err
	})
	H("POST /api/safety/personal", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Path   string
			Remove bool
		}
		decode(r, &b)
		p := filepath.Clean(b.Path)
		if !b.Remove {
			v := s.A.Guard.Classify(filepath.Join(p, "_probe_"))
			if v.Level == safety.Critical || v.Level == safety.Program {
				return nil, bad("%s can't be marked as personal: %s (Level %d)", p, v.Reason, v.Level)
			}
		}
		set, err := s.A.Settings.Update(func(st *config.Settings) {
			var out []string
			for _, x := range st.PersonalRoots {
				if !strings.EqualFold(x, p) {
					out = append(out, x)
				}
			}
			if !b.Remove {
				out = append(out, p)
			}
			st.PersonalRoots = out
		})
		s.A.RefreshGuard()
		return set, err
	})
	H("POST /api/safety/lock", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Enabled bool
			Confirm string
		}
		decode(r, &b)
		if !b.Enabled && strings.TrimSpace(b.Confirm) != "UNLOCK" {
			return nil, bad("type UNLOCK to confirm")
		}
		return s.A.Settings.Update(func(st *config.Settings) { st.SafetyLock = b.Enabled })
	})

	// ---- organizer
	H("POST /api/organizer/plan", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req organizer.Request
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return s.startJob("organize-plan", "Building preview", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Organizer.BuildPlan(ctx, req, func(n int) { rep.Set(int64(n), 0, "Reading files…") })
		})
	})
	H("POST /api/organizer/apply", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var plan organizer.Plan
		if err := decode(r, &plan); err != nil {
			return nil, err
		}
		return s.startJob("organize", "Organising files", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Organizer.Apply(ctx, &plan, false, func(d, t int, cur string) { rep.Set(int64(d), int64(t), filepath.Base(cur)) })
		})
	})
	H("GET /api/organizer/rules", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Organizer.ListRules() })
	H("POST /api/organizer/rules", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var rule organizer.Rule
		if err := decode(r, &rule); err != nil {
			return nil, err
		}
		res, err := s.A.Organizer.SaveRule(rule)
		if err != nil {
			return nil, bad("%v", err)
		}
		return res, nil
	})
	H("DELETE /api/organizer/rules/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.A.Organizer.DeleteRule(idParam(r))
	})
	H("GET /api/organizer/schedules", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Organizer.ListSchedules() })
	H("POST /api/organizer/schedules", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var sc organizer.Schedule
		if err := decode(r, &sc); err != nil {
			return nil, err
		}
		res, err := s.A.Organizer.SaveSchedule(sc)
		if err != nil {
			return nil, bad("%v", err)
		}
		return res, nil
	})
	H("DELETE /api/organizer/schedules/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.A.Organizer.DeleteSchedule(idParam(r))
	})
	H("POST /api/organizer/schedules/{id}/run", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := idParam(r)
		return s.startJob("organize", "Running schedule", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			notes := s.A.Organizer.RunDueSchedules(ctx, id)
			list, _ := s.A.Organizer.ListSchedules()
			for _, sc := range list {
				if sc.ID == id {
					return map[string]any{"result": sc.LastResult, "notes": notes}, nil
				}
			}
			return notes, nil
		})
	})
	H("GET /api/catalog", func(w http.ResponseWriter, r *http.Request) (any, error) {
		cats := map[string][]string{}
		for _, c := range catalog.CategoryOrder {
			cats[c] = catalog.Extensions(c)
		}
		return map[string]any{"order": catalog.CategoryOrder, "categories": cats, "count": catalog.Count()}, nil
	})

	// ---- renamer
	H("POST /api/renamer/preview", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req renamer.Request
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		p, err := s.A.Renamer.BuildPreview(req)
		if err != nil {
			return nil, bad("%v", err)
		}
		return p, nil
	})
	H("POST /api/renamer/apply", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req renamer.Request
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		return s.startJob("rename", "Renaming files", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Renamer.Apply(ctx, req, func(d, t int, cur string) { rep.Set(int64(d), int64(t), filepath.Base(cur)) })
		})
	})

	// ---- inventory
	H("POST /api/inventory/scan", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if id, ok := s.A.Jobs.RunningOfKind("inventory"); ok {
			j, _ := s.A.Jobs.Get(id)
			return j, nil
		}
		return s.startJob("inventory", "Scanning installed apps", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			rep.Message("Reading the list of installed apps…")
			res, err := s.A.Inventory.Scan(ctx, s.A.Settings.Get().IncludeStoreApps)
			s.A.RefreshGuard()
			return res, err
		})
	})
	H("GET /api/inventory/apps", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Inventory.Apps(r.URL.Query().Get("status"))
	})
	H("GET /api/inventory/events", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Inventory.Events(500) })
	H("GET /api/inventory/snapshots", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Inventory.Snapshots(60) })
	H("POST /api/inventory/leftovers", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.startJob("leftovers", "Looking for leftovers", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Inventory.FindLeftovers(ctx, s.A.Sys, func(p string) { rep.Message(p) })
		})
	})
	H("POST /api/inventory/uninstall", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ ID int64 }
		decode(r, &b)
		return nil, s.A.Inventory.Uninstall(b.ID)
	})

	// ---- storage
	H("GET /api/storage/drives", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Storage.Drives(s.A.Settings.Get().StorageSnapshotHrs), nil
	})
	H("POST /api/storage/analyze", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		if b.Path == "" {
			return nil, bad("choose a drive or folder")
		}
		return s.startJob("storage", "Analysing "+b.Path, func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Storage.Analyze(ctx, b.Path, 100, func(n int64, cur string) { rep.Set(n, 0, cur) })
		})
	})

	// ---- cleanup
	H("POST /api/cleanup/scan", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req cleanup.Request
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		set := s.A.Settings.Get()
		if len(req.Roots) == 0 {
			req.Roots = set.CleanupRoots
		}
		if req.DupMinBytes == 0 {
			req.DupMinBytes = set.DuplicateMinBytes
		}
		if req.LargeMB == 0 {
			req.LargeMB = set.LargeFileMB
		}
		if req.OldDays == 0 {
			req.OldDays = set.OldFileDays
		}
		if req.InstallerDays == 0 {
			req.InstallerDays = set.InstallerAgeDays
		}
		if req.TempHours == 0 {
			req.TempHours = set.TempAgeHours
		}
		return s.startJob("cleanup-scan", "Scanning for cleanup", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			s.A.RefreshGuard()
			res, err := s.A.Cleaner.Scan(ctx, req, func(m string) { rep.Message(m) })
			if err == nil {
				s.A.SetLastCleanup(res)
			}
			return res, err
		})
	})
	H("POST /api/cleanup/apply", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var req cleanup.ApplyRequest
		if err := decode(r, &req); err != nil {
			return nil, err
		}
		q := s.A.Settings.Get().QuarantineDir
		return s.startJob("cleanup", "Cleaning up", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Cleaner.Apply(ctx, req, q, func(d, t int, cur string) { rep.Set(int64(d), int64(t), filepath.Base(cur)) })
		})
	})
	H("GET /api/cleanup/last", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.LastCleanup(), nil })
	H("POST /api/cleanup/recyclebin/empty", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Confirm bool
			Root    string // one drive, e.g. D:\ (empty = every drive)
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		if !b.Confirm {
			return nil, bad("confirmation required")
		}
		info, err := winx.RecycleBinInfo()
		if err != nil {
			return nil, err
		}
		title := winx.Local("Emptied the Recycle Bin")
		if b.Root != "" {
			// never fall back to "all drives" when a named drive isn't found
			found := false
			for _, d := range info.Drives {
				if strings.EqualFold(d.Root, b.Root) {
					found, info.Items, info.Bytes = true, d.Items, d.Bytes
					title += " on " + strings.TrimSuffix(d.Root, `\`)
				}
			}
			if !found {
				return nil, bad("drive %s has no Recycle Bin", b.Root)
			}
		}
		if err := winx.EmptyRecycleBin(b.Root); err != nil {
			return nil, err
		}
		op := &store.Operation{Kind: "cleanup", Title: fmt.Sprintf("%s (%d items)", title, info.Items), Details: map[string]any{"bytes": info.Bytes}}
		if s.A.DB.CreateOperation(op, nil) == nil {
			s.A.DB.FinishOperation(op.ID, info.Bytes)
		}
		return info, nil
	})
	H("GET /api/cleanup/recyclebin", func(w http.ResponseWriter, r *http.Request) (any, error) { return winx.RecycleBinInfo() })
	H("GET /api/cleanup/quarantine", func(w http.ResponseWriter, r *http.Request) (any, error) {
		q := s.A.Settings.Get().QuarantineDir
		return map[string]any{"dir": q, "items": cleanup.ListQuarantine(q)}, nil
	})
	H("POST /api/cleanup/quarantine/purge", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Folder        string
			OlderThanDays int
			Confirm       bool
		}
		decode(r, &b)
		if !b.Confirm {
			return nil, bad("confirmation required")
		}
		n, err := cleanup.PurgeQuarantine(s.A.Settings.Get().QuarantineDir, b.OlderThanDays, b.Folder)
		return map[string]int{"purged": n}, err
	})

	// ---- startup
	H("GET /api/startup", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"entries": startup.List(), "jarvis": winx.RunAtLoginEnabled(config.AppName)}, nil
	})
	H("POST /api/startup/toggle", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			ID      string
			Enabled bool
			Ack     bool
		}
		decode(r, &b)
		if err := startup.SetEnabled(b.ID, b.Enabled, b.Ack); err != nil {
			return nil, bad("%v", err)
		}
		return nil, nil
	})

	// ---- plugins
	H("GET /api/plugins", func(w http.ResponseWriter, r *http.Request) (any, error) {
		scan, items, err := s.A.Plugins.Latest()
		return map[string]any{"scan": scan, "items": items, "locations": s.A.Plugins.Locations()}, err
	})
	H("GET /api/plugins/history", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Plugins.History() })
	H("GET /api/plugins/scan/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		scan, items, err := s.A.Plugins.ScanByID(idParam(r))
		return map[string]any{"scan": scan, "items": items}, err
	})
	H("POST /api/plugins/scan", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ IncludeBuiltIn bool }
		decode(r, &b)
		return s.startJob("plugins", "Scanning plug-ins", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			res, err := s.A.Plugins.RunScan(ctx, b.IncludeBuiltIn, func(n int, p string) { rep.Set(int64(n), 0, p) })
			s.A.RefreshGuard()
			return res, err
		})
	})
	H("POST /api/plugins/discover", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.startJob("plugins-discover", "Searching for plug-in folders", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Plugins.Discover(ctx, func(p string) { rep.Message(p) })
		})
	})
	H("POST /api/plugins/locations", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path, Host string }
		decode(r, &b)
		if err := s.A.Plugins.AddLocation(b.Path, b.Host); err != nil {
			return nil, bad("%v", err)
		}
		return nil, nil
	})
	H("DELETE /api/plugins/locations/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return nil, s.A.Plugins.RemoveLocation(idParam(r))
	})
	H("POST /api/plugins/export", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			IDs  []int64
			Path string
		}
		decode(r, &b)
		_, items, err := s.A.Plugins.Latest()
		if err != nil {
			return nil, err
		}
		if len(b.IDs) > 0 {
			want := map[int64]bool{}
			for _, id := range b.IDs {
				want[id] = true
			}
			var f []plugins.Plugin
			for _, it := range items {
				if want[it.ID] {
					f = append(f, it)
				}
			}
			items = f
		}
		path := b.Path
		if path == "" {
			path, err = winx.SaveFile(s.owner(), "Export plug-in inventory", "Jarvis plug-ins "+time.Now().Format("2006-01-02")+".csv", []winx.Filter{{Name: "CSV (Excel)", Pattern: "*.csv"}})
			if err != nil {
				return nil, err
			}
		}
		if err := plugins.ExportCSV(path, items); err != nil {
			return nil, err
		}
		return map[string]any{"path": path, "count": len(items)}, nil
	})

	// ---- wireless transfer
	H("GET /api/transfer/interfaces", func(w http.ResponseWriter, r *http.Request) (any, error) { return transfer.Interfaces(), nil })
	H("POST /api/transfer/start", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ IP string }
		decode(r, &b)
		info, err := s.A.Transfer.Start(b.IP)
		if err != nil {
			return nil, bad("%v", err)
		}
		if b.IP != "" {
			s.A.Settings.Update(func(st *config.Settings) { st.TransferInterface = b.IP })
		}
		return info, nil
	})
	H("POST /api/transfer/stop", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.A.Transfer.Stop("Ended on the PC")
		return nil, nil
	})
	H("GET /api/transfer/status", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Transfer.GetStatus(), nil })
	H("POST /api/transfer/decide", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			BatchID   string
			Accept    bool
			AcceptAll bool
		}
		decode(r, &b)
		return nil, s.A.Transfer.Decide(b.BatchID, b.Accept, b.AcceptAll)
	})
	H("POST /api/transfer/share", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Paths []string }
		decode(r, &b)
		res, err := s.A.Transfer.AddShares(b.Paths)
		if err != nil {
			return nil, bad("%v", err)
		}
		return res, nil
	})
	H("DELETE /api/transfer/share/{sid}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		s.A.Transfer.RemoveShare(r.PathValue("sid"))
		return nil, nil
	})
	H("GET /api/transfer/history", s.transferHistory)
	H("GET /api/recordings", s.recordings)
	mux.HandleFunc("GET /api/recordings/{id}/raw", s.recordingRaw)
	H("POST /api/recordings/{id}/wav", s.recordingWav)

	// ---- launcher
	H("GET /api/launcher", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Launcher.List() })
	H("POST /api/launcher", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var it launcher.Item
		if err := decode(r, &it); err != nil {
			return nil, err
		}
		res, err := s.A.Launcher.Save(it)
		if err != nil {
			return nil, bad("%v", err)
		}
		return res, nil
	})
	H("POST /api/launcher/order", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var in struct {
			IDs []int64 `json:"ids"`
		}
		if err := decode(r, &in); err != nil {
			return nil, err
		}
		return nil, s.A.Launcher.Reorder(in.IDs)
	})
	H("DELETE /api/launcher/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return nil, s.A.Launcher.Delete(idParam(r)) })
	H("POST /api/launcher/{id}/launch", func(w http.ResponseWriter, r *http.Request) (any, error) {
		if err := s.A.Launcher.Launch(idParam(r)); err != nil {
			return nil, bad("%v", err)
		}
		return nil, nil
	})
	H("GET /api/launcher/suggestions", func(w http.ResponseWriter, r *http.Request) (any, error) {
		k := s.A.Known
		return s.A.Launcher.Suggestions(s.A.Sys, []string{k.Desktop, k.Documents, k.Downloads, k.Videos, k.Pictures, k.Music}), nil
	})

	// ---- backup
	H("GET /api/backup", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Backup.List() })
	H("POST /api/backup/app", func(w http.ResponseWriter, r *http.Request) (any, error) {
		set := s.A.Settings.Get()
		return s.startJob("backup", "Backing up Jarvis data", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Backup.CreateAppBackup(ctx, set.BackupDir, set, false)
		})
	})
	H("POST /api/backup/files", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Sources []string
			Name    string
			Dest    string
		}
		decode(r, &b)
		dest := b.Dest
		if dest == "" {
			dest = s.A.Settings.Get().BackupDir
		}
		return s.startJob("backup", "Backing up files", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Backup.CreateFilesBackup(ctx, b.Sources, dest, b.Name, func(d, t int64, m string) { rep.Set(d, t, m) })
		})
	})
	H("POST /api/backup/{id}/verify", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := idParam(r)
		return s.startJob("backup-verify", "Verifying backup", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Backup.Verify(ctx, id, func(d, t int64, m string) { rep.Set(d, t, m) })
		})
	})
	H("POST /api/backup/{id}/restore", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := idParam(r)
		var b struct {
			Target  string
			Confirm bool
		}
		decode(r, &b)
		rec, err := s.A.Backup.Get(id)
		if err != nil {
			return nil, &httpError{404, err.Error()}
		}
		if rec.Kind == "app" {
			if !b.Confirm {
				return nil, bad("confirmation required")
			}
			return s.startJob("restore", "Restoring Jarvis data", func(ctx context.Context, rep jobs.Reporter) (any, error) {
				return map[string]string{"restored": rec.Path}, s.A.RestoreAppData(ctx, rec.Path)
			})
		}
		return s.startJob("restore", "Restoring files", func(ctx context.Context, rep jobs.Reporter) (any, error) {
			return s.A.Backup.RestoreFiles(ctx, id, b.Target, func(d, t int64, m string) { rep.Set(d, t, m) })
		})
	})
	H("DELETE /api/backup/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		rec, err := s.A.Backup.Get(idParam(r))
		if err != nil {
			return nil, &httpError{404, err.Error()}
		}
		if rec.Exists {
			if err := winx.RecycleFiles([]string{rec.Path}); err != nil {
				return nil, err
			}
		}
		return nil, s.A.Backup.Forget(rec.ID)
	})
	H("POST /api/backup/import", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct{ Path string }
		decode(r, &b)
		res, err := backup.VerifyFile(r.Context(), b.Path, nil)
		if err != nil {
			return nil, bad("%v", err)
		}
		return map[string]string{"result": res}, nil
	})

	// ---- dashboard & search
	H("GET /api/dashboard", s.dashboard)
	H("GET /api/search", s.search)

	// ---- finance (1.1.0)
	s.financeRoutes(mux)
	s.v5Routes(mux)
	s.controlRoutes(mux)
	s.extraRoutes(mux)

	return s.guard(mux)
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) (any, error) {
	a := s.A
	set := a.Settings.Get()
	set.StartWithWindows = winx.RunAtLoginEnabled(config.AppName)
	return map[string]any{
		"app": config.AppName, "version": config.Version, "settings": set, "paths": a.Paths, "known": a.Known, "sys": a.Sys,
		"isAdmin": winx.IsAdmin(), "notices": a.Notices, "extensions": catalog.Count(), "startWithWindows": winx.RunAtLoginEnabled(config.AppName),
		"platform": runtimeOS(), "canQuit": s.Quit != nil,
	}, nil
}

func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request) (any, error) {
	var in config.Settings
	if err := decode(r, &in); err != nil {
		return nil, err
	}
	cur := s.A.Settings.Get()
	in.SafetyLock = cur.SafetyLock // only changed via /api/safety/lock
	if in.QuarantineDir != cur.QuarantineDir {
		if v := s.A.Guard.Classify(filepath.Join(in.QuarantineDir, "_probe_")); v.Level == safety.Critical {
			return nil, bad("quarantine folder can't be inside a protected system location")
		}
	}
	res, err := s.A.Settings.Save(in)
	if err != nil {
		return nil, err
	}
	s.A.RefreshGuard()
	return res, nil
}

func (s *Server) safetyInfo(w http.ResponseWriter, r *http.Request) (any, error) {
	type row struct {
		ID    int64  `json:"id"`
		Path  string `json:"path"`
		Level int    `json:"level,omitempty"`
		Note  string `json:"note"`
	}
	var custom, excl []row
	rows, err := s.A.DB.Query(`SELECT id,path,level,note FROM protected_paths ORDER BY path`)
	if err == nil {
		for rows.Next() {
			var x row
			rows.Scan(&x.ID, &x.Path, &x.Level, &x.Note)
			custom = append(custom, x)
		}
		rows.Close()
	}
	rows, err = s.A.DB.Query(`SELECT id,path,note FROM scan_exclusions ORDER BY path`)
	if err == nil {
		for rows.Next() {
			var x row
			rows.Scan(&x.ID, &x.Path, &x.Note)
			excl = append(excl, x)
		}
		rows.Close()
	}
	if custom == nil {
		custom = []row{}
	}
	if excl == nil {
		excl = []row{}
	}
	return map[string]any{"builtin": s.A.Guard.BuiltinRules(), "custom": custom, "exclusions": excl,
		"personal": s.A.Settings.Get().PersonalRoots, "lock": s.A.Settings.Get().SafetyLock}, nil
}

func (s *Server) transferHistory(w http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := s.A.DB.Query(`SELECT id,session_id,direction,kind,file_name,rel_path,size,sha256,status,error,dest_path,started_at,COALESCE(finished_at,''),client_ip FROM transfers ORDER BY id DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, size int64
		var sid, dir, kind, name, rel, sha, status, er, dest, st, fin, ip string
		rows.Scan(&id, &sid, &dir, &kind, &name, &rel, &size, &sha, &status, &er, &dest, &st, &fin, &ip)
		out = append(out, map[string]any{"id": id, "sessionId": sid, "direction": dir, "kind": kind, "name": name, "relPath": rel, "size": size,
			"sha256": sha, "status": status, "error": er, "path": dest, "startedAt": st, "finishedAt": fin, "clientIp": ip})
	}
	return out, nil
}

func (s *Server) recordings(w http.ResponseWriter, r *http.Request) (any, error) {
	rows, err := s.A.DB.Query(`SELECT id,file_name,path,format,size,duration_ms,sample_rate,source,created_at,converted_path FROM recordings ORDER BY id DESC LIMIT 300`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, size, dur int64
		var rate int
		var name, path, format, source, created, conv string
		rows.Scan(&id, &name, &path, &format, &size, &dur, &rate, &source, &created, &conv)
		_, e1 := os.Stat(path)
		out = append(out, map[string]any{"id": id, "name": name, "path": path, "format": format, "size": size, "durationMs": dur, "sampleRate": rate,
			"source": source, "createdAt": created, "convertedPath": conv, "exists": e1 == nil})
	}
	return out, nil
}

func (s *Server) recordingPath(id int64) (string, error) {
	var p string
	if err := s.A.DB.QueryRow(`SELECT path FROM recordings WHERE id=?`, id).Scan(&p); err != nil {
		return "", &httpError{404, "recording not found"}
	}
	return p, nil
}

// recordingRaw serves a recording to the desktop UI (for playback and WAV conversion).
func (s *Server) recordingRaw(w http.ResponseWriter, r *http.Request) {
	p, err := s.recordingPath(idParam(r))
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": err.Error()})
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "file missing: " + p})
		return
	}
	defer f.Close()
	fi, _ := f.Stat()
	http.ServeContent(w, r, filepath.Base(p), fi.ModTime(), f)
}

// recordingWav saves a WAV produced by the desktop's decoder next to the original.
func (s *Server) recordingWav(w http.ResponseWriter, r *http.Request) (any, error) {
	id := idParam(r)
	src, err := s.recordingPath(id)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 12)
	body := io.LimitReader(r.Body, 4<<30)
	if _, err := io.ReadFull(body, head); err != nil || string(head[0:4]) != "RIFF" || string(head[8:12]) != "WAVE" {
		return nil, bad("the converted audio isn't a valid WAV file")
	}
	dst := fsops.UniquePath(strings.TrimSuffix(src, filepath.Ext(src)) + ".wav")
	if d := s.A.Guard.Check(safety.ActWriteInto, dst, safety.Mode{Feature: "transfer", AckLevel4: true}); !d.Allowed {
		return nil, bad("%s", d.Message)
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	out.Write(head)
	_, err = io.Copy(out, body)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dst)
		return nil, err
	}
	dur, rate, ok := transfer.WavInfo(dst)
	if !ok {
		os.Remove(dst)
		return nil, bad("the converted WAV couldn't be read back")
	}
	s.A.DB.Exec(`UPDATE recordings SET converted_path=? WHERE id=?`, dst, id)
	fi, _ := os.Stat(dst)
	return map[string]any{"path": dst, "durationMs": dur, "sampleRate": rate, "size": fi.Size()}, nil
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) (any, error) {
	a := s.A
	out := map[string]any{}
	out["drives"] = a.Storage.Drives(a.Settings.Get().StorageSnapshotHrs)
	out["system"] = winx.GetSystemInfo()
	ops, _ := a.DB.ListOperations("", 12)
	out["recentOps"] = ops
	var opsWeek, filesWeek int
	a.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(succeeded),0) FROM operations WHERE created_at >= ? AND kind IN ('organize','rename','cleanup','restore')`, store.FormatTime(time.Now().AddDate(0, 0, -7))).Scan(&opsWeek, &filesWeek)
	out["week"] = map[string]int{"operations": opsWeek, "files": filesWeek}
	evs, _ := a.Inventory.Events(60)
	var installed, removed []any
	for _, e := range evs {
		if e.Source == "Windows Installer log" {
			continue
		}
		if e.Event == "installed" && len(installed) < 6 {
			installed = append(installed, e)
		}
		if e.Event == "uninstalled" && len(removed) < 6 {
			removed = append(removed, e)
		}
	}
	out["recentInstalled"], out["recentRemoved"] = installed, removed
	var appCount int
	a.DB.QueryRow(`SELECT COUNT(*) FROM apps WHERE status='installed'`).Scan(&appCount)
	snaps, _ := a.Inventory.Snapshots(1)
	var last any
	if len(snaps) > 0 {
		last = snaps[0]
	}
	out["apps"] = map[string]any{"count": appCount, "lastScan": last}
	scan, items, _ := a.Plugins.Latest()
	byHost := map[string]int{}
	for _, it := range items {
		if it.Kind == "plugin" || it.Kind == "extension" {
			byHost[it.Host]++
		}
	}
	out["plugins"] = map[string]any{"scan": scan, "byHost": byHost, "total": len(items)}
	var lastCleanup json.RawMessage
	if found, _ := a.DB.GetSetting("cleanup.lastSummary", &lastCleanup); found {
		out["cleanup"] = lastCleanup
	}
	if rb, err := winx.RecycleBinInfo(); err == nil {
		out["recycleBin"] = rb
	}
	q := cleanup.ListQuarantine(a.Settings.Get().QuarantineDir)
	var qBytes int64
	for _, x := range q {
		qBytes += x.Size
	}
	out["quarantine"] = map[string]any{"batches": len(q), "bytes": qBytes}
	var tCount, tBytes int64
	a.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(size),0) FROM transfers WHERE started_at >= ? AND status='done'`, store.FormatTime(time.Now().AddDate(0, 0, -7))).Scan(&tCount, &tBytes)
	out["transfers"] = map[string]any{"week": tCount, "weekBytes": tBytes, "active": a.Transfer.GetStatus().Session}
	recs, _ := s.recordings(w, r)
	if list, ok := recs.([]map[string]any); ok && len(list) > 5 {
		recs = list[:5]
	}
	out["recordings"] = recs
	launch, _ := a.Launcher.List()
	if len(launch) > 10 {
		launch = launch[:10]
	}
	out["launcher"] = launch
	backups, _ := a.Backup.List()
	if len(backups) > 0 {
		out["lastBackup"] = backups[0]
	}
	health := []map[string]string{}
	for _, d := range a.Storage.Drives(24) {
		if d.Ready && d.Type == "fixed" && d.Total > 0 && float64(d.Free)/float64(d.Total) < 0.1 {
			health = append(health, map[string]string{"level": "warning", "text": fmt.Sprintf("Drive %s is %.0f%% full", d.Root, d.Percent)})
		}
	}
	if res, err := a.DB.IntegrityCheck(); err != nil || res != "ok" {
		health = append(health, map[string]string{"level": "error", "text": "Database integrity check failed — restore from a backup in Backup & Restore"})
	}
	if len(backups) == 0 {
		health = append(health, map[string]string{"level": "info", "text": "No backup of Jarvis data yet"})
	}
	out["health"] = health
	return out, nil
}

func runtimeOS() string { return goos }

func (s *Server) search(w http.ResponseWriter, r *http.Request) (any, error) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	type hit struct {
		Kind   string `json:"kind"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
		Page   string `json:"page"`
		ID     any    `json:"id,omitempty"`
		Path   string `json:"path,omitempty"`
	}
	out := []hit{}
	if len(q) < 2 {
		return out, nil
	}
	match := func(v ...string) bool {
		for _, x := range v {
			if strings.Contains(strings.ToLower(x), q) {
				return true
			}
		}
		return false
	}
	if items, err := s.A.Launcher.List(); err == nil {
		for _, it := range items {
			if match(it.Name, it.Target) {
				out = append(out, hit{"launcher", it.Name, it.Target, "launcher", it.ID, it.Target})
			}
		}
	}
	if apps, err := s.A.Inventory.Apps(""); err == nil {
		n := 0
		for _, a := range apps {
			if match(a.Name, a.Publisher) && n < 15 {
				st := a.Version
				if a.Status == "removed" {
					st += " · uninstalled"
				}
				out = append(out, hit{"app", a.Name, strings.TrimSpace(a.Publisher + " " + st), "inventory", a.ID, a.InstallLocation})
				n++
			}
		}
	}
	if _, items, err := s.A.Plugins.Latest(); err == nil {
		n := 0
		for _, p := range items {
			if match(p.Name, p.Vendor, p.Host) && n < 15 {
				out = append(out, hit{"plugin", p.Name, p.Host + " · " + p.Format, "plugins", p.ID, p.Path})
				n++
			}
		}
	}
	if ops, err := s.A.DB.ListOperations("", 300); err == nil {
		n := 0
		for _, o := range ops {
			if match(o.Title) && n < 10 {
				out = append(out, hit{"history", o.Title, o.CreatedAt, "history", o.ID, ""})
				n++
			}
		}
	}
	if recs, err := s.recordings(w, r); err == nil {
		for _, rc := range recs.([]map[string]any) {
			if match(fmt.Sprint(rc["name"])) {
				out = append(out, hit{"recording", fmt.Sprint(rc["name"]), fmt.Sprint(rc["path"]), "transfer", rc["id"], fmt.Sprint(rc["path"])})
			}
		}
	}
	if items, err := s.A.Library.List(library.Filter{Query: q, Limit: 10}); err == nil {
		for _, it := range items {
			out = append(out, hit{Kind: it.Kind, Title: it.Title, Detail: strings.TrimSpace("Library · " + strings.Join(it.Tags, ", ")), Page: "library", ID: it.ID})
		}
	}
	for _, f := range financeSearch(s, q) {
		out = append(out, hit{Kind: f["kind"].(string), Title: f["title"].(string), Detail: f["detail"].(string), Page: f["page"].(string), ID: f["id"]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.HasPrefix(strings.ToLower(out[i].Title), q) && !strings.HasPrefix(strings.ToLower(out[j].Title), q)
	})
	if len(out) > 60 {
		out = out[:60]
	}
	return out, nil
}
