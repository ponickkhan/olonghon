// Package embedded mediates bounded read operations for trusted application hosts.
package embedded

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Identity comes from a trusted host session, never from an agent request.
type Identity struct{ Actor, App, Client, Account, Project, Session string }

// Target describes one immutable host binding. Revision covers the underlying
// connection and selector (for example a directory or a database view).
type Target struct{ Project, Kind, ID, Revision, Capability string }

type Rule struct {
	Target                 Target
	Deny                   bool
	Classification         string
	Fields                 []string `json:",omitempty"`
	Mask                   []string `json:",omitempty"`
	Rows, Bytes, TimeoutMS int
}
type Policy struct {
	Version uint64
	Rules   []Rule
}
type Row map[string]string

// Read must use the pinned resource, honor cancellation, and return owned rows.
// Validate is a mandatory host check on every projected, masked row.
type Adapter struct {
	Read     func(context.Context, Identity, Target) ([]Row, error)
	Validate func(Target, Row) bool
}

type Decision struct{ Outcome, Reason, Explanation string }

var (
	allowed    = Decision{"ALLOW", "authorized", "The active grant covers this read."}
	ask        = Decision{"REQUIRE_APPROVAL", "scope_required", "Ask the host to approve this scope."}
	denied     = Decision{"DENY", "outside_policy", "This resource or capability is outside policy."}
	reauth     = Decision{"REQUIRE_REAUTHENTICATION", "context_changed", "Start a new authenticated investigation."}
	expired    = Decision{"EXPIRED", "grant_expired", "The investigation has expired."}
	revoked    = Decision{"REVOKED", "grant_revoked", "The host revoked this investigation."}
	exhausted  = Decision{"BUDGET_EXCEEDED", "budget_exhausted", "The request or data allowance is exhausted."}
	limited    = Decision{"BUDGET_EXCEEDED", "rate_limit", "Wait for the next rate window."}
	canceled   = Decision{"DENY", "interrupted", "The read was cancelled or timed out."}
	unsafe     = Decision{"DENY", "invalid_result", "The host could not verify the result."}
	failed     = Decision{"DENY", "adapter_failed", "The approved reader could not complete the request."}
	invalid    = errors.New("invalid embedded configuration")
	identifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$")
)

func valid(parts ...string) bool {
	for _, p := range parts {
		if !identifier.MatchString(p) {
			return false
		}
	}
	return true
}

func compile(p Policy, readers map[string]Adapter) (map[Target]Rule, error) {
	if p.Version == 0 || len(p.Rules) == 0 {
		return nil, invalid
	}
	rules := make(map[Target]Rule)
	for _, r := range p.Rules {
		t := r.Target
		if !valid(t.Project, t.Kind, t.ID, t.Revision, t.Capability) {
			return nil, invalid
		}
		if !r.Deny {
			a, ok := readers[t.Capability]
			if !ok || a.Read == nil || a.Validate == nil || !valid(r.Classification) {
				return nil, invalid
			}
			if len(r.Fields) == 0 || len(r.Fields) > 64 || !valid(r.Fields...) {
				return nil, invalid
			}
			if r.Rows < 1 || r.Rows > 1000 || r.Bytes < 2 || r.Bytes > 1<<20 || r.TimeoutMS < 1 || r.TimeoutMS > 60000 {
				return nil, invalid
			}
			for _, f := range r.Mask {
				if !slices.Contains(r.Fields, f) {
					return nil, invalid
				}
			}
		}
		if old, ok := rules[t]; ok {
			if old.Deny {
				continue
			}
			if !r.Deny {
				return nil, invalid
			}
		}
		r.Fields = slices.Clone(r.Fields)
		r.Mask = slices.Clone(r.Mask)
		rules[t] = r
	}
	return rules, nil
}

// ParsePolicy accepts a single trusted JSON configuration. Reject duplicate
// keys and unknown fields so a typo cannot silently discard a restriction.
func ParsePolicy(raw []byte, readers map[string]Adapter) (Policy, error) {
	if len(raw) > 1<<20 || !utf8.Valid(raw) {
		return Policy{}, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueKeys(dec, 0); err != nil {
		return Policy{}, invalid
	}
	dec = json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var p Policy
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || ValidatePolicy(p, readers) != nil {
		return Policy{}, invalid
	}
	return p, nil
}

func uniqueKeys(dec *json.Decoder, depth int) error {
	if depth > 10 {
		return invalid
	}
	token, err := dec.Token()
	if err != nil || token == nil {
		return invalid
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for dec.More() {
		if delim == '{' {
			k, err := dec.Token()
			name, ok := k.(string)
			if err != nil || !ok || !valid(name) {
				return invalid
			}
			key := strings.ToLower(name)
			if seen[key] {
				return invalid
			}
			seen[key] = true
		}
		if err := uniqueKeys(dec, depth+1); err != nil {
			return err
		}
	}
	_, err = dec.Token()
	return err
}

// ValidatePolicy checks a programmatic or decoded configuration without opening storage.
func ValidatePolicy(p Policy, readers map[string]Adapter) error {
	_, err := compile(p, readers)
	return err
}

// Result contains only data approved for release. Treat even these rows as untrusted.
type Result struct {
	Decision       Decision
	Classification string `json:",omitempty"`
	Rows           []Row  `json:",omitempty"`
	Truncated      bool   `json:",omitempty"`
}

// These markers are only a backstop. Hosts must validate field semantics.
var suspect = regexp.MustCompile(`(?i)(-----BEGIN |bearer\s|://|\b(?:token|secret|password|api[_-]?key|authorization)\s*[:=]|sk[-_]|AKIA[A-Z0-9]{16})`)

func project(ctx context.Context, rule Rule, a Adapter, rows []Row) (Result, int) {
	result := Result{Decision: allowed, Classification: rule.Classification}
	used := 2 // JSON array brackets
	for _, row := range rows {
		if ctx.Err() != nil {
			return Result{Decision: canceled}, 0
		}
		if len(result.Rows) >= rule.Rows {
			result.Truncated = true
			break
		}
		out := Row{}
		for _, name := range rule.Fields {
			v, ok := row[name]
			if !ok {
				continue
			}
			if slices.Contains(rule.Mask, name) {
				v = "[masked]"
			} else if len(v) > rule.Bytes || !utf8.ValidString(v) || suspect.MatchString(v) || strings.ContainsRune(v, 0) {
				v = "[redacted]"
			}
			out[name] = v
		}
		if len(out) == 0 || !a.Validate(rule.Target, maps.Clone(out)) {
			return Result{Decision: unsafe}, 0
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return Result{Decision: unsafe}, 0
		}
		cost := len(raw)
		if len(result.Rows) > 0 {
			cost++
		}
		if used+cost > rule.Bytes {
			result.Truncated = true
			break
		}
		used += cost
		result.Rows = append(result.Rows, out)
	}
	return result, used
}

func read(ctx context.Context, who Identity, rule Rule, a Adapter) (result Result, n int) {
	defer func() {
		if recover() != nil {
			result = Result{Decision: failed}
			n = 0
		}
	}()
	rows, err := a.Read(ctx, who, rule.Target)
	if err != nil {
		return Result{Decision: failed}, 0
	}
	return project(ctx, rule, a, rows)
}

type Limits struct {
	TTL, Idle                  time.Duration
	Requests, Bytes, PerMinute int
}
