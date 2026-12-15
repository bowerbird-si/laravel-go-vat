package vat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const syntheticRatesFeed = `{"items":{"NL":[{"effective_from":"2019-01-01","rates":{"standard":21,"reduced":9}},{"effective_from":"2010-01-01T00:00:00+01:00","rates":{"standard":19}}]}}`

func TestParseRatesResponse(t *testing.T) {
	periods, err := ParseRatesResponse([]byte(syntheticRatesFeed))
	if err != nil {
		t.Fatal(err)
	}
	if got := periods["NL"]; len(got) != 2 || !got[0].EffectiveFrom.Equal(time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)) || got[0].Rates[RateReduced] != 9 {
		t.Errorf("NL rates = %+v", got)
	}
	for _, input := range []string{
		"", `[]`, `{}`, `{"Items":{}}`, `{"items":null}`, `{"items":[]}`,
		`{"items":{"NL":null}}`, `{"items":{"NL":{}}}`, `{"items":{"NL":[null]}}`,
		`{"items":{"NL":[{}]}}`, `{"items":{"NL":[{"effective_from":"2019-01-01"}]}}`,
		`{"items":{"NL":[{"effective_from":"2019-02-29","rates":{}}]}}`, `{"items":{"NL":[{"effective_from":"2019-01-01T00:00:00+24:00","rates":{}}]}}`,
		`{"items":{"NL":[{"effective_from":"2019-01-01","rates":{"standard":-1,"standard":21}}]}}`, syntheticRatesFeed + "{}",
	} {
		if _, err := ParseRatesResponse([]byte(input)); !errors.Is(err, ErrRatesClient) {
			t.Errorf("parse %q: %v", input, err)
		}
	}
	for _, rate := range []string{`null`, `[]`, `"21"`, `-1`, `101`, `1e999`, `NaN`, `Infinity`} {
		input := fmt.Sprintf(`{"items":{"NL":[{"effective_from":"2019-01-01","rates":{"standard":%s}}]}}`, rate)
		if _, err := ParseRatesResponse([]byte(input)); !errors.Is(err, ErrRatesClient) {
			t.Errorf("invalid rate %q: %v", rate, err)
		}
	}
	oversized := strings.Repeat(" ", int(DefaultRatesMaxResponseBytes)+1)
	if _, err := ParseRatesResponse([]byte(oversized)); !errors.Is(err, ErrResponseTooLarge) {
		t.Errorf("oversized feed: %v", err)
	}
}

