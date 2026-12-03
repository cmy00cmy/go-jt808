package jt808server

import (
	"testing"
	"time"

	"github.com/cuteLittleDevil/go-jt808/protocol/model"
	"github.com/cuteLittleDevil/go-jt808/shared/consts"
)

func TestDecodeCoordinates(t *testing.T) {
	lng, lat := DecodeCoordinates(116407396, 39904200, model.StatusSignDetails{})
	if lng != 116.407396 || lat != 39.9042 {
		t.Fatalf("unexpected N/E coords: lng=%v lat=%v", lng, lat)
	}

	lng2, lat2 := DecodeCoordinates(151209296, 33868820, model.StatusSignDetails{South: true, East: true})
	if lng2 != -151.209296 || lat2 != -33.86882 {
		t.Fatalf("unexpected S/W coords: lng=%v lat=%v", lng2, lat2)
	}
}

func TestParseJT808Time(t *testing.T) {
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, cstLocation)
	parsed := ParseJT808Time("2026-12-02 09:30:15", now)
	if parsed.Hour() != 9 || parsed.Minute() != 30 || parsed.Second() != 15 {
		t.Fatalf("unexpected parsed time: %v", parsed)
	}

	fallback := ParseJT808Time("bad-time", now)
	if !fallback.Equal(now) {
		t.Fatalf("expected fallback to now, got %v", fallback)
	}
}

func TestExtractExtrasAndAlarms(t *testing.T) {
	add := model.T0x0200AdditionDetails{
		Additions: map[consts.JT808LocationAdditionType]model.Addition{
			consts.A0x01Mile:            {ID: 0x01, Len: 4, Content: model.AdditionContent{Mile: 1234}},
			consts.A0x31GNSSPositionNum: {ID: 0x31, Len: 1, Content: model.AdditionContent{GNSSPositionNum: 14}},
		},
	}
	mile, extras := ExtractExtras(add)
	if mile != 123.4 {
		t.Fatalf("expected mileage 123.4, got %v", mile)
	}
	if extras["gnss_satellites"] != uint8(14) {
		t.Fatalf("expected gnss_satellites=14, got %v", extras["gnss_satellites"])
	}

	alarms := ExtractAlarmTypes(model.AlarmSignDetails{EmergencyAlarm: true, OverSpeed: true})
	if len(alarms) != 2 || alarms[0] != "emergency_alarm" || alarms[1] != "overspeed" {
		t.Fatalf("unexpected alarms: %v", alarms)
	}
}
