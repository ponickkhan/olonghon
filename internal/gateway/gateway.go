// Package gateway exposes a single workspace's mediated actions over MCP.
package gateway

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/billing/stripetest"
	"github.com/ponickkhan/olonghon/connector/httpaction"
	"github.com/ponickkhan/olonghon/sandbox"
)

type operation struct {
	ID string `json:"operation_id" jsonschema:"Stable business operation ID from the ticket or caller."`
}

type submitCredit struct {
	ID      string `json:"operation_id" jsonschema:"Reuse the same business ID and input on every retry."`
	Account string `json:"account" jsonschema:"Synthetic account. The host policy allows demo-account."`
	Units   int    `json:"units" jsonschema:"Positive number of fictional credits. The policy allows up to 100."`
}

func toolResult(result any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		if errors.Is(err, action.ErrConflict) {
			message := "Operation ID already binds different input or action. Read get_operation_conflict with the same ID to inspect the first rejected change."
			return &mcp.CallToolResult{
				IsError:           true,
				Content:           []mcp.Content{&mcp.TextContent{Text: "operation_conflict: " + message}},
				StructuredContent: map[string]string{"code": "operation_conflict", "message": message},
			}, nil, nil
		}
		if !errors.Is(err, action.ErrInvalid) && !errors.Is(err, action.ErrMissing) {
			err = errors.New("journal unavailable; retain the original operation ID")
		}
		return nil, nil, err
	}
	return nil, result, nil
}

