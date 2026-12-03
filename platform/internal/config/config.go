package config

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"
)

// Config holds all configuration for the yulangGPS JT808 platform.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Ingest   IngestConfig   `yaml:"ingest"`
	Auth     AuthConfig     `yaml:"auth"`
	MQTT     MQTTConfig     `yaml:"mqtt"`
	Map      MapConfig      `yaml:"map"`
}

type ServerConfig struct {
	HTTPAddr            string `yaml:"http_addr"`
	JT808Addr           string `yaml:"jt808_addr"`
	JT808IdleTimeoutSec int    `yaml:"jt808_idle_timeout_sec"`
	Mode                string `yaml:"mode"`
}

type DatabaseConfig struct {
	DSN                    string `yaml:"dsn"`
	MaxConns               int32  `yaml:"max_conns"`
	MinConns               int32  `yaml:"min_conns"`
	AutoMigrate            bool   `yaml:"auto_migrate"`
	PartitionLookbackDays  int    `yaml:"partition_lookback_days"`
	PartitionLookaheadDays int    `yaml:"partition_lookahead_days"`
	PartitionRetentionDays int    `yaml:"partition_retention_days"`
}

type IngestConfig struct {
	AutoOnboard      bool `yaml:"auto_onboard"`
	BatchSize        int  `yaml:"batch_size"`
	FlushIntervalMs  int  `yaml:"flush_interval_ms"`
	BufferSize       int  `yaml:"buffer_size"`
	AlarmCooldownSec int  `yaml:"alarm_cooldown_sec"`
}

type AuthConfig struct {
	JWTSecret            string `yaml:"jwt_secret"`
	JWTExpireHours       int    `yaml:"jwt_expire_hours"`
	DefaultAdminUsername string `yaml:"default_admin_username"`
	DefaultAdminPassword string `yaml:"default_admin_password"`
}

type MQTTConfig struct {
	Enable          bool   `yaml:"enable"`
	Mode            string `yaml:"mode"` // embedded | external
	EmbeddedTCPAddr string `yaml:"embedded_tcp_addr"`
	EmbeddedWSAddr  string `yaml:"embedded_ws_addr"`
	Broker          string `yaml:"broker"`
	ClientID        string `yaml:"client_id"`
	Username        string `yaml:"username"`
	Password        string `yaml:"password"`
	TopicPrefix     string `yaml:"topic_prefix"`
	QoS             byte   `yaml:"qos"`
	RetainStatus    bool   `yaml:"retain_status"`
	RetainLocation  bool   `yaml:"retain_location"`
	BufferSize      int    `yaml:"buffer_size"`
}

type MapConfig struct {
	Provider      string `yaml:"provider"`
	TiandituToken string `yaml:"tianditu_token"`
}

// Default returns a Config populated with production-ready defaults.
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			HTTPAddr:            ":18080",
			JT808Addr:           ":808",
			JT808IdleTimeoutSec: 180,
			Mode:                "debug",
		},
		Database: DatabaseConfig{
			MaxConns:               20,
			MinConns:               2,
			AutoMigrate:            true,
			PartitionLookbackDays:  7,
			PartitionLookaheadDays: 7,
			PartitionRetentionDays: 0,
		},
		Ingest: IngestConfig{
			AutoOnboard:      true,
			BatchSize:        500,
			FlushIntervalMs:  1000,
			BufferSize:       20000,
			AlarmCooldownSec: 300,
		},
		Auth: AuthConfig{
			JWTSecret:            "change-this-secret-in-production",
			JWTExpireHours:       24,
			DefaultAdminUsername: "admin",
			DefaultAdminPassword: "admin123456",
		},
		MQTT: MQTTConfig{
			Enable:          false,
			Mode:            "embedded",
			EmbeddedTCPAddr: ":1883",
			EmbeddedWSAddr:  ":8083",
			Broker:          "tcp://127.0.0.1:1883",
			ClientID:        "yulang-gps-platform",
			TopicPrefix:     "yulang/gps",
			QoS:             0,
			RetainStatus:    true,
			RetainLocation:  false,
			BufferSize:      10000,
		},
		Map: MapConfig{
			Provider:      "tianditu",
			TiandituToken: "",
		},
	}
}

// Load reads YAML configuration from path and overlays it onto Default().
func Load(path string) (*Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if envDSN := os.Getenv("YULANG_DB_DSN"); envDSN != "" {
		cfg.Database.DSN = envDSN
	}
	if envJWT := os.Getenv("YULANG_JWT_SECRET"); envJWT != "" {
		cfg.Auth.JWTSecret = envJWT
	}
	if envMQTT := os.Getenv("YULANG_MQTT_ENABLE"); envMQTT == "true" {
		cfg.MQTT.Enable = true
	}
	if envBroker := os.Getenv("YULANG_MQTT_BROKER"); envBroker != "" {
		cfg.MQTT.Broker = envBroker
	}
	if cfg.Database.DSN == "" {
		return nil, fmt.Errorf("database.dsn is required")
	}
	if cfg.Ingest.BatchSize <= 0 {
		cfg.Ingest.BatchSize = 500
	}
	if cfg.Ingest.FlushIntervalMs <= 0 {
		cfg.Ingest.FlushIntervalMs = 1000
	}
	if cfg.Ingest.BufferSize <= 0 {
		cfg.Ingest.BufferSize = 20000
	}
	if cfg.Ingest.AlarmCooldownSec <= 0 {
		cfg.Ingest.AlarmCooldownSec = 300
	}
	if cfg.MQTT.BufferSize <= 0 {
		cfg.MQTT.BufferSize = 10000
	}
	if cfg.MQTT.TopicPrefix == "" {
		cfg.MQTT.TopicPrefix = "yulang/gps"
	}
	if cfg.MQTT.Mode == "" {
		cfg.MQTT.Mode = "embedded"
	}
	if cfg.MQTT.EmbeddedTCPAddr == "" {
		cfg.MQTT.EmbeddedTCPAddr = ":1883"
	}
	if cfg.MQTT.EmbeddedWSAddr == "" {
		cfg.MQTT.EmbeddedWSAddr = ":8083"
	}
	if cfg.Auth.JWTExpireHours <= 0 {
		cfg.Auth.JWTExpireHours = 24
	}
	return cfg, nil
}
