package api

import (
	"github.com/cuteLittleDevil/go-jt808/platform/internal/auth"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/geofence"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/ingest"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/jt808server"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/mqtt"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/simulator"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	cfg         *config.Config
	pool        *pgxpool.Pool
	authSvc     *auth.Service
	state       *ingest.DeviceStateStore
	writer      *ingest.BatchWriter
	jt808       *jt808server.Server
	mqtt        *mqtt.Publisher
	geofenceEng *geofence.Engine
	wsHub       *WSHub
	sim         *simulator.Manager
}

func NewApp(
	cfg *config.Config,
	pool *pgxpool.Pool,
	authSvc *auth.Service,
	state *ingest.DeviceStateStore,
	writer *ingest.BatchWriter,
	jt808 *jt808server.Server,
	mqttPub *mqtt.Publisher,
	geofenceEng *geofence.Engine,
	wsHub *WSHub,
	sim *simulator.Manager,
) *App {
	return &App{
		cfg:         cfg,
		pool:        pool,
		authSvc:     authSvc,
		state:       state,
		writer:      writer,
		jt808:       jt808,
		mqtt:        mqttPub,
		geofenceEng: geofenceEng,
		wsHub:       wsHub,
		sim:         sim,
	}
}

func (a *App) RegisterRoutes(r *gin.Engine) {
	r.Use(corsMiddleware())

	// OpenAPI spec & UI
	r.GET("/openapi.yaml", a.serveOpenAPI)
	r.GET("/docs", a.serveDocs)

	v1 := r.Group("/api/v1")
	{
		v1.GET("/health", a.health)
		v1.GET("/config/public", a.publicConfig)
		v1.POST("/auth/login", a.login)
	}

	authed := v1.Group("", a.authSvc.Authenticate())
	{
		authed.GET("/auth/me", a.me)
		authed.POST("/auth/password", a.changePassword)

		// WebSocket real-time push
		authed.GET("/ws", auth.RequirePerm("location:read"), a.wsHub.HandleWS)

		// Organizations
		authed.GET("/orgs", auth.RequirePerm("org:read"), a.listOrgs)
		authed.POST("/orgs", auth.RequirePerm("org:write"), a.createOrg)
		authed.PUT("/orgs/:id", auth.RequirePerm("org:write"), a.updateOrg)
		authed.DELETE("/orgs/:id", auth.RequirePerm("org:write"), a.deleteOrg)

		// Roles & Permissions
		authed.GET("/permissions", auth.RequirePerm("role:read"), a.listPermissions)
		authed.GET("/roles", auth.RequirePerm("role:read"), a.listRoles)
		authed.POST("/roles", auth.RequirePerm("role:write"), a.createRole)
		authed.PUT("/roles/:id", auth.RequirePerm("role:write"), a.updateRole)
		authed.DELETE("/roles/:id", auth.RequirePerm("role:write"), a.deleteRole)

		// Users
		authed.GET("/users", auth.RequirePerm("user:read"), a.listUsers)
		authed.POST("/users", auth.RequirePerm("user:write"), a.createUser)
		authed.PUT("/users/:id", auth.RequirePerm("user:write"), a.updateUser)
		authed.DELETE("/users/:id", auth.RequirePerm("user:write"), a.deleteUser)

		// Organization API Keys
		authed.GET("/api-keys", auth.RequirePerm("apikey:manage"), a.listAPIKeys)
		authed.POST("/api-keys", auth.RequirePerm("apikey:manage"), a.createAPIKey)
		authed.DELETE("/api-keys/:id", auth.RequirePerm("apikey:manage"), a.deleteAPIKey)

		// Devices & Trajectory
		authed.GET("/devices", auth.RequirePerm("device:read"), a.listDevices)
		authed.POST("/devices", auth.RequirePerm("device:write"), a.createDevice)
		authed.GET("/devices/:id", auth.RequirePerm("device:read"), a.getDevice)
		authed.PUT("/devices/:id", auth.RequirePerm("device:write"), a.updateDevice)
		authed.PUT("/devices/:id/assign-org", auth.RequirePerm("device:write"), a.assignDeviceOrg)
		authed.DELETE("/devices/:id", auth.RequirePerm("device:write"), a.deleteDevice)

		authed.GET("/realtime/devices", auth.RequirePerm("location:read"), a.realtimeDevices)
		authed.GET("/devices/:id/trajectory", auth.RequirePerm("trajectory:read"), a.deviceTrajectory)

		// Spatial & Geofences
		authed.GET("/spatial/nearby", auth.RequirePerm("location:read"), a.spatialNearby)
		authed.POST("/spatial/bbox", auth.RequirePerm("location:read"), a.spatialBBox)
		authed.GET("/geofences", auth.RequirePerm("geofence:read"), a.listGeofences)
		authed.POST("/geofences", auth.RequirePerm("geofence:write"), a.createGeofence)
		authed.PUT("/geofences/:id", auth.RequirePerm("geofence:write"), a.updateGeofence)
		authed.DELETE("/geofences/:id", auth.RequirePerm("geofence:write"), a.deleteGeofence)

		// Alarms
		authed.GET("/alarms", auth.RequirePerm("alarm:read"), a.listAlarms)
		authed.GET("/alarms/stats", auth.RequirePerm("alarm:read"), a.alarmStats)
		authed.PUT("/alarms/:id/handle", auth.RequirePerm("alarm:handle"), a.handleAlarm)
		authed.POST("/alarms/batch-handle", auth.RequirePerm("alarm:handle"), a.batchHandleAlarms)

		// JT808 Active Commands
		authed.GET("/commands", auth.RequirePerm("device:read"), a.listCommands)
		authed.POST("/devices/:id/commands/query-location", auth.RequirePerm("device:command"), a.cmdQueryLocation)
		authed.POST("/devices/:id/commands/text", auth.RequirePerm("device:command"), a.cmdSendText)
		authed.POST("/devices/:id/commands/query-params", auth.RequirePerm("device:command"), a.cmdQueryParams)
		authed.POST("/devices/:id/commands/set-params", auth.RequirePerm("device:command"), a.cmdSetParams)

		// Built-in Simulator
		authed.GET("/simulator", auth.RequirePerm("simulator:use"), a.listSimulators)
		authed.POST("/simulator/start", auth.RequirePerm("simulator:use"), a.startSimulator)
		authed.POST("/simulator/stop", auth.RequirePerm("simulator:use"), a.stopSimulator)
		authed.POST("/simulator/start-all", auth.RequirePerm("simulator:use"), a.startAllSimulators)
		authed.POST("/simulator/devices", auth.RequirePerm("simulator:use"), a.createSimulatorDevice)
		authed.PUT("/simulator/devices/:id", auth.RequirePerm("simulator:use"), a.updateSimulatorDevice)
		authed.DELETE("/simulator/devices/:id", auth.RequirePerm("simulator:use"), a.deleteSimulatorDevice)
		authed.POST("/simulator/devices/:id/start", auth.RequirePerm("simulator:use"), a.startSimulatorDevice)
		authed.POST("/simulator/devices/:id/stop", auth.RequirePerm("simulator:use"), a.stopSimulatorDevice)

		// Runtime System Settings
		authed.GET("/settings", auth.RequireSuperAdmin(), a.getSettings)
		authed.PUT("/settings", auth.RequireSuperAdmin(), a.updateSettings)
	}
}

func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Origin, Content-Type, Authorization, X-API-Key")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}
