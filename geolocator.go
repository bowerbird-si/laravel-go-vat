package vat

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const (
	// GeolocationServiceIP2C selects IP2C. PHP equivalent: the ip2c.org service in Geolocator.
	GeolocationServiceIP2C = "ip2c.org"
	// GeolocationServiceIP2Country selects IP2Country. PHP equivalent: the ip2country.info service in Geolocator.
	GeolocationServiceIP2Country = "ip2country.info"
	// DefaultGeolocationTimeout is the HTTP request timeout. PHP equivalent: the cURL timeout in IP2C and IP2Country.
	DefaultGeolocationTimeout = 10 * time.Second
	// DefaultGeolocationMaxResponseBytes is the default geolocation response limit.
	DefaultGeolocationMaxResponseBytes int64 = 4 * 1024
)

// GeolocationService looks up an IP address's country code.
// PHP equivalent: Geolocation\GeolocatorInterface.
type GeolocationService interface {
	// LocateIPAddress returns a country code or an empty string. PHP equivalent: GeolocatorInterface::locateIpAddress.
	LocateIPAddress(ctx context.Context, ipAddress string) (string, error)
}

// Geolocator looks up country codes with a selected geolocation service.
// PHP equivalent: Geolocator. Use NewGeolocator to configure its service.
type Geolocator struct {
	service GeolocationService
}

type geoConfig struct {
	http    httpConfig
	service GeolocationService
}

// GeolocatorOption configures a Geolocator.
type GeolocatorOption func(*geoConfig)

// WithGeolocationService supplies a custom service implementation.
func WithGeolocationService(service GeolocationService) GeolocatorOption {
	return func(cfg *geoConfig) { cfg.service = service }
}

// WithGeolocationBaseURL sets the service base URL. IP2C appends the IP path
// segment, and IP2Country appends /ip and adds the IP to the query.
func WithGeolocationBaseURL(rawURL string) GeolocatorOption {
	return func(cfg *geoConfig) { cfg.http.endpoint = rawURL }
}

// AllowInsecureGeolocationHTTP allows a configured plain HTTP service URL.
func AllowInsecureGeolocationHTTP() GeolocatorOption {
	return func(cfg *geoConfig) { cfg.http.allowHTTP = true }
}

// WithGeolocationTimeout sets the built-in service's total HTTP timeout.
func WithGeolocationTimeout(d time.Duration) GeolocatorOption {
	return func(cfg *geoConfig) { cfg.http.timeout = d }
}

// WithGeolocationMaxResponseBytes sets the built-in service's HTTP response limit.
func WithGeolocationMaxResponseBytes(n int64) GeolocatorOption {
	return func(cfg *geoConfig) { cfg.http.maxBytes = n }
}

// WithGeolocationHTTPClient uses a copy of the HTTP client with the configured timeout and redirect limit.
func WithGeolocationHTTPClient(client *http.Client) GeolocatorOption {
	return func(cfg *geoConfig) { cfg.http.client = client }
}

