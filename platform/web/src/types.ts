export interface UserPrincipal {
  user_id: number
  username: string
  display_name: string
  org_id: number
  org_name: string
  org_path: string
  is_super_admin: boolean
  roles: string[]
  permissions: string[]
  auth_type: string
}

export interface DeviceSnapshot {
  id: number
  org_id: number
  org_name: string
  org_path: string
  phone: string
  terminal_id: string
  plate_no: string
  plate_color: number
  alias: string
  manufacturer_id: string
  terminal_model: string
  protocol_version: number
  auth_code: string
  online: boolean
  last_online_at?: string
  last_offline_at?: string
  last_gps_time?: string
  last_lng?: number
  last_lat?: number
  last_altitude: number
  last_speed: number
  last_direction: number
  last_alarm_sign: number
  last_status_sign: number
  last_acc: boolean
  last_mileage: number
  last_extras?: Record<string, any>
  remark: string
}

export interface OrgNode {
  id: number
  parent_id: number | null
  name: string
  code: string
  path: string
  is_default_unassigned: boolean
  children: OrgNode[]
}

export interface TrajectoryPoint {
  id: number
  gps_time: string
  lng: number
  lat: number
  altitude: number
  speed: number
  direction: number
  alarm_sign: number
  status_sign: number
  acc: boolean
  located: boolean
  mileage: number
  is_blind_upload: boolean
  extras?: Record<string, any>
}

export interface StopSegment {
  start_time: string
  end_time: string
  duration_sec: number
  lng: number
  lat: number
}

export interface TrajectoryResult {
  phone: string
  summary: {
    raw_points: number
    returned_points: number
    simplified: boolean
    distance_km: number
    max_speed_kmh: number
    avg_moving_speed_kmh: number
    duration_sec: number
    start_time?: string
    end_time?: string
    stop_count: number
  }
  stops: StopSegment[]
  points: TrajectoryPoint[]
}

export interface GeofenceItem {
  id: number
  org_id: number
  org_name: string
  name: string
  fence_type: 'polygon' | 'circle'
  rule_type: 'enter' | 'exit' | 'both'
  bind_scope: 'org' | 'devices'
  center_lng?: number
  center_lat?: number
  radius_m?: number
  geojson: any
  enabled: boolean
  remark: string
  device_ids: number[]
  created_at: string
}

export interface AlarmItem {
  id: number
  device_id: number
  org_id: number
  org_name: string
  phone: string
  plate_no: string
  alarm_source: 'terminal' | 'geofence'
  alarm_type: string
  alarm_flag: number
  geofence_id?: number
  geofence_name?: string
  lng: number
  lat: number
  speed: number
  gps_time: string
  status: number
  handle_remark: string
  handled_at?: string
  detail?: any
}