func server(e *action.Engine, write bool, stripePolicy *stripetest.Policy, registry *httpaction.Registry) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "olonghon", Version: "1"}, nil)
	read := &mcp.ToolAnnotations{ReadOnlyHint: true}
	mcp.AddTool(s, &mcp.Tool{Name: "get_receipt", Description: "Read a stored receipt for a business operation ID.", Annotations: read}, func(ctx context.Context, _ *mcp.CallToolRequest, in operation) (*mcp.CallToolResult, any, error) {
		return toolResult(e.GetContext(ctx, sandbox.Actor, in.ID))
	})
	mcp.AddTool(s, &mcp.Tool{Name: "get_operation_conflict", Description: "Read the original receipt snapshot and the first rejected change for this workspace operation ID.", Annotations: read}, func(ctx context.Context, _ *mcp.CallToolRequest, in operation) (*mcp.CallToolResult, any, error) {
		return toolResult(e.GetConflict(ctx, sandbox.Actor, in.ID))
	})
	type listInput struct {
		After string `json:"after,omitempty" jsonschema:"Cursor from the preceding page. Omit for the first page."`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_unresolved", Description: "List this workspace's unknown and needs_review operations. Use Next for the following page.", Annotations: read}, func(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, any, error) {
		page, err := e.Review(ctx, sandbox.Actor, in.After)
		if page.Items == nil {
			page.Items = []action.ReviewItem{}
		}
		return toolResult(page, err)
	})
	if registry != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "list_actions", Description: "List configured HTTP actions and their required input fields and types.", Annotations: read}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return toolResult(map[string]any{"actions": registry.List()}, nil)
		})
		if write {
			type submission struct {
				ID    string         `json:"operation_id" jsonschema:"Stable business operation ID."`
				Name  string         `json:"action" jsonschema:"Action name from list_actions."`
				Input map[string]any `json:"input" jsonschema:"Fields and JSON types declared by this action."`
			}
			mcp.AddTool(s, &mcp.Tool{Name: "submit_action", Description: "Submit a configured service action under the host policy. Use list_actions to discover inputs.", Annotations: &mcp.ToolAnnotations{IdempotentHint: true}}, func(ctx context.Context, req *mcp.CallToolRequest, in submission) (*mcp.CallToolResult, any, error) {
				if !registry.Has(in.Name) {
					return toolResult(nil, action.ErrInvalid)
				}
				// Use the wire JSON so converting an integer through float64 cannot
				// round a caller's input before policy evaluation or receipt binding.
				var wire struct {
					Input json.RawMessage `json:"input"`
				}
				if err := json.Unmarshal(req.Params.Arguments, &wire); err != nil {
					return toolResult(nil, action.ErrInvalid)
				}
				return toolResult(e.Submit(ctx, sandbox.Actor, action.Request{ID: in.ID, Action: in.Name, Input: wire.Input}))
			})
		}
	}
	if stripePolicy != nil {
		mcp.AddTool(s, &mcp.Tool{Name: "get_stripe_test_credit_policy", Description: "Read the host-configured Stripe sandbox customer and maximum USD cents per credit.", Annotations: read}, func(context.Context, *mcp.CallToolRequest, struct{}) (*mcp.CallToolResult, any, error) {
			return toolResult(*stripePolicy, nil)
		})
	}
	if write {
		if stripePolicy != nil {
			type stripeCredit struct {
				ID     string `json:"operation_id" jsonschema:"Reuse the same support ticket ID across retries."`
				Amount int64  `json:"amount_cents" jsonschema:"USD cents to credit to the configured Stripe test customer. See get_stripe_test_credit_policy for the current limit."`
			}
			mcp.AddTool(s, &mcp.Tool{Name: "submit_stripe_test_credit", Description: "Issue a USD invoice-balance credit to the configured Stripe test customer. Reuse the original operation ID. Reconcile an unknown result.", Annotations: &mcp.ToolAnnotations{IdempotentHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, in stripeCredit) (*mcp.CallToolResult, any, error) {
				raw, err := json.Marshal(stripetest.Credit{Customer: stripePolicy.Customer, Amount: in.Amount})
				if err != nil {
					return nil, nil, err
				}
				return toolResult(e.Submit(ctx, sandbox.Actor, action.Request{ID: in.ID, Action: stripetest.Name, Input: raw}))
			})
		}
		mcp.AddTool(s, &mcp.Tool{Name: "submit_credit", Description: "Request a synthetic service credit under host policy. Reuse the original operation ID. An unknown receipt requires readback.", Annotations: &mcp.ToolAnnotations{IdempotentHint: true}}, func(ctx context.Context, _ *mcp.CallToolRequest, in submitCredit) (*mcp.CallToolResult, any, error) {
			raw, err := json.Marshal(sandbox.Credit{Account: in.Account, Units: in.Units})
			if err != nil {
				return nil, nil, err
			}
			return toolResult(e.Submit(ctx, sandbox.Actor, action.Request{ID: in.ID, Action: sandbox.Name, Input: raw}))
		})
		mcp.AddTool(s, &mcp.Tool{Name: "reconcile_receipt", Description: "Read the provider record and update an unknown receipt. Never resends the action."}, func(ctx context.Context, _ *mcp.CallToolRequest, in operation) (*mcp.CallToolResult, any, error) {
			return toolResult(e.Reconcile(ctx, sandbox.Actor, in.ID))
		})
	}
	return s
}

// New binds each capability to a separate stateless MCP server. A read-only
// credential cannot select a write tool even if the caller already knows its name.
func New(e *action.Engine, writer, reader string, stripePolicy *stripetest.Policy, registry *httpaction.Registry) (http.Handler, error) {
	if len(writer) < 32 || (reader != "" && (len(reader) < 32 || reader == writer)) {
		return nil, errors.New("set distinct gateway tokens of at least 32 characters")
	}
	writeHash, readHash := sha256.Sum256([]byte(writer)), sha256.Sum256([]byte(reader))
	transport := func(write bool) http.Handler {
		s := server(e, write, stripePolicy, registry)
		return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 64 << 10})
	}
	writeHandler, readHandler := transport(true), transport(false)
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Origin") != "" {
			http.Error(w, "native MCP client required", http.StatusForbidden)
			return
		}
		scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		got := sha256.Sum256([]byte(token))
		if ok && strings.EqualFold(scheme, "Bearer") {
			if subtle.ConstantTimeCompare(got[:], writeHash[:]) == 1 {
				writeHandler.ServeHTTP(w, r)
				return
			}
			if reader != "" && subtle.ConstantTimeCompare(got[:], readHash[:]) == 1 {
				readHandler.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", `Bearer realm="olonghon"`)
		http.Error(w, "valid gateway credential required", http.StatusUnauthorized)
	})
	return mux, nil
}
