package laravelvat

import (
	"context"
	"fmt"
	"slices"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	laravel "go.laravel.com"
)

// Package installs VAT services in a Laravel for Go application. The zero
// value installs defaults. Use [New] to configure an installation.
type Package struct {
	configure []func(cfg *Config)
}

var _ laravel.Package = (*Package)(nil)

// New creates a VAT package for laravel.Options.Packages. Callbacks run in order
// after reading VAT_* variables. For example, set cfg.ViesTimeout to 5*time.Second.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register validates configuration and installs a fresh set of VAT services.
// Laravel calls it when booting an application with New() in its packages.
func (p *Package) Register(app *laravel.Registrar) error {
	if p == nil {
		return fmt.Errorf("%w: laravelvat package is nil", vat.ErrInvalidConfig)
	}
	cfg := DefaultConfig()
	cfg.readFrom(app.Env())
	if err := app.Env().Err(); err != nil {
		return fmt.Errorf("laravelvat: %w: %w", vat.ErrInvalidConfig, err)
	}
	for _, change := range p.configure {
		if change != nil {
			change(&cfg)
		}
	}
	svc, err := newService(cfg, app.Config().Cache.Prefix)
	if err != nil {
		return fmt.Errorf("laravelvat: %w", err)
	}
	app.Services(svc)
	return nil
}

type service struct {
	validator   *vat.Validator
	vies        vat.ViesChecker
	rates       *vat.Rates
	geolocator  *vat.Geolocator
	countries   *vat.Countries
	config      Config
	cachePrefix string
}

func newService(cfg Config, cachePrefix string) (*service, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	vies := cfg.ViesClient
	if vies == nil {
		client, err := cfg.buildViesClient()
		if err != nil {
			return nil, err
		}
		vies = client
	}
	ratesClient := cfg.RatesClient
	if ratesClient == nil {
		client, err := cfg.buildRatesClient()
		if err != nil {
			return nil, err
		}
		ratesClient = client
	}
	ratesOptions := []vat.RatesOption{
		vat.WithRatesClient(ratesClient),
		vat.WithRefreshInterval(cfg.RatesRefreshInterval),
	}
	if cfg.Clock != nil {
		ratesOptions = append(ratesOptions, vat.WithClock(cfg.Clock))
	}
	switch {
	case cfg.RatesStore != nil:
		ratesOptions = append(ratesOptions, vat.WithRatesStore(cfg.RatesStore))
	case cfg.RatesStoragePath != "":
		ratesOptions = append(ratesOptions, vat.WithStoragePath(cfg.RatesStoragePath))
	case cfg.usesLaravelCache():
		store, err := NewCacheRatesStore(
			WithCacheStoreName(cfg.RatesCacheStore),
			WithCachePrefix(cachePrefix),
			WithCacheKey(cfg.RatesCacheKey),
			WithStaleTTL(cfg.RatesStaleTTL),
			WithMaxCacheBytes(cfg.RatesMaxResponseBytes),
		)
		if err != nil {
			return nil, err
		}
		ratesOptions = append(ratesOptions, vat.WithRatesStore(store))
	}
	rates, err := vat.NewRates(ratesOptions...)
	if err != nil {
		return nil, err
	}
	geolocator, err := cfg.buildGeolocator(cfg.GeolocationService)
	if err != nil {
		return nil, err
	}
	countries := vat.NewCountries()
	return &service{
		validator: vat.NewValidator(vat.WithViesClient(vies)), vies: vies,
		rates: rates, geolocator: geolocator, countries: &countries, config: cfg, cachePrefix: cachePrefix,
	}, nil
}

func tryServiceFrom(ctx context.Context) (svc *service) {
	// Rules can also run outside any app. ServicesOf reports a missing app
	// or service with a panic, so recover only around this lookup.
	defer func() {
		if recover() != nil {
			svc = nil
		}
	}()
	return laravel.ServicesOf[*service](ctx)
}

// ValidatorFrom returns the app's validator and panics if ctx lacks a
// registered VAT package. PHP equivalent: Validator.
func ValidatorFrom(ctx context.Context) *vat.Validator {
	return laravel.ServicesOf[*service](ctx).validator
}

// RatesFrom returns the app's rate service and panics if ctx lacks a
// registered VAT package. PHP equivalent: Rates.
func RatesFrom(ctx context.Context) *vat.Rates {
	return laravel.ServicesOf[*service](ctx).rates
}

// GeolocatorFrom returns the app's geolocator and panics if ctx lacks a
// registered VAT package. PHP equivalent: Geolocator.
func GeolocatorFrom(ctx context.Context) *vat.Geolocator {
	return laravel.ServicesOf[*service](ctx).geolocator
}

// CountriesFrom returns the app's country directory and panics if ctx lacks
// a registered VAT package. PHP equivalent: Countries.
func CountriesFrom(ctx context.Context) *vat.Countries {
	return laravel.ServicesOf[*service](ctx).countries
}

// ConfigFrom returns a copy of the app's configuration and panics if ctx
// lacks a registered VAT package. See [DefaultConfig] for the default settings.
func ConfigFrom(ctx context.Context) Config {
	return laravel.ServicesOf[*service](ctx).config
}

// GetRateForCountry returns today's VAT rate, for example for "NL" at the
// default standard level. PHP equivalent: Rates::getRateForCountry.
func GetRateForCountry(ctx context.Context, countryCode string, level ...string) (float64, error) {
	return RatesFrom(ctx).GetRateForCountry(ctx, countryCode, level...)
}

// GetRateForCountryOnDate returns the rate effective on date, for example the
// standard rate for "NL". PHP equivalent: Rates::getRateForCountryOnDate.
func GetRateForCountryOnDate(ctx context.Context, countryCode string, date time.Time, level ...string) (float64, error) {
	return RatesFrom(ctx).GetRateForCountryOnDate(ctx, countryCode, date, level...)
}

// ValidateVATNumber checks the number's format and, if valid, queries VIES.
// PHP equivalent: Validator::validateVatNumber.
func ValidateVATNumber(ctx context.Context, vatNumber string) (bool, error) {
	return ValidatorFrom(ctx).ValidateVATNumber(ctx, vatNumber)
}

// LocateIPAddress returns the country code for an IP address using the
// configured service. PHP equivalent: Geolocator::locateIpAddress.
func LocateIPAddress(ctx context.Context, ipAddress string) (string, error) {
	return GeolocatorFrom(ctx).LocateIPAddress(ctx, ipAddress)
}
