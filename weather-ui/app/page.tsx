"use client";

import { useState } from "react";
import styles from "./page.module.css";

interface WeatherData {
  latitude: number;
  longitude: number;
  city: string;
  state: string;
  short_forecast: string;
  temperature_f: number;
  temperature_class: string;
}

const COORD_REGEX = /^-?\d{1,3}(\.\d{1,6})?$/;

function validateCoord(
  raw: string,
  name: string,
  min: number,
  max: number
): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return `${name} is required`;
  if (!COORD_REGEX.test(trimmed))
    return `${name} must be a number (up to 6 decimal places)`;
  const val = parseFloat(trimmed);
  if (!isFinite(val)) return `${name} must be a finite number`;
  if (val < min || val > max) return `${name} must be between ${min} and ${max}`;
  return null;
}

export default function Home() {
  const [lat, setLat] = useState("39.7456");
  const [lon, setLon] = useState("-97.0892");
  const [weather, setWeather] = useState<WeatherData | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [locating, setLocating] = useState(false);

  function validate(): string | null {
    return (
      validateCoord(lat, "Latitude", -90, 90) ||
      validateCoord(lon, "Longitude", -180, 180)
    );
  }

  async function fetchWeather(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setWeather(null);

    const validationError = validate();
    if (validationError) {
      setError(validationError);
      return;
    }

    setLoading(true);
    try {
      const res = await fetch(
        `/api/weather?lat=${encodeURIComponent(lat.trim())}&lon=${encodeURIComponent(lon.trim())}`
      );
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || "Failed to fetch forecast");
        return;
      }
      setWeather(data);
    } catch {
      setError("Could not connect to the weather service");
    } finally {
      setLoading(false);
    }
  }

  function useMyLocation() {
    if (!navigator.geolocation) {
      setError("Geolocation is not supported by your browser");
      return;
    }
    setLocating(true);
    setError("");
    navigator.geolocation.getCurrentPosition(
      (position) => {
        setLat(position.coords.latitude.toFixed(4));
        setLon(position.coords.longitude.toFixed(4));
        setLocating(false);
      },
      (err) => {
        setLocating(false);
        switch (err.code) {
          case err.PERMISSION_DENIED:
            setError("Location permission denied");
            break;
          case err.POSITION_UNAVAILABLE:
            setError("Location unavailable");
            break;
          case err.TIMEOUT:
            setError("Location request timed out");
            break;
          default:
            setError("Unable to get location");
        }
      },
      { enableHighAccuracy: true, timeout: 10000, maximumAge: 60000 }
    );
  }

  function tempClassEmoji(cls: string) {
    switch (cls) {
      case "hot":
        return "🔥";
      case "cold":
        return "❄️";
      default:
        return "🌤️";
    }
  }

  return (
    <main className={styles.main}>
      <h1 className={styles.title}>Weather Forecast</h1>
      <p className={styles.subtitle}>
        Enter coordinates to get the current forecast from the National Weather
        Service
      </p>

      <form onSubmit={fetchWeather} className={styles.form}>
        <div className={styles.inputGroup}>
          <label htmlFor="lat">Latitude</label>
          <input
            id="lat"
            type="text"
            value={lat}
            onChange={(e) => setLat(e.target.value)}
            placeholder="e.g. 39.7456"
            required
          />
        </div>
        <div className={styles.inputGroup}>
          <label htmlFor="lon">Longitude</label>
          <input
            id="lon"
            type="text"
            value={lon}
            onChange={(e) => setLon(e.target.value)}
            placeholder="e.g. -97.0892"
            required
          />
        </div>
        <button
          type="button"
          onClick={useMyLocation}
          disabled={locating}
          className={styles.locateButton}
          title="Use my location"
          aria-label="Use my location"
        >
          {locating ? (
            <span className={styles.spinner} />
          ) : (
            <svg
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <circle cx="12" cy="12" r="4" />
              <line x1="12" y1="2" x2="12" y2="6" />
              <line x1="12" y1="18" x2="12" y2="22" />
              <line x1="2" y1="12" x2="6" y2="12" />
              <line x1="18" y1="12" x2="22" y2="12" />
            </svg>
          )}
        </button>
        <button type="submit" disabled={loading} className={styles.button}>
          {loading ? "Loading..." : "Get Forecast"}
        </button>
      </form>

      {error && <div className={styles.error}>{error}</div>}

      {weather && (
        <div className={styles.card}>
          {(weather.city || weather.state) && (
            <div className={styles.location}>
              {[weather.city, weather.state].filter(Boolean).join(", ")}
            </div>
          )}
          <div className={styles.forecast}>{weather.short_forecast}</div>
          <div className={styles.temp}>
            {weather.temperature_f}°F
            <span className={styles.tempClass}>
              {tempClassEmoji(weather.temperature_class)}{" "}
              {weather.temperature_class}
            </span>
          </div>
          <div className={styles.coords}>
            {weather.latitude.toFixed(4)}, {weather.longitude.toFixed(4)}
          </div>
        </div>
      )}
    </main>
  );
}
