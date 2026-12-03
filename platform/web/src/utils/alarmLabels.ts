export const ALARM_TYPE_LABELS: Record<string, string> = {
  emergency_alarm: '紧急报警',
  overspeed: '超速报警',
  fatigue_driving: '疲劳驾驶',
  dangerous_alarm: '危险预警',
  gnss_module_fault: 'GNSS 模块故障',
  gnss_antenna_fault: 'GNSS 天线未接/剪断',
  gnss_antenna_short: 'GNSS 天线短路',
  power_undervoltage: '终端主电源欠压',
  power_off: '终端主电源掉电',
  overspeed_warning: '超速预警',
  fatigue_warning: '疲劳驾驶预警',
  driving_timeout: '当天累计驾驶超时',
  overtime_stop: '超时停车',
  terminal_area_alarm: '终端进出区域',
  terminal_route_alarm: '终端进出路线',
  route_deviation: '路段偏离报警',
  vehicle_stolen: '车辆被盗',
  illegal_ignition: '非法点火',
  illegal_displacement: '非法位移',
  collision_warning: '碰撞预警',
  rollover_warning: '侧翻预警',
  illegal_door_open: '非法开门',
  geofence_enter: '进入电子围栏',
  geofence_exit: '驶出电子围栏',
}

export function formatAlarmType(code?: string): string {
  if (!code) return '未知告警'
  return ALARM_TYPE_LABELS[code] || code
}
