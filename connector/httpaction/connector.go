// Package httpaction connects a host-selected HTTP service to the action engine.
package httpaction

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ponickkhan/olonghon/action"
)

// Descriptor is the caller-visible part of a configured action.
type Descriptor struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Fields      []string          `json:"fields"`
	Types       map[string]string `json:"types,omitempty"`
}

type definition struct {
	Descriptor
	Endpoint  string              `json:"endpoint"`
	Request   *writeMapping       `json:"request,omitempty"`
	Readback  *readMapping        `json:"readback,omitempty"`
	BearerEnv string              `json:"bearer_env,omitempty"`
	Allow     map[string][]string `json:"allow"`
}

type connector struct {
	definition
	token  string
	lookup string
}

type Registry struct {
	actions map[string]*connector
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func decode(raw []byte, target any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

func Load(path string) (*Registry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var config struct {
		Actions []definition `json:"actions"`
	}
	if err := decode(raw, &config); err != nil {
		return nil, fmt.Errorf("actions config: %w", err)
	}
	if len(config.Actions) == 0 {
		return nil, errors.New("actions config needs at least one action")
	}
	reg := &Registry{actions: make(map[string]*connector)}
	for _, d := range config.Actions {
		if !identifier.MatchString(d.Name) || reg.actions[d.Name] != nil {
			return nil, errors.New("invalid or duplicate action name")
		}
		c, err := newConnector(d)
		if err != nil {
			return nil, fmt.Errorf("action %s: %w", d.Name, err)
		}
		reg.actions[d.Name] = c
	}
	return reg, nil
}

func newConnector(d definition) (*connector, error) {
	u, err := url.Parse(d.Endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("expected an absolute endpoint without embedded credentials, query or fragment")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errors.New("use HTTPS or loopback HTTP")
	}
	if strings.TrimSpace(d.Description) == "" || len(d.Fields) == 0 || len(d.Allow) == 0 {
		return nil, errors.New("description, required fields and an explicit allow rule are required")
	}
	seen := make(map[string]bool)
	for _, f := range d.Fields {
		if !identifier.MatchString(f) || seen[f] {
			return nil, errors.New("invalid or duplicate field")
		}
		seen[f] = true
	}
	for f, typ := range d.Types {
		if !seen[f] || (typ != "string" && typ != "integer" && typ != "boolean") {
			return nil, fmt.Errorf("invalid type for field %s", f)
		}
	}
	for f, values := range d.Allow {
		if !seen[f] || len(values) == 0 || slices.Contains(values, "") {
			return nil, errors.New("each allow rule needs a declared field and permitted values")
		}
	}
	c := &connector{definition: d}
	if err := c.configureMappings(u); err != nil {
		return nil, err
	}
	if d.BearerEnv != "" {
		if !envName.MatchString(d.BearerEnv) {
			return nil, errors.New("invalid bearer_env name")
		}
		c.token = os.Getenv(d.BearerEnv)
		if c.token == "" {
			return nil, fmt.Errorf("missing environment variable %s", d.BearerEnv)
		}
	}
	return c, nil
}

// Register adds the configured contracts and composes their rules with the host policy.
// Only the specified trusted actor may use these connectors.
func (r *Registry) Register(contracts map[string]action.Contract, actor string, fallback action.Policy) (action.Policy, error) {
	for name := range r.actions {
		if _, ok := contracts[name]; ok {
			return nil, fmt.Errorf("action %s already registered", name)
		}
	}
	for name, c := range r.actions {
		contracts[name] = c
	}
	return func(caller, name string, raw json.RawMessage) bool {
		c, ok := r.actions[name]
		if !ok {
			return fallback != nil && fallback(caller, name, raw)
		}
		if caller != actor {
			return false
		}
		var input map[string]any
		if decode(raw, &input) != nil {
			return false
		}
		for field, allowed := range c.Allow {
			value, ok := input[field]
			if !ok || value == nil || !slices.Contains(allowed, fmt.Sprint(value)) {
				return false
			}
		}
		return true
	}, nil
}

func (r *Registry) Has(name string) bool { return r.actions[name] != nil }

func (r *Registry) List() []Descriptor {
	var result []Descriptor
	for _, c := range r.actions {
		result = append(result, c.Descriptor)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}

func (c *connector) Normalize(raw json.RawMessage) (json.RawMessage, error) {
	var input map[string]any
	if err := decode(raw, &input); err != nil {
		return nil, err
	}
	if len(input) != len(c.Fields) {
		return nil, errors.New("unexpected fields")
	}
	for _, f := range c.Fields {
		switch c.Types[f] {
		case "integer":
			n, ok := input[f].(json.Number)
			i, err := strconv.ParseInt(string(n), 10, 64)
			// Bound integers to the exact range shared with JavaScript and MCP clients.
			if !ok || err != nil || i < -9007199254740991 || i > 9007199254740991 {
				return nil, fmt.Errorf("expected a safe integer for %s", f)
			}
			input[f] = i
		case "boolean":
			if _, ok := input[f].(bool); !ok {
				return nil, fmt.Errorf("expected a boolean for %s", f)
			}
		default:
			v, ok := input[f].(string)
			if !ok || strings.TrimSpace(v) == "" {
				return nil, fmt.Errorf("missing or empty string field %s", f)
			}
		}
	}
	return json.Marshal(input)
}

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (c *connector) request(ctx context.Context, method, endpoint, key string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		header := "Idempotency-Key"
		if c.Request != nil {
			header = c.Request.KeyHeader
		}
		if header != "" {
			req.Header.Set(header, key)
		}
		req.GetBody = nil // The engine owns dispatch. Do not replay a write on a stale connection.
	}
	return client.Do(req)
}

func (c *connector) Execute(ctx context.Context, key string, input json.RawMessage) error {
	method := http.MethodPost
	if c.Request != nil {
		method = c.Request.Method
		body, err := c.Request.body(key, input)
		if err != nil {
			return err
		}
		input = body
	}
	resp, err := c.request(ctx, method, c.Endpoint, key, bytes.NewReader(input))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("service returned %d", resp.StatusCode)
	}
	return nil
}

func (c *connector) Observe(ctx context.Context, key string) (*action.Observation, error) {
	endpoint := strings.TrimRight(c.Endpoint, "/") + "/" + url.PathEscape(key)
	if c.Readback != nil {
		endpoint = strings.Replace(c.lookup, "{key}", url.PathEscape(key), 1)
	}
	resp, err := c.request(ctx, http.MethodGet, endpoint, key, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("readback returned %d", resp.StatusCode)
	}
	const max = 128 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > max {
		return nil, errors.New("readback exceeds limit")
	}
	if c.Readback != nil {
		return c.Readback.observation(raw)
	}
	var obs action.Observation
	if err := decode(raw, &obs); err != nil {
		return nil, err
	}
	return &obs, nil
}
