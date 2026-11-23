package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/xt-line/polyforge-kit/gateway/internal/gitevidence"
	"github.com/xt-line/polyforge-kit/gateway/internal/httpapi"
	"github.com/xt-line/polyforge-kit/gateway/internal/inventory"
	"github.com/xt-line/polyforge-kit/gateway/internal/overview"
	"github.com/xt-line/polyforge-kit/gateway/internal/pipeline"
	"github.com/xt-line/polyforge-kit/gateway/internal/source"
	webassets "github.com/xt-line/polyforge-kit/gateway/web"
)

func main() {
	inventoryPath := flag.String("inventory", "configs/inventory.json", "path to strict JSON inventory")
	listenAddress := flag.String("listen", "127.0.0.1:8930", "loopback listen address")
	flag.Parse()
	if err := inventory.ValidateListen(*listenAddress); err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	config, err := inventory.Load(*inventoryPath)
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	endpoints := make(map[string]string, len(config.Sources))
	for _, configured := range config.Sources {
		endpoints[configured.SourceID] = configured.Endpoint
	}
	dataDir := os.Getenv("POLYFORGE_GATEWAY_DATA_DIR")
	projectIDs := make([]string, len(config.Projects))
	for index, project := range config.Projects {
		projectIDs[index] = project.ProjectID
	}
	pipelines, err := pipeline.Open(dataDir, projectIDs, nil)
	if err != nil {
		log.Fatalf("startup failed: %v", err)
	}
	controlToken, err := newControlToken()
	if err != nil {
		log.Fatalf("startup failed: generate control token: %v", err)
	}
	liveSources := source.NewLiveReader(endpoints)
	runner := pipeline.NewEngine(pipelines, liveSources)
	service := &overview.Service{Inventory: config, Sources: liveSources, Git: &gitevidence.Git{}}
	server := &http.Server{
		Addr: *listenAddress,
		Handler: httpapi.NewWithOptions(httpapi.Options{
			Generator: service, Assets: webassets.Files, Inventory: config, Pipelines: pipelines, Runner: runner,
			Sources: liveSources, ControlToken: controlToken, AllowedHost: *listenAddress,
		}),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 125 * time.Second, WriteTimeout: 125 * time.Second, IdleTimeout: 30 * time.Second,
	}

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-stopCtx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("polyforge gateway listening on %s", *listenAddress)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}

func newControlToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}
