// Package stripetest mediates USD invoice credits for one configured Stripe test customer.
package stripetest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ponickkhan/olonghon/action"
)

const Name = "stripe.test.invoice_credit.v1"

const DefaultMaxCreditCents = 100

// Policy binds a gateway to one sandbox customer and a per-operation USD limit.
type Policy struct {
	Customer       string `json:"customer"`
	MaxCreditCents int64  `json:"max_credit_cents"`
}

type Credit struct {
	Customer string `json:"customer"`
	Amount   int64  `json:"amount_cents"`
}
type Adapter struct {
	policy           Policy
	secret, endpoint string
	http             *http.Client
	lose             atomic.Bool
}

var customerID = regexp.MustCompile(`^cus_[a-zA-Z0-9]+$`)

func New(secret, customer string, loseFirstReply bool) (*Adapter, error) {
	return NewWithPolicy(secret, Policy{Customer: customer, MaxCreditCents: DefaultMaxCreditCents}, loseFirstReply)
}

func NewWithPolicy(secret string, policy Policy, loseFirstReply bool) (*Adapter, error) {
	if policy.MaxCreditCents <= 0 {
		return nil, errors.New("Stripe credit limit must be a positive number of USD cents")
	}
	if !(strings.HasPrefix(secret, "sk_test_") || strings.HasPrefix(secret, "rk_test_") || strings.HasPrefix(secret, "rkcs_test_")) || !customerID.MatchString(policy.Customer) {
		return nil, errors.New("a Stripe test key and dedicated cus_ customer ID are required")
	}
	a := &Adapter{policy: policy, secret: secret, endpoint: "https://api.stripe.com", http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	a.lose.Store(loseFirstReply)
	return a, nil
}

func (a *Adapter) Normalize(raw json.RawMessage) (json.RawMessage, error) {
	var c Credit
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || d.Decode(new(any)) != io.EOF || !customerID.MatchString(c.Customer) || c.Amount <= 0 {
		return nil, errors.New("positive credit amount and customer ID required")
	}
	return json.Marshal(c)
}
func (a *Adapter) Allows(raw json.RawMessage) bool {
	var c Credit
	return json.Unmarshal(raw, &c) == nil && c.Customer == a.policy.Customer && c.Amount > 0 && c.Amount <= a.policy.MaxCreditCents
}
func (a *Adapter) request(ctx context.Context, method, path string, form url.Values, key string) (*http.Response, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, a.endpoint+path, body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(a.secret, "")
	req.Header.Set("Stripe-Version", "2026-11-18.endive")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", "olonghon-"+key)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, fmt.Errorf("Stripe returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (a *Adapter) path() string {
	return "/v1/customers/" + a.policy.Customer + "/balance_transactions"
}

func (a *Adapter) Execute(ctx context.Context, key string, input json.RawMessage) error {
	var c Credit
	if json.Unmarshal(input, &c) != nil || !a.Allows(input) {
		return errors.New("credit outside test policy")
	}
	form := url.Values{"amount": {strconv.FormatInt(-c.Amount, 10)}, "currency": {"usd"}, "metadata[olonghon_operation_key]": {key}, "description": {"Olonghon test invoice credit"}}
	resp, err := a.request(ctx, http.MethodPost, a.path(), form, key)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if a.lose.Swap(false) {
		return errors.New("simulated lost Stripe reply after successful creation")
	}
	return nil
}

type transaction struct {
	ID, Object, Customer, Currency, Type string
	Amount                               int64
	Livemode                             *bool
	Metadata                             map[string]string
}

// Read through every page before accepting a unique match. A second match or
// inconsistent provider evidence must reach the engine as a contract mismatch.
func (a *Adapter) Observe(ctx context.Context, key string) (*action.Observation, error) {
	var match *action.Observation
	cursor := ""
	seen := map[string]bool{}
	for {
		query := url.Values{"limit": {"100"}}
		if cursor != "" {
			query.Set("starting_after", cursor)
		}
		resp, err := a.request(ctx, http.MethodGet, a.path()+"?"+query.Encode(), nil, "")
		if err != nil {
			return nil, err
		}
		var page struct {
			Object  string
			Data    []transaction
			HasMore *bool `json:"has_more"`
		}
		err = json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if page.Object != "list" || page.HasMore == nil || page.Data == nil {
			return nil, errors.New("incomplete Stripe transaction list")
		}
		for _, tx := range page.Data {
			if tx.Metadata["olonghon_operation_key"] != key {
				continue
			}
			obs := &action.Observation{Key: key, Reference: tx.ID}
			if match != nil {
				return obs, nil
			}
			if tx.Object == "customer_balance_transaction" && strings.HasPrefix(tx.ID, "cbtxn_") && tx.Type == "adjustment" && tx.Livemode != nil && !*tx.Livemode && tx.Currency == "usd" && tx.Amount < 0 {
				obs.Input, err = json.Marshal(Credit{Customer: tx.Customer, Amount: -tx.Amount})
				if err != nil {
					return nil, err
				}
			}
			match = obs
		}
		if !*page.HasMore {
			return match, nil
		}
		if len(page.Data) == 0 {
			return nil, errors.New("empty Stripe continuation page")
		}
		cursor = page.Data[len(page.Data)-1].ID
		if cursor == "" || seen[cursor] {
			return nil, errors.New("invalid Stripe pagination cursor")
		}
		seen[cursor] = true
	}
}
