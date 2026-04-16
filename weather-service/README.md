# weather-service

Go HTTP backend that serves current-day weather forecasts from the [National Weather Service (NWS) API](https://www.weather.gov/documentation/services-web-api).

## Prerequisites

- Go 1.22+

## Build

```bash
go build -o weather-service.exe .
```

Or use the provided script:

```bash
build.bat
```

## Run

```bash
./weather-service.exe
```

The server starts on port **8080** by default.

## Test

```bash
go test -v ./...
```

## API

### `GET /weather?lat={latitude}&lon={longitude}`

Returns the current-day forecast for the given coordinates.

**Query parameters:**

| Parameter | Required | Description |
|-----------|----------|-------------|
| `lat`     | yes      | Latitude (`-90` to `90`, up to 6 decimal places) |
| `lon`     | yes      | Longitude (`-180` to `180`, up to 6 decimal places) |

**Example:**

```bash
curl "http://localhost:8080/weather?lat=39.7456&lon=-97.0892"
```

**Success response (200):**

```json
{
  "latitude": 39.7456,
  "longitude": -97.0892,
  "city": "Lebanon",
  "state": "KS",
  "short_forecast": "Sunny",
  "temperature_f": 72,
  "temperature_class": "moderate"
}
```

`temperature_class` is one of `hot` (≥ 85 °F), `moderate` (51–84 °F), or `cold` (≤ 50 °F).

**Error response:**

```json
{ "error": "description of the problem" }
```

### `GET /health`

Returns `{"status":"ok"}`. Intended for load balancers and orchestrators.

## Configuration

All configuration is via environment variables.

| Variable          | Default  | Description                              |
|-------------------|----------|------------------------------------------|
| `PORT`            | `8080`   | HTTP listen port                         |
| `REQUEST_TIMEOUT` | `30s`    | Timeout for upstream NWS requests        |
| `CACHE_TTL`       | `10m`    | How long forecast responses are cached   |

## Design Notes

- **Caching** — Coordinates are rounded to 2 decimal places (~1 km) and used as cache keys. This deduplicates requests for nearby locations and reduces NWS API traffic.
- **Retries** — Transient NWS failures (5xx, 429) are retried up to 3 times with linear backoff.
- **Input validation** — Coordinates are validated with a strict regex and range check before any upstream call.
- **URL validation** — Forecast URLs returned by NWS are verified to be `https://api.weather.gov/` before following them.
- **Graceful shutdown** — The server drains in-flight requests on SIGINT/SIGTERM with a 10-second deadline.
- **Structured logging** — All log output is JSON for easy ingestion by log aggregators.
- **Connection pooling** — The HTTP client reuses connections to NWS for throughput under load.
