# weather-ui

Next.js frontend for the weather-service Go backend. Displays current-day forecasts from the National Weather Service API.

## Prerequisites

- Node.js 18+
- [pnpm](https://pnpm.io/)
- `weather-service` backend running on `http://localhost:8080`

## Setup

```bash
pnpm install
pnpm dev
```

App runs at [http://localhost:3000](http://localhost:3000).

## How It Works

1. User enters latitude/longitude (or clicks the geolocation button)
2. Client-side validation checks coordinate format and range before submission
3. Next.js API route (`/api/weather`) proxies the request to the Go backend
4. Backend response (forecast, temperature, city, state) is rendered in the UI

## Project Structure

```
app/
  page.tsx            # Main UI — form, validation, weather card
  page.module.css     # Styles (light/dark mode)
  api/weather/route.ts # Proxy to Go backend
  layout.tsx          # Root layout
```

## Configuration

| Variable      | Default                  | Description            |
|---------------|--------------------------|------------------------|
| `BACKEND_URL` | `http://localhost:8080`  | Go backend address     |

## Tech

- Next.js 16 (App Router)
- TypeScript
- React 19
- No external UI libraries
