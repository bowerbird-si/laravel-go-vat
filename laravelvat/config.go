package laravelvat

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	"go.laravel.com/config"
)

const (
	defaultRatesCacheKey = "vat:rates"
	defaultRatesStaleTTL = 7 * 24 * time.Hour
)

// Config configures the Laravel for Go integration. [New] loads VAT_* variables
// before applying Go overrides. PHP equivalents include Rates::__construct
// and Geolocator::__construct.
type Config struct {
	// ViesEndpoint sets the SOAP endpoint (VAT_VIES_ENDPOINT).
	ViesEndpoint string
	// AllowInsecureViesHTTP enables plain HTTP for a Go-configured local proxy or test.
	AllowInsecureViesHTTP bool
	// ViesTimeout bounds a SOAP request (VAT_VIES_TIMEOUT).
	ViesTimeout time.Duration
	// ViesMaxResponseBytes bounds a SOAP reply (VAT_VIES_MAX_RESPONSE_BYTES).
	ViesMaxResponseBytes int64
	// RatesURL selects the rates feed (VAT_RATES_URL).
	RatesURL string
	// AllowInsecureRatesHTTP enables plain HTTP for a Go-configured local proxy or test.
	AllowInsecureRatesHTTP bool
	// RatesTimeout bounds a rate feed request (VAT_RATES_TIMEOUT).
	RatesTimeout time.Duration
	// RatesMaxResponseBytes bounds a rate feed reply (VAT_RATES_MAX_RESPONSE_BYTES).
	RatesMaxResponseBytes int64
	// RatesRefreshInterval controls freshness (VAT_RATES_REFRESH_INTERVAL).
	RatesRefreshInterval time.Duration
	// RatesStoragePath selects a file cache when set (VAT_RATES_STORAGE_PATH).
	RatesStoragePath string
	// UseCacheRatesStore uses Laravel's cache when no store or path is set (VAT_RATES_USE_CACHE).
	UseCacheRatesStore bool
	// RatesCacheStore selects a named Laravel cache store (VAT_RATES_CACHE_STORE).
	// An empty name selects the app's default cache.
	RatesCacheStore string
	// RatesCacheKey is the snapshot key in Laravel's cache (VAT_RATES_CACHE_KEY).
	RatesCacheKey string
	// RatesStaleTTL is the retention period in Laravel's cache (VAT_RATES_STALE_TTL).
	RatesStaleTTL time.Duration
	// GeolocationServiceName selects the backend (VAT_GEOLOCATION_SERVICE).
	GeolocationServiceName string
	// GeolocationBaseURL overrides the backend's URL (VAT_GEOLOCATION_BASE_URL).
	GeolocationBaseURL string
	// AllowInsecureGeolocationHTTP enables plain HTTP for a Go-configured local proxy or test.
	AllowInsecureGeolocationHTTP bool
	// GeolocationTimeout bounds an IP lookup (VAT_GEOLOCATION_TIMEOUT).
	GeolocationTimeout time.Duration
	// Message sets the default rule failure template (VAT_VALIDATION_MESSAGE).
	Message string
	// ViesClient replaces the built-in SOAP client when supplied.
	ViesClient vat.ViesChecker
	// RatesClient replaces the built-in rate feed client when supplied.
	RatesClient vat.RatesClient
	// RatesStore overrides both the file and Laravel cache stores when supplied.
	RatesStore vat.RatesStore
	// GeolocationService replaces the built-in IP lookup when supplied.
	GeolocationService vat.GeolocationService
	// Clock supplies the current time to [vat.Rates]. Nil uses [time.Now].
	Clock func() time.Time
}

// DefaultConfig returns the built-in client settings and enables Laravel's
// cache with key "vat:rates" and a seven-day retention period.
func DefaultConfig() Config {
	return Config{
		ViesEndpoint:           vat.DefaultViesEndpoint,
		ViesTimeout:            vat.DefaultViesTimeout,
		ViesMaxResponseBytes:   vat.DefaultViesMaxResponseBytes,
		RatesURL:               vat.DefaultRatesURL,
		RatesTimeout:           vat.DefaultRatesTimeout,
		RatesMaxResponseBytes:  vat.DefaultRatesMaxResponseBytes,
		RatesRefreshInterval:   vat.DefaultRatesRefreshInterval,
		UseCacheRatesStore:     true,
		RatesCacheKey:          defaultRatesCacheKey,
		RatesStaleTTL:          defaultRatesStaleTTL,
		GeolocationServiceName: vat.GeolocationServiceIP2C,
		GeolocationTimeout:     vat.DefaultGeolocationTimeout,
		Message:                DefaultValidationMessage,
	}
}

