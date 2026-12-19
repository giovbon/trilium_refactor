// Package config resolves the runtime configuration from flags and environment
// variables. Every setting can be overridden with a TRILIUM_GO_* variable.
package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Config holds the settings of one backend process.
type Config struct {
	Addr               string
	DataDir            string
	DBPath             string
	InstanceName       string
	InstanceID         string
	ComponentID        string
	CORSOrigins        []string
	DisableCSRF        bool
	SessionTTL         time.Duration
	RememberTTL        time.Duration
	AppVersion         string
	BuildDate          string
	BuildRevision      string
	AllowSetup         bool
	LogLevel           string
	FrontendDir        string
	LegacyBackendURL   string
	LegacyBackendToken string
	LegacyAutostart    bool
	LegacyEntrypoint   string
}

// Version constants reported by /api/app-info and /bootstrap. They can be
// overridden at build time with -ldflags "-X ...".
var (
	Version       = "0.1.0-go"
	BuildDate     = "unknown"
	BuildRevision = "dev"
)

// Default returns the configuration with environment overrides applied.
func Default() Config {
	wd, _ := os.Getwd()
	cfg := Config{
		Addr:          ":8080",
		DataDir:       filepath.Join(wd, "data"),
		InstanceName:  "Trilium (Go backend)",
		InstanceID:    "trilium-go-instance",
		ComponentID:   "trilium-go",
		SessionTTL:    21 * 24 * time.Hour,
		RememberTTL:   30 * 24 * time.Hour,
		AppVersion:    Version,
		BuildDate:     BuildDate,
		BuildRevision: BuildRevision,
		AllowSetup:    true,
		LogLevel:      "info",
	}

	cfg.Addr = envOr("TRILIUM_GO_ADDR", cfg.Addr)
	cfg.DataDir = envOr("TRILIUM_GO_DATA_DIR", cfg.DataDir)
	cfg.DBPath = envOr("TRILIUM_GO_DB_PATH", filepath.Join(cfg.DataDir, "trilium.db"))
	cfg.InstanceName = envOr("TRILIUM_GO_INSTANCE_NAME", cfg.InstanceName)
	cfg.InstanceID = envOr("TRILIUM_GO_INSTANCE_ID", cfg.InstanceID)
	cfg.ComponentID = envOr("TRILIUM_GO_COMPONENT_ID", cfg.ComponentID)
	cfg.LogLevel = envOr("TRILIUM_GO_LOG_LEVEL", cfg.LogLevel)
	cfg.FrontendDir = envOr("TRILIUM_GO_FRONTEND_DIR", defaultFrontendDir(wd))
	cfg.LegacyBackendURL = envOr("TRILIUM_GO_LEGACY_URL", "http://127.0.0.1:18089")
	cfg.LegacyBackendToken = envOr("TRILIUM_GO_LEGACY_TOKEN", "trilium-go-local-bridge")
	cfg.LegacyAutostart = envBool("TRILIUM_GO_LEGACY_AUTOSTART", true)
	cfg.LegacyEntrypoint = envOr("TRILIUM_GO_LEGACY_ENTRYPOINT", defaultLegacyEntrypoint(wd))
	cfg.DisableCSRF = envBool("TRILIUM_GO_DISABLE_CSRF", false)
	cfg.AllowSetup = envBool("TRILIUM_GO_ALLOW_SETUP", true)

	if origins := os.Getenv("TRILIUM_GO_CORS_ORIGINS"); origins != "" {
		for _, origin := range strings.Split(origins, ",") {
			if trimmed := strings.TrimSpace(origin); trimmed != "" {
				cfg.CORSOrigins = append(cfg.CORSOrigins, trimmed)
			}
		}
	} else {
		// Sensible defaults for a Vite dev server beside the API.
		cfg.CORSOrigins = []string{"http://localhost:5173", "http://127.0.0.1:5173"}
	}

	if ttl := envDuration("TRILIUM_GO_SESSION_TTL", 0); ttl > 0 {
		cfg.SessionTTL = ttl
	}
	if ttl := envDuration("TRILIUM_GO_REMEMBER_TTL", 0); ttl > 0 {
		cfg.RememberTTL = ttl
	}
	cfg.AppVersion = envOr("TRILIUM_GO_APP_VERSION", cfg.AppVersion)

	return cfg
}

// Platform reports the operating system name in the shape the client expects.
func (c Config) Platform() string {
	return runtime.GOOS
}

func defaultFrontendDir(wd string) string {
	candidates := []string{
		filepath.Join(wd, "frontend", "dist"),
		filepath.Join(wd, "..", "frontend", "dist"),
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			abs, err := filepath.Abs(candidate)
			if err == nil {
				return abs
			}
			return candidate
		}
	}
	return ""
}

func defaultLegacyEntrypoint(wd string) string {
	candidates := []string{
		filepath.Join(wd, "legacy-backend", "apps", "server", "src", "bridge_main.ts"),
		filepath.Join(wd, "..", "legacy-backend", "apps", "server", "src", "bridge_main.ts"),
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			abs, err := filepath.Abs(candidate)
			if err == nil {
				return abs
			}
			return candidate
		}
	}
	return ""
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func envBool(name string, fallback bool) bool {
	value, ok := os.LookupEnv(name)
	if !ok {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envDuration(name string, fallback time.Duration) time.Duration {
	value := os.Getenv(name)
	if value == "" {
		return fallback
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}
	return parsed
}
