package embedded

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Options selects memory-only history by default. Directory must be a private
// application-owned directory, with one runtime per directory.
type Options struct {
	Directory string
	Retain    int
}
type Event struct {
	At                          time.Time
	Session, Capability, Reason string
	Bytes                       int
	PolicyVersion               uint64 `json:",omitempty"`
}
type history struct {
	dir      string
	unlock   func() error
	syncFile func(*os.File) error
	limit    int
	events   []Event
}
type snapshot struct {
	Version int
	Events  []Event
	Digest  string
}

var errStorage = errors.New("audit store unavailable or invalid")

func checksum(events []Event) string {
	b, _ := json.Marshal(events)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func openHistory(opts Options) (*history, error) {
	if opts.Retain == 0 {
		opts.Retain = 512
	}
	if opts.Retain < 1 || opts.Retain > 10000 {
		return nil, invalid
	}
	h := &history{dir: opts.Directory, limit: opts.Retain, syncFile: (*os.File).Sync}
	if h.dir == "" {
		return h, nil
	}
	abs, err := filepath.Abs(h.dir)
	if err != nil {
		return nil, errStorage
	}
	h.dir = abs
	if os.MkdirAll(h.dir, 0700) != nil {
		return nil, errStorage
	}
	info, err := os.Lstat(h.dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errStorage
	}
	lock := filepath.Join(h.dir, "writer.lock")
	h.unlock, err = lockHistory(lock)
	if err != nil {
		return nil, errStorage
	}
	if err := h.load(); err != nil {
		h.unlock()
		return nil, err
	}
	return h, nil
}

func (h *history) load() error {
	path := filepath.Join(h.dir, "events.json")
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8<<20 {
		return errStorage
	}
	data, err := os.ReadFile(path)
	var saved snapshot
	if err != nil || json.Unmarshal(data, &saved) != nil || len(saved.Events) > 10000 || saved.Digest != checksum(saved.Events) {
		return errStorage
	}
	switch saved.Version {
	case 1:
		// v1 lacked policy attribution. Keep its revision unknown on upgrade.
		for i := range saved.Events {
			saved.Events[i].PolicyVersion = 0
		}
	case 2:
	default:
		return errStorage
	}
	h.events = saved.Events[max(0, len(saved.Events)-h.limit):]
	return nil
}
func (r *Runtime) record(now time.Time, id, capability, reason string, size int) {
	h := r.audit
	if id != "" {
		digest := sha256.Sum256([]byte(id))
		id = hex.EncodeToString(digest[:12])
	}
	if len(h.events) == h.limit {
		h.events = h.events[1:]
	}
	h.events = append(h.events, Event{now.UTC(), id, capability, reason, size, r.version})
}
func (r *Runtime) History() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.audit.events)
}
func (r *Runtime) Flush() error {
	r.ioMu.Lock()
	defer r.ioMu.Unlock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return errStorage
	}
	h := *r.audit
	h.events = slices.Clone(h.events)
	r.mu.Unlock()
	return h.save()
}
func (r *Runtime) ClearHistory() error {
	r.ioMu.Lock()
	defer r.ioMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return errStorage
	}
	h := *r.audit
	h.events = nil
	if err := h.save(); err != nil {
		return err
	}
	r.audit.events = nil
	return nil
}
func (h *history) save() error {
	if h.dir == "" {
		return nil
	}
	f, err := os.CreateTemp(h.dir, ".pending-")
	if err != nil {
		return errStorage
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(snapshot{2, h.events, checksum(h.events)})
	if err == nil {
		err = h.syncFile(f)
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errStorage
	}
	if os.Rename(f.Name(), filepath.Join(h.dir, "events.json")) != nil {
		return errStorage
	}
	dir, err := os.Open(h.dir)
	if err != nil {
		return errStorage
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return errStorage
	}
	return nil
}
func (h *history) close() error {
	if h.dir == "" {
		return nil
	}
	err := h.save()
	if h.unlock() != nil {
		return errStorage
	}
	return err
}
