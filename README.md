# Weather App

A full-stack weather forecast application that retrieves current-day forecasts from the [National Weather Service API](https://www.weather.gov/documentation/services-web-api). Users enter latitude/longitude coordinates (or use browser geolocation) and receive the forecast, temperature, and location name.

## Architecture

```
┌────────────┐       ┌────────────┐       ┌──────────────────┐
│  Browser   │──────▶│ weather-ui │──────▶│ weather-service  │──▶ NWS API
│            │◀──────│ (Next.js)  │◀──────│ (Go)             │◀──
└────────────┘ :3000 └────────────┘ :8080 └──────────────────┘
```

- **weather-ui** — Next.js 16 / React 19 frontend. Provides the form, client-side validation, and an API route that proxies requests to the Go backend.
- **weather-service** — Go HTTP server. Validates coordinates, calls the NWS API, caches responses, and returns a JSON forecast.

## Quick Start

### 1. Start the backend

```bash
cd weather-service
go build -o weather-service.exe .
./weather-service.exe
```

The API starts on `http://localhost:8080`.

### 2. Start the frontend

```bash
cd weather-ui
pnpm install
pnpm dev
```

The UI starts on `http://localhost:3000`.

### 3. Use the app

Open `http://localhost:3000`, enter coordinates or click **Use my location**, and submit.

## Project Structure

```
weather-service/     # Go backend
  main.go            # Server, handler, NWS client, cache
  main_test.go       # Unit and integration tests
  build.bat          # Build script
  test.bat           # Test script

weather-ui/          # Next.js frontend
  app/
    page.tsx          # Main UI — form, validation, weather card
    page.module.css   # Styles (light/dark mode)
    api/weather/
      route.ts        # Proxy route to Go backend
    layout.tsx        # Root layout
    globals.css       # Global styles
```

## Prerequisites

- Go 1.22+
- Node.js 18+
- [pnpm](https://pnpm.io/)

## Configuration

### Backend (`weather-service`)

| Variable          | Default | Description                            |
|-------------------|---------|----------------------------------------|
| `PORT`            | `8080`  | HTTP listen port                       |
| `REQUEST_TIMEOUT` | `30s`   | Timeout for upstream NWS requests      |
| `CACHE_TTL`       | `10m`   | How long forecast responses are cached |

### Frontend (`weather-ui`)

| Variable      | Default                 | Description          |
|---------------|-------------------------|----------------------|
| `BACKEND_URL` | `http://localhost:8080` | Go backend address   |
