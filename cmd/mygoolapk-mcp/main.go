// Command mygoolapk-mcp serves read-only Coolapk queries over the Model Context
// Protocol, as a guest: over stdio for a local client, or over Streamable
// HTTP for clients elsewhere on the network.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"app/internal/backend/live"
	"app/internal/diaglog"
	"app/internal/netconf"
	"app/internal/statefile"
)

// version is set at release builds with -ldflags "-X main.version=<version>".
var version = "dev"

func main() {
	httpAddr := flag.String("http", "", "serve Streamable HTTP at this address, as 0.0.0.0:18765, instead of stdio")
	checkUpdate := flag.Bool("check-update", false, "check GitHub for the latest release and exit")
	noUpdateCheck := flag.Bool("no-update-check", false, "disable automatic update checks")
	showVersion := flag.Bool("version", false, "print the version and exit")
	dataDir := flag.String("data", "", "directory of the device identity (default: <user config dir>/mygoolapk-mcp)")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	diaglog.Install()
	netconf.Install()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	updates := &updateChecker{current: version, endpoint: latestReleaseURL}
	var err error
	if *checkUpdate {
		var report string
		report, err = updates.check(ctx)
		if err == nil {
			fmt.Println(report)
		}
	} else {
		err = run(ctx, *httpAddr, *dataDir, updates, !*noUpdateCheck)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mygoolapk-mcp:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, httpAddr, dataDir string, updates *updateChecker, automatic bool) error {
	if dataDir == "" {
		dir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(dir, "mygoolapk-mcp")
	}
	b, err := live.NewGuest(dataDir)
	if err != nil {
		return err
	}
	if automatic {
		updates.start(ctx, dataDir)
	}
	server := newServer(b, updates)
	if httpAddr == "" {
		return server.Run(ctx, &mcp.StdioTransport{})
	}
	return serveHTTP(ctx, server, httpAddr, dataDir)
}

// serveHTTP answers MCP requests that carry the bearer token. The token comes
// from MYGOOLAPK_MCP_TOKEN, or is generated once and kept in the data directory.
func serveHTTP(ctx context.Context, server *mcp.Server, addr, dataDir string) error {
	token, err := httpToken(dataDir)
	if err != nil {
		return err
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	want := []byte("Bearer " + token)
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		// A browser page must not reach the server through the user's network.
		if r.Header.Get("Origin") != "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	})
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	diaglog.Infof("mcp: serving http://%s/mcp", listener.Addr())
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	return runHTTP(ctx, srv, listener)
}

func runHTTP(ctx context.Context, srv *http.Server, listener net.Listener) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}

func httpToken(dataDir string) (string, error) {
	if token := strings.TrimSpace(os.Getenv("MYGOOLAPK_MCP_TOKEN")); token != "" {
		return token, nil
	}
	path := filepath.Join(dataDir, "http-token")
	data, err := statefile.LoadOrCreate(path, func() ([]byte, error) {
		raw := make([]byte, 32)
		rand.Read(raw)
		return []byte(base64.RawURLEncoding.EncodeToString(raw) + "\n"), nil
	})
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", errors.New("http-token 文件为空")
	}
	return token, nil
}
