package mqtt

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	pahomqtt "github.com/eclipse/paho.mqtt.golang"
	mochi "github.com/mochi-mqtt/server/v2"
	mochiauth "github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"
)

// StatusSnapshot describes the runtime health of the MQTT distributor.
type StatusSnapshot struct {
	Enabled         bool   `json:"enabled"`
	Mode            string `json:"mode"`
	Connected       bool   `json:"connected"`
	Broker          string `json:"broker"`
	EmbeddedTCPAddr string `json:"embedded_tcp_addr,omitempty"`
	EmbeddedWSAddr  string `json:"embedded_ws_addr,omitempty"`
	TopicPrefix     string `json:"topic_prefix"`
	QoS             byte   `json:"qos"`
	Published       uint64 `json:"published"`
	Dropped         uint64 `json:"dropped"`
	Errors          uint64 `json:"errors"`
	LocationTopic   string `json:"location_topic_pattern"`
	StatusTopic     string `json:"status_topic_pattern"`
	AlarmTopic      string `json:"alarm_topic_pattern"`
}

// Publisher asynchronously publishes platform events via either an embedded Mochi MQTT broker
// (TCP + WebSocket for Mini Program integration) or an external MQTT broker (EMQX/Mosquitto).
type Publisher struct {
	cfg       config.MQTTConfig
	mode      string
	broker    *mochi.Server
	client    pahomqtt.Client
	unsub     func()
	wg        sync.WaitGroup
	connected atomic.Bool
	published atomic.Uint64
	dropped   atomic.Uint64
	errors    atomic.Uint64
}

func NewPublisher(cfg config.MQTTConfig, bus event.Bus) *Publisher {
	prefix := strings.Trim(cfg.TopicPrefix, "/")
	if prefix == "" {
		prefix = "yulang/gps"
	}
	cfg.TopicPrefix = prefix

	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = "embedded"
	}

	p := &Publisher{
		cfg:  cfg,
		mode: mode,
	}
	if !cfg.Enable {
		return p
	}

	if mode == "embedded" {
		if err := p.startEmbedded(); err != nil {
			slog.Error("embedded mqtt broker failed to start", slog.Any("err", err))
			return p
		}
	} else {
		p.startExternal()
	}

	ch, unsub := bus.Subscribe("mqtt-publisher", cfg.BufferSize)
	p.unsub = unsub
	p.wg.Add(1)
	go p.loop(ch)
	return p
}

func (p *Publisher) startEmbedded() error {
	srv := mochi.New(&mochi.Options{
		InlineClient: true,
	})

	if p.cfg.Username != "" {
		ledger := &mochiauth.Ledger{
			Auth: mochiauth.AuthRules{
				{
					Username: mochiauth.RString(p.cfg.Username),
					Password: mochiauth.RString(p.cfg.Password),
					Allow:    true,
				},
			},
		}
		if err := srv.AddHook(new(mochiauth.Hook), &mochiauth.Options{Ledger: ledger}); err != nil {
			return fmt.Errorf("add mqtt auth hook: %w", err)
		}
	} else {
		if err := srv.AddHook(new(mochiauth.AllowHook), nil); err != nil {
			return fmt.Errorf("add mqtt allow hook: %w", err)
		}
	}

	if p.cfg.EmbeddedTCPAddr != "" {
		tcp := listeners.NewTCP(listeners.Config{
			ID:      "yulang-mqtt-tcp",
			Address: p.cfg.EmbeddedTCPAddr,
		})
		if err := srv.AddListener(tcp); err != nil {
			return fmt.Errorf("add mqtt tcp listener %s: %w", p.cfg.EmbeddedTCPAddr, err)
		}
	}

	if p.cfg.EmbeddedWSAddr != "" {
		ws := listeners.NewWebsocket(listeners.Config{
			ID:      "yulang-mqtt-ws",
			Address: p.cfg.EmbeddedWSAddr,
		})
		if err := srv.AddListener(ws); err != nil {
			return fmt.Errorf("add mqtt ws listener %s: %w", p.cfg.EmbeddedWSAddr, err)
		}
	}

	go func() {
		if err := srv.Serve(); err != nil {
			slog.Error("embedded mqtt serve error", slog.Any("err", err))
		}
	}()

	p.broker = srv
	p.connected.Store(true)
	slog.Info("embedded mqtt broker started",
		slog.String("tcp", p.cfg.EmbeddedTCPAddr),
		slog.String("ws", p.cfg.EmbeddedWSAddr))
	return nil
}

