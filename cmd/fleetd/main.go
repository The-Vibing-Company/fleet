package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"fleet/internal/api"
	"fleet/internal/auth"
	"fleet/internal/config"
	"fleet/internal/hub"
	"fleet/internal/mcp"
	"fleet/internal/mcu"
	"fleet/internal/store"
	"fleet/web"
)

func main() {
	cfg := config.Load(os.Args[1:])

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	_ = os.MkdirAll(filepath.Join(cfg.DataDir, "downloads"), 0o755)

	masterKey, err := store.LoadOrCreateMasterKey(filepath.Join(cfg.DataDir, "master.key"))
	if err != nil {
		log.Fatalf("master key: %v", err)
	}

	st, err := store.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("open sqlite store: %v", err)
	}
	defer st.Close()

	// Bootstrap initial admin API key if database has no keys yet.
	keyCount, err := st.CountAPIKeys()
	if err != nil {
		log.Fatalf("count api keys: %v", err)
	}
	if keyCount == 0 {
		raw := cfg.BootstrapToken
		var prefix, hash string
		if raw != "" {
			if len(raw) >= 14 {
				prefix = raw[:14]
			} else {
				prefix = raw
			}
			hash = auth.HashToken(raw)
		} else {
			var gerr error
			raw, prefix, hash, gerr = auth.GenerateKey(auth.ScopeAdmin)
			if gerr != nil {
				log.Fatalf("generate bootstrap key: %v", gerr)
			}
		}
		if err := st.CreateAPIKey(&store.APIKey{
			Name:    "bootstrap-admin",
			Prefix:  prefix,
			KeyHash: hash,
			Scope:   auth.ScopeAdmin,
		}); err != nil {
			log.Fatalf("store bootstrap key: %v", err)
		}
		fmt.Printf("\n========================================================\n")
		fmt.Printf("  FLEET INITIAL ADMIN TOKEN: %s\n", raw)
		fmt.Printf("  (Save this token — it is only printed once on first boot)\n")
		fmt.Printf("========================================================\n\n")
	}

	h := hub.New()
	broker := mcu.NewStreamBroker(cfg.DataDir, st, h)
	mcuHandler := &mcu.Handler{Store: st, Hub: h, Broker: broker}
	mcpServer := &mcp.Server{Store: st, Hub: h, Broker: broker, MasterKey: masterKey}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go mcuHandler.StartPollSweeper(ctx, 15*time.Second, 60*time.Second)

	srv := &api.Server{
		Store:     st,
		Hub:       h,
		Broker:    broker,
		MCU:       mcuHandler,
		MCP:       mcpServer,
		Auth:      &auth.Middleware{Store: st, AllowedOrigins: cfg.AllowedOrigins},
		MasterKey: masterKey,
		DataDir:   cfg.DataDir,
		WebFS:     web.DistFS(),
		PublicURL: cfg.PublicURL,
		HAAddon:   cfg.IngressAddr != "",
	}

	router := srv.Router()
	httpSrv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("fleetd listening on http://%s (data_dir=%s)", cfg.Addr, cfg.DataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	var ingressSrv *http.Server
	if cfg.IngressAddr != "" {
		ingressSrv = &http.Server{
			Addr:              cfg.IngressAddr,
			Handler:           auth.IngressMiddleware(cfg.IngressTrustedIP)(router),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			log.Printf("fleetd ingress listening on http://%s (trusted_ip=%s)", cfg.IngressAddr, cfg.IngressTrustedIP)
			if err := ingressSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatalf("ingress http server: %v", err)
			}
		}()
	}

	<-ctx.Done()
	log.Println("fleetd shutting down...")
	shCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shCtx)
	if ingressSrv != nil {
		_ = ingressSrv.Shutdown(shCtx)
	}
}
