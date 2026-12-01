package main

import (
	"context"
	"encoding/json"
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

	"github.com/halfisnine/prism-gate/internal/backup"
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
	backupOutput := flags.String("output", "", "new offline backup directory")
	backupSource := flags.String("source", "", "offline backup source directory")
	restoreDestination := flags.String("destination", "", "new restored data directory")
	backupLogs := flags.Bool("include-logs", true, "include request log database")
	configPath := flags.String("config", "config.yaml", "configuration file")
	expectedEpoch := flags.Int64("expected-auth-epoch", 0, "expected current cluster credential epoch")
	enabledMaintenance := flags.Bool("enabled", true, "maintenance enabled")
	nextConfig := flags.String("next-config", "", "new private configuration file for credential rotation")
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
	if command != "serve" && command != "healthcheck" && command != "cluster-maintenance" && command != "cluster-rotate" && command != "cluster-status" && command != "resources-collect" && command != "backup" && command != "restore" {
		return errors.New("unknown subcommand")
	}
	if command == "restore" {
		if *backupSource == "" || *restoreDestination == "" {
			return errors.New("restore requires --source and --destination")
		}
		return backup.Restore(*backupSource, *restoreDestination)
	}
	c, err := bootstrap.Load(*configPath)
	if err != nil {
		return err
	}
	if command == "backup" {
		if *backupOutput == "" {
			return errors.New("backup requires --output")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return backup.Backup(ctx, c, *configPath, *backupOutput, *backupLogs)
	}
	if command == "healthcheck" {
		return healthcheck(c)
	}

	assets := web.Assets()
	if _, err = fs.Stat(assets, "index.html"); err != nil {
		return errors.New("frontend build missing; run npm --prefix web run build before compiling the server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	var repo *store.SQLite
	if c.Storage.Driver == "postgres" {
		identity := clusterIdentity(c)
		repo, err = store.OpenPostgres(ctx, c.Storage.DataDir, c.Storage.DSNFile, identity, command == "serve")
	} else {
		repo, err = store.OpenSQLite(ctx, c.Storage.DataDir)
	}
	cancel()
	if err != nil {
		return err
	}
	defer repo.Close()
	if command != "serve" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		switch command {
		case "cluster-maintenance":
			return repo.SetMaintenance(ctx, *expectedEpoch, *enabledMaintenance)
		case "cluster-rotate":
			if *nextConfig == "" {
				return errors.New("--next-config is required")
			}
			next, e := bootstrap.Load(*nextConfig)
			if e != nil {
				return e
			}
			if next.Cluster.ID != c.Cluster.ID || next.Cluster.AuthEpoch != *expectedEpoch+1 {
				return errors.New("next config must preserve cluster ID and advance auth_epoch by one")
			}
			return repo.RotateCredentials(ctx, *expectedEpoch, clusterIdentity(next).Credentials)
		case "cluster-status":
			v, e := repo.ClusterStatus(ctx)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(v)
		case "resources-collect":
			v, e := repo.CollectResources(store.WithImmediate(ctx, 0, nil), 0, nil)
			if e != nil {
				return e
			}
			return json.NewEncoder(os.Stdout).Encode(v)
		}
	}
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
	slog.Info("PrismGate started", "listen", listener.Addr().String(), "mode", map[bool]string{true: "cluster", false: "standalone"}[repo.Shared()], "chat", true, "messages", true, "gemini", true, "sse", true)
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

func clusterIdentity(c bootstrap.Config) store.ClusterIdentity {
	id := store.ClusterIdentity{ClusterID: c.Cluster.ID, InstanceID: c.Cluster.InstanceID, AuthEpoch: c.Cluster.AuthEpoch}
	id.Credentials[0] = store.Digest([]byte(c.Auth.AdminKey))
	for _, k := range c.Auth.UpstreamKeys {
		index := 1
		if k.ID == "upstream-b" {
			index = 2
		}
		id.Credentials[index] = store.Digest([]byte(k.Value))
	}
	return id
}
