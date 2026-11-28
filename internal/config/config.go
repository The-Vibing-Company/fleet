package config

import (
	"flag"
	"os"
	"strings"
)

// Config holds runtime settings for fleetd.
type Config struct {
	Addr           string
	DataDir        string
	BootstrapToken string
	AllowedOrigins []string
}

// Load parses flags and environment variables into Config.
func Load(args []string) Config {
	cfg := Config{
		Addr:           envOr("FLEET_ADDR", "127.0.0.1:8080"),
		DataDir:        envOr("FLEET_DATA_DIR", "./data"),
		BootstrapToken: os.Getenv("FLEET_BOOTSTRAP_TOKEN"),
	}
	originsRaw := os.Getenv("FLEET_ALLOWED_ORIGINS")

	fs := flag.NewFlagSet("fleetd", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Directory for SQLite DB, keys, and recordings")
	fs.StringVar(&cfg.BootstrapToken, "bootstrap-token", cfg.BootstrapToken, "Optional initial admin API token on first boot")
	fs.StringVar(&originsRaw, "allowed-origins", originsRaw, "Comma-separated allowed Origin URLs for /mcp")
	_ = fs.Parse(args)

	if originsRaw != "" {
		for _, part := range strings.Split(originsRaw, ",") {
			p := strings.TrimSpace(part)
			if p != "" {
				cfg.AllowedOrigins = append(cfg.AllowedOrigins, p)
			}
		}
	}
	return cfg
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
