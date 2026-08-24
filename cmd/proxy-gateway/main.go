package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"mihomo-proxy/internal/api"
	"mihomo-proxy/internal/config"
	reposqlite "mihomo-proxy/internal/repo/sqlite"
	"mihomo-proxy/internal/service"
)

func main() {
	cfg := config.Load()

	repo, err := reposqlite.NewNodeRepository(cfg.DBPath)
	if err != nil {
		log.Fatalf("init repository failed: %v", err)
	}
	defer repo.Close()

	nodeChecker := service.NewNodeChecker(cfg.ProxyAddr, cfg.CheckTarget, "x", time.Duration(cfg.CheckTimeout)*time.Second)
	nodeSvc := service.NewNodeService(repo, nodeChecker)
	subscriptionSvc := service.NewSubscriptionService(repo, nodeSvc)
	nodeGroupSvc := service.NewNodeGroupService(repo, nodeSvc)
	mihomoConfigSvc := service.NewMihomoConfigService(repo, cfg.MihomoConfigPath, cfg.MihomoControllerURL, cfg.MihomoRuntimeConfigPath)
	activitySvc := service.NewActivityService(repo)
	sessionSvc := service.NewProxySessionService(repo)
	settingsSvc := service.NewSettingsService(repo, nodeChecker, service.DefaultNodeCheckSettings(cfg.CheckTarget, cfg.CheckTimeout))
	adminAuthSvc := service.NewAdminAuthService(cfg.AdminKey)
	if _, err := settingsSvc.ApplyNodeCheckSettings(context.Background()); err != nil {
		log.Printf("apply node check settings failed: %v", err)
	}

	var mihomoProc *service.MihomoProcess
	if cfg.MihomoAutoSpawn {
		if _, err := os.Stat(cfg.MihomoConfigPath); os.IsNotExist(err) {
			if _, err := mihomoConfigSvc.Sync(context.Background()); err != nil {
				log.Fatalf("generate initial mihomo config failed: %v", err)
			}
		}
		mihomoProc = service.NewMihomoProcess(cfg.MihomoBinary, cfg.MihomoConfigPath, cfg.MihomoControllerURL)
		if err := mihomoProc.Start(); err != nil {
			log.Fatalf("failed to start mihomo: %v", err)
		}
	}

	nodeCheckScheduler := service.NewNodeCheckScheduler(nodeSvc, settingsSvc, activitySvc)
	nodeCheckScheduler.Start()
	logCleanupScheduler := service.NewLogCleanupScheduler(repo, settingsSvc, activitySvc)
	logCleanupScheduler.Start()

	controlMux := http.NewServeMux()
	api.NewControlHandler(nodeSvc, subscriptionSvc, nodeGroupSvc, mihomoConfigSvc, activitySvc, sessionSvc, settingsSvc, nodeCheckScheduler, logCleanupScheduler, adminAuthSvc).Register(controlMux)
	controlMux.Handle("/admin/", http.StripPrefix("/admin/", http.FileServer(http.Dir("web/admin"))))
	controlMux.HandleFunc("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusTemporaryRedirect)
	})
	controlSrv := &http.Server{
		Addr:    cfg.ControlAddr,
		Handler: api.NewLoggingMiddleware(api.NewAdminAuthMiddleware(controlMux, adminAuthSvc)),
	}

	servers := []gracefulServer{controlSrv, nodeCheckScheduler, logCleanupScheduler}

	go func() {
		log.Printf("control api listening at %s", cfg.ControlAddr)
		if err := controlSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("control server failed: %v", err)
		}
	}()

	if cfg.AdminOnly {
		log.Printf("admin-only mode enabled: skip proxy and socks5 listeners")
		waitForShutdown(servers...)
		if mihomoProc != nil {
			mihomoProc.Stop()
		}
		return
	}

	if cfg.ProxyAddr != "" {
		proxyHandler := api.NewProxyHandler(nodeSvc, sessionSvc, cfg.UpstreamHost)
		proxySrv := &http.Server{
			Addr:    cfg.ProxyAddr,
			Handler: api.NewLoggingMiddleware(proxyHandler),
		}
		servers = append(servers, proxySrv)
		go func() {
			log.Printf("proxy server listening at %s", cfg.ProxyAddr)
			if err := proxySrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Fatalf("proxy server failed: %v", err)
			}
		}()
	}

	if cfg.Socks5Addr != "" {
		socks5Srv := api.NewSOCKS5ProxyServer(cfg.Socks5Addr, nodeSvc, sessionSvc, cfg.UpstreamHost, api.SOCKS5ServerOptions{
			AuthMode:    cfg.Socks5Auth,
			DefaultPort: cfg.Socks5Port,
		})
		servers = append(servers, socks5Srv)
		go func() {
			if err := socks5Srv.ListenAndServe(); err != nil {
				log.Fatalf("socks5 server failed: %v", err)
			}
		}()
	}

	waitForShutdown(servers...)
	if mihomoProc != nil {
		mihomoProc.Stop()
	}
}

type gracefulServer interface {
	Shutdown(context.Context) error
}

func waitForShutdown(servers ...gracefulServer) {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for _, s := range servers {
		if s == nil {
			continue
		}
		_ = s.Shutdown(ctx)
	}
}