func TestIbericodeRatesClient(t *testing.T) {
	var downgrade, forbiddenHop atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rates":
			if r.Method != http.MethodGet {
				t.Errorf("unexpected method %s", r.Method)
			}
			fmt.Fprint(w, syntheticRatesFeed)
		case "/hop-a":
			http.Redirect(w, r, "/hop-b", http.StatusFound)
		case "/hop-b":
			http.Redirect(w, r, "/hop-c", http.StatusFound)
		case "/hop-c":
			http.Redirect(w, r, "/rates", http.StatusFound)
		case "/hop-start":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/loop":
			if r.URL.RawQuery == "end" {
				forbiddenHop.Store(true)
			}
			http.Redirect(w, r, "/hop-next", http.StatusFound)
		case "/hop-next":
			http.Redirect(w, r, "/hop-last", http.StatusFound)
		case "/hop-last":
			http.Redirect(w, r, "/loop?end", http.StatusFound)
		case "/downgrade":
			downgrade.Store(true)
		default:
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer server.Close()

	makeClient := func(path string, options ...RatesClientOption) *IbericodeRatesClient {
		t.Helper()
		options = append([]RatesClientOption{WithRatesURL(server.URL + path), AllowInsecureRatesHTTP()}, options...)
		client, err := NewIbericodeRatesClient(options...)
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	if _, err := NewIbericodeRatesClient(WithRatesURL(server.URL)); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("insecure URL error = %v", err)
	}
	if got, err := makeClient("/hop-a").Fetch(t.Context()); err != nil || len(got["NL"]) != 2 {
		t.Errorf("fetch with three redirects = %v, %v", got, err)
	}
	if _, err := makeClient("/hop-start").Fetch(t.Context()); !errors.Is(err, ErrRatesClient) || forbiddenHop.Load() {
		t.Errorf("fetch with four redirects = %v, reached final hop = %t", err, forbiddenHop.Load())
	}
	if _, err := makeClient("/rates", WithRatesMaxResponseBytes(8)).Fetch(t.Context()); !errors.Is(err, ErrResponseTooLarge) || !errors.Is(err, ErrRatesClient) {
		t.Errorf("small response limit: %v", err)
	}
	var failure *RatesClientError
	if _, err := makeClient("/unavailable").Fetch(t.Context()); !errors.As(err, &failure) || failure.StatusCode != 502 {
		t.Errorf("HTTP failure: %v", err)
	}
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/downgrade", http.StatusFound)
	}))
	defer tls.Close()
	if _, err := makeClient("", WithRatesURL(tls.URL), WithRatesHTTPClient(tls.Client())).Fetch(t.Context()); !errors.Is(err, ErrRatesClient) || downgrade.Load() {
		t.Errorf("downgrade result: %v, reached HTTP destination = %t", err, downgrade.Load())
	}

	var crossOriginHit atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		crossOriginHit.Store(true)
		fmt.Fprint(w, syntheticRatesFeed)
	}))
	defer other.Close()
	redirecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/rates", http.StatusFound)
	}))
	defer redirecting.Close()
	if _, err := makeClient("", WithRatesURL(redirecting.URL)).Fetch(t.Context()); !errors.Is(err, ErrRatesClient) || crossOriginHit.Load() {
		t.Errorf("cross-origin redirect = %v, hit other origin = %t", err, crossOriginHit.Load())
	}

	originURL, err := url.Parse("https://example.test/rates")
	if err != nil {
		t.Fatal(err)
	}
	checkRedirect := sameOriginRedirect(originURL)
	nonASCIIReq, err := http.NewRequest(http.MethodGet, "https://\u017fample.test/rates", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkRedirect(nonASCIIReq, []*http.Request{nonASCIIReq}); err == nil {
		t.Error("expected non-ASCII redirect host to be rejected")
	}
}

func TestFileRatesStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rates.json")
	store, err := NewFileRatesStore(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, contents := range []string{"", `a:0:{}`, "null", `{"NL":[{"effective_from":"invalid","rates":{}}]}`,
		strings.Repeat(" ", int(DefaultRatesMaxResponseBytes)+1)} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, found, err := store.Load(t.Context()); err != nil || found {
			t.Errorf("invalid snapshot: found %t, %v", found, err)
		}
	}
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	periods, err := ParseRatesResponse([]byte(syntheticRatesFeed))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := RatesSnapshot{UpdatedAt: when, Periods: periods}
	if err := store.Save(t.Context(), snapshot); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.Mode().Perm() != 0o600 {
		t.Errorf("cache permissions = %o", file.Mode().Perm())
	}
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cached map[string][]jsonPeriod
	if err := json.Unmarshal(contents, &cached); err != nil {
		t.Fatal(err)
	}
	if len(cached["NL"]) != 2 || cached["NL"][0].EffectiveFrom != "2019-01-01" || cached["NL"][1].EffectiveFrom != "2010-01-01T00:00:00+01:00" {
		t.Errorf("unexpected cache schema: %s", contents)
	}
	got, found, err := store.Load(t.Context())
	if err != nil || !found || !got.UpdatedAt.Equal(when) || got.Periods["NL"][0].Rates[RateStandard] != 21 {
		t.Fatalf("reload = %+v, %t, %v", got, found, err)
	}
	symlink := filepath.Join(dir, "symlink.json")
	if err := os.Symlink(path, symlink); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	linkedStore, err := NewFileRatesStore(symlink)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, err := linkedStore.Load(t.Context()); found || !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("symlink load: found %t, %v", found, err)
	}
	if err := linkedStore.Save(t.Context(), RatesSnapshot{}); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("symlink save: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(contents) {
		t.Errorf("cache target changed after symlink rejection: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Errorf("test directory contains leftover files: %v, %v", entries, err)
	}
}

type fetchRatesFunc func(context.Context) (map[string][]Period, error)

func (f fetchRatesFunc) Fetch(ctx context.Context) (map[string][]Period, error) { return f(ctx) }

type testRatesStore struct {
	snapshot RatesSnapshot
	saves    int
	saveErr  error
}

func (s *testRatesStore) Load(context.Context) (RatesSnapshot, bool, error) {
	return s.snapshot, s.snapshot.Periods != nil, nil
}

