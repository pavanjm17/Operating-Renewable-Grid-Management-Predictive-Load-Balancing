# Renewable Grid Management & Predictive Load Balancing – POC (India)

React + TypeScript · Go · PostgreSQL · REST `/api/v1` · Docker Compose

## Run
```bash
docker compose up --build
```
- UI: http://localhost:3000
- API: http://localhost:8080/api/v1/health
- Postgres: localhost:5433 (user/password/db: grid / grid / gridpoc)

The DB seeds 5 states (KA, TN, RJ, GJ, MH) with 14 days of synthetic hourly demand, solar, wind and hydro data.
Reset data: `docker compose down -v && docker compose up --build`.

## API (all under `/api/v1`)
| Method | Path | Purpose |
|---|---|---|
| GET | /health | liveness |
| GET | /regions | states and their battery/thermal capacity |
| GET | /grid/overview | latest reading per state, renewable share, status |
| GET | /forecast?region_id=1&hours=24 | demand and renewable forecast |
| POST | /readings | ingest telemetry `{region_id, ts, demand_mw, solar_mw, wind_mw, hydro_mw}` |
| POST | /balancing/plans | `{region_id, hours}` → hourly dispatch plan, persisted |
| GET | /balancing/plans | last 20 plans |

## How it works
- **Forecast:** hour-of-day (IST) profile averaged over the last 7 days, with demand scaled by the last-24h trend (capped ±10%). Replace `forecast()` in `backend/main.go` with an ML service when ready.
- **Balancing:** greedy hourly dispatch. Deficit → discharge battery, then thermal. Surplus → charge battery (90% efficiency), curtail the rest. Flags load-shedding risk when capacity runs out.

## Next steps for a real pilot
SCADA/AMI ingestion (MQTT/Kafka), weather feeds for solar/wind, proper models (gradient boosting/LSTM), ramp-rate and minimum-stable-generation constraints, auth, TimescaleDB.
