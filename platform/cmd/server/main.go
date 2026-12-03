package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/api"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/db"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/geofence"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/ingest"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/jt808server"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/mqtt"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/simulator"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/webui"
	"github.com/gin-gonic/gin"
)

func main() {
	cfgPath := flag.String("config", "config.yaml", "path to YAML configuration file")
	flag.Parse()

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		slog.Error("load config failed", slog.Any("err", err))
		os.Exit(1)
	}

	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()

	// 1. Connect PostgreSQL + PostGIS
	pool, err := db.Connect(rootCtx, cfg.Database)
	if err != nil {
		slog.Error("database connect failed", slog.Any("err", err))
		os.Exit(1)
	}
	defer pool.Close()

	pgVer, postgisVer, err := db.PostGISVersion(rootCtx, pool)
	if err != nil {
		slog.Warn("postgis check before migration", slog.Any("err", err))
	} else {
		slog.Info("connected postgresql", slog.String("pg", pgVer), slog.String("postgis", postgisVer))
	}

	// 2. Run migrations & daily partitions
	if cfg.Database.AutoMigrate {
		if err := db.Migrate(rootCtx, pool); err != nil {
			slog.Error("database migration failed", slog.Any("err", err))
			os.Exit(1)
		}
	}
	createdParts, err := db.EnsureDailyPartitions(rootCtx, pool, time.Now(), cfg.Database.PartitionLookbackDays, cfg.Database.PartitionLookaheadDays)
	if err != nil {
		slog.Error("ensure daily partitions failed", slog.Any("err", err))
		os.Exit(1)
	}
	slog.Info("daily partitions ready", slog.Int("count", len(createdParts)))
	db.StartPartitionScheduler(rootCtx, pool, cfg.Database)

	// 3. Seed organizations, permissions, roles, admin user & settings
	seedRes, err := db.Seed(rootCtx, pool, cfg)
	if err != nil {
		slog.Error("database seed failed", slog.Any("err", err))
		os.Exit(1)
	}

	autoOnboard := cfg.Ingest.AutoOnboard
	var rawSetting []byte
	if err := pool.QueryRow(rootCtx, `SELECT value FROM system_settings WHERE key = 'auto_onboard'`).Scan(&rawSetting); err == nil {
		var s struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.Unmarshal(rawSetting, &s); err == nil {
			autoOnboard = s.Enabled
		}
	}

	// 4. Initialize state cache, EventBus, MQTT, BatchWriter, GeofenceEngine
	stateStore := ingest.NewDeviceStateStore(seedRes, autoOnboard)
	if err := stateStore.LoadFromDB(rootCtx, pool); err != nil {
		slog.Error("load device states failed", slog.Any("err", err))
		os.Exit(1)
	}

	bus := event.NewMemoryBus()
	mqttPub := mqtt.NewPublisher(cfg.MQTT, bus)
	writer := ingest.NewBatchWriter(pool, cfg.Ingest, bus, stateStore)
	geofenceEng := geofence.NewEngine(pool, bus)
	wsHub := api.NewWSHub(bus)
	simMgr := simulator.NewManager(cfg.Server.JT808Addr)

	// 5. Start JT808 TCP Server
	jtServer := jt808server.New(cfg.Server, pool, stateStore, writer, bus)
	jtServer.Start()
	slog.Info("jt808 tcp server listening", slog.String("addr", cfg.Server.JT808Addr))

	// 6. Start HTTP + WebSocket + Embedded SPA Server
	if cfg.Server.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.Recovery(), gin.Logger())

	authSvc := auth.NewService(pool, cfg.Auth)
	app := api.NewApp(cfg, pool, authSvc, stateStore, writer, jtServer, mqttPub, geofenceEng, wsHub, simMgr)
	app.RegisterRoutes(r)
	webui.RegisterSPA(r)

	httpSrv := &http.Server{
		Addr:              cfg.Server.HTTPAddr,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		slog.Info("http admin server listening", slog.String("addr", cfg.Server.HTTPAddr))
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server error", slog.Any("err", err))
		}
	}()

	// 7. Graceful shutdown
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	slog.Info("shutting down gracefully", slog.String("signal", sig.String()))

	simMgr.StopAll()

	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	_ = httpSrv.Shutdown(shutdownCtx)
	wsHub.Close()
	geofenceEng.Close()
	writer.Shutdown(shutdownCtx)
	mqttPub.Close()
	cancelRoot()
	slog.Info("shutdown complete")
}
