package laravelvat

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

func TestConfigDefaults(t *testing.T) {
	want := Config{
		ViesEndpoint:           vat.DefaultViesEndpoint,
		ViesTimeout:            vat.DefaultViesTimeout,
		ViesMaxResponseBytes:   vat.DefaultViesMaxResponseBytes,
		RatesURL:               vat.DefaultRatesURL,
		RatesTimeout:           vat.DefaultRatesTimeout,
		RatesMaxResponseBytes:  vat.DefaultRatesMaxResponseBytes,
		RatesRefreshInterval:   vat.DefaultRatesRefreshInterval,
		UseCacheRatesStore:     true,
		RatesCacheKey:          "vat:rates",
		RatesStaleTTL:          7 * 24 * time.Hour,
		GeolocationServiceName: vat.GeolocationServiceIP2C,
		GeolocationTimeout:     vat.DefaultGeolocationTimeout,
		Message:                "The :attribute must be a valid VAT number.",
	}
	cfg := DefaultConfig()
	if !reflect.DeepEqual(cfg, want) {
		t.Fatalf("DefaultConfig() = %+v, want %+v", cfg, want)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestConfigEnvironment(t *testing.T) {
	vars := map[string]string{
		"VAT_VIES_ENDPOINT":                   "https://example.test/vies",
		"VAT_VIES_TIMEOUT":                    "7",
		"VAT_VIES_MAX_RESPONSE_BYTES":         "4096",
		"VAT_RATES_URL":                       "https://example.test/rates",
		"VAT_RATES_TIMEOUT":                   "1500ms",
		"VAT_RATES_MAX_RESPONSE_BYTES":        "8192",
		"VAT_RATES_REFRESH_INTERVAL":          "7200",
		"VAT_RATES_STORAGE_PATH":              "local-rates.json",
		"VAT_RATES_USE_CACHE":                 "off",
		"VAT_RATES_CACHE_STORE":               "named",
		"VAT_RATES_CACHE_KEY":                 "custom:rates",
		"VAT_RATES_STALE_TTL":                 "48h",
		"VAT_GEOLOCATION_SERVICE":             vat.GeolocationServiceIP2Country,
		"VAT_GEOLOCATION_BASE_URL":            "https://example.test/geo",
		"VAT_GEOLOCATION_TIMEOUT":             "5s",
		"VAT_VALIDATION_MESSAGE":              "Check :attribute.",
		"VAT_ALLOW_INSECURE_VIES_HTTP":        "true",
		"VAT_ALLOW_INSECURE_RATES_HTTP":       "true",
		"VAT_ALLOW_INSECURE_GEOLOCATION_HTTP": "true",
	}
	ctx := bootApp(t, vars, New(func(cfg *Config) {
		if cfg.ViesTimeout != 7*time.Second {
			t.Fatalf("callback VIES timeout = %s", cfg.ViesTimeout)
		}
		cfg.ViesTimeout = 8 * time.Second
	}))
	want := Config{
		ViesEndpoint:           vars["VAT_VIES_ENDPOINT"],
		ViesTimeout:            8 * time.Second,
		ViesMaxResponseBytes:   4096,
		RatesURL:               vars["VAT_RATES_URL"],
		RatesTimeout:           1500 * time.Millisecond,
		RatesMaxResponseBytes:  8192,
		RatesRefreshInterval:   2 * time.Hour,
		RatesStoragePath:       vars["VAT_RATES_STORAGE_PATH"],
		RatesCacheStore:        vars["VAT_RATES_CACHE_STORE"],
		RatesCacheKey:          vars["VAT_RATES_CACHE_KEY"],
		RatesStaleTTL:          48 * time.Hour,
		GeolocationServiceName: vat.GeolocationServiceIP2Country,
		GeolocationBaseURL:     vars["VAT_GEOLOCATION_BASE_URL"],
		GeolocationTimeout:     5 * time.Second,
		Message:                vars["VAT_VALIDATION_MESSAGE"],
	}
	if got := ConfigFrom(ctx); !reflect.DeepEqual(got, want) {
		t.Fatalf("ConfigFrom() = %+v, want %+v", got, want)
	}

	r := mustRule(t)
	failure := validationFailure(t, r.Validate(ctx, validation.Field{Value: "invalid"}))
	if failure.Message != want.Message {
		t.Fatalf("app validation message = %q", failure.Message)
	}
}

func TestConfigRejectsInvalidSettings(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"VIES endpoint":       func(c *Config) { c.ViesEndpoint = "https://user:pass@example.test/vies" },
		"VIES timeout":        func(c *Config) { c.ViesTimeout = 0 },
		"VIES size":           func(c *Config) { c.ViesMaxResponseBytes = math.MaxInt64 },
		"rates URL":           func(c *Config) { c.RatesURL = "http://example.test/rates" },
		"rates timeout":       func(c *Config) { c.RatesTimeout = vat.MaxTimeout + time.Second },
		"rates size":          func(c *Config) { c.RatesMaxResponseBytes = -1 },
		"rates refresh":       func(c *Config) { c.RatesRefreshInterval = 0 },
		"rates key":           func(c *Config) { c.RatesCacheKey = " " },
		"rates TTL":           func(c *Config) { c.RatesStaleTTL = c.RatesRefreshInterval - time.Second },
		"geolocation name":    func(c *Config) { c.GeolocationServiceName = "unknown" },
		"geolocation URL":     func(c *Config) { c.GeolocationBaseURL = "https://example.test/geo#fragment" },
		"geolocation timeout": func(c *Config) { c.GeolocationTimeout = -time.Second },
		"message":             func(c *Config) { c.Message = " \t" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := DefaultConfig()
			change(&cfg)
			if err := cfg.Validate(); !errors.Is(err, vat.ErrInvalidConfig) {
				t.Fatalf("Validate() = %v", err)
			}
			_, err := laravel.New(appOptions(nil, New(change)))
			if !errors.Is(err, vat.ErrInvalidConfig) {
				t.Fatalf("app startup = %v", err)
			}
		})
	}
	cfg := DefaultConfig()
	cfg.RatesStaleTTL = time.Second
	cfg.RatesStoragePath = "local-rates.json"
	if err := cfg.Validate(); err != nil {
		t.Fatalf("file cache config: %v", err)
	}
	if err := (*Package)(nil).Register(nil); !errors.Is(err, vat.ErrInvalidConfig) {
		t.Fatalf("nil package: %v", err)
	}
}

