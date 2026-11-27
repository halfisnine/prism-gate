package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/halfisnine/prism-gate/internal/bootstrap"
	"github.com/halfisnine/prism-gate/internal/httpapi"
	"github.com/halfisnine/prism-gate/internal/store"
	"github.com/halfisnine/prism-gate/web"
)

var version = "dev-foundation"

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("PrismGate stopped", "error", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	if len(args) == 1 && (args[0] == "--version" || args[0] == "version") {
		fmt.Println(version)
		return nil
	}
	if len(args) == 0 {
		return errors.New("usage: prismgate init-config|serve|healthcheck --config <path>")
	}
	command := args[0]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	configPath := flags.String("config", "config.yaml", "configuration file")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if command == "init-config" {
		if err := bootstrap.Generate(*configPath); err != nil {
			return err
		}
		fmt.Println("Configuration created with random credentials; read the local file to obtain them.")
		return nil
	}
	if command != "serve" && command != "healthcheck" {
		return errors.New("unknown subcommand")
	}
	c, err := bootstrap.Load(*configPath)
	if err != nil {
		return err
	}
	if command == "healthcheck" {
		return healthcheck(c)
	}
	if c.Storage.Driver != "sqlite" {
		return errors.New("PostgreSQL cluster storage is not implemented in the foundation milestone")
	}
	assets := web.Assets()
	if _, err = fs.Stat(assets, "index.html"); err != nil {
		return errors.New("frontend build missing; run npm --prefix web run build before compiling the server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	repo, err := store.OpenSQLite(ctx, c.Storage.DataDir)
	cancel()
	if err != nil {
		return err
	}
	defer repo.Close()
	app := httpapi.New(c, repo, assets, version)
	defer app.Close()
	samplers, cancelSamplers := context.WithCancel(context.Background())
	defer cancelSamplers()
	go app.RunSampler(samplers)
	server := &http.Server{Addr: c.Server.Listen, Handler: app.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	listener, err := net.Listen("tcp", c.Server.Listen)
	if err != nil {
		return fmt.Errorf("listen HTTP: %w", err)
	}
	socketPath := filepath.Join(c.Storage.DataDir, "health.sock")
	// We own the standalone directory lock, so a socket here can only be stale.
	if err = os.Remove(socketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		listener.Close()
		return err
	}
	local, err := net.Listen("unix", socketPath)
	if err != nil {
		listener.Close()
		return err
	}
	defer os.Remove(socketPath)
	if err = os.Chmod(socketPath, 0600); err != nil {
		listener.Close()
		local.Close()
		return err
	}
	localMux := http.NewServeMux()
	localMux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Err() != nil {
			return
		}
		w.WriteHeader(200)
		_, _ = io.WriteString(w, "ok\n")
	})
	localServer := &http.Server{Handler: localMux, ReadHeaderTimeout: 3 * time.Second}
	errCh := make(chan error, 2)
	go func() { errCh <- server.Serve(listener) }()
	go func() { errCh <- localServer.Serve(local) }()
	slog.Info("PrismGate started", "listen", listener.Addr().String(), "mode", "standalone", "chat", true, "messages", true, "gemini", true, "sse", true)
	sig, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var serveErr error
	select {
	case <-sig.Done():
	case serveErr = <-errCh:
	}
	app.Drain()
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), c.Shutdown.DrainTimeout)
	defer cancelShutdown()
	err = server.Shutdown(shutdown)
	if err != nil {
		_ = server.Close()
	}
	_ = localServer.Close()
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}
	return errors.Join(serveErr, err)
}
func healthcheck(c bootstrap.Config) error {
	client := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(c.Storage.DataDir, "health.sock"))
	}}}
	r, err := client.Get("http://unix/healthz")
	if err != nil {
		return errors.New("local healthcheck failed")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return errors.New("local healthcheck unhealthy")
	}
	return nil
}