// Validate checks config and returns an error matching [vat.ErrInvalidConfig]
// for an invalid setting.
func (c Config) Validate() error {
	switch {
	case strings.TrimSpace(c.Message) == "":
		return fmt.Errorf("%w: validation message is blank", vat.ErrInvalidConfig)
	case strings.TrimSpace(c.RatesCacheKey) == "":
		return fmt.Errorf("%w: rates cache key is blank", vat.ErrInvalidConfig)
	case c.RatesRefreshInterval <= 0:
		return fmt.Errorf("%w: rates refresh interval must be positive", vat.ErrInvalidConfig)
	case c.usesLaravelCache() && c.RatesStaleTTL < c.RatesRefreshInterval:
		return fmt.Errorf("%w: rates stale TTL must be at least the refresh interval", vat.ErrInvalidConfig)
	case strings.ContainsRune(c.RatesStoragePath, 0):
		return fmt.Errorf("%w: invalid rates storage path", vat.ErrInvalidConfig)
	case isTypedNil(c.ViesClient) || isTypedNil(c.RatesClient) || isTypedNil(c.RatesStore) || isTypedNil(c.GeolocationService):
		return fmt.Errorf("%w: client or store override is nil", vat.ErrInvalidConfig)
	}
	if _, err := c.buildViesClient(); err != nil {
		return fmt.Errorf("VIES: %w", err)
	}
	if _, err := c.buildRatesClient(); err != nil {
		return fmt.Errorf("rates: %w", err)
	}
	if _, err := c.buildGeolocator(nil); err != nil {
		return fmt.Errorf("%w: geolocation: %w", vat.ErrInvalidConfig, err)
	}
	return nil
}

func (c Config) usesLaravelCache() bool {
	return c.UseCacheRatesStore && c.RatesStore == nil && c.RatesStoragePath == ""
}

func (c Config) buildViesClient() (*vat.ViesClient, error) {
	options := []vat.ViesOption{
		vat.WithViesEndpoint(c.ViesEndpoint),
		vat.WithViesTimeout(c.ViesTimeout),
		vat.WithViesMaxResponseBytes(c.ViesMaxResponseBytes),
	}
	if c.AllowInsecureViesHTTP {
		options = append(options, vat.AllowInsecureViesHTTP())
	}
	if c.Clock != nil {
		options = append(options, vat.WithViesClock(c.Clock))
	}
	return vat.NewViesClient(options...)
}

func (c Config) buildRatesClient() (*vat.IbericodeRatesClient, error) {
	options := []vat.RatesClientOption{
		vat.WithRatesURL(c.RatesURL),
		vat.WithRatesTimeout(c.RatesTimeout),
		vat.WithRatesMaxResponseBytes(c.RatesMaxResponseBytes),
	}
	if c.AllowInsecureRatesHTTP {
		options = append(options, vat.AllowInsecureRatesHTTP())
	}
	return vat.NewIbericodeRatesClient(options...)
}

func (c Config) buildGeolocator(service vat.GeolocationService) (*vat.Geolocator, error) {
	options := []vat.GeolocatorOption{vat.WithGeolocationTimeout(c.GeolocationTimeout)}
	if c.GeolocationBaseURL != "" {
		options = append(options, vat.WithGeolocationBaseURL(c.GeolocationBaseURL))
	}
	if c.AllowInsecureGeolocationHTTP {
		options = append(options, vat.AllowInsecureGeolocationHTTP())
	}
	return vat.NewGeolocator(c.GeolocationServiceName, append(options, vat.WithGeolocationService(service))...)
}

