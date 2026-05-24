CREATE TABLE IF NOT EXISTS nodes (
    id          VARCHAR(32) PRIMARY KEY,
    name        VARCHAR(128) NOT NULL,
    latitude    DOUBLE PRECISION NOT NULL,
    longitude   DOUBLE PRECISION NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS readings (
    id           BIGSERIAL PRIMARY KEY,
    node_id      VARCHAR(32) NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    temperature  DOUBLE PRECISION NOT NULL,
    humidity     DOUBLE PRECISION NOT NULL,
    wind_speed   DOUBLE PRECISION NOT NULL,
    recorded_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_readings_node_time ON readings(node_id, recorded_at DESC);

CREATE TABLE IF NOT EXISTS bad_points (
    id           BIGSERIAL PRIMARY KEY,
    reading_id   BIGINT NOT NULL REFERENCES readings(id) ON DELETE CASCADE,
    node_id      VARCHAR(32) NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    metric       VARCHAR(16) NOT NULL,
    deviation    DOUBLE PRECISION NOT NULL,
    group_mean   DOUBLE PRECISION NOT NULL,
    group_std     DOUBLE PRECISION NOT NULL,
    flagged_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bad_points_flagged ON bad_points(flagged_at DESC);

CREATE INDEX IF NOT EXISTS idx_bad_points_dedup ON bad_points(reading_id, metric, flagged_at DESC);

CREATE TABLE IF NOT EXISTS reports (
    id           BIGSERIAL PRIMARY KEY,
    report_type    VARCHAR(32) NOT NULL,
    content     TEXT NOT NULL,
    generated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
