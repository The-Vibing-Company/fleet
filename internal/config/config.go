package config

import (
	"flag"
	"os"
	"strings"
)

// Config holds runtime settings for fleetd.
type Config struct {
	Addr             string
	IngressAddr      string
	IngressTrustedIP string
	PublicURL        string
	DataDir          string
	BootstrapToken   string
	AllowedOrigins   []string
}

// Load parses flags and environment variables into Config.
func Load(args []string) Config {
	cfg := Config{
		Addr:             envOr("FLEET_ADDR", "127.0.0.1:8080"),
		IngressAddr:      os.Getenv("FLEET_INGRESS_ADDR"),
		IngressTrustedIP: envOr("FLEET_INGRESS_TRUSTED_IP", "172.30.32.2"),
		PublicURL:        strings.TrimRight(strings.TrimSpace(os.Getenv("FLEET_PUBLIC_URL")), "/"),
		DataDir:          envOr("FLEET_DATA_DIR", "./data"),
		BootstrapToken:   os.Getenv("FLEET_BOOTSTRAP_TOKEN"),
	}
	originsRaw := os.Getenv("FLEET_ALLOWED_ORIGINS")

	fs := flag.NewFlagSet("fleetd", flag.ContinueOnError)
	fs.StringVar(&cfg.Addr, "addr", cfg.Addr, "HTTP listen address")
	fs.StringVar(&cfg.IngressAddr, "ingress-addr", cfg.IngressAddr, "Optional HTTP listen address for Home Assistant Ingress")
	fs.StringVar(&cfg.IngressTrustedIP, "ingress-trusted-ip", cfg.IngressTrustedIP, "Trusted proxy IP for Home Assistant Ingress")
	fs.StringVar(&cfg.PublicURL, "public-url", cfg.PublicURL, "Optional public server URL shown in onboarding instructions")
	fs.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "Directory for SQLite DB, keys, and recordings")
	fs.StringVar(&cfg.BootstrapToken, "bootstrap-token", cfg.BootstrapToken, "Optional initial admin API token on first boot")
	fs.StringVar(&originsRaw, "allowed-origins", originsRaw, "Comma-separated allowed Origin URLs for /mcp")
	_ = fs.Parse(args)

	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(cfg.PublicURL), "/")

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