// String formats non-sensitive diagnostic settings such as timeouts and byte limits.
func (c Config) String() string {
	return fmt.Sprintf(
		"laravelvat.Config{ViesTimeout:%s, ViesMaxResponseBytes:%d, RatesTimeout:%s, RatesMaxResponseBytes:%d, RatesRefreshInterval:%s, UseCacheRatesStore:%t, RatesStaleTTL:%s, GeolocationTimeout:%s}",
		c.ViesTimeout, c.ViesMaxResponseBytes, c.RatesTimeout, c.RatesMaxResponseBytes,
		c.RatesRefreshInterval, c.UseCacheRatesStore, c.RatesStaleTTL, c.GeolocationTimeout,
	)
}

// GoString formats the same non-sensitive settings as [Config.String] for %#v.
func (c Config) GoString() string { return c.String() }

// LogValue formats the same non-sensitive settings as [Config.String] for log/slog.
func (c Config) LogValue() slog.Value { return slog.StringValue(c.String()) }

func (c *Config) readFrom(env *config.Env) {
	c.ViesEndpoint = env.String("VAT_VIES_ENDPOINT", c.ViesEndpoint)
	c.ViesTimeout = env.Value("VAT_VIES_TIMEOUT", c.ViesTimeout, parseTimeout)
	c.ViesMaxResponseBytes = env.Value("VAT_VIES_MAX_RESPONSE_BYTES", c.ViesMaxResponseBytes, parseByteLimit)
	c.RatesURL = env.String("VAT_RATES_URL", c.RatesURL)
	c.RatesTimeout = env.Value("VAT_RATES_TIMEOUT", c.RatesTimeout, parseTimeout)
	c.RatesMaxResponseBytes = env.Value("VAT_RATES_MAX_RESPONSE_BYTES", c.RatesMaxResponseBytes, parseByteLimit)
	c.RatesRefreshInterval = env.Value("VAT_RATES_REFRESH_INTERVAL", c.RatesRefreshInterval, parseDuration)
	c.RatesStoragePath = env.String("VAT_RATES_STORAGE_PATH", c.RatesStoragePath)
	c.UseCacheRatesStore = env.Value("VAT_RATES_USE_CACHE", c.UseCacheRatesStore, parseBool)
	c.RatesCacheStore = env.String("VAT_RATES_CACHE_STORE", c.RatesCacheStore)
	c.RatesCacheKey = env.String("VAT_RATES_CACHE_KEY", c.RatesCacheKey)
	c.RatesStaleTTL = env.Value("VAT_RATES_STALE_TTL", c.RatesStaleTTL, parseDuration)
	c.GeolocationServiceName = env.String("VAT_GEOLOCATION_SERVICE", c.GeolocationServiceName)
	c.GeolocationBaseURL = env.String("VAT_GEOLOCATION_BASE_URL", c.GeolocationBaseURL)
	c.GeolocationTimeout = env.Value("VAT_GEOLOCATION_TIMEOUT", c.GeolocationTimeout, parseTimeout)
	c.Message = env.String("VAT_VALIDATION_MESSAGE", c.Message)
}

func parseDuration(raw string) (time.Duration, error) {
	if seconds, err := strconv.ParseInt(raw, 10, 64); err == nil && seconds > 0 && seconds <= math.MaxInt64/int64(time.Second) {
		return time.Duration(seconds) * time.Second, nil
	}
	if d, err := time.ParseDuration(raw); err == nil && d > 0 {
		return d, nil
	}
	return 0, errors.New("must be a positive number of seconds or Go duration")
}

func parseTimeout(raw string) (time.Duration, error) {
	d, err := parseDuration(raw)
	if err != nil || d > vat.MaxTimeout {
		return 0, fmt.Errorf("must be a positive timeout of at most %s", vat.MaxTimeout)
	}
	return d, nil
}

func parseByteLimit(raw string) (int64, error) {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n <= 0 || n == math.MaxInt64 {
		return 0, errors.New("must be a positive byte limit below MaxInt64")
	}
	return n, nil
}

func parseBool(raw string) (bool, error) {
	switch strings.ToLower(raw) {
	case "1", "true", "on", "yes":
		return true, nil
	case "0", "false", "off", "no":
		return false, nil
	default:
		return false, errors.New("must be a boolean")
	}
}
