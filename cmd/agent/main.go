package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/api"
	"github.com/nicebrowser/fingerprint-browser/internal/config"
	"github.com/nicebrowser/fingerprint-browser/internal/fingerprint"
	"github.com/nicebrowser/fingerprint-browser/internal/geoip"
	"github.com/nicebrowser/fingerprint-browser/internal/kernel"
	"github.com/nicebrowser/fingerprint-browser/internal/proxygw"
	"github.com/nicebrowser/fingerprint-browser/internal/storage"
)

func main() {
	cfg, err := config.LoadFromEnv()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	flag.StringVar(&cfg.ListenAddr, "listen", cfg.ListenAddr, "loopback or cluster listen address")
	flag.StringVar(&cfg.AgentToken, "token", cfg.AgentToken, "bearer token injected by desktop shell")
	flag.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "root directory for profiles and db")
	flag.BoolVar(&cfg.Headless, "headless", cfg.Headless, "run kernels in headless mode")
	flag.StringVar(&cfg.ServerURL, "server-url", cfg.ServerURL, "optional central control server URL")
	flag.StringVar(&cfg.ServerToken, "server-token", cfg.ServerToken, "optional central control server token")
	flag.StringVar(&cfg.NodeID, "node-id", cfg.NodeID, "node identifier reported to central server")
	flag.Parse()

	if err := cfg.EnsureDirs(); err != nil {
		log.Fatalf("ensure data dirs: %v", err)
	}

	cipher := storage.NewCipher(cfg.MasterKey)
	store, err := storage.OpenSQLite(cfg.DBPath, cipher)
	if err != nil {
		log.Fatalf("open sqlite: %v", err)
	}
	defer store.Close()

	proxyMgr := proxygw.NewManager()
	geoResolver := geoip.NewResolver(cfg.GeoIPDBPath)
	fpGen := fingerprint.NewGenerator(cfg.FPGeneratorCmd)

	supervisor := kernel.NewSupervisor(
		store,
		proxyMgr,
		geoResolver,
		cfg.Headless,
		kernel.NewCamoufoxDriver(cfg.CamoufoxDir),
		kernel.NewChromiumDriver(cfg.BinDir),
	)
	if err := supervisor.ReconcileOnStartup(); err != nil {
		log.Printf("warning: startup reconciliation failed: %v", err)
	}

	events := api.NewEventHub()
	supervisor.SetEventEmitter(events.Publish)

	handler := api.NewServer(cfg, store, cipher, supervisor, fpGen, events)
	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	hbCtx, hbCancel := context.WithCancel(context.Background())
	defer hbCancel()
	if cfg.ServerURL != "" {
		go runHeartbeatLoop(hbCtx, cfg, supervisor)
	}

	go func() {
		log.Printf("nicebrowser-agent listening on http://%s (data=%s)", cfg.ListenAddr, cfg.DataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	log.Println("shutting down nicebrowser-agent...")
	hbCancel()
	supervisor.StopAll()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}

func runHeartbeatLoop(ctx context.Context, cfg *config.Config, supervisor *kernel.Supervisor) {
	client := &http.Client{Timeout: 5 * time.Second}
	endpoint := strings.TrimRight(cfg.ServerURL, "/") + "/api/v1/nodes/heartbeat"
	send := func() {
		payload, _ := json.Marshal(map[string]any{
			"node_id":         cfg.NodeID,
			"active_sessions": len(supervisor.ListSessions()),
			"listen_addr":     cfg.ListenAddr,
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		if cfg.ServerToken != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.ServerToken)
		}
		resp, err := client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
		}
	}

	send()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send()
		}
	}
}
