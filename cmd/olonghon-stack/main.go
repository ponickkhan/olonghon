// Command olonghon-stack serves the PostgreSQL-backed sandbox and its recovery worker.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.temporal.io/sdk/client"

	"github.com/ponickkhan/olonghon/action"
	"github.com/ponickkhan/olonghon/internal/httpapi"
	"github.com/ponickkhan/olonghon/postgres"
	"github.com/ponickkhan/olonghon/recovery"
	"github.com/ponickkhan/olonghon/sandbox"
)

func setting(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func run(ctx context.Context) error {
	role := flag.String("role", "all", "api, worker, or all")
	port := flag.Int("port", 8787, "loopback HTTP port")
	lose := flag.Bool("lose-first-reply", false, "simulate a lost reply after one synthetic credit commits")
	flag.Parse()
	if *role != "api" && *role != "worker" && *role != "all" {
		return errors.New("role must be api, worker, or all")
	}
	dsn := setting("OLONGHON_DATABASE_URL", "postgres://olonghon:local-demo@127.0.0.1:55432/olonghon?sslmode=disable")
	start, cancel := context.WithTimeout(ctx, 15*time.Second)
	store, err := postgres.Open(start, dsn)
	cancel()
	if err != nil {
		return fmt.Errorf("open journal: %w", err)
	}
	defer store.Close()
	provider := &postgres.Credits{Store: store}
	provider.LoseNext.Store(*lose)
	engine, err := action.New(store, map[string]action.Contract{sandbox.Name: provider}, sandbox.Policy)
	if err != nil {
		return err
	}
	if *role != "api" {
		connect, cancel := context.WithTimeout(ctx, 10*time.Second)
		c, err := client.DialContext(connect, client.Options{HostPort: setting("OLONGHON_TEMPORAL_ADDRESS", "127.0.0.1:57233"), Namespace: setting("OLONGHON_TEMPORAL_NAMESPACE", "default")})
		cancel()
		if err != nil {
			return err
		}
		defer c.Close()
		w := recovery.NewWorker(c, engine)
		if err := w.Start(); err != nil {
			return err
		}
		defer w.Stop()
		relayCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); recovery.Relay(relayCtx, store, c) }()
		defer func() { stop(); <-done }()
	}
	if *role == "worker" {
		<-ctx.Done()
		return nil
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: httpapi.New(engine, listener.Addr().String()), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Printf("Olonghon stack ready at http://%s\n", listener.Addr())
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}