// NewGeolocator configures a service. An empty name selects IP2C.
// PHP equivalent: Geolocator::__construct.
func NewGeolocator(service string, options ...GeolocatorOption) (*Geolocator, error) {
	cfg := geoConfig{http: httpConfig{timeout: DefaultGeolocationTimeout, maxBytes: DefaultGeolocationMaxResponseBytes}}
	switch service {
	case "", GeolocationServiceIP2C:
		cfg.http.endpoint = "https://ip2c.org"
	case GeolocationServiceIP2Country:
		cfg.http.endpoint = "https://api.ip2country.info"
	default:
		return nil, ErrInvalidGeolocationService
	}
	for _, opt := range options {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.service != nil {
		return &Geolocator{service: cfg.service}, nil
	}
	base, client, err := cfg.http.build(boundedRedirect)
	if err != nil {
		return nil, err
	}
	lookup := geoHTTP{base: base, client: client, maxBytes: cfg.http.maxBytes}
	if service == GeolocationServiceIP2Country {
		return &Geolocator{service: &IP2CountryClient{http: lookup}}, nil
	}
	return &Geolocator{service: &IP2CClient{http: lookup}}, nil
}

// LocateIPAddress returns an empty result for invalid inputs or an unknown country.
// The built-in services return errors for transport, cancellation, and oversized
// replies. PHP equivalent: Geolocator::locateIpAddress.
func (g *Geolocator) LocateIPAddress(ctx context.Context, ipAddress string) (string, error) {
	addr, ok := geolocationIP(ipAddress)
	if !ok {
		return "", nil
	}
	return g.service.LocateIPAddress(ctx, addr.String())
}

func geolocationIP(address string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(address)
	return addr, err == nil && addr.Zone() == ""
}

type geoHTTP struct {
	base     *url.URL
	client   *http.Client
	maxBytes int64
}

// IP2CClient looks up addresses with the IP2C service. Its zero value uses the
// default IP2C endpoint. PHP equivalent: Geolocation\IP2C.
type IP2CClient struct {
	http geoHTTP
}

// LocateIPAddress returns the address's country code using IP2C.
// PHP equivalent: Geolocation\IP2C::locateIpAddress.
func (c IP2CClient) LocateIPAddress(ctx context.Context, ipAddress string) (string, error) {
	addr, ok := geolocationIP(ipAddress)
	if !ok {
		return "", nil
	}
	if c.http.base == nil {
		locator, err := NewGeolocator(GeolocationServiceIP2C)
		if err != nil {
			return "", err
		}
		return locator.LocateIPAddress(ctx, addr.String())
	}
	endpoint := c.http.base.JoinPath(url.PathEscape(addr.String()))
	body, err := c.http.fetch(ctx, endpoint)
	return ParseIP2CResponse(body), err
}

// IP2CountryClient looks up addresses with the IP2Country service. Its zero
// value uses the default endpoint. PHP equivalent: Geolocation\IP2Country.
type IP2CountryClient struct {
	http geoHTTP
}

// LocateIPAddress returns the address's country code using IP2Country.
// PHP equivalent: Geolocation\IP2Country::locateIpAddress.
func (c IP2CountryClient) LocateIPAddress(ctx context.Context, ipAddress string) (string, error) {
	addr, ok := geolocationIP(ipAddress)
	if !ok {
		return "", nil
	}
	if c.http.base == nil {
		locator, err := NewGeolocator(GeolocationServiceIP2Country)
		if err != nil {
			return "", err
		}
		return locator.LocateIPAddress(ctx, addr.String())
	}
	endpoint := c.http.base.JoinPath("ip")
	endpoint.RawQuery = url.QueryEscape(addr.String())
	body, err := c.http.fetch(ctx, endpoint)
	return ParseIP2CountryResponse(body), err
}

func (c geoHTTP) fetch(ctx context.Context, endpoint *url.URL) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil
	}
	body, err := readBounded(resp.Body, c.maxBytes)
	if err != nil {
		return nil, fmt.Errorf("cannot read geolocation response: %w", err)
	}
	return body, nil
}

// ParseIP2CResponse returns an uppercase country code from an IP2C reply.
// PHP equivalent: response parsing in Geolocation\IP2C::locateIpAddress.
func ParseIP2CResponse(body []byte) string {
	_, rest, ok := strings.Cut(string(body), ";")
	if !ok {
		return ""
	}
	code, _, _ := strings.Cut(rest, ";")
	return geolocationCode(code)
}

// ParseIP2CountryResponse returns an uppercase country code from an IP2Country reply.
// PHP equivalent: response parsing in Geolocation\IP2Country::locateIpAddress.
func ParseIP2CountryResponse(body []byte) string {
	var response struct {
		CountryCode string `json:"countryCode"`
	}
	if json.Unmarshal(body, &response) != nil {
		return ""
	}
	return geolocationCode(response.CountryCode)
}

func geolocationCode(code string) string {
	if !isCountryCode(code) || code == "ZZ" {
		return ""
	}
	return code
}
