package vat

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"math"
	"net/http"
	"regexp"
	"time"
)

const (
	// DefaultRatesURL is the Ibericode rate feed. PHP equivalent: the URL in Clients\IbericodeVatRatesClient::fetch.
	DefaultRatesURL = "https://raw.githubusercontent.com/ibericode/vat-rates/master/vat-rates.json"
	// DefaultRatesTimeout is the feed request timeout. PHP equivalent: the cURL timeout in Clients\IbericodeVatRatesClient::fetch.
	DefaultRatesTimeout = 10 * time.Second
	// DefaultRatesMaxResponseBytes is the default rate feed and file cache byte limit.
	DefaultRatesMaxResponseBytes int64 = 4 * 1024 * 1024
)

// RatesClient retrieves VAT rate history. PHP equivalent: Clients\Client.
type RatesClient interface {
	// Fetch returns VAT periods by country. PHP equivalent: Clients\Client::fetch.
	Fetch(ctx context.Context) (map[string][]Period, error)
}

// IbericodeRatesClient fetches the Ibericode rate feed.
// PHP equivalent: Clients\IbericodeVatRatesClient. Construct it with NewIbericodeRatesClient.
type IbericodeRatesClient struct {
	endpoint string
	client   *http.Client
	maxBytes int64
}

// RatesClientOption configures an IbericodeRatesClient.
type RatesClientOption func(*httpConfig)

// WithRatesURL overrides the Ibericode feed URL.
func WithRatesURL(rawURL string) RatesClientOption {
	return func(cfg *httpConfig) { cfg.endpoint = rawURL }
}

// AllowInsecureRatesHTTP allows a configured plain HTTP feed URL.
func AllowInsecureRatesHTTP() RatesClientOption {
	return func(cfg *httpConfig) { cfg.allowHTTP = true }
}

// WithRatesTimeout sets the feed request timeout.
func WithRatesTimeout(d time.Duration) RatesClientOption {
	return func(cfg *httpConfig) { cfg.timeout = d }
}

// WithRatesMaxResponseBytes sets the feed response limit.
func WithRatesMaxResponseBytes(n int64) RatesClientOption {
	return func(cfg *httpConfig) { cfg.maxBytes = n }
}

// WithRatesHTTPClient uses a copy of client with the configured timeout and rates redirect policy.
func WithRatesHTTPClient(client *http.Client) RatesClientOption {
	return func(cfg *httpConfig) { cfg.client = client }
}

// NewIbericodeRatesClient constructs a bounded HTTP client for the Ibericode feed.
// PHP equivalent: Clients\IbericodeVatRatesClient.
func NewIbericodeRatesClient(options ...RatesClientOption) (*IbericodeRatesClient, error) {
	cfg := httpConfig{endpoint: DefaultRatesURL, timeout: DefaultRatesTimeout, maxBytes: DefaultRatesMaxResponseBytes}
	for _, opt := range options {
		if opt != nil {
			opt(&cfg)
		}
	}
	endpoint, client, err := cfg.build(nil)
	if err != nil {
		return nil, err
	}
	return &IbericodeRatesClient{endpoint: endpoint.String(), client: client, maxBytes: cfg.maxBytes}, nil
}

// Fetch requests and decodes the feed. PHP equivalent: Clients\IbericodeVatRatesClient::fetch.
func (c *IbericodeRatesClient) Fetch(ctx context.Context) (map[string][]Period, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return nil, &RatesClientError{Message: "cannot create request", Err: err}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, &RatesClientError{Message: "request failed", Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &RatesClientError{StatusCode: resp.StatusCode, Message: "unexpected HTTP status"}
	}
	data, err := readBounded(resp.Body, c.maxBytes)
	if err != nil {
		return nil, &RatesClientError{StatusCode: resp.StatusCode, Message: "cannot read response", Err: err}
	}
	periods, err := parseRatesResponse(data)
	if err != nil {
		return nil, &RatesClientError{StatusCode: resp.StatusCode, Message: err.Error()}
	}
	return periods, nil
}

// ParseRatesResponse validates and decodes the Ibericode feed.
// PHP equivalent: Clients\IbericodeVatRatesClient::parseResponse.
func ParseRatesResponse(data []byte) (map[string][]Period, error) {
	if int64(len(data)) > DefaultRatesMaxResponseBytes {
		return nil, &RatesClientError{Message: "cannot read response", Err: ErrResponseTooLarge}
	}
	periods, err := parseRatesResponse(data)
	if err != nil {
		return nil, &RatesClientError{Message: err.Error()}
	}
	return periods, nil
}

func parseRatesResponse(data []byte) (map[string][]Period, error) {
	var response map[string]jsontext.Value
	if json.Unmarshal(data, &response) != nil {
		return nil, errors.New("malformed rate feed")
	}
	return decodePeriods(response["items"])
}

var rfc3339Date = regexp.MustCompile(`\A[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]+)?(?:Z|[+-](?:[01][0-9]|2[0-3]):[0-5][0-9])\z`)

func decodePeriods(data []byte) (map[string][]Period, error) {
	var items map[string][]map[string]jsontext.Value
	if json.Unmarshal(data, &items) != nil || items == nil {
		return nil, errors.New("expected an object containing VAT periods")
	}
	result := make(map[string][]Period, len(items))
	for code, entries := range items {
		if entries == nil {
			return nil, errors.New("expected an array of VAT periods")
		}
		periods := make([]Period, 0, len(entries))
		for _, entry := range entries {
			var date string
			if json.Unmarshal(entry["effective_from"], &date) != nil {
				return nil, errors.New("missing or invalid VAT effective date")
			}
			dateOnly := false
			effective, err := time.Parse(time.DateOnly, date)
			if err == nil {
				dateOnly = true
			} else {
				if !rfc3339Date.MatchString(date) {
					return nil, errors.New("invalid VAT effective date")
				}
				effective, err = time.Parse(time.RFC3339, date)
				if err != nil {
					return nil, errors.New("invalid VAT effective date")
				}
			}
			var values map[string]*float64
			if json.Unmarshal(entry["rates"], &values) != nil || values == nil {
				return nil, errors.New("missing or invalid rates object")
			}
			rates := make(map[string]float64, len(values))
			for level, value := range values {
				if value == nil || *value < 0 || *value > 100 || math.IsNaN(*value) || math.IsInf(*value, 0) {
					return nil, errors.New("invalid VAT rate")
				}
				rates[level] = *value
			}
			periods = append(periods, Period{EffectiveFrom: effective, DateOnly: dateOnly, Rates: rates})
		}
		result[code] = periods
	}
	return result, nil
}
