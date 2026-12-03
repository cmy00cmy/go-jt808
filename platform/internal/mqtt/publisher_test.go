package mqtt

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/cuteLittleDevil/go-jt808/platform/internal/config"
	"github.com/cuteLittleDevil/go-jt808/platform/internal/event"
	pahomqtt "github.com/eclipse/paho.mqtt.golang"
)

func TestEmbeddedMQTTPublisherAndSubscriber(t *testing.T) {
	bus := event.NewMemoryBus()
	cfg := config.MQTTConfig{
		Enable:          true,
		Mode:            "embedded",
		EmbeddedTCPAddr: "127.0.0.1:18831",
		EmbeddedWSAddr:  "127.0.0.1:18832",
		TopicPrefix:     "yulang/gps",
		QoS:             0,
		RetainStatus:    true,
		BufferSize:      128,
	}

	pub := NewPublisher(cfg, bus)
	defer pub.Close()

	st := pub.Status()
	if !st.Enabled || !st.Connected || st.Mode != "embedded" {
		t.Fatalf("expected embedded mqtt running & connected, got %+v", st)
	}

	// Connect an independent MQTT subscriber client over TCP
	var mu sync.Mutex
	received := make(map[string]event.Envelope)
	doneCh := make(chan struct{}, 3)

	opts := pahomqtt.NewClientOptions().
		AddBroker("tcp://127.0.0.1:18831").
		SetClientID("test-miniapp-sub")
	subClient := pahomqtt.NewClient(opts)
	tok := subClient.Connect()
	if !tok.WaitTimeout(5*time.Second) || tok.Error() != nil {
		t.Fatalf("subscriber connect failed: %v", tok.Error())
	}
	defer subClient.Disconnect(200)

	subTok := subClient.Subscribe("yulang/gps/org/+/device/+/+", 0, func(_ pahomqtt.Client, msg pahomqtt.Message) {
		var env event.Envelope
		if err := json.Unmarshal(msg.Payload(), &env); err == nil {
			mu.Lock()
			received[msg.Topic()] = env
			mu.Unlock()
			doneCh <- struct{}{}
		}
	})
	if !subTok.WaitTimeout(5*time.Second) || subTok.Error() != nil {
		t.Fatalf("subscribe failed: %v", subTok.Error())
	}

	now := time.Now()
	bus.Publish(event.Envelope{
		Type:      event.TypeLocation,
		OrgID:     7,
		OrgPath:   "/1/7/",
		DeviceID:  10,
		Phone:     "13800138001",
		PlateNo:   "京A88888",
		Timestamp: now,
		Data:      event.LocationPayload{Lng: 116.404, Lat: 39.915, Speed: 45.5, GPSTime: now},
	})
	bus.Publish(event.Envelope{
		Type:      event.TypeStatus,
		OrgID:     7,
		OrgPath:   "/1/7/",
		DeviceID:  10,
		Phone:     "13800138001",
		PlateNo:   "京A88888",
		Timestamp: now,
		Data:      event.StatusPayload{Online: true, At: now},
	})
	bus.Publish(event.Envelope{
		Type:      event.TypeAlarm,
		OrgID:     7,
		OrgPath:   "/1/7/",
		DeviceID:  10,
		Phone:     "13800138001",
		PlateNo:   "京A88888",
		Timestamp: now,
		Data:      event.AlarmPayload{AlarmSource: "geofence", AlarmType: "geofence_enter", Lng: 116.404, Lat: 39.915, GPSTime: now},
	})

	deadline := time.After(5 * time.Second)
	for i := 0; i < 3; i++ {
		select {
		case <-doneCh:
		case <-deadline:
			t.Fatalf("timed out waiting for all 3 MQTT messages; received %d", len(received))
		}
	}

	expectedTopics := []string{
		"yulang/gps/org/7/device/13800138001/location",
		"yulang/gps/org/7/device/13800138001/status",
		"yulang/gps/org/7/device/13800138001/alarm",
	}
	mu.Lock()
	defer mu.Unlock()
	for _, tp := range expectedTopics {
		env, ok := received[tp]
		if !ok {
			t.Fatalf("missing expected MQTT topic %s", tp)
		}
		if env.Phone != "13800138001" || env.OrgID != 7 {
			t.Fatalf("unexpected envelope on %s: %+v", tp, env)
		}
	}

	finalSt := pub.Status()
	if finalSt.Published != 3 || finalSt.Errors != 0 {
		t.Fatalf("unexpected publisher stats: %+v", finalSt)
	}
}
