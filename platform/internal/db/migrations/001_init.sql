CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE IF NOT EXISTS organizations (
    id                    BIGSERIAL PRIMARY KEY,
    parent_id             BIGINT REFERENCES organizations(id) ON DELETE RESTRICT,
    name                  TEXT NOT NULL,
    code                  TEXT NOT NULL UNIQUE,
    path                  TEXT NOT NULL,
    is_default_unassigned BOOLEAN NOT NULL DEFAULT FALSE,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_organizations_parent_id ON organizations(parent_id);
CREATE INDEX IF NOT EXISTS idx_organizations_path_prefix ON organizations(path text_pattern_ops);

CREATE TABLE IF NOT EXISTS roles (
    id          BIGSERIAL PRIMARY KEY,
    org_id      BIGINT REFERENCES organizations(id) ON DELETE CASCADE,
    code        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    is_system   BOOLEAN NOT NULL DEFAULT FALSE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS permissions (
    id     BIGSERIAL PRIMARY KEY,
    code   TEXT NOT NULL UNIQUE,
    name   TEXT NOT NULL,
    module TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS role_permissions (
    role_id       BIGINT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id BIGINT NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE IF NOT EXISTS users (
    id            BIGSERIAL PRIMARY KEY,
    org_id        BIGINT NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    status        SMALLINT NOT NULL DEFAULT 1,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_org_id ON users(org_id);

CREATE TABLE IF NOT EXISTS user_roles (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role_id BIGINT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, role_id)
);

CREATE TABLE IF NOT EXISTS org_api_keys (
    id           BIGSERIAL PRIMARY KEY,
    org_id       BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    key_prefix   TEXT NOT NULL,
    key_hash     TEXT NOT NULL UNIQUE,
    scopes       TEXT[] NOT NULL DEFAULT ARRAY[]::TEXT[],
    enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    expires_at   TIMESTAMPTZ,
    last_used_at TIMESTAMPTZ,
    created_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_org_api_keys_org_id ON org_api_keys(org_id);

CREATE TABLE IF NOT EXISTS devices (
    id               BIGSERIAL PRIMARY KEY,
    org_id           BIGINT NOT NULL REFERENCES organizations(id) ON DELETE RESTRICT,
    phone            TEXT NOT NULL UNIQUE,
    terminal_id      TEXT NOT NULL DEFAULT '',
    plate_no         TEXT NOT NULL DEFAULT '',
    plate_color      SMALLINT NOT NULL DEFAULT 0,
    alias            TEXT NOT NULL DEFAULT '',
    manufacturer_id  TEXT NOT NULL DEFAULT '',
    terminal_model   TEXT NOT NULL DEFAULT '',
    protocol_version SMALLINT NOT NULL DEFAULT 2,
    auth_code        TEXT NOT NULL DEFAULT '',
    online           BOOLEAN NOT NULL DEFAULT FALSE,
    last_online_at   TIMESTAMPTZ,
    last_offline_at  TIMESTAMPTZ,
    last_gps_time    TIMESTAMPTZ,
    last_lng         DOUBLE PRECISION,
    last_lat         DOUBLE PRECISION,
    last_altitude    INTEGER NOT NULL DEFAULT 0,
    last_speed       DOUBLE PRECISION NOT NULL DEFAULT 0,
    last_direction   SMALLINT NOT NULL DEFAULT 0,
    last_alarm_sign  BIGINT NOT NULL DEFAULT 0,
    last_status_sign BIGINT NOT NULL DEFAULT 0,
    last_acc         BOOLEAN NOT NULL DEFAULT FALSE,
    last_mileage     DOUBLE PRECISION NOT NULL DEFAULT 0,
    last_geom        GEOMETRY(Point, 4326),
    last_extras      JSONB NOT NULL DEFAULT '{}'::jsonb,
    remark           TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_devices_org_id ON devices(org_id);
CREATE INDEX IF NOT EXISTS idx_devices_online ON devices(online);
CREATE INDEX IF NOT EXISTS idx_devices_plate_no ON devices(plate_no);
CREATE INDEX IF NOT EXISTS idx_devices_last_geom ON devices USING GIST (last_geom);

CREATE TABLE IF NOT EXISTS device_locations (
    id              BIGSERIAL,
    device_id       BIGINT NOT NULL,
    org_id          BIGINT NOT NULL,
    phone           TEXT NOT NULL,
    gps_time        TIMESTAMPTZ NOT NULL,
    server_time     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    source_cmd      SMALLINT NOT NULL DEFAULT 512,
    is_blind_upload BOOLEAN NOT NULL DEFAULT FALSE,
    lng             DOUBLE PRECISION NOT NULL,
    lat             DOUBLE PRECISION NOT NULL,
    altitude        INTEGER NOT NULL DEFAULT 0,
    speed           DOUBLE PRECISION NOT NULL DEFAULT 0,
    direction       SMALLINT NOT NULL DEFAULT 0,
    alarm_sign      BIGINT NOT NULL DEFAULT 0,
    status_sign     BIGINT NOT NULL DEFAULT 0,
    acc             BOOLEAN NOT NULL DEFAULT FALSE,
    located         BOOLEAN NOT NULL DEFAULT TRUE,
    mileage         DOUBLE PRECISION NOT NULL DEFAULT 0,
    geom            GEOMETRY(Point, 4326) GENERATED ALWAYS AS (ST_SetSRID(ST_MakePoint(lng, lat), 4326)) STORED,
    extras          JSONB NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (id, gps_time)
) PARTITION BY RANGE (gps_time);

CREATE INDEX IF NOT EXISTS idx_device_locations_phone_time ON device_locations(phone, gps_time DESC);
CREATE INDEX IF NOT EXISTS idx_device_locations_org_time ON device_locations(org_id, gps_time DESC);
CREATE INDEX IF NOT EXISTS idx_device_locations_geom ON device_locations USING GIST (geom);

CREATE TABLE IF NOT EXISTS device_locations_default PARTITION OF device_locations DEFAULT;

CREATE TABLE IF NOT EXISTS geofences (
    id          BIGSERIAL PRIMARY KEY,
    org_id      BIGINT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    fence_type  TEXT NOT NULL,
    rule_type   TEXT NOT NULL DEFAULT 'both',
    bind_scope  TEXT NOT NULL DEFAULT 'org',
    center_lng  DOUBLE PRECISION,
    center_lat  DOUBLE PRECISION,
    radius_m    DOUBLE PRECISION,
    geojson     JSONB NOT NULL,
    geom        GEOMETRY(Geometry, 4326) NOT NULL,
    enabled     BOOLEAN NOT NULL DEFAULT TRUE,
    remark      TEXT NOT NULL DEFAULT '',
    created_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_geofences_org_id ON geofences(org_id);
CREATE INDEX IF NOT EXISTS idx_geofences_geom ON geofences USING GIST (geom);

CREATE TABLE IF NOT EXISTS geofence_bindings (
    geofence_id BIGINT NOT NULL REFERENCES geofences(id) ON DELETE CASCADE,
    device_id   BIGINT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    PRIMARY KEY (geofence_id, device_id)
);

CREATE TABLE IF NOT EXISTS device_alarms (
    id            BIGSERIAL PRIMARY KEY,
    device_id     BIGINT NOT NULL,
    org_id        BIGINT NOT NULL,
    phone         TEXT NOT NULL,
    alarm_source  TEXT NOT NULL,
    alarm_type    TEXT NOT NULL,
    alarm_flag    BIGINT NOT NULL DEFAULT 0,
    geofence_id   BIGINT REFERENCES geofences(id) ON DELETE SET NULL,
    lng           DOUBLE PRECISION NOT NULL,
    lat           DOUBLE PRECISION NOT NULL,
    geom          GEOMETRY(Point, 4326) GENERATED ALWAYS AS (ST_SetSRID(ST_MakePoint(lng, lat), 4326)) STORED,
    speed         DOUBLE PRECISION NOT NULL DEFAULT 0,
    gps_time      TIMESTAMPTZ NOT NULL,
    status        SMALLINT NOT NULL DEFAULT 0,
    handled_by    BIGINT REFERENCES users(id) ON DELETE SET NULL,
    handled_at    TIMESTAMPTZ,
    handle_remark TEXT NOT NULL DEFAULT '',
    detail        JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_device_alarms_org_time ON device_alarms(org_id, gps_time DESC);
CREATE INDEX IF NOT EXISTS idx_device_alarms_phone_time ON device_alarms(phone, gps_time DESC);
CREATE INDEX IF NOT EXISTS idx_device_alarms_status ON device_alarms(status);

CREATE TABLE IF NOT EXISTS device_commands (
    id               BIGSERIAL PRIMARY KEY,
    device_id        BIGINT NOT NULL,
    org_id           BIGINT NOT NULL,
    phone            TEXT NOT NULL,
    command_code     TEXT NOT NULL,
    command_name     TEXT NOT NULL,
    request_payload  JSONB NOT NULL DEFAULT '{}'::jsonb,
    response_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    status           TEXT NOT NULL,
    error_msg        TEXT NOT NULL DEFAULT '',
    operator_id      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    operator_name    TEXT NOT NULL DEFAULT '',
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    responded_at     TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_device_commands_org_time ON device_commands(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_device_commands_phone_time ON device_commands(phone, created_at DESC);

CREATE TABLE IF NOT EXISTS system_settings (
    key        TEXT PRIMARY KEY,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
