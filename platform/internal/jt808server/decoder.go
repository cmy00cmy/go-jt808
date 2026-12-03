package jt808server

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/cuteLittleDevil/go-jt808/protocol/model"
	"github.com/cuteLittleDevil/go-jt808/shared/consts"
)

var cstLocation = loadCSTLocation()

func loadCSTLocation() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}

// DecodeCoordinates converts JT808 1e-6 degree integers + South/East flags into signed WGS-84 (lng, lat).
// Note: In go-jt808 StatusSignDetails, South=true (bit2=1) means South latitude,
// and East=true (bit3=1) represents JT808 status bit3=1 (West longitude).
func DecodeCoordinates(lngRaw, latRaw uint32, status model.StatusSignDetails) (lng float64, lat float64) {
	lat = float64(latRaw) / 1e6
	if status.South {
		lat = -lat
	}
	lng = float64(lngRaw) / 1e6
	if status.East {
		lng = -lng
	}
	// Round to 6 decimal places to avoid binary floating-point artifacts
	lng = math.Round(lng*1e6) / 1e6
	lat = math.Round(lat*1e6) / 1e6
	return lng, lat
}

// ParseJT808Time parses BCD-formatted "2006-01-02 15:04:05" in GMT+8 with fallback to now.
func ParseJT808Time(raw string, now time.Time) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return now
	}
	t, err := time.ParseInLocation("2006-01-02 15:04:05", s, cstLocation)
	if err != nil {
		return now
	}
	if t.Year() < 2010 || t.Year() > now.Year()+2 {
		return now
	}
	return t
}

// ExtractAlarmTypes converts active JT808 alarm bits into readable snake_case alarm codes.
func ExtractAlarmTypes(d model.AlarmSignDetails) []string {
	var out []string
	if d.EmergencyAlarm {
		out = append(out, "emergency_alarm")
	}
	if d.OverSpeed {
		out = append(out, "overspeed")
	}
	if d.FatigueDriving {
		out = append(out, "fatigue_driving")
	}
	if d.DangerousAlarm {
		out = append(out, "dangerous_alarm")
	}
	if d.GNSSModuleFault {
		out = append(out, "gnss_module_fault")
	}
	if d.GNSSAntennaFault {
		out = append(out, "gnss_antenna_fault")
	}
	if d.GNSSAntennaShortCircuit {
		out = append(out, "gnss_antenna_short")
	}
	if d.TerminalPowerSupply {
		out = append(out, "power_undervoltage")
	}
	if d.TerminalPowerSupplyShutdown {
		out = append(out, "power_off")
	}
	if d.OverSpeedAlarm {
		out = append(out, "overspeed_warning")
	}
	if d.FatigueDrivingAlarm {
		out = append(out, "fatigue_warning")
	}
	if d.DrivingTimeout {
		out = append(out, "driving_timeout")
	}
	if d.OverTimeStop {
		out = append(out, "overtime_stop")
	}
	if d.InOutArea {
		out = append(out, "terminal_area_alarm")
	}
	if d.InOutLine {
		out = append(out, "terminal_route_alarm")
	}
	if d.LineDeviation {
		out = append(out, "route_deviation")
	}
	if d.StealCar {
		out = append(out, "vehicle_stolen")
	}
	if d.LaneDeviation {
		out = append(out, "illegal_ignition")
	}
	if d.LaneOffset {
		out = append(out, "illegal_displacement")
	}
	if d.CollisionAlarm {
		out = append(out, "collision_warning")
	}
	if d.SideSlipAlarm {
		out = append(out, "rollover_warning")
	}
	if d.LaneOpeningAlarm {
		out = append(out, "illegal_door_open")
	}
	return out
}

// ExtractExtras extracts standardized JT808 addition fields (mileage, oil, GNSS satellites, WiFi RSSI, etc.).
func ExtractExtras(add model.T0x0200AdditionDetails) (mileageKm float64, extras map[string]any) {
	if len(add.Additions) == 0 {
		return 0, nil
	}
	extras = make(map[string]any, len(add.Additions))
	for k, v := range add.Additions {
		switch k {
		case consts.A0x01Mile:
			mileageKm = math.Round(float64(v.Content.Mile)/10.0*10) / 10
			extras["mileage_km"] = mileageKm
		case consts.A0x02Oil:
			extras["oil_l"] = float64(v.Content.Oil) / 10.0
		case consts.A0x03Speed:
			extras["recorder_speed_kmh"] = float64(v.Content.Speed) / 10.0
		case consts.A0x06CarTemperature:
			extras["car_temp_raw"] = v.Content.CarTemperature
		case consts.A0x30WIFISignalStrength:
			extras["signal_strength"] = v.Content.WIFISignalStrength
		case consts.A0x31GNSSPositionNum:
			extras["gnss_satellites"] = v.Content.GNSSPositionNum
		default:
			key := fmt.Sprintf("0x%02x", uint8(k))
			if v.Content.CustomValue != nil {
				extras[key] = v.Content.CustomValue
			} else if len(v.Content.Data) > 0 {
				extras[key] = fmt.Sprintf("%x", v.Content.Data)
			}
		}
	}
	if len(extras) == 0 {
		return mileageKm, nil
	}
	return mileageKm, extras
}
