package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/billing/stripetest"
	"github.com/ponickkhan/olonghon/connector/httpaction"
	"github.com/ponickkhan/olonghon/internal/gateway"
	"github.com/ponickkhan/olonghon/internal/ticketpreview"
	"github.com/ponickkhan/olonghon/postgres"
	"github.com/ponickkhan/olonghon/sandbox"
)

func creditLimit(value string, configured bool) (int64, error) {
	if !configured {
		return stripetest.DefaultMaxCreditCents, nil
	}
	cents, err := strconv.ParseInt(value, 10, 64)
	if err != nil || cents <= 0 {
		return 0, errors.New("OLONGHON_STRIPE_MAX_CREDIT_CENTS must be a positive whole number of USD cents")
	}
	return cents, nil
}

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Get("http://127.0.0.1:8788/readyz")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNoContent {
			return errors.New("gateway unready")
		}
		return nil
	}
	listen := flag.String("listen", "127.0.0.1:8788", "MCP listen address")
	lose := flag.Bool("lose-first-reply", false, "simulate a lost reply for the first synthetic credit")
	loseStripe := flag.Bool("lose-first-stripe-reply", false, "discard the first successful Stripe test credit response")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	start, cancel := context.WithTimeout(ctx, 15*time.Second)
	store, err := postgres.Open(start, os.Getenv("OLONGHON_DATABASE_URL"))
	cancel()
	if err != nil {
		return err
	}
	defer store.Close()
	provider := &postgres.Credits{Store: store}
	provider.LoseNext.Store(*lose)
	contracts := map[string]action.Contract{sandbox.Name: provider}
	policy := sandbox.Policy
	customer := os.Getenv("OLONGHON_STRIPE_TEST_CUSTOMER")
	secret := os.Getenv("OLONGHON_STRIPE_TEST_KEY")
	var stripePolicy *stripetest.Policy
	limit, configured := os.LookupEnv("OLONGHON_STRIPE_MAX_CREDIT_CENTS")
	if secret != "" || customer != "" || configured || *loseStripe {
		maxCents, err := creditLimit(limit, configured)
		if err != nil {
			return err
		}
		stripePolicy = &stripetest.Policy{Customer: customer, MaxCreditCents: maxCents}
		stripe, err := stripetest.NewWithPolicy(secret, *stripePolicy, *loseStripe)
		if err != nil {
			return err
		}
		contracts[stripetest.Name] = stripe
		policy = func(actor, name string, input json.RawMessage) bool {
			if name == stripetest.Name {
				return actor == sandbox.Actor && stripe.Allows(input)
			}
			return sandbox.Policy(actor, name, input)
		}
	}
	var registry *httpaction.Registry
	if path := os.Getenv("OLONGHON_ACTIONS_FILE"); path != "" {
		registry, err = httpaction.Load(path)
		if err != nil {
			return err
		}
		policy, err = registry.Register(contracts, sandbox.Actor, policy)
		if err != nil {
			return err
		}
	}
	engine, err := action.New(store, contracts, policy)
	if err != nil {
		return err
	}
	handler, err := gateway.New(engine, os.Getenv("OLONGHON_GATEWAY_TOKEN"), os.Getenv("OLONGHON_READ_TOKEN"), stripePolicy, registry)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/mcp", handler)
	if caseFile := os.Getenv("OLONGHON_REVIEW_CASE_FILE"); caseFile != "" {
		workspace, err := ticketpreview.NewWorkspace(store, caseFile, os.Getenv("OLONGHON_OPERATOR_PASSWORD"), os.Getenv("OLONGHON_REVIEWER_PASSWORD"))
		if err != nil {
			return err
		}
		if err := store.InitReviewSnapshots(ctx); err != nil {
			return err
		}
		mux.Handle("/", workspace)
	} else {
		mux.Handle("GET /{$}", http.RedirectHandler("/tickets/preview", http.StatusFound))
	}
	mux.HandleFunc("GET /tickets/preview", ticketpreview.Serve)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		probe, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if store.Ping(probe) != nil {
			http.Error(w, "journal unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	log.Printf("Olonghon MCP gateway listening on %s", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
