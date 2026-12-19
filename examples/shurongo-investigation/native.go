package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/ponickkhan/olonghon/embedded"
)

// The Swift parent connects fd 3 to a private socketpair. Agent-controlled
// stdin is exclusively MCP. A lost, stalled or desynchronized host ends the grant.
type nativeRequest struct {
	ID     int
	Scope  []embedded.Target `json:",omitempty"`
	Target *embedded.Target  `json:",omitempty"`
}

// Supplied by the trusted host over fd 3 only. Client includes the verified
// process ID. Session randomness is generated independently in openSession.
type nativeBinding struct{ Actor, Client, Project, Revision string }

func (b *nativeBinding) valid() bool {
	return b != nil && regexp.MustCompile(`^uid-[0-9]+$`).MatchString(b.Actor) &&
		regexp.MustCompile(`^(claude|codex)-[1-9][0-9]*$`).MatchString(b.Client) &&
		regexp.MustCompile(`^[A-F0-9]{8}(-[A-F0-9]{4}){3}-[A-F0-9]{12}$`).MatchString(b.Project) &&
		regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(b.Revision)
}

type nativeReply struct {
	Binding  *nativeBinding
	ID       int
	Approved bool
	Rows     []embedded.Row
}

const labTTL = 5 * time.Minute

var errHost = errors.New("native fixture unavailable")

func serveNative(parent context.Context, auditDir string, lab bool) error {
	f := os.NewFile(3, "host")
	if f == nil {
		return errHost
	}
	conn, err := net.FileConn(f)
	f.Close()
	if err != nil {
		return errHost
	}
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runNative(ctx, conn, os.Stdin, os.Stdout, auditDir, lab)
}

func runNative(parent context.Context, conn net.Conn, in io.ReadCloser, out io.WriteCloser, auditDir string, lab bool) error {
	lifetime := 30 * time.Minute
	if lab {
		lifetime = labTTL
	}
	ctx, stop := context.WithTimeout(parent, lifetime)
	defer stop()
	defer conn.Close()
	replies := make(chan nativeReply)
	go func() {
		defer stop()
		scan := bufio.NewScanner(conn)
		scan.Buffer(make([]byte, 1024), 8192)
		for scan.Scan() {
			var reply nativeReply
			if json.Unmarshal(scan.Bytes(), &reply) != nil {
				return
			}
			select {
			case replies <- reply:
			case <-ctx.Done():
				return
			}
		}
	}()
	// Serialize native callbacks, including when a client calls all tools at once.
	slot := make(chan struct{}, 1)
	seq := 0
	exchange := func(call context.Context, req nativeRequest) (nativeReply, error) {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		case <-call.Done():
			return nativeReply{}, errHost
		case <-ctx.Done():
			return nativeReply{}, errHost
		}
		if ctx.Err() != nil || call.Err() != nil {
			return nativeReply{}, errHost
		}
		seq++
		req.ID = seq
		deadline, ok := call.Deadline()
		if !ok || conn.SetWriteDeadline(deadline) != nil || json.NewEncoder(conn).Encode(req) != nil {
			stop()
			return nativeReply{}, errHost
		}
		select {
		case reply := <-replies:
			if reply.ID == seq && ctx.Err() == nil && call.Err() == nil {
				return reply, nil
			}
		case <-ctx.Done():
		case <-call.Done():
		}
		stop() // Never reuse the stream after an interrupted native callback.
		return nativeReply{}, errHost
	}
	var scope []embedded.Target
	for _, tool := range tools {
		scope = append(scope, tool.target)
	}
	startup, cancel := context.WithTimeout(ctx, 8*time.Second)
	response, err := exchange(startup, nativeRequest{Scope: scope})
	cancel()
	if err != nil || !response.Approved || response.Rows != nil {
		return errHost
	}
	app := "swift"
	if lab {
		if !response.Binding.valid() {
			return errHost
		}
		app = "shurongo-lab"
	} else if response.Binding != nil {
		return errHost
	}
	r, w, g, err := openSession(auditDir, app, response.Binding, func(call context.Context, t embedded.Target) ([]embedded.Row, error) {
		reply, err := exchange(call, nativeRequest{Target: &t})
		if err != nil || reply.Approved || reply.Binding != nil || len(reply.Rows) != 1 {
			return nil, errHost
		}
		return reply.Rows, nil
	})
	if err != nil {
		return err
	}
	if err = r.Flush(); err == nil {
		server := diagnosticServer(r, w, g)
		err = server.Run(ctx, &mcp.IOTransport{Reader: in, Writer: out, MaxLineLength: 16 << 10})
	}
	r.Revoke(g.ID)
	return errors.Join(err, r.Close())
}
