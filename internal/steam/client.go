// Package steam is a small client for the parts of the Steam Web API and the
// Steam store API that the exporter needs.
package steam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/time/rate"
)

const (
	// DefaultAPIURL is the base URL of the Steam Web API.
	DefaultAPIURL = "https://api.steampowered.com"
	// DefaultStoreURL is the base URL of the Steam store API.
	DefaultStoreURL = "https://store.steampowered.com"

	// maxSummaryIDs is the number of SteamIDs GetPlayerSummaries accepts per call.
	maxSummaryIDs = 100
	// maxPriceAppIDs is the number of apps requested per appdetails call.
	maxPriceAppIDs = 100
)

// Options configure a Client. Zero values are replaced with defaults.
type Options struct {
	APIKey   string
	APIURL   string
	StoreURL string

	// HTTPClient is used for all requests. Its Timeout applies per attempt.
	HTTPClient *http.Client

	// APILimiter and StoreLimiter throttle requests per host. The store API
	// allows roughly 200 requests per 5 minutes.
	APILimiter   *rate.Limiter
	StoreLimiter *rate.Limiter

	// MaxAttempts is the number of tries for a request that fails with a
	// network error, 429 or 5xx.
	MaxAttempts int
	// RetryBackoff is the wait before the first retry; it doubles each time.
	RetryBackoff time.Duration

	// Registerer receives the client's request metrics. Optional.
	Registerer prometheus.Registerer
}

// Client talks to the Steam Web API and the store API. It is safe for
// concurrent use.
type Client struct {
	apiKey       string
	apiURL       string
	storeURL     string
	http         *http.Client
	apiLimiter   *rate.Limiter
	storeLimiter *rate.Limiter
	maxAttempts  int
	retryBackoff time.Duration

	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// NewClient returns a Client for the given options.
func NewClient(o Options) *Client {
	c := &Client{
		apiKey:       o.APIKey,
		apiURL:       strings.TrimSuffix(o.APIURL, "/"),
		storeURL:     strings.TrimSuffix(o.StoreURL, "/"),
		http:         o.HTTPClient,
		apiLimiter:   o.APILimiter,
		storeLimiter: o.StoreLimiter,
		maxAttempts:  o.MaxAttempts,
		retryBackoff: o.RetryBackoff,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "steam_api_requests_total",
			Help: "Requests made to the Steam APIs, by endpoint and HTTP status code (\"error\" for transport failures).",
		}, []string{"endpoint", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "steam_api_request_duration_seconds",
			Help:    "Duration of requests to the Steam APIs, by endpoint.",
			Buckets: []float64{.05, .1, .25, .5, 1, 2.5, 5, 10},
		}, []string{"endpoint"}),
	}
	if c.apiURL == "" {
		c.apiURL = DefaultAPIURL
	}
	if c.storeURL == "" {
		c.storeURL = DefaultStoreURL
	}
	if c.http == nil {
		c.http = &http.Client{Timeout: 10 * time.Second}
	}
	if c.apiLimiter == nil {
		c.apiLimiter = rate.NewLimiter(5, 10)
	}
	if c.storeLimiter == nil {
		c.storeLimiter = rate.NewLimiter(rate.Every(1500*time.Millisecond), 1)
	}
	if c.maxAttempts <= 0 {
		c.maxAttempts = 3
	}
	if c.retryBackoff <= 0 {
		c.retryBackoff = time.Second
	}
	if o.Registerer != nil {
		o.Registerer.MustRegister(c.requests, c.duration)
	}
	return c
}

// StatusError is returned when Steam answers with a non-2xx status code.
type StatusError struct {
	Endpoint   string
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	msg := fmt.Sprintf("steam %s: unexpected status %d", e.Endpoint, e.StatusCode)
	if e.Body != "" {
		msg += ": " + e.Body
	}
	return msg
}

func (e *StatusError) retryable() bool {
	return e.StatusCode == http.StatusTooManyRequests || e.StatusCode >= 500
}

// getAPI calls a Steam Web API method with the API key and decodes the JSON
// response into v.
func (c *Client) getAPI(ctx context.Context, endpoint string, params url.Values, v any) error {
	params.Set("format", "json")
	return c.get(ctx, c.apiLimiter, endpoint, c.apiURL+"/"+endpoint+"/?"+params.Encode(), true, v)
}

func (c *Client) get(ctx context.Context, limiter *rate.Limiter, endpoint, rawURL string, withKey bool, v any) error {
	backoff := c.retryBackoff
	var err error
	for attempt := 1; ; attempt++ {
		if err = limiter.Wait(ctx); err != nil {
			return err
		}
		var retryAfter time.Duration
		retryAfter, err = c.do(ctx, endpoint, rawURL, withKey, v)
		if err == nil || attempt >= c.maxAttempts || !isRetryable(err) {
			return err
		}
		wait := max(backoff, retryAfter)
		backoff *= 2
		select {
		case <-ctx.Done():
			return err
		case <-time.After(wait):
		}
	}
}

func (c *Client) do(ctx context.Context, endpoint, rawURL string, withKey bool, v any) (retryAfter time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, fmt.Errorf("steam %s: %w", endpoint, err)
	}
	req.Header.Set("Accept", "application/json")
	if withKey {
		// Sent as a header rather than the key= parameter, so it never
		// appears in URLs, logs or errors.
		req.Header.Set("x-webapi-key", c.apiKey)
	}

	start := time.Now()
	resp, err := c.http.Do(req)
	c.duration.WithLabelValues(endpoint).Observe(time.Since(start).Seconds())
	if err != nil {
		c.requests.WithLabelValues(endpoint, "error").Inc()
		return 0, fmt.Errorf("steam %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	c.requests.WithLabelValues(endpoint, strconv.Itoa(resp.StatusCode)).Inc()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil {
			retryAfter = time.Duration(s) * time.Second
		}
		return retryAfter, &StatusError{
			Endpoint:   endpoint,
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(c.redactString(string(body))),
		}
	}
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return 0, fmt.Errorf("steam %s: decoding response: %w", endpoint, err)
	}
	return 0, nil
}

func isRetryable(err error) bool {
	var serr *StatusError
	if errors.As(err, &serr) {
		return serr.retryable()
	}
	// Transport errors, including per-attempt timeouts. Once the caller's
	// context is done, get stops before the next attempt.
	var uerr *url.Error
	return errors.As(err, &uerr) && !errors.Is(err, context.Canceled)
}

// redactString removes the API key from text Steam sends back.
func (c *Client) redactString(s string) string {
	if c.apiKey == "" {
		return s
	}
	s = strings.ReplaceAll(s, url.QueryEscape(c.apiKey), "REDACTED")
	return strings.ReplaceAll(s, c.apiKey, "REDACTED")
}