func TestPackageRejectsInvalidEnvironment(t *testing.T) {
	for key, bad := range map[string]string{
		"VAT_VIES_TIMEOUT":             "typo",
		"VAT_VIES_MAX_RESPONSE_BYTES":  "0",
		"VAT_RATES_TIMEOUT":            "301",
		"VAT_RATES_MAX_RESPONSE_BYTES": "-1",
		"VAT_RATES_REFRESH_INTERVAL":   "9223372036854775807",
		"VAT_RATES_USE_CACHE":          "sometimes",
		"VAT_RATES_STALE_TTL":          "-1h",
		"VAT_GEOLOCATION_TIMEOUT":      "0s",
		"VAT_GEOLOCATION_SERVICE":      "unknown",
		"VAT_VIES_ENDPOINT":            "http://example.test/vies",
	} {
		t.Run(key, func(t *testing.T) {
			_, err := laravel.New(appOptions(map[string]string{key: bad}, New()))
			if !errors.Is(err, vat.ErrInvalidConfig) {
				t.Fatalf("app startup = %v", err)
			}
		})
	}
}

func TestConfigDiagnosticsOmitStringsAndOverrides(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ViesEndpoint = "https://example.test/hidden-marker"
	cfg.RatesURL = cfg.ViesEndpoint
	cfg.GeolocationBaseURL = cfg.ViesEndpoint
	cfg.GeolocationServiceName = "hidden-marker"
	cfg.RatesStoragePath = "/hidden-marker"
	cfg.RatesCacheKey = "hidden-marker"
	cfg.RatesCacheStore = "hidden-marker"
	cfg.Message = "hidden-marker"
	for _, output := range []string{fmt.Sprint(cfg), fmt.Sprintf("%#v", cfg), cfg.LogValue().String()} {
		if strings.Contains(output, "hidden-marker") || !strings.Contains(output, cfg.ViesTimeout.String()) {
			t.Fatalf("unexpected diagnostics: %q", output)
		}
	}
}

func TestCacheRatesStoreLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := cache.New(cache.NewMemoryStore(), "test:")
		store := mustStore(t, WithCache(c, ""), WithCacheKey("rates"), WithStaleTTL(time.Hour))
		ctx := t.Context()
		requireCacheMiss(t, ctx, store)
		want := snapshot(time.Now())
		if err := store.Save(ctx, want); err != nil {
			t.Fatal(err)
		}
		got, found, err := store.Load(ctx)
		if err != nil || !found || !reflect.DeepEqual(got, want) {
			t.Fatalf("Load() = (%+v, %t, %v)", got, found, err)
		}
		time.Sleep(time.Hour)
		requireCacheMiss(t, ctx, store)
	})
}

func TestCacheRatesStoreRejectsCorruptAndOversizedData(t *testing.T) {
	ctx := t.Context()
	backend := cache.NewMemoryStore()
	c := cache.New(backend, "")
	store := mustStore(t, WithCache(c, ""), WithMaxCacheBytes(512))
	valid := `{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[{"effective_from":"2020-01-01T00:00:00Z","rates":{"standard":21}}]}}`
	for name, payload := range map[string]string{
		"malformed":      "{",
		"wrong version":  strings.Replace(valid, `"version":1`, `"version":2`, 1),
		"timestamp":      strings.Replace(valid, "2026-01-01T00:00:00Z", "yesterday", 1),
		"effective date": strings.Replace(valid, "2020-01-01T00:00:00Z", "2020-02-31T00:00:00Z", 1),
		"bad rates":      strings.Replace(valid, "21", "101", 1),
		"negative rates": strings.Replace(valid, "21", "-1", 1),
		"null rates":     strings.Replace(valid, "21", "null", 1),
		"oversized":      strings.Replace(valid, "standard", strings.Repeat("x", 512), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := backend.Put(ctx, defaultRatesCacheKey, []byte(payload), time.Hour); err != nil {
				t.Fatal(err)
			}
			requireCacheMiss(t, ctx, store)
		})
	}
	client := fakeRates(func(context.Context) (map[string][]vat.Period, error) {
		return snapshot(time.Now()).Periods, nil
	})
	rates, err := vat.NewRates(vat.WithRatesStore(store), vat.WithRatesClient(client))
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.Put(ctx, defaultRatesCacheKey, []byte("{"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if rate, err := rates.GetRateForCountry(ctx, "NL"); err != nil || rate != 21 {
		t.Fatalf("corrupt cache recovery = (%v, %v)", rate, err)
	}
	if _, found, err := store.Load(ctx); err != nil || !found {
		t.Fatalf("recovered Load() = (_, %t, %v)", found, err)
	}
	tiny := mustStore(t, WithCache(c, ""), WithMaxCacheBytes(1))
	if err := tiny.Save(ctx, snapshot(time.Now())); !errors.Is(err, vat.ErrResponseTooLarge) {
		t.Fatalf("oversized Save() = %v", err)
	}
	invalid := snapshot(time.Now())
	invalid.Periods["NL"][0].Rates[vat.RateStandard] = math.NaN()
	if err := store.Save(ctx, invalid); err == nil {
		t.Fatal("Save accepted NaN")
	}
}

func TestCacheRatesStoreStaleWhileFeedUnavailable(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	store := mustStore(t, WithCache(cache.New(cache.NewMemoryStore(), ""), ""))
	if err := store.Save(t.Context(), snapshot(now)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	client := fakeRates(func(context.Context) (map[string][]vat.Period, error) {
		calls++
		return nil, vat.ErrRatesClient
	})
	rates, err := vat.NewRates(vat.WithClock(func() time.Time { return now }),
		vat.WithRefreshInterval(time.Hour), vat.WithRatesStore(store), vat.WithRatesClient(client))
	if err != nil {
		t.Fatal(err)
	}
	if rate, err := rates.GetRateForCountry(t.Context(), "NL"); rate != 21 || err != nil || calls != 0 {
		t.Fatalf("fresh rate = %v, error = %v, fetches = %d", rate, err, calls)
	}
	now = now.Add(2 * time.Hour)
	if rate, err := rates.GetRateForCountry(t.Context(), "NL"); rate != 21 || err != nil || calls != 1 {
		t.Fatalf("stale rate = %v, error = %v, fetches = %d", rate, err, calls)
	}
}

func TestCacheRatesStoreNamedAndMissingScope(t *testing.T) {
	ctx := bootApp(t, nil, registerFunc(func(app *laravel.Registrar) error {
		app.CacheStore("vat-cache", cache.NewMemoryStore())
		return nil
	}))
	s := mustStore(t, WithCacheStoreName("vat-cache"))
	requireCacheMiss(t, ctx, s)
	if err := s.Save(ctx, snapshot(time.Now())); err != nil {
		t.Fatal(err)
	}
	if found, err := cache.Use("vat-cache").Has(ctx, defaultRatesCacheKey); err != nil || !found {
		t.Fatalf("named store entry = (%t, %v)", found, err)
	}
	requireCacheMiss(t, ctx, mustStore(t))
	for _, store := range []*CacheRatesStore{mustStore(t), s} {
		if _, found, err := store.Load(t.Context()); !errors.Is(err, vat.ErrInvalidConfig) || found {
			t.Fatalf("unscoped Load() = (_, %t, %v)", found, err)
		}
		if err := store.Save(t.Context(), snapshot(time.Now())); !errors.Is(err, vat.ErrInvalidConfig) {
			t.Fatalf("unscoped Save() = %v", err)
		}
	}
}

func TestPackageWithLocalServices(t *testing.T) {
	var viesCalls, rateCalls, geoCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /vies", func(w http.ResponseWriter, r *http.Request) {
		viesCalls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || !strings.Contains(string(body), "000000000B00") {
			t.Errorf("VIES request: %q, %v", body, err)
		}
		io.WriteString(w, `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><checkVatResponse xmlns="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><countryCode>NL</countryCode><vatNumber>000000000B00</vatNumber><requestDate>2026-01-01</requestDate><valid>true</valid></checkVatResponse></Body></Envelope>`)
	})
	mux.HandleFunc("GET /rates", func(w http.ResponseWriter, r *http.Request) {
		rateCalls.Add(1)
		io.WriteString(w, `{"items":{"NL":[{"effective_from":"2020-01-01","rates":{"standard":21,"reduced":9}},{"effective_from":"2000-01-01","rates":{"standard":19}}]}}`)
	})
	mux.HandleFunc("GET /geo/192.0.2.1", func(w http.ResponseWriter, r *http.Request) {
		geoCalls.Add(1)
		io.WriteString(w, "1;NL;NLD;Netherlands")
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ctx := bootApp(t, nil, New(func(cfg *Config) {
		cfg.ViesEndpoint, cfg.AllowInsecureViesHTTP = server.URL+"/vies", true
		cfg.RatesURL, cfg.AllowInsecureRatesHTTP = server.URL+"/rates", true
		cfg.GeolocationBaseURL, cfg.AllowInsecureGeolocationHTTP = server.URL+"/geo", true
		cfg.RatesCacheKey = "app:vat:rates"
		cfg.Clock = func() time.Time { return now }
	}))
	const number = "NL000000000B00"
	if !ValidatorFrom(ctx).ValidateVATNumberFormat(number) {
		t.Fatal("format validator unavailable")
	}
	if valid, err := ValidateVATNumber(ctx, number); !valid || err != nil {
		t.Fatalf("ValidateVATNumber() = (%t, %v)", valid, err)
	}
	if err := mustRule(t, VerifyExistence()).Validate(ctx, validation.Field{Value: number}); err != nil {
		t.Fatalf("app VIES rule: %v", err)
	}
	if rate, err := GetRateForCountry(ctx, "NL", vat.RateReduced); rate != 9 || err != nil {
		t.Fatalf("GetRateForCountry() = (%v, %v)", rate, err)
	}
	past := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC)
	if rate, err := GetRateForCountryOnDate(ctx, "NL", past); rate != 19 || err != nil {
		t.Fatalf("GetRateForCountryOnDate() = (%v, %v)", rate, err)
	}
	key := ConfigFrom(ctx).RatesCacheKey
	shared := mustStore(t, WithCacheKey(key))
	cached, found, err := shared.Load(ctx)
	if err != nil || !found || !cached.UpdatedAt.Equal(now) || len(cached.Periods["NL"]) != 2 {
		t.Fatalf("app cache Load() = (%+v, %t, %v)", cached, found, err)
	}
	if country, err := LocateIPAddress(ctx, "192.0.2.1"); country != "NL" || err != nil {
		t.Fatalf("LocateIPAddress() = (%q, %v)", country, err)
	}
	if !CountriesFrom(ctx).HasCountryCode("NL") || RatesFrom(ctx) == nil || GeolocatorFrom(ctx) == nil {
		t.Fatal("app accessors returned invalid services")
	}
	if viesCalls.Load() != 2 || rateCalls.Load() != 1 || geoCalls.Load() != 1 {
		t.Fatalf("request counts = VIES %d, rates %d, geo %d", viesCalls.Load(), rateCalls.Load(), geoCalls.Load())
	}
}

func TestRuleFormatAndFilters(t *testing.T) {
	type taxID string
	form := struct{ VAT taxID }{"NL000000000B00"}
	r := mustRule(t, Countries("nl", "DE"), Countries("NL", "BE"), Message("Check the :attribute."))
	if failures, err := validation.Validate(t.Context(), &form, rule.Field(&form.VAT, r)); err != nil || len(failures) != 0 {
		t.Fatalf("Validate() = (%v, %v)", failures, err)
	}
	form.VAT = "DE000000000"
	failures, err := validation.Validate(t.Context(), &form, rule.Field(&form.VAT, r))
	if err != nil || len(failures) != 1 || len(failures[0].Messages) != 1 ||
		!strings.HasPrefix(failures[0].Messages[0], "Check the ") {
		t.Fatalf("filtered Validate() = (%v, %v)", failures, err)
	}
	for _, value := range []any{nil, 42, "NL000000000B00\n", "EU000000000"} {
		validationFailure(t, r.Validate(t.Context(), validation.Field{Value: value}))
	}
	for _, option := range []RuleOption{nil, Countries(), Countries("GR"), Countries("ZZ"), Message(" \t"), WithViesClient(nil)} {
		if _, err := NewRule(option); err == nil {
			t.Errorf("NewRule(%T) accepted an invalid option", option)
		}
	}
	disjoint := mustRule(t, Countries("BE"), Countries("NL"))
	validationFailure(t, disjoint.Validate(t.Context(), validation.Field{Value: "BE0000000000"}))

	eu := mustRule(t, EUMemberOnly())
	for _, value := range []string{"EL000000000", "XI000000000", "NL000000000B00", "BE1000000000"} {
		if err := eu.Validate(t.Context(), validation.Field{Value: value}); err != nil {
			t.Errorf("EU rule rejected %s: %v", value, err)
		}
	}
	oss := validation.Field{Value: "EU000000000"}
	validationFailure(t, eu.Validate(t.Context(), oss))
	if err := mustRule(t, Countries("eu")).Validate(t.Context(), oss); err != nil {
		t.Fatalf("OSS rule: %v", err)
	}
}

func TestRuleExistence(t *testing.T) {
	field := validation.Field{Value: "de000000000"}
	for _, tc := range []struct {
		name      string
		valid     bool
		clientErr error
		want      error
	}{
		{name: "verified", valid: true},
		{name: "unregistered"},
		{name: "outage", valid: true, clientErr: fmt.Errorf("private detail: %w", vat.ErrViesServiceUnavailable), want: vat.ErrViesServiceUnavailable},
		{name: "other error", clientErr: errors.New("private detail"), want: vat.ErrVies},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeVies(func(_ context.Context, country, number string) (bool, error) {
				if country != "DE" || number != "000000000" {
					t.Fatalf("unexpected VIES arguments: %q, %q", country, number)
				}
				return tc.valid, tc.clientErr
			})
			r := mustRule(t, WithViesClient(client))
			got := r.Validate(t.Context(), field)
			if tc.valid && tc.clientErr == nil {
				if got != nil {
					t.Fatal(got)
				}
			} else {
				validationFailure(t, got)
			}
			propagating := mustRule(t, WithViesClient(client), PropagateViesErrors())
			got = propagating.Validate(t.Context(), field)
			if tc.want != nil {
				if !errors.Is(got, tc.want) || strings.Contains(got.Error(), "private detail") {
					t.Fatalf("propagated VIES error = %v", got)
				}
			} else if !tc.valid {
				validationFailure(t, got)
			} else if got != nil {
				t.Fatal(got)
			}
		})
	}

	r := mustRule(t, VerifyExistence())
	validationFailure(t, r.Validate(t.Context(), field))
	validationFailure(t, r.Validate(bootApp(t, nil), field))
	if err := mustRule(t, VerifyExistence(), PropagateViesErrors()).Validate(t.Context(), field); !errors.Is(err, vat.ErrVies) {
		t.Fatalf("unscoped verification error = %v", err)
	}
}

