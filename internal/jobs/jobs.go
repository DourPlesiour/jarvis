// Package jobs runs long tasks (scans, hashing, backups) in the background
// with progress reporting and cancellation, so the interface never freezes.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"runtime/debug"
	"sync"
	"time"
)

// Status values.
const (
	Running   = "running"
	Done      = "done"
	Failed    = "failed"
	Cancelled = "cancelled"
)

// Progress is reported by a running job.
type Progress struct {
	Done    int64  `json:"done"`
	Total   int64  `json:"total"`
	Message string `json:"message"`
}

// Job is a background task.
type Job struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Title     string    `json:"title"`
	Status    string    `json:"status"`
	Progress  Progress  `json:"progress"`
	Result    any       `json:"result,omitempty"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt,omitempty"`
}

type entry struct {
	mu     sync.Mutex
	job    Job
	cancel context.CancelFunc
}

// Reporter lets a job report progress.
type Reporter struct{ j *entry }

// Set replaces progress values.
func (r Reporter) Set(done, total int64, msg string) {
	r.j.mu.Lock()
	r.j.job.Progress = Progress{Done: done, Total: total, Message: msg}
	r.j.mu.Unlock()
}

// Message updates only the message.
func (r Reporter) Message(msg string) {
	r.j.mu.Lock()
	r.j.job.Progress.Message = msg
	r.j.mu.Unlock()
}

// Add increments the done counter.
func (r Reporter) Add(n int64, msg string) {
	r.j.mu.Lock()
	r.j.job.Progress.Done += n
	if msg != "" {
		r.j.job.Progress.Message = msg
	}
	r.j.mu.Unlock()
}

// Manager tracks jobs.
type Manager struct {
	mu   sync.Mutex
	jobs map[string]*entry
	// OnFinish is called when any job ends (used to refresh caches).
	OnFinish func(Job)
}

// NewManager creates an empty manager.
func NewManager() *Manager { return &Manager{jobs: map[string]*entry{}} }

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Start launches fn in the background and returns the job immediately.
func (m *Manager) Start(kind, title string, fn func(ctx context.Context, r Reporter) (any, error)) Job {
	ctx, cancel := context.WithCancel(context.Background())
	j := &entry{job: Job{ID: newID(), Kind: kind, Title: title, Status: Running, StartedAt: time.Now()}, cancel: cancel}
	m.mu.Lock()
	m.jobs[j.job.ID] = j
	m.gcLocked()
	m.mu.Unlock()
	go func() {
		var res any
		var err error
		func() {
			defer func() {
				if p := recover(); p != nil {
					err = fmt.Errorf("internal error: %v", p)
					fmt.Printf("job %s panic: %v\n%s", kind, p, debug.Stack())
				}
			}()
			res, err = fn(ctx, Reporter{j})
		}()
		j.mu.Lock()
		j.job.EndedAt = time.Now()
		j.job.Result = res
		switch {
		case ctx.Err() != nil:
			j.job.Status = Cancelled
			if err != nil && err != context.Canceled {
				j.job.Error = err.Error()
			}
		case err != nil:
			j.job.Status, j.job.Error = Failed, err.Error()
		default:
			j.job.Status = Done
		}
		snap := j.job
		j.mu.Unlock()
		cancel()
		if m.OnFinish != nil {
			m.OnFinish(snap)
		}
	}()
	return j.job
}

// Get returns a snapshot of a job.
func (m *Manager) Get(id string) (Job, bool) {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if !ok {
		return Job{}, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.job, true
}

// Cancel requests cancellation.
func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	j, ok := m.jobs[id]
	m.mu.Unlock()
	if ok && j.cancel != nil {
		j.cancel()
	}
	return ok
}

// Active lists running jobs (without results).
func (m *Manager) Active() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Job{}
	for _, j := range m.jobs {
		j.mu.Lock()
		if j.job.Status == Running {
			c := j.job
			c.Result = nil
			out = append(out, c)
		}
		j.mu.Unlock()
	}
	return out
}

// RunningOfKind returns a running job of the given kind, if any.
func (m *Manager) RunningOfKind(kind string) (string, bool) {
	for _, j := range m.Active() {
		if j.Kind == kind {
			return j.ID, true
		}
	}
	return "", false
}

// gcLocked forgets finished jobs older than 30 minutes.
func (m *Manager) gcLocked() {
	cut := time.Now().Add(-30 * time.Minute)
	for id, j := range m.jobs {
		j.mu.Lock()
		old := j.job.Status != Running && j.job.EndedAt.Before(cut)
		j.mu.Unlock()
		if old {
			delete(m.jobs, id)
		}
	}
}
