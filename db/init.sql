CREATE TABLE regions (
  id           SERIAL PRIMARY KEY,
  code         TEXT UNIQUE NOT NULL,
  name         TEXT NOT NULL,
  solar_cap_mw DOUBLE PRECISION NOT NULL,
  wind_cap_mw  DOUBLE PRECISION NOT NULL,
  hydro_cap_mw DOUBLE PRECISION NOT NULL,
  peak_demand_mw DOUBLE PRECISION NOT NULL,
  battery_mw   DOUBLE PRECISION NOT NULL,
  battery_mwh  DOUBLE PRECISION NOT NULL,
  thermal_cap_mw DOUBLE PRECISION NOT NULL
);

CREATE TABLE readings (
  id        BIGSERIAL PRIMARY KEY,
  region_id INT NOT NULL REFERENCES regions(id),
  ts        TIMESTAMPTZ NOT NULL,
  demand_mw DOUBLE PRECISION NOT NULL,
  solar_mw  DOUBLE PRECISION NOT NULL,
  wind_mw   DOUBLE PRECISION NOT NULL,
  hydro_mw  DOUBLE PRECISION NOT NULL,
  file_path TEXT,
  scanner   TEXT,
  UNIQUE (region_id, ts)
);

CREATE TABLE balancing_plans (
  id            BIGSERIAL PRIMARY KEY,
  region_id     INT NOT NULL REFERENCES regions(id),
  horizon_hours INT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  summary       JSONB NOT NULL,
  steps         JSONB NOT NULL,
  file_path     TEXT,
  scanner       TEXT
);

INSERT INTO regions (code, name, solar_cap_mw, wind_cap_mw, hydro_cap_mw, peak_demand_mw, battery_mw, battery_mwh, thermal_cap_mw) VALUES
 ('KA', 'Karnataka',   9000, 5500, 3800, 17000, 600, 2400, 9000),
 ('TN', 'Tamil Nadu',  7500, 10500, 2200, 20000, 500, 2000, 11000),
 ('RJ', 'Rajasthan',  18000, 5000, 600, 18000, 800, 3200, 8000),
 ('GJ', 'Gujarat',    12000, 11500, 1000, 24000, 700, 2800, 13000),
 ('MH', 'Maharashtra', 6000, 5000, 3300, 30000, 600, 2400, 22000);

-- 14 days of hourly history ending at the current hour, shaped like an Indian daily load curve
INSERT INTO readings (region_id, ts, demand_mw, solar_mw, wind_mw, hydro_mw)
SELECT r.id, g.ts,
  r.peak_demand_mw * (0.68
      + 0.12 * sin(2*pi()*(h.hr-9)/24)
      + 0.14 * GREATEST(0, sin(pi()*(h.hr-17)/5.0))) * (0.97 + random()*0.06),
  r.solar_cap_mw * GREATEST(0, sin(pi()*(h.hr-6)/12.0)) * (0.65 + random()*0.3),
  GREATEST(0, r.wind_cap_mw * (0.33 + 0.22*sin(2*pi()*(h.hr-3)/24) + (random()-0.5)*0.2)),
  r.hydro_cap_mw * (0.45 + random()*0.1)
FROM regions r
CROSS JOIN generate_series(date_trunc('hour', now()) - interval '14 days', date_trunc('hour', now()), interval '1 hour') AS g(ts)
CROSS JOIN LATERAL (SELECT EXTRACT(HOUR FROM g.ts AT TIME ZONE 'Asia/Kolkata')::int AS hr) h;
