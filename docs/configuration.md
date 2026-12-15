# Configuration

Configure timeouts, endpoints, cache storage, geolocation services, and validation messages with `VAT_*` environment variables or Go callbacks.

## Loading order

When `laravelvat.New(configure...)` registers with a Laravel for Go application, it builds `laravelvat.DefaultConfig()`, applies every `VAT_*` environment variable from `app.Env()`, and then runs each Go callback in order. Invalid environment values or out-of-range settings stop application boot with an error matching `vat.ErrInvalidConfig`.

## Environment variables

| Variable | Field | Default | Notes |
| --- | --- | --- | --- |
| `VAT_VIES_ENDPOINT` | `ViesEndpoint` | EC VIES SOAP URL | Must use `https://` unless `AllowInsecureViesHTTP` is set in Go |
| `VAT_VIES_TIMEOUT` | `ViesTimeout` | `10s` | Positive seconds or Go duration, at most `5m` |
| `VAT_VIES_MAX_RESPONSE_BYTES` | `ViesMaxResponseBytes` | `262144` (256 KiB) | Positive byte limit below `math.MaxInt64` |
| `VAT_RATES_URL` | `RatesURL` | Ibericode rates JSON URL | Must use `https://` unless `AllowInsecureRatesHTTP` is set in Go |
| `VAT_RATES_TIMEOUT` | `RatesTimeout` | `10s` | Positive seconds or Go duration, at most `5m` |
| `VAT_RATES_MAX_RESPONSE_BYTES` | `RatesMaxResponseBytes` | `4194304` (4 MiB) | Applies to remote feed responses and `CacheRatesStore`; `FileRatesStore` uses the 4 MiB default |
| `VAT_RATES_REFRESH_INTERVAL` | `RatesRefreshInterval` | `12h` | Positive seconds or Go duration |
| `VAT_RATES_STORAGE_PATH` | `RatesStoragePath` | `""` | Set to an application-owned file path to use `FileRatesStore` instead of Laravel's cache |
| `VAT_RATES_USE_CACHE` | `UseCacheRatesStore` | `true` | Uses Laravel's cache when `RatesStore` and `RatesStoragePath` are unset |
| `VAT_RATES_CACHE_STORE` | `RatesCacheStore` | `""` | Named Laravel cache store (`cache.Use`), or empty for the app default cache |
| `VAT_RATES_CACHE_KEY` | `RatesCacheKey` | `vat:rates` | Cache key storing the versioned rates snapshot |
| `VAT_RATES_STALE_TTL` | `RatesStaleTTL` | `168h` (7 days) | Must be at least `RatesRefreshInterval` when using Laravel's cache |
| `VAT_GEOLOCATION_SERVICE` | `GeolocationServiceName` | `ip2c.org` | Accepts `ip2c.org` or `ip2country.info` |
| `VAT_GEOLOCATION_BASE_URL` | `GeolocationBaseURL` | `""` | Overrides the default HTTPS service host |
| `VAT_GEOLOCATION_TIMEOUT` | `GeolocationTimeout` | `10s` | Positive seconds or Go duration, at most `5m` |
| `VAT_VALIDATION_MESSAGE` | `Message` | `The :attribute must be a valid VAT number.` | Default failure message for `laravelvat.Rule` |

## Rates cache selection

`laravelvat` selects one persistence backend for `vat.Rates` in this order:

1. `Config.RatesStore`, when supplied in Go code.
2. `vat.FileRatesStore` at `Config.RatesStoragePath`, when a file path is set. Place cache files inside an application-owned directory with restricted permissions rather than a world-writable temporary directory.
3. `laravelvat.CacheRatesStore`, when `UseCacheRatesStore` is `true` (the default).
4. In-memory caching only, when `UseCacheRatesStore` is `false` and no file path or custom store is set.

When a cached snapshot is older than `RatesRefreshInterval` but still retained within `RatesStaleTTL`, `vat.Rates` attempts a remote refresh and falls back to the stale snapshot if the remote feed is unreachable.

## Go callbacks and testing overrides

Use `laravelvat.New` callbacks to adjust settings or inject test doubles without touching live services:

```go
pkg := laravelvat.New(func(cfg *laravelvat.Config) {
	cfg.ViesTimeout = 5 * time.Second
	cfg.RatesCacheStore = "memory"
	cfg.RatesCacheKey = "billing:vat-rates"
	cfg.RatesRefreshInterval = 6 * time.Hour
})
```

Plain `http://` endpoints (`AllowInsecureViesHTTP`, `AllowInsecureRatesHTTP`, `AllowInsecureGeolocationHTTP`) are configurable only in Go code so environment misconfiguration cannot silently disable TLS.

## Core client options

When using the root `vat` package without Laravel for Go, pass functional options to each constructor:

- `vat.NewViesClient(vat.WithViesTimeout(...), vat.WithViesMaxResponseBytes(...), vat.WithViesEndpoint(...))`
- `vat.NewIbericodeRatesClient(vat.WithRatesTimeout(...), vat.WithRatesMaxResponseBytes(...), vat.WithRatesURL(...))`
- `vat.NewRates(vat.WithStoragePath("storage/vat-rates.json"), vat.WithRefreshInterval(12*time.Hour), vat.WithRatesClient(...))`
- `vat.NewGeolocator(vat.GeolocationServiceIP2C, vat.WithGeolocationTimeout(...))`
