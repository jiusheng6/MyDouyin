// Command mydouyin-web serves the browser client and its private core on one port.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"douyin/internal/core"
	"douyin/internal/netproxy"
	"douyin/internal/plugin"
	"douyin/internal/securestore"
	"douyin/internal/tiktok"
	"douyin/internal/webbrowser"
	"douyin/internal/webclient"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--pair" {
		code, err := webclient.GeneratePairCode(dataDir(), os.Getenv("MYDOUYIN_WEB_PASSWORD"))
		if err != nil {
			log.Fatal("无法生成授权码，请检查访问口令和数据目录权限")
		}
		fmt.Println(code)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(os.Args) == 2 && os.Args[1] == "--check-browser" {
		if err := checkBrowser(ctx); err != nil {
			log.Fatal(err)
		}
		log.Print("Chromium sandbox and local page OK")
		return
	}
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func dataDir() string {
	if data := os.Getenv("MYDOUYIN_DATA_DIR"); data != "" {
		return data
	}
	return "/data"
}

func checkBrowser(ctx context.Context) error {
	b, err := webbrowser.New(os.Getenv("MYDOUYIN_WEB_CHROMIUM"))
	if err != nil {
		return err
	}
	defer b.Close()
	return b.Check(ctx)
}

func run(ctx context.Context) error {
	password := os.Getenv("MYDOUYIN_WEB_PASSWORD")
	chrome := os.Getenv("MYDOUYIN_WEB_CHROMIUM")
	if (chrome != "" || os.Getenv("MYDOUYIN_PANDA_KEY_FILE") != "") && strings.TrimSpace(password) == "" {
		return errors.New("MYDOUYIN_WEB_PASSWORD is required when Chromium or PandaLive account storage is enabled")
	}
	addr := os.Getenv("MYDOUYIN_WEB_ADDR")
	if addr == "" {
		addr = "0.0.0.0:8080"
	}
	data := dataDir()
	proxy := os.Getenv("MYDOUYIN_PROXY")
	if _, err := netproxy.Parse(proxy); err != nil {
		return errors.New("invalid MYDOUYIN_PROXY: expected an HTTP(S) or SOCKS5 URL")
	}
	if password == "" && !loopbackOnly(addr) && os.Getenv("MYDOUYIN_WEB_ALLOW_NO_PASSWORD") != "1" {
		return fmt.Errorf("MYDOUYIN_WEB_ADDR=%s accepts other devices, so MYDOUYIN_WEB_PASSWORD must be set "+
			"(请设置访问口令；仅本机使用时改为 127.0.0.1:8080，已有反代鉴权时可设 MYDOUYIN_WEB_ALLOW_NO_PASSWORD=1)", addr)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	store, err := tiktok.OpenWebCookieStore(data, os.Getenv("MYDOUYIN_PANDA_KEY_FILE"))
	if err != nil {
		return errors.New("TikTok 授权存储初始化失败，请检查原有服务密钥和数据卷")
	}
	sealer, err := securestore.Default()
	if err != nil {
		return err
	}
	securestore.Use(sealer)
	cfg := core.Config{
		TikTokStore:       store,
		HanimeLocal:       os.Getenv("MYDOUYIN_HANIME_LOCAL") == "1",
		HanimeRemoteProxy: strings.TrimSpace(os.Getenv("MYDOUYIN_HANIME_REMOTE_PROXY")),
		DeviceName:        "MyDouyin Web", AppVersion: webclient.Version, Platform: plugin.PlatformWeb, HostVersion: webclient.Version,
		SystemProxy: proxy, EnableRemoteWeb: false,
	}
	if chrome != "" {
		b, err := webbrowser.NewWithStore(chrome, store)
		if err != nil {
			return err
		}
		defer b.Close()
		cfg.Browser = b
	}
	engine, err := core.Start(data, filepath.Join(data, "cache"), cfg)
	if err != nil {
		return fmt.Errorf("start core: %w", err)
	}
	defer engine.Close()
	if password == "" {
		log.Print("未设置 MYDOUYIN_WEB_PASSWORD，所有可访问此端口的设备都能使用账号和修改设置。请仅在可信内网使用。")
	}
	handler, err := webclient.NewPersistentWithTikTok(engine.Info(), password, data, engine.TikTokBrowser)
	if err != nil {
		return fmt.Errorf("start web gateway: %w", err)
	}
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	failed := make(chan error, 1)
	go func() { failed <- server.Serve(ln) }()
	log.Printf("MyDouyin Web listening on %s", ln.Addr())
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(deadline); err != nil {
			server.Close()
			return err
		}
		return nil
	}
}

// loopbackOnly reports whether addr accepts connections from this machine
// only. An empty host listens on every interface.
func loopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}
