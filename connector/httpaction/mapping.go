package httpaction

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/ponickkhan/olonghon/action"
)

// Each field maps from the public action name to a path in the provider's JSON.
type writeMapping struct {
	Method    string            `json:"method,omitempty"`
	KeyHeader string            `json:"key_header,omitempty"`
	KeyField  string            `json:"key_field,omitempty"`
	Fields    map[string]string `json:"fields"`
}

type readMapping struct {
	Path      string            `json:"path"`
	Key       string            `json:"key"`
	Reference string            `json:"reference"`
	Fields    map[string]string `json:"fields"`
	// A provider may expose a pending record before applying the effect.
	When       map[string]string `json:"when,omitempty"`
	ExactlyOne exactlyOneRule    `json:"exactly_one,omitzero"`
}

var objectPath = regexp.MustCompile(`^[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)
var headerName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

func validatePaths(fields []string, paths map[string]string) error {
	if len(paths) != len(fields) {
		return errors.New("map each declared action field exactly once")
	}
	for _, f := range fields {
		if !objectPath.MatchString(paths[f]) {
			return fmt.Errorf("missing or invalid JSON path for %s", f)
		}
	}
	return nil
}

// A write path must have a single value and cannot also be an object's parent.
func (w *writeMapping) validateBody(fields []string) error {
	if err := validatePaths(fields, w.Fields); err != nil {
		return err
	}
	destinations := make(map[string]bool)
	if w.KeyField != "" {
		if !objectPath.MatchString(w.KeyField) {
			return errors.New("invalid request key_field")
		}
		destinations[w.KeyField] = true
	}
	for _, path := range w.Fields {
		if destinations[path] {
			return fmt.Errorf("duplicate request destination %s", path)
		}
		destinations[path] = true
	}
	for path := range destinations {
		for prefix := path; ; {
			dot := strings.LastIndexByte(prefix, '.')
			if dot < 0 {
				break
			}
			prefix = prefix[:dot]
			if destinations[prefix] {
				return fmt.Errorf("overlapping request destinations at %s", prefix)
			}
		}
	}
	return nil
}

func (c *connector) configureMappings(base *url.URL) error {
	if w := c.Request; w != nil {
		if w.Method == "" {
			w.Method = http.MethodPost
		}
		switch w.Method {
		case http.MethodPost, http.MethodPatch, http.MethodPut:
		default:
			return errors.New("request method must be POST, PATCH or PUT")
		}
		if w.KeyHeader == "" && w.KeyField == "" {
			w.KeyHeader = "Idempotency-Key"
		}
		if w.KeyHeader != "" {
			switch http.CanonicalHeaderKey(w.KeyHeader) {
			case "Authorization", "Proxy-Authorization", "Content-Type", "Content-Length", "Host", "Connection", "Transfer-Encoding", "Cookie", "Trailer", "Upgrade", "Expect":
				return errors.New("key_header conflicts with an HTTP control header")
			}
			if !headerName.MatchString(w.KeyHeader) {
				return errors.New("invalid key_header")
			}
		}
		if err := w.validateBody(c.Fields); err != nil {
			return fmt.Errorf("request: %w", err)
		}
	}
	if r := c.Readback; r != nil {
		if !strings.HasPrefix(r.Path, "/") || strings.HasPrefix(r.Path, "//") || strings.ContainsAny(r.Path, "#\\") || strings.Count(r.Path, "{key}") != 1 || strings.ContainsAny(strings.ReplaceAll(r.Path, "{key}", ""), "{}") {
			return errors.New("readback path must be a same-origin absolute path with one {key} placeholder")
		}
		// Validate the URI after substitution. Only a hex journal key varies at runtime.
		if _, err := url.ParseRequestURI(strings.Replace(r.Path, "{key}", "key", 1)); err != nil {
			return errors.New("invalid readback path")
		}
		c.lookup = base.Scheme + "://" + base.Host + r.Path
		if !objectPath.MatchString(r.Key) || !objectPath.MatchString(r.Reference) {
			return errors.New("readback key and reference need valid JSON paths")
		}
		if err := r.validateMatchPaths(); err != nil {
			return err
		}
		if err := validatePaths(c.Fields, r.Fields); err != nil {
			return fmt.Errorf("readback: %w", err)
		}
		for path, value := range r.When {
			if !objectPath.MatchString(path) || value == "" {
				return errors.New("invalid readback when condition")
			}
		}
	}
	return nil
}

func put(object map[string]any, path string, value any) {
	parts := strings.Split(path, ".")
	for _, p := range parts[:len(parts)-1] {
		child, _ := object[p].(map[string]any)
		if child == nil {
			child = make(map[string]any)
			object[p] = child
		}
		object = child
	}
	object[parts[len(parts)-1]] = value
}

func lookup(record any, path string) (any, bool) {
	for _, part := range strings.Split(path, ".") {
		switch v := record.(type) {
		case map[string]any:
			var ok bool
			record, ok = v[part]
			if !ok {
				return nil, false
			}
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(v) {
				return nil, false
			}
			record = v[i]
		default:
			return nil, false
		}
	}
	return record, record != nil
}

func (m *writeMapping) body(key string, input json.RawMessage) (json.RawMessage, error) {
	var source map[string]json.RawMessage
	if err := json.Unmarshal(input, &source); err != nil {
		return nil, err
	}
	out := make(map[string]any)
	for f, path := range m.Fields {
		put(out, path, source[f])
	}
	if m.KeyField != "" {
		put(out, m.KeyField, key)
	}
	return json.Marshal(out)
}

func (m *readMapping) observation(raw []byte) (*action.Observation, error) {
	var record any
	if err := decode(raw, &record); err != nil {
		return nil, err
	}
	if m.ExactlyOne.Items != "" {
		single, err := m.ExactlyOne.check(record)
		if err != nil || !single {
			return nil, err
		}
	}
	for path, want := range m.When {
		value, _ := lookup(record, path)
		if value != want {
			return nil, nil
		}
	}
	keyValue, _ := lookup(record, m.Key)
	key, _ := keyValue.(string)
	refValue, _ := lookup(record, m.Reference)
	var ref string
	switch v := refValue.(type) {
	case string:
		ref = v
	case json.Number:
		if _, err := v.Int64(); err == nil {
			ref = v.String()
		}
	}
	if key == "" || strings.TrimSpace(ref) == "" {
		return nil, nil
	}
	input := make(map[string]any)
	for f, path := range m.Fields {
		value, ok := lookup(record, path)
		if !ok {
			return nil, nil
		}
		input[f] = value
	}
	data, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	return &action.Observation{Key: key, Reference: ref, Input: data}, nil
}
