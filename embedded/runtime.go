package embedded

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"maps"
	"slices"
	"sync"
	"time"
)

type Grant struct {
	ID                         string
	Identity                   Identity
	Version                    uint64
	Scope                      []Target
	Limits                     Limits
	Created, Expires, LastUsed time.Time
	Requests, Bytes            int
	Revoked                    bool
}
type session struct {
	Grant
	ctx    context.Context
	stop   context.CancelFunc
	window time.Time
	rate   int
}
type proposal struct {
	who     Identity
	scope   []Target
	limits  Limits
	until   time.Time
	version uint64
}
type Runtime struct {
	mu      sync.Mutex
	ioMu    sync.Mutex
	readers map[string]Adapter
	version uint64
	rules   map[Target]Rule
	grants  map[string]*session
	pending map[string]proposal
	audit   *history
	now     func() time.Time
	closed  bool
}

func New(p Policy, readers map[string]Adapter, opts Options) (*Runtime, error) {
	rules, err := compile(p, readers)
	if err != nil {
		return nil, err
	}
	h, err := openHistory(opts)
	if err != nil {
		return nil, err
	}
	return &Runtime{readers: maps.Clone(readers), rules: rules, version: p.Version, grants: make(map[string]*session), pending: make(map[string]proposal), audit: h, now: time.Now}, nil
}

func nonce() string {
	var b [24]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Request returns a short-lived proposal ID and whether the host should show a
// new prompt. Only the trusted UI can pass that ID to Approve or Reject.
func (r *Runtime) Request(w Identity, scope []Target, l Limits) (id string, prompt bool, d Decision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || !valid(w.Actor, w.App, w.Account, w.Client, w.Project, w.Session) {
		return "", false, reauth
	}
	if l.TTL <= 0 || l.TTL > 24*time.Hour || l.Idle < 0 || l.Idle > l.TTL || l.Requests < 1 || l.Bytes < 2 || l.PerMinute < 0 || len(scope) == 0 || len(scope) > 256 {
		return "", false, denied
	}
	seen := make(map[Target]bool)
	for _, t := range scope {
		rule, ok := r.rules[t]
		if !ok || rule.Deny || t.Project != w.Project || seen[t] {
			return "", false, denied
		}
		seen[t] = true
	}
	now := r.now()
	for k, p := range r.pending {
		if !now.Before(p.until) {
			delete(r.pending, k)
			continue
		}
		if p.who == w && p.limits == l && len(scope) == len(p.scope) {
			same := true
			for _, t := range p.scope {
				if !seen[t] {
					same = false
					break
				}
			}
			if same {
				return k, false, ask
			}
		}
	}
	if len(r.pending) >= 256 {
		return "", false, limited
	}
	id = nonce()
	r.pending[id] = proposal{w, slices.Clone(scope), l, now.Add(time.Minute), r.version}
	return id, true, ask
}

func (r *Runtime) Reject(id string) { r.mu.Lock(); defer r.mu.Unlock(); delete(r.pending, id) }

func (r *Runtime) Approve(id string) (Grant, Decision) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.pending[id]
	delete(r.pending, id)
	now := r.now()
	if r.closed || !ok || p.version != r.version || !now.Before(p.until) {
		return Grant{}, reauth
	}
	for key, s := range r.grants {
		if s.Revoked || !s.live(now) {
			s.stop()
			delete(r.grants, key)
		}
	}
	if len(r.grants) >= 1024 {
		return Grant{}, limited
	}
	g := Grant{ID: nonce(), Identity: p.who, Scope: p.scope, Version: r.version, Limits: p.limits, Created: now, Expires: now.Add(p.limits.TTL), LastUsed: now}
	ctx, cancel := context.WithCancel(context.Background())
	r.grants[g.ID] = &session{Grant: g, ctx: ctx, stop: cancel, window: now}
	r.record(now, g.ID, "", "approved", 0)
	g.Scope = slices.Clone(g.Scope)
	return g, allowed
}

func (s *session) live(now time.Time) bool {
	return !now.Before(s.LastUsed) && now.Before(s.Expires) && (s.Limits.Idle == 0 || now.Before(s.LastUsed.Add(s.Limits.Idle)))
}

func (r *Runtime) Active() []Grant {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Grant
	now := r.now()
	for _, s := range r.grants {
		if !s.live(now) {
			s.stop()
			continue
		}
		if s.ctx.Err() == nil {
			g := s.Grant
			g.Scope = slices.Clone(g.Scope)
			out = append(out, g)
		}
	}
	return out
}

