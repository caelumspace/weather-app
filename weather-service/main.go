package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ---------------------------------------------------------------------------
// Structured JSON logger
// ---------------------------------------------------------------------------

type logLevel string

const (
	levelInfo  logLevel = "INFO"
	levelWarn  logLevel = "WARN"
	levelError logLevel = "ERROR"
)

type logEntry struct {
	Time      string   `json:"time"`
	Level     logLevel `json:"level"`
	Msg       string   `json:"msg"`
	RequestID string   `json:"request_id,omitempty"`
	Lat       *float64 `json:"lat,omitempty"`
	Lon       *float64 `json:"lon,omitempty"`
	Duration  string   `json:"duration,omitempty"`
	Status    int      `json:"status,omitempty"`
	Error     string   `json:"error,omitempty"`
}

var logMu sync.Mutex

func logJSON(entry logEntry) {
	entry.Time = time.Now().UTC().Format(time.RFC3339)
	logMu.Lock()
	defer logMu.Unlock()
	json.NewEncoder(os.Stdout).Encode(entry)
}

// ---------------------------------------------------------------------------
// Configuration (environment variables with sensible defaults)
// ---------------------------------------------------------------------------

type config struct {
	Port           string
	NWSBaseURL     string
	RequestTimeout time.Duration
	CacheTTL       time.Duration
}

func loadConfig() config {
	cfg := config{
		Port:           envOrDefault("PORT", "8080"),
		NWSBaseURL:     "https://api.weather.gov",
		RequestTimeout: envDurationOrDefault("REQUEST_TIMEOUT", 30*time.Second),
		CacheTTL:       envDurationOrDefault("CACHE_TTL", 10*time.Minute),
	}
	return cfg
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envDurationOrDefault(key string, fallback time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		d, err := time.ParseDuration(v)
		if err == nil {
			return d
		}
	}
	return fallback
}

// ---------------------------------------------------------------------------
// In-memory cache (scalability: avoid repeated NWS calls for the same area)
//
// NWS forecasts update roughly every hour. Caching avoids redundant upstream
// calls when many clients request the same coordinates, which is the primary
// lever for handling high request volume without adding external infrastructure.
// ---------------------------------------------------------------------------

type cacheEntry struct {
	period    *forecastPeriod
	location  locationInfo
	expiresAt time.Time
}

type forecastCache struct {
	mu      sync.RWMutex
	entries map[string]cacheEntry
	ttl     time.Duration
}

func newForecastCache(ttl time.Duration) *forecastCache {
	return &forecastCache{
		entries: make(map[string]cacheEntry),
		ttl:     ttl,
	}
}

// cacheKey rounds coordinates to 2 decimal places (~1 km) so nearby requests
// share cache entries. NWS grid cells are roughly this size.
func cacheKey(lat, lon float64) string {
	return fmt.Sprintf("%.2f,%.2f", lat, lon)
}

func (c *forecastCache) get(key string) (*forecastPeriod, locationInfo, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	entry, ok := c.entries[key]
	if !ok || time.Now().After(entry.expiresAt) {
		return nil, locationInfo{}, false
	}
	return entry.period, entry.location, true
}

func (c *forecastCache) set(key string, period *forecastPeriod, loc locationInfo) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = cacheEntry{
		period:    period,
		location:  loc,
		expiresAt: time.Now().Add(c.ttl),
	}
}

// evictExpired removes stale entries. Called periodically in a background goroutine.
func (c *forecastCache) evictExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	for k, v := range c.entries {
		if now.After(v.expiresAt) {
			delete(c.entries, k)
		}
	}
}

// ---------------------------------------------------------------------------
// NWS API types
// ---------------------------------------------------------------------------

type pointsResponse struct {
	Properties struct {
		Forecast         string `json:"forecast"`
		RelativeLocation struct {
			Properties struct {
				City  string `json:"city"`
				State string `json:"state"`
			} `json:"properties"`
		} `json:"relativeLocation"`
	} `json:"properties"`
}

type forecastResponse struct {
	Properties struct {
		Periods []forecastPeriod `json:"periods"`
	} `json:"properties"`
}

type forecastPeriod struct {
	Name          string `json:"name"`
	Temperature   int    `json:"temperature"`
	ShortForecast string `json:"shortForecast"`
	IsDaytime     bool   `json:"isDaytime"`
}

// ---------------------------------------------------------------------------
// API response type
// ---------------------------------------------------------------------------

type locationInfo struct {
	City  string `json:"city"`
	State string `json:"state"`
}