func appOptions(env map[string]string, packages ...laravel.Package) laravel.Options {
	vars := map[string]string{
		"APP_KEY":          "base64:AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=",
		"APP_URL":          "https://example.test",
		"SESSION_DRIVER":   "memory",
		"CACHE_STORE":      "memory",
		"QUEUE_CONNECTION": "sync",
	}
	for key, value := range env {
		vars[key] = value
	}
	return laravel.Options{
		Env: config.NewEnv(vars), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Packages: packages,
	}
}

func bootApp(t *testing.T, env map[string]string, packages ...laravel.Package) context.Context {
	t.Helper()
	app, err := laravel.New(appOptions(env, packages...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	return app.Context(t.Context())
}

func snapshot(at time.Time) vat.RatesSnapshot {
	return vat.RatesSnapshot{
		UpdatedAt: at.UTC(),
		Periods: map[string][]vat.Period{
			"NL": {{EffectiveFrom: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), Rates: map[string]float64{vat.RateStandard: 21}}},
		},
	}
}

func mustStore(t *testing.T, options ...CacheRatesStoreOption) *CacheRatesStore {
	t.Helper()
	store, err := NewCacheRatesStore(options...)
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func requireCacheMiss(t *testing.T, ctx context.Context, store *CacheRatesStore) {
	t.Helper()
	if snapshot, found, err := store.Load(ctx); err != nil || found || snapshot.Periods != nil || !snapshot.UpdatedAt.IsZero() {
		t.Fatalf("cache miss = (%+v, %t, %v)", snapshot, found, err)
	}
}

func mustRule(t *testing.T, options ...RuleOption) Rule {
	t.Helper()
	r, err := NewRule(options...)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func validationFailure(t *testing.T, err error) *validation.Failure {
	t.Helper()
	var fail *validation.Failure
	if !errors.As(err, &fail) || fail.Rule != "vat" {
		t.Fatalf("expected VAT validation failure, got %v", err)
	}
	return fail
}

type registerFunc func(*laravel.Registrar) error

func TestCacheStorePreDecodeLimitPrefixAndFutureRejection(t *testing.T) {
	// Pre-decode byte limit: oversized invalid JSON is rejected as a miss without error.
	mem := cache.NewMemoryStore()
	store := mustStore(t, WithCacheStore(mem, "pfx_"), WithCacheKey("vat:rates"), WithMaxCacheBytes(32))
	if err := mem.Put(t.Context(), "pfx_vat:rates", []byte(strings.Repeat("{", 64)), time.Hour); err != nil {
		t.Fatal(err)
	}
	requireCacheMiss(t, t.Context(), store)

	// Prefix scoping inside a booted Laravel app with custom CACHE_PREFIX.
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var fetches int
	ctx := bootApp(t, map[string]string{"CACHE_PREFIX": "scoped_vat_"}, New(func(cfg *Config) {
		cfg.Clock = func() time.Time { return now }
		cfg.RatesClient = fakeRates(func(context.Context) (map[string][]vat.Period, error) {
			fetches++
			return snapshot(now).Periods, nil
		})
	}))
	if rate, err := GetRateForCountry(ctx, "NL"); err != nil || rate != 21 || fetches != 1 {
		t.Fatalf("scoped GetRateForCountry = (%v, %v, fetches=%d)", rate, err, fetches)
	}
	// Verify the raw key is stored under the configured CACHE_PREFIX, not unprefixed.
	rawStore := cache.From(ctx).Store()
	if unprefixed, err := rawStore.Get(ctx, "vat:rates"); err != nil || unprefixed != nil {
		t.Fatalf("expected unprefixed key to be empty, got %q, %v", unprefixed, err)
	}
	if prefixed, err := rawStore.Get(ctx, "scoped_vat_vat:rates"); err != nil || len(prefixed) == 0 {
		t.Fatalf("expected prefixed key to be populated, got len=%d, %v", len(prefixed), err)
	}

	// Two prefixed caches sharing one backing store stay isolated.
	sharedMem := cache.NewMemoryStore()
	storeA := mustStore(t, WithCache(cache.New(sharedMem, "appA_"), "appA_"), WithCacheKey("vat:rates"))
	storeB := mustStore(t, WithCache(cache.New(sharedMem, "appB_"), "appB_"), WithCacheKey("vat:rates"))
	if err := storeA.Save(t.Context(), snapshot(now)); err != nil {
		t.Fatal(err)
	}
	requireCacheMiss(t, t.Context(), storeB)
	if _, found, err := storeA.Load(t.Context()); err != nil || !found {
		t.Fatalf("storeA Load = (%t, %v)", found, err)
	}

	// CacheRatesStore preserves DateOnly vs explicit UTC-midnight timestamps across round trips.
	dateOnlyStore := mustStore(t, WithCacheStore(cache.NewMemoryStore(), "tz_"), WithCacheKey("vat:rates"))
	orig := vat.RatesSnapshot{
		UpdatedAt: now,
		Periods: map[string][]vat.Period{
			"NL": {
				{EffectiveFrom: time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC), DateOnly: true, Rates: map[string]float64{"standard": 21}},
				{EffectiveFrom: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), DateOnly: false, Rates: map[string]float64{"standard": 22}},
			},
		},
	}
	if err := dateOnlyStore.Save(t.Context(), orig); err != nil {
		t.Fatal(err)
	}
	roundTripped, found, err := dateOnlyStore.Load(t.Context())
	if err != nil || !found || len(roundTripped.Periods["NL"]) != 2 ||
		!roundTripped.Periods["NL"][0].DateOnly || roundTripped.Periods["NL"][1].DateOnly {
		t.Fatalf("DateOnly roundtrip mismatch: %+v, found=%t, err=%v", roundTripped, found, err)
	}

	// Future-dated cached snapshot (years ahead) must NOT suppress refresh.
	futureStore := mustStore(t, WithCacheStore(cache.NewMemoryStore(), "fut_"), WithCacheKey("vat:rates"))
	if err := futureStore.Save(t.Context(), snapshot(now.Add(365*24*time.Hour))); err != nil {
		t.Fatal(err)
	}
	var refreshed int
	rates, err := vat.NewRates(
		vat.WithRatesStore(futureStore),
		vat.WithRefreshInterval(12*time.Hour),
		vat.WithClock(func() time.Time { return now }),
		vat.WithRatesClient(fakeRates(func(context.Context) (map[string][]vat.Period, error) {
			refreshed++
			return snapshot(now).Periods, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	if rate, err := rates.GetRateForCountry(t.Context(), "NL"); err != nil || rate != 21 || refreshed != 1 {
		t.Fatalf("future-dated cache snapshot = (%v, %v, refreshed=%d), want (21, nil, 1)", rate, err, refreshed)
	}
}

func TestRuleRejectsUnqualifiedAndStaleViesSOAP(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name, body string
	}{
		{"empty namespace", `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><checkVatResponse xmlns=""><countryCode>NL</countryCode><vatNumber>000000000B00</vatNumber><requestDate>2026-01-01</requestDate><valid>true</valid></checkVatResponse></Body></Envelope>`},
		{"stale requestDate", `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><checkVatResponse xmlns="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><countryCode>NL</countryCode><vatNumber>000000000B00</vatNumber><requestDate>2025-12-01</requestDate><valid>true</valid></checkVatResponse></Body></Envelope>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client, err := vat.NewViesClient(
				vat.WithViesEndpoint(srv.URL),
				vat.AllowInsecureViesHTTP(),
				vat.WithViesClock(func() time.Time { return now }),
			)
			if err != nil {
				t.Fatal(err)
			}
			r := mustRule(t, WithViesClient(client))
			validationFailure(t, r.Validate(t.Context(), validation.Field{Value: "NL000000000B00"}))
		})
	}
}

func (f registerFunc) Register(app *laravel.Registrar) error { return f(app) }

type fakeRates func(context.Context) (map[string][]vat.Period, error)

func (f fakeRates) Fetch(ctx context.Context) (map[string][]vat.Period, error) { return f(ctx) }

type fakeVies func(context.Context, string, string) (bool, error)

func (f fakeVies) CheckVAT(ctx context.Context, country, number string) (bool, error) {
	return f(ctx, country, number)
}
