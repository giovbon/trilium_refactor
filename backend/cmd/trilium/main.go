// Command trilium runs the Trilium Go backend.
package main

import (
	"context"
	"log"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"trilium-go/internal/api"
	"trilium-go/internal/config"
	"trilium-go/internal/service"
	"trilium-go/internal/store"
)

func main() {
	cfg := config.Default()
	if abs, err := filepath.Abs(cfg.DataDir); err == nil {
		cfg.DataDir = abs
	}
	if abs, err := filepath.Abs(cfg.DBPath); err == nil {
		cfg.DBPath = abs
	}

	st, err := store.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer st.Close()

	svc := service.New(st, cfg)
	ctx := context.Background()
	if _, err := svc.EnsureInitialized(ctx); err != nil {
		log.Fatalf("initialize database: %v", err)
	}

	// Start the temporary Node legacy backend after the Go backend has created
	// and initialized the shared database, before accepting requests so advanced
	// routes can be proxied immediately.
	stopLegacy := startLegacyBackend(cfg)
	defer stopLegacy()

	// Periodically clean up expired sessions.
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				svc.CleanupExpiredSessions(context.Background())
			case <-ctx.Done():
				return
			}
		}
	}()

	srv := api.New(svc, cfg)
	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := api.Serve(sigCtx, srv, cfg.Addr); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

func startLegacyBackend(cfg config.Config) func() {
	noop := func() {}
	if !cfg.LegacyAutostart || cfg.LegacyBackendURL == "" {
		return noop
	}
	entry := cfg.LegacyEntrypoint
	if entry == "" {
		log.Printf("legacy backend: entrypoint not found; running in Go-only mode")
		return noop
	}
	if _, err := os.Stat(entry); err != nil {
		log.Printf("legacy backend: entrypoint unavailable (%v); running in Go-only mode", err)
		return noop
	}
	legacyURL, err := url.Parse(cfg.LegacyBackendURL)
	if err != nil || legacyURL.Host == "" {
		log.Printf("legacy backend: invalid TRILIUM_GO_LEGACY_URL %q; running in Go-only mode", cfg.LegacyBackendURL)
		return noop
	}
	legacyHost := legacyURL.Hostname()
	if legacyHost == "" || legacyHost == "0.0.0.0" || legacyHost == "::" {
		legacyHost = "127.0.0.1"
	}
	legacyPort := legacyURL.Port()
	if legacyPort == "" {
		if legacyURL.Scheme == "https" {
			legacyPort = "443"
		} else {
			legacyPort = "80"
		}
	}

	// If something is already listening at the legacy endpoint, reuse it.
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort(legacyHost, legacyPort), 500*time.Millisecond); err == nil {
		_ = conn.Close()
		log.Printf("legacy backend: reusing existing listener at %s", cfg.LegacyBackendURL)
		return noop
	}

	root := findWorkspaceRoot(entry)
	if root == "" {
		log.Printf("legacy backend: workspace root not found; running in Go-only mode")
		return noop
	}
	tsx := filepath.Join(root, "node_modules", ".bin", "tsx")
	if _, err := os.Stat(tsx); err != nil {
		log.Printf("legacy backend: tsx not found at %s (run pnpm install); running in Go-only mode", tsx)
		return noop
	}

	cmd := exec.Command(tsx, entry)
	cmd.Dir = root
	env := os.Environ()
	env = append(env,
		"NODE_ENV=production",
		"TRILIUM_ENV=production",
		"TRILIUM_DATA_DIR="+cfg.DataDir,
		"TRILIUM_DOCUMENT_PATH="+cfg.DBPath,
		"TRILIUM_RESOURCE_DIR="+filepath.Join(root, "legacy-backend", "apps", "server", "src"),
		"TRILIUM_LEGACY_HOST="+legacyHost,
		"TRILIUM_LEGACY_PORT="+legacyPort,
		"TRILIUM_LEGACY_INTERNAL_TOKEN="+cfg.LegacyBackendToken,
		"TRILIUM_GO_INTERNAL_URL="+internalBaseURL(cfg.Addr),
	)
	cmd.Env = env
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		log.Printf("legacy backend: failed to start: %v; running in Go-only mode", err)
		return noop
	}
	log.Printf("legacy backend: started pid %d (%s)", cmd.Process.Pid, entry)

	exited := make(chan struct{})
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("legacy backend: process exited: %v", err)
		}
		close(exited)
	}()

	addr := net.JoinHostPort(legacyHost, legacyPort)
	deadline := time.Now().Add(30 * time.Second)
	for {
		if conn, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
			_ = conn.Close()
			log.Printf("legacy backend: ready at %s", addr)
			break
		}
		select {
		case <-exited:
			log.Printf("legacy backend: exited before becoming ready; Go-only mode remains available")
			return noop
		default:
		}
		if time.Now().After(deadline) {
			log.Printf("legacy backend: not ready after 30s; continuing while it starts")
			break
		}
		time.Sleep(200 * time.Millisecond)
	}

	return func() {
		if cmd.Process == nil {
			return
		}
		pgid := cmd.Process.Pid
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			<-exited
		}
	}
}

func findWorkspaceRoot(entry string) string {
	dir := filepath.Dir(entry)
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "node_modules", ".bin", "tsx")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	if wd, err := os.Getwd(); err == nil {
		for _, candidate := range []string{wd, filepath.Dir(wd)} {
			if _, err := os.Stat(filepath.Join(candidate, "node_modules", ".bin", "tsx")); err == nil {
				return candidate
			}
		}
	}
	return ""
}

func internalBaseURL(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		if strings.HasPrefix(addr, ":") {
			port = strings.TrimPrefix(addr, ":")
		} else {
			return "http://127.0.0.1:8080"
		}
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}