func (s *testRatesStore) Save(_ context.Context, snapshot RatesSnapshot) error {
	s.saves++
	s.snapshot = snapshot
	return s.saveErr
}

func TestRatesCaching(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	periods, err := ParseRatesResponse([]byte(syntheticRatesFeed))
	if err != nil {
		t.Fatal(err)
	}
	offline := errors.New("feed unavailable")
	for _, tc := range []struct {
		name               string
		age, interval      time.Duration
		cached, fetchFails bool
		want               float64
		calls, saves       int
		wantErr            error
	}{
		{"fresh", time.Hour, 12 * time.Hour, true, true, 21, 0, 0, nil},
		{"at expiry", 12 * time.Hour, 12 * time.Hour, true, false, 25, 1, 1, nil},
		{"stale after error", 24 * time.Hour, 12 * time.Hour, true, true, 21, 1, 0, nil},
		{"zero interval", -time.Hour, 0, true, false, 25, 1, 1, nil},
		{"negative interval", -time.Hour, -time.Hour, true, false, 25, 1, 1, nil},
		{"missing", 0, 12 * time.Hour, false, false, 25, 1, 1, nil},
		{"unavailable without cache", 0, 12 * time.Hour, false, true, 0, 1, 0, offline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			store := &testRatesStore{saveErr: errors.New("cache write failed")}
			if tc.cached {
				store.snapshot = RatesSnapshot{Periods: periods, UpdatedAt: now.Add(-tc.age)}
			}
			rates, err := NewRates(WithClock(func() time.Time { return now }), WithRefreshInterval(tc.interval),
				WithRatesStore(store), WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
					calls++
					if tc.fetchFails {
						return nil, offline
					}
					noonPeriod := Period{EffectiveFrom: now, Rates: map[string]float64{RateStandard: 30}}
					activePeriod := Period{EffectiveFrom: now.Add(-24 * time.Hour), Rates: map[string]float64{RateStandard: 25}}
					duplicate := Period{EffectiveFrom: activePeriod.EffectiveFrom, Rates: map[string]float64{RateStandard: 27}}
					return map[string][]Period{"NL": {activePeriod, noonPeriod, duplicate}}, nil
				})))
			if err != nil {
				t.Fatal(err)
			}
			got, err := rates.GetRateForCountry(t.Context(), "NL")
			if !errors.Is(err, tc.wantErr) || got != tc.want || calls != tc.calls || store.saves != tc.saves {
				t.Fatalf("rate = %g, %v, fetches %d, saves %d", got, err, calls, store.saves)
			}
			if tc.wantErr == nil {
				if got, err := rates.GetRateForCountry(t.Context(), "NL"); err != nil || got != tc.want || calls != tc.calls {
					t.Errorf("in-memory hit = %g, %v, fetches %d", got, err, calls)
				}
				if tc.saves == 1 {
					store.snapshot.Periods["NL"][0].Rates[RateStandard] = 0
					if got, err := rates.GetRateForCountryOnDate(t.Context(), "NL", now); err != nil || got != 30 {
						t.Errorf("stored snapshot mutated in-memory rates: %g, %v", got, err)
					}
				}
			}
		})
	}
}

