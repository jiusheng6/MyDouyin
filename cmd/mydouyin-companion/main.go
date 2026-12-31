// Command mydouyin-companion runs the headless pure-Go MyDouyin Companion
// Server for Linux, Docker, and NAS deployments (#416).
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	_ "golang.org/x/crypto/x509roots/fallback"

	"douyin/internal/companiond"
	"douyin/internal/companiond/webui"
	"douyin/internal/securestore"
)

func main() {
	var (
		dataDir     = flag.String("data-dir", envOr("MYDOUYIN_DATA_DIR", defaultDataDir()), "persistent data directory for pairings, sessions, subscriptions, and watch history")
		port        = flag.Int("port", envIntOr("MYDOUYIN_COMPANION_PORT", companiond.DefaultCompanionPort), "Android TV companion sync TCP port")
		adminAddr   = flag.String("admin-addr", envOr("MYDOUYIN_ADMIN_ADDR", companiond.DefaultAdminAddr), "LAN Admin WebUI and REST API listen address (keep separate from -port)")
		adminToken  = flag.String("admin-token", envOr("MYDOUYIN_ADMIN_TOKEN", ""), "Admin WebUI/API token (auto-generated into <data-dir>/admin-token when empty)")
		serverName  = flag.String("name", envOr("MYDOUYIN_SERVER_NAME", ""), "display name shown to Android TV devices")
		showVersion = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println(companiond.Version)
		return
	}
	if *port < 1 || *port > 65535 {
		log.Fatalf("invalid -port %d (must be 1..65535)", *port)
	}

	sealer, err := securestore.Default()
	if err != nil {
		log.Fatal(err)
	}
	securestore.Use(sealer)

	srv, err := companiond.New(companiond.Config{
		DataDir:       *dataDir,
		ServerName:    *serverName,
		CompanionPort: *port,
		AdminAddr:     *adminAddr,
		AdminToken:    *adminToken,
		WebUI:         webui.Handler(),
	})
	if err != nil {
		log.Fatalf("init companion server: %v", err)
	}
	if err := srv.Start(); err != nil {
		log.Fatalf("start companion server: %v", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("received %s, shutting down...", sig)
	if err := srv.Close(); err != nil {
		log.Printf("shutdown error: %v", err)
	}
}

func defaultDataDir() string {
	if base, err := os.UserConfigDir(); err == nil && strings.TrimSpace(base) != "" {
		return filepath.Join(base, "mydouyin-companion")
	}
	return "./data"
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 65535 {
		return fallback
	}
	return n
}
