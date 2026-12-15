package vat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
)

func TestGeolocatorLookups(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("method = %q", r.Method)
		}
		switch r.URL.Path {
		case "/lookup/2001:db8::1":
			fmt.Fprint(w, "1;BE;BEL;Belgium")
		case "/lookup/ip":
			ip, err := url.QueryUnescape(r.URL.RawQuery)
			if err != nil || ip != "2001:db8::1" {
				t.Errorf("query = %q, parsed %q, %v", r.URL.RawQuery, ip, err)
			}
			fmt.Fprint(w, `{"countryCode":"BE"}`)
		default:
			t.Errorf("unexpected request %q", r.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()

	for _, name := range []string{"", GeolocationServiceIP2C, GeolocationServiceIP2Country} {
		locator, err := NewGeolocator(name, WithGeolocationBaseURL(server.URL+"/lookup"), AllowInsecureGeolocationHTTP())
		if err != nil {
			t.Fatal(err)
		}
		if name == "" {
			if _, ok := locator.service.(*IP2CClient); !ok {
				t.Fatalf("default geolocator service = %T, want *IP2CClient", locator.service)
			}
		}
		before := calls.Load()
		for _, invalid := range []string{"", "2001:db8::1%test", "192.0.2.1/extra", "192.0.2.1?key=value", " 192.0.2.1"} {
			if got, err := locator.LocateIPAddress(t.Context(), invalid); got != "" || err != nil {
				t.Errorf("invalid input %q: %q, %v", invalid, got, err)
			}
		}
		if calls.Load() != before {
			t.Fatal("invalid IP caused network requests")
		}
		if got, err := locator.LocateIPAddress(t.Context(), "2001:0DB8:0000::1"); got != "BE" || err != nil {
			t.Errorf("service %q = %q, %v", name, got, err)
		}
	}
}

func TestGeolocatorFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/192.0.2.1":
			http.NotFound(w, r)
		case "/192.0.2.2":
			fmt.Fprint(w, "1;ZZ;ZZZ;Unknown")
		case "/192.0.2.3":
			fmt.Fprint(w, "1;BE;BEL;Belgium")
		case "/192.0.2.4":
			http.Redirect(w, r, r.URL.Path, http.StatusFound)
		}
	}))
	defer server.Close()
	if _, err := NewGeolocator("unknown"); !errors.Is(err, ErrInvalidGeolocationService) {
		t.Errorf("unknown geolocation service = %v", err)
	}
	if _, err := NewGeolocator("", WithGeolocationBaseURL(server.URL)); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("plain HTTP constructor error = %v", err)
	}
	locator, err := NewGeolocator("", WithGeolocationBaseURL(server.URL), AllowInsecureGeolocationHTTP())
	if err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"192.0.2.1", "192.0.2.2"} {
		if got, err := locator.LocateIPAddress(t.Context(), ip); err != nil || got != "" {
			t.Errorf("unavailable lookup = %q, %v", got, err)
		}
	}
	if got, err := locator.LocateIPAddress(t.Context(), "192.0.2.4"); err == nil || got != "" {
		t.Errorf("redirect limit = %q, %v", got, err)
	}
	small, err := NewGeolocator("", WithGeolocationBaseURL(server.URL), AllowInsecureGeolocationHTTP(), WithGeolocationMaxResponseBytes(4))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := small.LocateIPAddress(t.Context(), "192.0.2.3"); !errors.Is(err, ErrResponseTooLarge) || got != "" {
		t.Errorf("small response limit = %q, %v", got, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got, err := locator.LocateIPAddress(ctx, "192.0.2.3"); !errors.Is(err, context.Canceled) || got != "" {
		t.Errorf("canceled lookup = %q, %v", got, err)
	}

	var otherHit atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		otherHit.Store(true)
		fmt.Fprint(w, "1;BE;BEL;Belgium")
	}))
	defer other.Close()
	cross := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.Path, http.StatusFound)
	}))
	defer cross.Close()
	crossLoc, err := NewGeolocator("", WithGeolocationBaseURL(cross.URL), AllowInsecureGeolocationHTTP())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := crossLoc.LocateIPAddress(t.Context(), "192.0.2.3"); err == nil || got != "" || otherHit.Load() {
		t.Errorf("cross-origin geolocation redirect = (%q, %v), otherHit=%t", got, err, otherHit.Load())
	}
}

func TestGeolocationParsers(t *testing.T) {
	for _, tc := range []struct {
		parse       func([]byte) string
		input, want string
	}{
		{ParseIP2CResponse, "1;NL;NLD;Netherlands", "NL"},
		{ParseIP2CResponse, "1;ZZ;ZZZ;Unknown", ""},
		{ParseIP2CResponse, "1;nl;NLD;Netherlands", ""},
		{ParseIP2CResponse, "malformed", ""},
		{ParseIP2CountryResponse, `{"countryCode":"NL"}`, "NL"},
		{ParseIP2CountryResponse, `{"countryCode":"ZZ"}`, ""},
		{ParseIP2CountryResponse, `{"countryCode":"NLD"}`, ""},
		{ParseIP2CountryResponse, `{"countryCode":"NÉ"}`, ""},
		{ParseIP2CountryResponse, `{"countryCode":null}`, ""},
		{ParseIP2CountryResponse, `{"countryCode":1}`, ""},
		{ParseIP2CountryResponse, `{"countryCode":"NL"}{}`, ""},
	} {
		if got := tc.parse([]byte(tc.input)); got != tc.want {
			t.Errorf("parse %q = %q, want %q", tc.input, got, tc.want)
		}
	}
}