func (p *Publisher) startExternal() {
	opts := pahomqtt.NewClientOptions().
		AddBroker(p.cfg.Broker).
		SetClientID(p.cfg.ClientID).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5 * time.Second).
		SetKeepAlive(30 * time.Second).
		SetOnConnectHandler(func(_ pahomqtt.Client) {
			p.connected.Store(true)
			slog.Info("external mqtt broker connected", slog.String("broker", p.cfg.Broker))
		}).
		SetConnectionLostHandler(func(_ pahomqtt.Client, err error) {
			p.connected.Store(false)
			slog.Warn("external mqtt broker connection lost", slog.Any("err", err))
		})

	if p.cfg.Username != "" {
		opts.SetUsername(p.cfg.Username)
		opts.SetPassword(p.cfg.Password)
	}

	client := pahomqtt.NewClient(opts)
	tok := client.Connect()
	if tok.WaitTimeout(3 * time.Second) {
		if err := tok.Error(); err != nil {
			slog.Warn("initial external mqtt connect failed (will retry in background)", slog.Any("err", err))
		}
	}
	p.client = client
}

func (p *Publisher) loop(ch <-chan event.Envelope) {
	defer p.wg.Done()
	for ev := range ch {
		if !p.connected.Load() {
			p.dropped.Add(1)
			continue
		}
		topic := p.BuildTopic(ev.OrgID, ev.Phone, ev.Type)
		payload, err := json.Marshal(ev)
		if err != nil {
			p.errors.Add(1)
			continue
		}
		retained := false
		if ev.Type == event.TypeStatus {
			retained = p.cfg.RetainStatus
		} else if ev.Type == event.TypeLocation {
			retained = p.cfg.RetainLocation
		}

		if p.mode == "embedded" && p.broker != nil {
			if err := p.broker.Publish(topic, payload, retained, p.cfg.QoS); err != nil {
				p.errors.Add(1)
				continue
			}
			p.published.Add(1)
			continue
		}

		if p.client != nil {
			tok := p.client.Publish(topic, p.cfg.QoS, retained, payload)
			if !tok.WaitTimeout(2 * time.Second) {
				p.errors.Add(1)
				continue
			}
			if err := tok.Error(); err != nil {
				p.errors.Add(1)
				continue
			}
			p.published.Add(1)
		}
	}
}

func (p *Publisher) BuildTopic(orgID int64, phone string, typ event.EventType) string {
	return fmt.Sprintf("%s/org/%d/device/%s/%s", p.cfg.TopicPrefix, orgID, phone, typ)
}

func (p *Publisher) Status() StatusSnapshot {
	brokerAddr := p.cfg.Broker
	var embTCP, embWS string
	if p.mode == "embedded" {
		brokerAddr = fmt.Sprintf("embedded (TCP %s / WS %s)", p.cfg.EmbeddedTCPAddr, p.cfg.EmbeddedWSAddr)
		embTCP = p.cfg.EmbeddedTCPAddr
		embWS = p.cfg.EmbeddedWSAddr
	}
	return StatusSnapshot{
		Enabled:         p.cfg.Enable,
		Mode:            p.mode,
		Connected:       p.connected.Load(),
		Broker:          brokerAddr,
		EmbeddedTCPAddr: embTCP,
		EmbeddedWSAddr:  embWS,
		TopicPrefix:     p.cfg.TopicPrefix,
		QoS:             p.cfg.QoS,
		Published:       p.published.Load(),
		Dropped:         p.dropped.Load(),
		Errors:          p.errors.Load(),
		LocationTopic:   fmt.Sprintf("%s/org/{org_id}/device/{phone}/location", p.cfg.TopicPrefix),
		StatusTopic:     fmt.Sprintf("%s/org/{org_id}/device/{phone}/status", p.cfg.TopicPrefix),
		AlarmTopic:      fmt.Sprintf("%s/org/{org_id}/device/{phone}/alarm", p.cfg.TopicPrefix),
	}
}

func (p *Publisher) Close() {
	if p.unsub != nil {
		p.unsub()
	}
	p.wg.Wait()
	if p.client != nil && p.client.IsConnected() {
		p.client.Disconnect(500)
	}
	if p.broker != nil {
		p.connected.Store(false)
		_ = p.broker.Close()
	}
}
