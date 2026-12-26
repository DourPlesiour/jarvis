package api

import (
	"bytes"
	"errors"
	"net/http"
	"time"

	"jarvis/internal/finance"
	"jarvis/internal/library"
	"jarvis/internal/store"
)

// extraRoutes registers sharing between ledgers, the Library, breaks and
// notifications.
func (s *Server) extraRoutes(mux *http.ServeMux) {
	H := func(pattern string, fn ctxHandler) { mux.HandleFunc(pattern, s.h(fn)) }
	F := func(pattern string, fn finHandler) { mux.HandleFunc(pattern, s.fh(false, fn)) }

	// ---- personal <-> business
	F("GET /api/finance/between", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Finance.Between(), nil })
	F("POST /api/finance/transactions/move", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			IDs        []int64
			Env        string
			CategoryID int64
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return s.A.Finance.MoveTransactions(b.IDs, b.Env, b.CategoryID)
	})
	F("POST /api/finance/transactions/{id}/split", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b finance.SplitInput
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		b.ID = idParam(r)
		return s.A.Finance.SplitTransaction(b)
	})
	F("POST /api/finance/transactions/{id}/join", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return s.A.Finance.JoinSplit(idParam(r))
	})

	// ---- library
	lib := func() *library.Service { return s.A.Library }
	wrap := func(v any, err error) (any, error) {
		var e *library.Error
		if errors.As(err, &e) {
			return nil, bad("%s", e.Error())
		}
		return v, err
	}
	H("GET /api/library", func(w http.ResponseWriter, r *http.Request) (any, error) {
		items, err := lib().List(library.Filter{Kind: qs(r, "kind"), Tag: qs(r, "tag"), Query: qs(r, "q"), Trash: qs(r, "trash") == "1"})
		if err != nil {
			return nil, err
		}
		sum, err := lib().Summary()
		return map[string]any{"items": items, "summary": sum}, err
	})
	H("GET /api/library/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return wrap(lib().Get(idParam(r))) })
	H("POST /api/library", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var it library.Item
		if err := decode(r, &it); err != nil {
			return nil, err
		}
		return wrap(lib().Save(it))
	})
	H("POST /api/library/import", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var b struct {
			Paths []string
			Kind  string
		}
		if err := decode(r, &b); err != nil {
			return nil, err
		}
		return wrap(lib().Import(b.Paths, b.Kind))
	})
	H("GET /api/library/export", func(w http.ResponseWriter, r *http.Request) (any, error) {
		var buf bytes.Buffer
		if err := lib().Export(&buf); err != nil {
			return nil, err
		}
		sendFile(w, "Jarvis Library "+time.Now().Format("2006-01-02")+".zip", "application/zip", buf.Bytes(), false)
		return errWritten, nil
	})
	H("GET /api/library/{id}/file", func(w http.ResponseWriter, r *http.Request) (any, error) {
		it, err := lib().Get(idParam(r))
		if err != nil {
			return wrap(nil, err)
		}
		sendFile(w, library.FileName(it.Title)+".md", "text/markdown; charset=utf-8", []byte(it.Body), false)
		return errWritten, nil
	})
	H("POST /api/library/{id}/{act}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		id := idParam(r)
		switch r.PathValue("act") {
		case "used":
			return nil, lib().Used(id)
		case "restore":
			return nil, lib().Restore(id)
		case "favourite":
			var b struct{ On bool }
			if err := decode(r, &b); err != nil {
				return nil, err
			}
			return nil, lib().SetFavourite(id, b.On)
		}
		return nil, &httpError{404, "unknown action"}
	})
	H("DELETE /api/library/{id}", func(w http.ResponseWriter, r *http.Request) (any, error) { return wrap(nil, lib().Delete(idParam(r))) })

	// ---- breaks
	H("GET /api/breaks", func(w http.ResponseWriter, r *http.Request) (any, error) { return s.A.Breaks.Status(), nil })
	H("POST /api/breaks/{act}", func(w http.ResponseWriter, r *http.Request) (any, error) {
		switch r.PathValue("act") {
		case "now":
			s.A.Breaks.TakeNow()
		case "skip":
			s.A.Breaks.Skip()
		case "resume":
			s.A.Breaks.Pause(0)
		case "pause":
			var b struct{ Minutes int }
			if err := decode(r, &b); err != nil {
				return nil, err
			}
			if b.Minutes < 1 || b.Minutes > 24*60 {
				return nil, bad("choose how long to pause")
			}
			s.A.Breaks.Pause(time.Duration(b.Minutes) * time.Minute)
		default:
			return nil, &httpError{404, "unknown action"}
		}
		return s.A.Breaks.Status(), nil
	})

	// ---- notifications
	H("GET /api/notes", func(w http.ResponseWriter, r *http.Request) (any, error) {
		return map[string]any{"notes": s.A.Notes(), "now": store.Now()}, nil
	})
	H("DELETE /api/notes", func(w http.ResponseWriter, r *http.Request) (any, error) { s.A.ClearNotes(); return nil, nil })
	H("POST /api/chime", func(w http.ResponseWriter, r *http.Request) (any, error) { s.A.Chime("end"); return nil, nil })
}
