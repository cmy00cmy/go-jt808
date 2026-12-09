-- Simulator persistent device profiles & custom looping routes

CREATE TABLE IF NOT EXISTS simulator_devices (
    id                BIGSERIAL PRIMARY KEY,
    phone             VARCHAR(32) NOT NULL UNIQUE,
    plate_no          VARCHAR(64) NOT NULL DEFAULT '',
    route_preset      VARCHAR(32) NOT NULL DEFAULT 'custom',
    waypoints         JSONB NOT NULL DEFAULT '[]'::jsonb,
    interpolate_steps INT NOT NULL DEFAULT 1,
    interval_ms       INT NOT NULL DEFAULT 2000,
    speed_kmh         DOUBLE PRECISION NOT NULL DEFAULT 50,
    trigger_alarm     BOOLEAN NOT NULL DEFAULT FALSE,
    remark            TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_simulator_devices_updated ON simulator_devices(id DESC);