func TestRatesConcurrentLookup(t *testing.T) {
	var calls atomic.Int32
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	rates, err := NewRates(WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
		calls.Add(1)
		return ParseRatesResponse([]byte(syntheticRatesFeed))
	})))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 24 {
		wg.Go(func() {
			if got, err := rates.GetRateForCountryOnDate(t.Context(), "NL", now, RateReduced); err != nil || got != 9 {
				t.Errorf("concurrent rate lookup = %g, %v", got, err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Errorf("%d rate fetches, want 1", calls.Load())
	}
	if _, err := rates.GetRateForCountryOnDate(t.Context(), "NL", now, RateParking); !errors.Is(err, ErrInvalidRateLevel) {
		t.Errorf("missing rate level: %v", err)
	}
	if _, err := rates.GetRateForCountryOnDate(t.Context(), "NL", time.Time{}); !errors.Is(err, ErrNoRateForDate) {
		t.Errorf("missing date: %v", err)
	}
	if _, err := rates.GetRateForCountryOnDate(t.Context(), "BE", now); !errors.Is(err, ErrInvalidCountryCode) {
		t.Errorf("missing country: %v", err)
	}
}

func TestRatesInMemoryRefreshAfterInterval(t *testing.T) {
	currentTime := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var calls int
	var failNext bool
	rateValue := 21.0
	rates, err := NewRates(
		WithRefreshInterval(time.Hour),
		WithClock(func() time.Time { return currentTime }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
			calls++
			if failNext {
				return nil, &RatesClientError{Message: "upstream outage"}
			}
			return map[string][]Period{
				"NL": {{EffectiveFrom: time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC), Rates: map[string]float64{"standard": rateValue}}},
			}, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}

	got, err := rates.GetRateForCountry(t.Context(), "NL")
	if err != nil || got != 21.0 || calls != 1 {
		t.Fatalf("initial = (%v, %v, calls=%d), want (21, nil, 1)", got, err, calls)
	}

	// Still within refresh interval: no new fetch.
	currentTime = currentTime.Add(30 * time.Minute)
	got, err = rates.GetRateForCountry(t.Context(), "NL")
	if err != nil || got != 21.0 || calls != 1 {
		t.Fatalf("within interval = (%v, %v, calls=%d), want (21, nil, 1)", got, err, calls)
	}

	// After refresh interval, upstream fails: serves stale in-memory rates.
	currentTime = currentTime.Add(time.Hour)
	failNext = true
	got, err = rates.GetRateForCountry(t.Context(), "NL")
	if err != nil || got != 21.0 || calls != 2 {
		t.Fatalf("stale fallback = (%v, %v, calls=%d), want (21, nil, 2)", got, err, calls)
	}

	// Next interval succeeds and updates the cached rate.
	currentTime = currentTime.Add(2 * time.Hour)
	failNext = false
	rateValue = 22.0
	got, err = rates.GetRateForCountry(t.Context(), "NL")
	if err != nil || got != 22.0 || calls != 3 {
		t.Fatalf("refreshed = (%v, %v, calls=%d), want (22, nil, 3)", got, err, calls)
	}
}

func TestRatesDefaultsTimezonesAndFutureCacheRejection(t *testing.T) {
	defaultRates, err := NewRates()
	if err != nil {
		t.Fatal(err)
	}
	if DefaultRatesRefreshInterval != 12*time.Hour || defaultRates.interval != 12*time.Hour {
		t.Fatalf("default refresh interval = %v / %v, want 12h", DefaultRatesRefreshInterval, defaultRates.interval)
	}

	// Non-UTC timezone boundaries for date-only feed entries across initial load and cache reload.
	cet := time.FixedZone("CET", 1*3600)
	est := time.FixedZone("EST", -5*3600)
	cachePath := filepath.Join(t.TempDir(), "rates-tz.json")
	parsedFeed, err := ParseRatesResponse([]byte(`{"items":{"NL":[{"effective_from":"2000-01-01","rates":{"standard":19,"reduced":6}},{"effective_from":"2019-01-01","rates":{"standard":21,"reduced":9}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	clockNow := time.Date(2019, 1, 1, 0, 30, 0, 0, cet)
	rates1, err := NewRates(
		WithStoragePath(cachePath),
		WithClock(func() time.Time { return clockNow }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) { return parsedFeed, nil })),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rates1.GetRateForCountry(t.Context(), "NL"); err != nil || got != 21 {
		t.Fatalf("CET GetRateForCountry on 2019-01-01 = (%v, %v), want 21", got, err)
	}
	if got, err := rates1.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2019, 1, 1, 0, 0, 0, 0, cet)); err != nil || got != 21 {
		t.Fatalf("CET GetRateForCountryOnDate on 2019-01-01 = (%v, %v), want 21", got, err)
	}
	if got, err := rates1.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2018, 12, 31, 23, 0, 0, 0, est)); err != nil || got != 19 {
		t.Fatalf("EST GetRateForCountryOnDate on 2018-12-31 = (%v, %v), want 19", got, err)
	}

	// Reload from persisted JSON cache and verify identical CET/EST boundary behavior.
	var reloadFetches int
	rates2, err := NewRates(
		WithStoragePath(cachePath),
		WithClock(func() time.Time { return clockNow.Add(time.Minute) }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
			reloadFetches++
			return parsedFeed, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rates2.GetRateForCountry(t.Context(), "NL"); err != nil || got != 21 || reloadFetches != 0 {
		t.Fatalf("reloaded CET GetRateForCountry = (%v, %v, fetches=%d), want (21, nil, 0)", got, err, reloadFetches)
	}
	if got, err := rates2.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2018, 12, 31, 23, 0, 0, 0, est)); err != nil || got != 19 {
		t.Fatalf("reloaded EST GetRateForCountryOnDate = (%v, %v), want 19", got, err)
	}

	// Future-dated cache file mtime (years ahead) must NOT suppress refresh.
	futureTime := clockNow.Add(365 * 24 * time.Hour)
	if err := os.Chtimes(cachePath, futureTime, futureTime); err != nil {
		t.Fatal(err)
	}
	var refreshed int
	rates3, err := NewRates(
		WithStoragePath(cachePath),
		WithClock(func() time.Time { return clockNow }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
			refreshed++
			return parsedFeed, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := rates3.GetRateForCountry(t.Context(), "NL"); err != nil || got != 21 || refreshed != 1 {
		t.Fatalf("future-dated file cache = (%v, %v, refreshed=%d), want (21, nil, 1)", got, err, refreshed)
	}

	// Explicit RFC3339 UTC-midnight timestamps must compare exact instants in CET and EST,
	// both before and after JSON file cache reload.
	tsPath := filepath.Join(t.TempDir(), "rates-explicit-ts.json")
	tsFeed, err := ParseRatesResponse([]byte(`{"items":{"NL":[{"effective_from":"2000-01-01T00:00:00Z","rates":{"standard":19}},{"effective_from":"2019-01-01T00:00:00Z","rates":{"standard":21}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	tsClock := time.Date(2019, 1, 1, 0, 30, 0, 0, cet) // 2018-12-31T23:30:00Z -> still before 2019-01-01T00:00:00Z
	tsRates1, err := NewRates(
		WithStoragePath(tsPath),
		WithClock(func() time.Time { return tsClock }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) { return tsFeed, nil })),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tsRates1.GetRateForCountry(t.Context(), "NL"); err != nil || got != 19 {
		t.Fatalf("explicit UTC-midnight CET GetRateForCountry = (%v, %v), want 19", got, err)
	}
	if got, err := tsRates1.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2019, 1, 1, 0, 30, 0, 0, cet)); err != nil || got != 19 {
		t.Fatalf("explicit UTC-midnight CET GetRateForCountryOnDate = (%v, %v), want 19", got, err)
	}
	if got, err := tsRates1.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2018, 12, 31, 23, 30, 0, 0, est)); err != nil || got != 21 {
		t.Fatalf("explicit UTC-midnight EST GetRateForCountryOnDate = (%v, %v), want 21", got, err)
	}
	var tsReloadFetches int
	tsRates2, err := NewRates(
		WithStoragePath(tsPath),
		WithClock(func() time.Time { return tsClock }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
			tsReloadFetches++
			return tsFeed, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tsRates2.GetRateForCountry(t.Context(), "NL"); err != nil || got != 19 || tsReloadFetches != 0 {
		t.Fatalf("reloaded explicit UTC-midnight CET = (%v, %v, fetches=%d), want (19, nil, 0)", got, err, tsReloadFetches)
	}
	if got, err := tsRates2.GetRateForCountryOnDate(t.Context(), "NL", time.Date(2018, 12, 31, 23, 30, 0, 0, est)); err != nil || got != 21 {
		t.Fatalf("reloaded explicit UTC-midnight EST = (%v, %v), want 21", got, err)
	}

	// Backward clock jump (> 5m) with interval <= 0 must invalidate in-memory freshness.
	jumpNow := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var jumpCalls int
	jumpRates, err := NewRates(
		WithRefreshInterval(-time.Second),
		WithClock(func() time.Time { return jumpNow }),
		WithRatesClient(fetchRatesFunc(func(context.Context) (map[string][]Period, error) {
			jumpCalls++
			return parsedFeed, nil
		})),
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jumpRates.GetRateForCountry(t.Context(), "NL"); err != nil || jumpCalls != 1 {
		t.Fatalf("initial jumpRates = (%v, calls=%d)", err, jumpCalls)
	}
	jumpNow = jumpNow.Add(-10 * time.Minute)
	if _, err := jumpRates.GetRateForCountry(t.Context(), "NL"); err != nil || jumpCalls != 2 {
		t.Fatalf("backward clock jump with interval<=0 = (%v, calls=%d), want calls=2", err, jumpCalls)
	}
}