type weatherResponse struct {
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
	City             string  `json:"city"`
	State            string  `json:"state"`
	ShortForecast    string  `json:"short_forecast"`
	Temperature      int     `json:"temperature_f"`
	TemperatureClass string  `json:"temperature_class"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// ---------------------------------------------------------------------------
// Temperature classification
// ---------------------------------------------------------------------------

func classifyTemperature(tempF int) string {
	switch {
	case tempF >= 85:
		return "hot"
	case tempF <= 50:
		return "cold"
	default:
		return "moderate"
	}
}

// ---------------------------------------------------------------------------
// Input validation & sanitization
// ---------------------------------------------------------------------------

// coordRegex permits only digits, optional leading minus, and a single decimal point.
var coordRegex = regexp.MustCompile(`^-?\d{1,3}(\.\d{1,6})?$`)

const maxCoordPrecision = 4 // decimal places forwarded to NWS

func validateCoordinate(raw string, name string, min, max float64) (float64, error) {
	raw = strings.TrimSpace(raw)
	if !coordRegex.MatchString(raw) {
		return 0, fmt.Errorf("%s contains invalid characters", name)
	}
	val, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s is not a valid number", name)
	}
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("%s is not a finite number", name)
	}
	if val < min || val > max {
		return 0, fmt.Errorf("%s out of range (%.0f to %.0f)", name, min, max)
	}
	// Truncate to maxCoordPrecision to normalize and limit what we send upstream.
	factor := math.Pow(10, float64(maxCoordPrecision))
	val = math.Round(val*factor) / factor
	return val, nil
}

// ---------------------------------------------------------------------------
// NWS URL validation (do not follow redirects to arbitrary domains)
// ---------------------------------------------------------------------------

var allowedNWSHost = regexp.MustCompile(`^api\.weather\.gov$`)

func validateNWSURL(rawURL string) error {
	if !strings.HasPrefix(rawURL, "https://api.weather.gov/") {
		return fmt.Errorf("unexpected NWS URL: %s", rawURL)
	}
	return nil
}

// ---------------------------------------------------------------------------
// NWS HTTP client with connection pooling for high throughput
// ---------------------------------------------------------------------------

const maxRetries = 3
const maxResponseBytes = 1 << 20 // 1 MB limit on upstream response body

func newNWSClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		// Do not follow redirects automatically — we validate URLs ourselves.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// nwsRequest performs a GET with retries on transient failures.
func nwsRequest(ctx context.Context, client *http.Client, url string, dest interface{}) error {
	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			wait := time.Duration(attempt) * 2 * time.Second
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			logJSON(logEntry{Level: levelWarn, Msg: "retrying NWS request", Error: fmt.Sprintf("attempt %d for %s", attempt+1, url)})
		}

		lastErr = doNWSRequest(ctx, client, url, dest)
		if lastErr == nil {
			return nil
		}
	}
	return lastErr
}

func doNWSRequest(ctx context.Context, client *http.Client, url string, dest interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	req.Header.Set("User-Agent", "(weather-service, weather-service@example.com)")
	req.Header.Set("Accept", "application/geo+json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("requesting %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return fmt.Errorf("NWS API returned retryable status %d for %s", resp.StatusCode, url)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("NWS API returned status %d for %s", resp.StatusCode, url)
	}

	// Limit how much data we read from upstream to prevent resource exhaustion.
	limited := io.LimitReader(resp.Body, maxResponseBytes)
	if err := json.NewDecoder(limited).Decode(dest); err != nil {
		return fmt.Errorf("decoding response from %s: %w", url, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Forecast fetcher
// ---------------------------------------------------------------------------

func getTodayForecast(ctx context.Context, client *http.Client, baseURL string, lat, lon float64) (*forecastPeriod, locationInfo, error) {
	// Step 1: Resolve grid from coordinates.
	pointsURL := fmt.Sprintf("%s/points/%.4f,%.4f", baseURL, lat, lon)
	var points pointsResponse
	if err := nwsRequest(ctx, client, pointsURL, &points); err != nil {
		return nil, locationInfo{}, fmt.Errorf("looking up grid point: %w", err)
	}

	loc := locationInfo{
		City:  points.Properties.RelativeLocation.Properties.City,
		State: points.Properties.RelativeLocation.Properties.State,
	}

	forecastURL := points.Properties.Forecast
	if forecastURL == "" {
		return nil, loc, fmt.Errorf("no forecast URL returned for coordinates %.4f,%.4f", lat, lon)
	}

	// Validate the forecast URL before following it.
	if err := validateNWSURL(forecastURL); err != nil {
		return nil, loc, err
	}

	// Step 2: Fetch forecast periods.
	var forecast forecastResponse
	if err := nwsRequest(ctx, client, forecastURL, &forecast); err != nil {
		return nil, loc, fmt.Errorf("fetching forecast: %w", err)
	}

	// Step 3: Return today's daytime period, or the first available period.
	for i := range forecast.Properties.Periods {
		p := &forecast.Properties.Periods[i]
		if p.IsDaytime {
			return p, loc, nil
		}
	}
	if len(forecast.Properties.Periods) > 0 {
		return &forecast.Properties.Periods[0], loc, nil
	}
	return nil, loc, fmt.Errorf("no forecast periods available")
}

// ---------------------------------------------------------------------------
// Request-ID middleware
// ---------------------------------------------------------------------------

type contextKey string

const requestIDKey contextKey = "request_id"

var reqCounter uint64
var reqCounterMu sync.Mutex

func nextRequestID() string {
	reqCounterMu.Lock()
	reqCounter++
	id := reqCounter
	reqCounterMu.Unlock()
	return fmt.Sprintf("req-%d-%d", time.Now().UnixMilli(), id)
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := nextRequestID()
		ctx := context.WithValue(r.Context(), requestIDKey, rid)
		w.Header().Set("X-Request-ID", rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getRequestID(ctx context.Context) string {
	if rid, ok := ctx.Value(requestIDKey).(string); ok {
		return rid
	}
	return ""
}

// ---------------------------------------------------------------------------
// Weather handler
// ---------------------------------------------------------------------------

type weatherHandler struct {
	client  *http.Client
	cache   *forecastCache
	baseURL string
}

func (h *weatherHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rid := getRequestID(r.Context())

	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}

	// --- Input validation ---
	latStr := r.URL.Query().Get("lat")
	lonStr := r.URL.Query().Get("lon")
	if latStr == "" || lonStr == "" {
		writeError(w, http.StatusBadRequest, `missing required query parameters "lat" and "lon"`)
		return
	}

	lat, err := validateCoordinate(latStr, "latitude", -90, 90)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	lon, err := validateCoordinate(lonStr, "longitude", -180, 180)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	logJSON(logEntry{
		Level:     levelInfo,
		Msg:       "request received",
		RequestID: rid,
		Lat:       &lat,
		Lon:       &lon,
	})

	// --- Check cache ---
	key := cacheKey(lat, lon)
	if period, loc, ok := h.cache.get(key); ok {
		logJSON(logEntry{Level: levelInfo, Msg: "cache hit", RequestID: rid, Duration: time.Since(start).String()})
		writeWeather(w, lat, lon, period, loc)
		return
	}

	// --- Fetch from NWS ---
	period, loc, err := getTodayForecast(r.Context(), h.client, h.baseURL, lat, lon)
	if err != nil {
		logJSON(logEntry{
			Level:     levelError,
			Msg:       "NWS forecast fetch failed",
			RequestID: rid,
			Lat:       &lat,
			Lon:       &lon,
			Duration:  time.Since(start).String(),
			Error:     err.Error(),
		})
		writeError(w, http.StatusBadGateway, "unable to retrieve forecast from NWS")
		return
	}

	h.cache.set(key, period, loc)

	logJSON(logEntry{
		Level:     levelInfo,
		Msg:       "request completed",
		RequestID: rid,
		Duration:  time.Since(start).String(),
	})

	writeWeather(w, lat, lon, period, loc)
}

func writeWeather(w http.ResponseWriter, lat, lon float64, period *forecastPeriod, loc locationInfo) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(weatherResponse{
		Latitude:         lat,
		Longitude:        lon,
		City:             loc.City,
		State:            loc.State,
		ShortForecast:    period.ShortForecast,
		Temperature:      period.Temperature,
		TemperatureClass: classifyTemperature(period.Temperature),
	})
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(errorResponse{Error: msg})
}

// ---------------------------------------------------------------------------
// Health endpoint (for load balancers / orchestrators)
// ---------------------------------------------------------------------------

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

// ---------------------------------------------------------------------------
// Main with graceful shutdown
// ---------------------------------------------------------------------------

func main() {
	cfg := loadConfig()
	client := newNWSClient(cfg.RequestTimeout)
	cache := newForecastCache(cfg.CacheTTL)

	handler := &weatherHandler{
		client:  client,
		cache:   cache,
		baseURL: cfg.NWSBaseURL,
	}

	mux := http.NewServeMux()
	mux.Handle("/weather", requestIDMiddleware(handler))
	mux.HandleFunc("/health", healthHandler)

	addr := ":" + cfg.Port
	srv := &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  5 * time.Second,
		WriteTimeout: 40 * time.Second,
		IdleTimeout:  120 * time.Second,
	}

	// Start background cache evictor.
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			cache.evictExpired()
		}
	}()

	// Start server in a goroutine so we can listen for shutdown signals.
	go func() {
		logJSON(logEntry{Level: levelInfo, Msg: fmt.Sprintf("weather service starting on %s", addr)})
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logJSON(logEntry{Level: levelError, Msg: "server error", Error: err.Error()})
			os.Exit(1)
		}
	}()

	// Graceful shutdown on SIGINT / SIGTERM.
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	logJSON(logEntry{Level: levelInfo, Msg: fmt.Sprintf("shutting down (signal: %v)", sig)})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logJSON(logEntry{Level: levelError, Msg: "shutdown error", Error: err.Error()})
	}
	logJSON(logEntry{Level: levelInfo, Msg: "server stopped"})
}