func (r *Runtime) Revoke(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.grants[id]; s != nil && !s.Revoked && !r.closed {
		for key, p := range r.pending {
			if p.who == s.Identity {
				delete(r.pending, key)
			}
		}
		s.Revoked = true
		s.stop()
		r.record(r.now(), id, "", "revoked", 0)
	}
}

// Disconnect invalidates every grant and pending prompt on one authenticated
// channel. The host assigns a new session identity on reconnect.
func (r *Runtime) Disconnect(w Identity) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, p := range r.pending {
		if p.who == w {
			delete(r.pending, id)
		}
	}
	for id, s := range r.grants {
		if s.Identity == w {
			s.stop()
			delete(r.grants, id)
			r.record(r.now(), id, "", "disconnected", 0)
		}
	}
}

// Reset ends all sessions and outstanding approvals, including on sleep or sign-out.
func (r *Runtime) Reset() { r.mu.Lock(); defer r.mu.Unlock(); r.reset() }
func (r *Runtime) reset() {
	for id, s := range r.grants {
		s.stop()
		r.record(r.now(), id, "", "session_ended", 0)
	}
	clear(r.grants)
	clear(r.pending)
}

func (r *Runtime) Update(p Policy) error {
	rules, err := compile(p, r.readers)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || p.Version <= r.version {
		return invalid
	}
	r.reset()
	r.rules = rules
	r.version = p.Version
	return nil
}

// Simulate consumes no budget, writes no evidence and never calls an adapter.
func (r *Runtime) Simulate(w Identity, id string, t Target) Decision {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.check(w, id, t, r.now(), false)
}

func (r *Runtime) check(w Identity, id string, t Target, now time.Time, delivery bool) Decision {
	s := r.grants[id]
	if r.closed || s == nil || s.Identity != w || s.Version != r.version {
		return reauth
	}
	if s.Revoked {
		return revoked
	}
	if !s.live(now) || s.ctx.Err() != nil {
		return expired
	}
	rule, ok := r.rules[t]
	if !ok || rule.Deny || t.Project != w.Project {
		return denied
	}
	if !slices.Contains(s.Scope, t) {
		return ask
	}
	if !delivery {
		if s.Requests >= s.Limits.Requests || s.Bytes >= s.Limits.Bytes {
			return exhausted
		}
		if s.Limits.PerMinute > 0 && now.Sub(s.window) < time.Minute && s.rate >= s.Limits.PerMinute {
			return limited
		}
	}
	return allowed
}

// Execute reserves one request before dispatch. A second check gates delivery,
// including concurrent reads competing for the last bytes of a grant.
func (r *Runtime) Execute(parent context.Context, w Identity, id string, t Target) Result {
	r.mu.Lock()
	now := r.now()
	d := r.check(w, id, t, now, false)
	if parent.Err() != nil {
		d = canceled
	}
	if d != allowed {
		if !r.closed {
			if session := r.grants[id]; session != nil && session.Identity == w {
				r.record(now, id, "", d.Reason, 0)
			} else {
				r.record(now, "", "", d.Reason, 0)
			}
		}
		r.mu.Unlock()
		return Result{Decision: d}
	}
	s := r.grants[id]
	if now.Sub(s.window) >= time.Minute {
		s.window = now
		s.rate = 0
	}
	s.Requests++
	s.rate++
	s.LastUsed = now
	rule := r.rules[t]
	timeout := min(time.Duration(rule.TimeoutMS)*time.Millisecond, s.Expires.Sub(now))
	if s.Limits.Idle > 0 {
		timeout = min(timeout, s.Limits.Idle)
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	r.mu.Unlock()

	var result Result
	var size int
	if ctx.Err() == nil && s.ctx.Err() == nil {
		result, size = read(ctx, w, rule, r.readers[t.Capability])
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now = r.now()
	d = r.check(w, id, t, now, true)
	switch {
	case d != allowed:
	case ctx.Err() != nil:
		d = canceled
	case result.Decision != allowed:
		d = result.Decision
	case size > s.Limits.Bytes-s.Bytes:
		d = exhausted
	default:
		s.Bytes += size
	}
	if d != allowed {
		result = Result{Decision: d}
		size = 0
	}
	if !r.closed {
		r.record(now, id, t.Capability, d.Reason, size)
	}
	return result
}

func (r *Runtime) Close() error {
	r.ioMu.Lock()
	defer r.ioMu.Unlock()
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return nil
	}
	r.closed = true
	r.reset()
	r.mu.Unlock()
	return r.audit.close()
}
