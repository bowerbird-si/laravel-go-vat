package vat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
)

type conformanceCaseFile struct {
	Group string            `json:"group"`
	Cases []json.RawMessage `json:"cases"`
}

type conformanceFixtureFile struct {
	Group string `json:"group"`
	Cases []struct {
		ID  string          `json:"id"`
		Out json.RawMessage `json:"out"`
	} `json:"cases"`
}

func loadConformanceGroup(t *testing.T, group string) ([]json.RawMessage, map[string]json.RawMessage) {
	t.Helper()
	casesRaw, err := os.ReadFile(filepath.Join("testdata", "conformance", "cases", group+".json"))
	if err != nil {
		t.Fatalf("read cases/%s.json: %v", group, err)
	}
	fixturesRaw, err := os.ReadFile(filepath.Join("testdata", "conformance", "fixtures", group+".json"))
	if err != nil {
		t.Fatalf("read fixtures/%s.json: %v", group, err)
	}
	var cf conformanceCaseFile
	if err := json.Unmarshal(casesRaw, &cf); err != nil {
		t.Fatalf("unmarshal cases/%s.json: %v", group, err)
	}
	var ff conformanceFixtureFile
	if err := json.Unmarshal(fixturesRaw, &ff); err != nil {
		t.Fatalf("unmarshal fixtures/%s.json: %v", group, err)
	}
	expected := make(map[string]json.RawMessage, len(ff.Cases))
	for _, item := range ff.Cases {
		expected[item.ID] = item.Out
	}
	if len(cf.Cases) != len(expected) {
		t.Fatalf("%s: case count %d != fixture count %d", group, len(cf.Cases), len(expected))
	}
	return cf.Cases, expected
}

func TestConformanceCount(t *testing.T) {
	groups := []string{"countries", "validator", "vies", "rates", "geolocation"}
	total := 0
	for _, group := range groups {
		cases, _ := loadConformanceGroup(t, group)
		total += len(cases)
	}
	if total != 234 {
		t.Fatalf("total conformance cases = %d, want 234", total)
	}
}

func TestConformanceCountries(t *testing.T) {
	cases, expected := loadConformanceGroup(t, "countries")
	countries := vat.NewCountries()

	for _, raw := range cases {
		var c struct {
			ID   string `json:"id"`
			Fn   string `json:"fn"`
			Code string `json:"code"`
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode case: %v", err)
		}
		exp := expected[c.ID]
		t.Run(c.ID, func(t *testing.T) {
			switch c.Fn {
			case "countries.all":
				var want struct {
					Count   int           `json:"count"`
					Entries []vat.Country `json:"entries"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				got := countries.List()
				if countries.Len() != want.Count || len(got) != want.Count {
					t.Fatalf("len = %d/%d, want %d", countries.Len(), len(got), want.Count)
				}
				if !slices.Equal(got, want.Entries) {
					for i := range got {
						if got[i] != want.Entries[i] {
							t.Fatalf("entry[%d] = %+v, want %+v", i, got[i], want.Entries[i])
						}
					}
				}
				iterated := make([]vat.Country, 0, want.Count)
				for code, name := range countries.All() {
					iterated = append(iterated, vat.Country{Code: code, Name: name})
				}
				if !slices.Equal(iterated, want.Entries) {
					t.Fatalf("All() iterator did not match PHP order/entries")
				}
			case "countries.eu_codes":
				var want []string
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				got := countries.CountryCodesInEU()
				if !slices.Equal(got, want) {
					t.Fatalf("CountryCodesInEU() = %v, want %v", got, want)
				}
			case "countries.has_code":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if got := countries.HasCountryCode(c.Code); got != want {
					t.Fatalf("HasCountryCode(%q) = %v, want %v", c.Code, got, want)
				}
			case "countries.get_name":
				var want struct {
					OK    bool   `json:"ok"`
					Value string `json:"value"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				got, err := countries.Name(c.Code)
				if want.OK {
					if err != nil || got != want.Value {
						t.Fatalf("Name(%q) = (%q, %v), want (%q, nil)", c.Code, got, err, want.Value)
					}
				} else if !errors.Is(err, vat.ErrInvalidCountryCode) {
					t.Fatalf("Name(%q) err = %v, want ErrInvalidCountryCode", c.Code, err)
				}
			case "countries.is_eu":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if got := countries.IsCountryCodeInEU(c.Code); got != want {
					t.Fatalf("IsCountryCodeInEU(%q) = %v, want %v", c.Code, got, want)
				}
			case "countries.offset_set", "countries.offset_unset":
				// Deliberate divergence (countries.immutable): Go exposes a read-only
				// country registry returning copies rather than runtime mutation exceptions.
				var want struct {
					OK bool `json:"ok"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if want.OK {
					t.Fatalf("expected PHP fixture to fail mutation")
				}
				list := countries.List()
				list[0].Name = "MUTATED"
				if name, err := countries.Name(list[0].Code); err != nil || name == "MUTATED" {
					t.Fatalf("mutating returned List() mutated registry")
				}
				eu := countries.CountryCodesInEU()
				eu[0] = "ZZ"
				if !countries.IsCountryCodeInEU("AT") || countries.IsCountryCodeInEU("ZZ") {
					t.Fatalf("mutating returned CountryCodesInEU() mutated registry")
				}
			default:
				t.Fatalf("unhandled fn %q", c.Fn)
			}
		})
	}
}

type mockViesChecker struct {
	mode        string
	called      bool
	seenCountry string
	seenNumber  string
}

func (m *mockViesChecker) CheckVAT(_ context.Context, countryCode, vatNumber string) (bool, error) {
	m.called = true
	m.seenCountry = countryCode
	m.seenNumber = vatNumber
	switch m.mode {
	case "valid":
		return true, nil
	case "invalid":
		return false, nil
	case "unavailable":
		return false, &vat.ViesError{FaultString: "MS_UNAVAILABLE", Transient: true, Message: "SOAP fault"}
	case "fault":
		return false, &vat.ViesError{FaultString: "INVALID_INPUT", Transient: false, Message: "SOAP fault"}
	default:
		return false, fmt.Errorf("unknown mode %q", m.mode)
	}
}

func TestConformanceValidator(t *testing.T) {
	cases, expected := loadConformanceGroup(t, "validator")
	validator := vat.NewValidator()

	for _, raw := range cases {
		var c struct {
			ID         string `json:"id"`
			Fn         string `json:"fn"`
			VAT        string `json:"vat"`
			Code       string `json:"code"`
			IP         string `json:"ip"`
			ViesResult string `json:"vies_result"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode case: %v", err)
		}
		exp := expected[c.ID]
		t.Run(c.ID, func(t *testing.T) {
			switch c.Fn {
			case "validator.vat_format":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				got := validator.ValidateVATNumberFormat(c.VAT)
				if c.ID == "vat-format-trailing-newline-php" {
					// Deliberate divergence: PHP PCRE `$` accepts trailing `\n`; Go rejects it.
					if !want {
						t.Fatalf("expected PHP fixture to accept trailing newline")
					}
					if got {
						t.Fatalf("ValidateVATNumberFormat(%q) = true, want false (strict full-string anchor)", c.VAT)
					}
					return
				}
				if got != want {
					t.Fatalf("ValidateVATNumberFormat(%q) = %v, want %v", c.VAT, got, want)
				}
			case "validator.vat_existence":
				var want struct {
					OK            bool    `json:"ok"`
					Value         bool    `json:"value"`
					IsUnavailable bool    `json:"is_unavailable"`
					ViesCalled    bool    `json:"vies_called"`
					SeenCountry   *string `json:"seen_country"`
					SeenNumber    *string `json:"seen_number"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				mock := &mockViesChecker{mode: c.ViesResult}
				v := vat.NewValidator(vat.WithViesClient(mock))
				got, err := v.ValidateVATNumber(context.Background(), c.VAT)
				if mock.called != want.ViesCalled {
					t.Fatalf("vies_called = %v, want %v", mock.called, want.ViesCalled)
				}
				if want.SeenCountry != nil && mock.seenCountry != *want.SeenCountry {
					t.Fatalf("seen_country = %q, want %q", mock.seenCountry, *want.SeenCountry)
				}
				if want.SeenNumber != nil && mock.seenNumber != *want.SeenNumber {
					t.Fatalf("seen_number = %q, want %q", mock.seenNumber, *want.SeenNumber)
				}
				if want.OK {
					if err != nil || got != want.Value {
						t.Fatalf("ValidateVATNumber(%q) = (%v, %v), want (%v, nil)", c.VAT, got, err, want.Value)
					}
				} else {
					if got || err == nil {
						t.Fatalf("ValidateVATNumber(%q) = (%v, %v), want (false, error)", c.VAT, got, err)
					}
					if !errors.Is(err, vat.ErrVies) {
						t.Fatalf("err = %v, want ErrVies", err)
					}
					if errors.Is(err, vat.ErrViesServiceUnavailable) != want.IsUnavailable {
						t.Fatalf("is_unavailable = %v, want %v", errors.Is(err, vat.ErrViesServiceUnavailable), want.IsUnavailable)
					}
				}
			case "validator.country_code":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if got := validator.ValidateCountryCode(c.Code); got != want {
					t.Fatalf("ValidateCountryCode(%q) = %v, want %v", c.Code, got, want)
				}
			case "validator.ip_address":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if got := validator.ValidateIPAddress(c.IP); got != want {
					t.Fatalf("ValidateIPAddress(%q) = %v, want %v", c.IP, got, want)
				}
			default:
				t.Fatalf("unhandled fn %q", c.Fn)
			}
		})
	}
}

func soapCheckVatEnvelope(fields map[string]any) string {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="UTF-8"?>`)
	body.WriteString(`<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><checkVatResponse xmlns="urn:ec.europa.eu:taxud:vies:services:checkVat:types">`)
	for _, key := range []string{"countryCode", "vatNumber", "requestDate", "valid", "name", "address"} {
		val, ok := fields[key]
		if !ok {
			continue
		}
		fmt.Fprintf(&body, "<%s>%v</%s>", key, val, key)
	}
	body.WriteString(`</checkVatResponse></soap:Body></soap:Envelope>`)
	return body.String()
}

func TestConformanceVies(t *testing.T) {
	cases, expected := loadConformanceGroup(t, "vies")

	for _, raw := range cases {
		var c struct {
			ID       string         `json:"id"`
			Fn       string         `json:"fn"`
			Fault    string         `json:"fault"`
			Country  string         `json:"country"`
			Number   string         `json:"number"`
			Response map[string]any `json:"response"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode case: %v", err)
		}
		exp := expected[c.ID]
		t.Run(c.ID, func(t *testing.T) {
			switch c.Fn {
			case "vies.is_transient":
				var want bool
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if got := vat.IsTransientViesFault(c.Fault); got != want {
					t.Fatalf("IsTransientViesFault(%q) = %v, want %v", c.Fault, got, want)
				}
			case "vies.check_vat":
				var want struct {
					OK    bool `json:"ok"`
					Value bool `json:"value"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/xml; charset=utf-8")
					fields := make(map[string]any, len(c.Response)+2)
					for k, v := range c.Response {
						fields[k] = v
					}
					if _, ok := fields["valid"]; ok {
						if _, hasCC := fields["countryCode"]; !hasCC {
							fields["countryCode"] = c.Country
						}
						if _, hasVN := fields["vatNumber"]; !hasVN {
							fields["vatNumber"] = c.Number
						}
						if _, hasRD := fields["requestDate"]; !hasRD {
							fields["requestDate"] = "2026-01-15+01:00"
						}
					}
					_, _ = w.Write([]byte(soapCheckVatEnvelope(fields)))
				}))
				defer srv.Close()
				client, err := vat.NewViesClient(
					vat.WithViesEndpoint(srv.URL),
					vat.AllowInsecureViesHTTP(),
					vat.WithViesClock(func() time.Time { return time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC) }),
				)
				if err != nil {
					t.Fatal(err)
				}
				got, err := client.CheckVAT(context.Background(), c.Country, c.Number)
				if want.OK {
					if err != nil || got != want.Value {
						t.Fatalf("CheckVAT() = (%v, %v), want (%v, nil)", got, err, want.Value)
					}
				} else if got || !errors.Is(err, vat.ErrVies) {
					t.Fatalf("CheckVAT() = (%v, %v), want (false, ErrVies)", got, err)
				}
			case "vies.get_info":
				var want struct {
					CountryCode string `json:"countryCode"`
					VATNumber   string `json:"vatNumber"`
					RequestDate string `json:"requestDate"`
					Valid       bool   `json:"valid"`
					Name        string `json:"name"`
					Address     string `json:"address"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "text/xml; charset=utf-8")
					fields := make(map[string]any, len(c.Response)+2)
					for k, v := range c.Response {
						fields[k] = v
					}
					if _, ok := fields["valid"]; ok {
						if _, hasCC := fields["countryCode"]; !hasCC {
							fields["countryCode"] = c.Country
						}
						if _, hasVN := fields["vatNumber"]; !hasVN {
							fields["vatNumber"] = c.Number
						}
						if _, hasRD := fields["requestDate"]; !hasRD {
							fields["requestDate"] = "2026-01-15+01:00"
						}
					}
					_, _ = w.Write([]byte(soapCheckVatEnvelope(fields)))
				}))
				defer srv.Close()
				client, err := vat.NewViesClient(
					vat.WithViesEndpoint(srv.URL),
					vat.AllowInsecureViesHTTP(),
					vat.WithViesClock(func() time.Time { return time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC) }),
				)
				if err != nil {
					t.Fatal(err)
				}
				got, err := client.GetInfo(context.Background(), c.Country, c.Number)
				if err != nil {
					t.Fatalf("GetInfo() error = %v", err)
				}
				wantInfo := vat.ViesInfo{
					CountryCode: want.CountryCode,
					VATNumber:   want.VATNumber,
					RequestDate: want.RequestDate,
					Valid:       want.Valid,
					Name:        want.Name,
					Address:     want.Address,
				}
				if got != wantInfo {
					t.Fatalf("GetInfo() = %+v, want %+v", got, wantInfo)
				}
			default:
				t.Fatalf("unhandled fn %q", c.Fn)
			}
		})
	}
}

func sampleConformanceRates() map[string][]vat.Period {
	mustDate := func(s string) time.Time {
		tm, err := time.Parse(time.RFC3339, s)
		if err != nil {
			panic(err)
		}
		return tm
	}
	return map[string][]vat.Period{
		"NL": {
			{EffectiveFrom: mustDate("2000-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 19.0, "reduced": 6.0}},
			{EffectiveFrom: mustDate("2012-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 21.0, "reduced": 6.0}},
			{EffectiveFrom: mustDate("2019-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 21.0, "reduced": 9.0}},
		},
		"ES": {
			{EffectiveFrom: mustDate("2012-09-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 21.0, "reduced": 10.0, "super_reduced": 4.0}},
		},
		"BE": {
			{EffectiveFrom: mustDate("2000-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 21.0, "reduced1": 6.0, "reduced2": 12.0, "parking": 12.0}},
		},
	}
}

type staticRatesClient struct {
	data  map[string][]vat.Period
	err   error
	calls int
}

func (c *staticRatesClient) Fetch(context.Context) (map[string][]vat.Period, error) {
	c.calls++
	if c.err != nil {
		return nil, c.err
	}
	return c.data, nil
}

func TestConformanceRates(t *testing.T) {
	cases, expected := loadConformanceGroup(t, "rates")
	ctx := context.Background()

	for _, raw := range cases {
		var c struct {
			ID       string   `json:"id"`
			Fn       string   `json:"fn"`
			Country  string   `json:"country"`
			Date     string   `json:"date"`
			Dates    []string `json:"dates"`
			Level    string   `json:"level"`
			Contents string   `json:"contents"`
			Body     string   `json:"body"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode case: %v", err)
		}
		exp := expected[c.ID]
		t.Run(c.ID, func(t *testing.T) {
			switch c.Fn {
			case "rates.constant_standard":
				var want string
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				if vat.RateStandard != want {
					t.Fatalf("RateStandard = %q, want %q", vat.RateStandard, want)
				}
			case "rates.on_date":
				var want struct {
					OK    bool    `json:"ok"`
					Value float64 `json:"value"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				rates, err := vat.NewRates(vat.WithRatesClient(&staticRatesClient{data: sampleConformanceRates()}))
				if err != nil {
					t.Fatal(err)
				}
				tm, err := time.Parse(time.RFC3339, c.Date)
				if err != nil {
					t.Fatal(err)
				}
				got, err := rates.GetRateForCountryOnDate(ctx, c.Country, tm, c.Level)
				if want.OK {
					if err != nil || got != want.Value {
						t.Fatalf("GetRateForCountryOnDate() = (%v, %v), want (%v, nil)", got, err, want.Value)
					}
				} else if err == nil {
					t.Fatalf("GetRateForCountryOnDate() succeeded with %v, want error", got)
				}
			case "rates.unsorted_periods":
				var want []float64
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				mustDate := func(s string) time.Time {
					tm, _ := time.Parse(time.RFC3339, s)
					return tm
				}
				dataset := map[string][]vat.Period{
					"NL": {
						{EffectiveFrom: mustDate("2010-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 19.0}},
						{EffectiveFrom: mustDate("2020-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 21.0}},
						{EffectiveFrom: mustDate("2015-01-01T00:00:00+00:00"), Rates: map[string]float64{"standard": 20.5}},
					},
				}
				rates, err := vat.NewRates(vat.WithRatesClient(&staticRatesClient{data: dataset}))
				if err != nil {
					t.Fatal(err)
				}
				got := make([]float64, 0, len(c.Dates))
				for _, d := range c.Dates {
					tm, err := time.Parse(time.RFC3339, d)
					if err != nil {
						t.Fatal(err)
					}
					v, err := rates.GetRateForCountryOnDate(ctx, c.Country, tm)
					if err != nil {
						t.Fatal(err)
					}
					got = append(got, v)
				}
				if !slices.Equal(got, want) {
					t.Fatalf("unsorted rates = %v, want %v", got, want)
				}
			case "rates.cache_roundtrip":
				var want struct {
					FirstStandard    float64 `json:"first_standard"`
					SecondReduced    float64 `json:"second_reduced"`
					FirstFetchCalls  int     `json:"first_fetch_calls"`
					SecondFetchCalls int     `json:"second_fetch_calls"`
					LeftoverTmpCount int     `json:"leftover_tmp_count"`
					CachedHasNL      bool    `json:"cached_has_nl"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				dir := t.TempDir()
				path := filepath.Join(dir, "rates.json")
				c1 := &staticRatesClient{data: sampleConformanceRates()}
				r1, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(time.Hour), vat.WithRatesClient(c1))
				if err != nil {
					t.Fatal(err)
				}
				date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
				first, err := r1.GetRateForCountryOnDate(ctx, "NL", date)
				if err != nil {
					t.Fatal(err)
				}
				c2 := &staticRatesClient{data: sampleConformanceRates()}
				r2, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(time.Hour), vat.WithRatesClient(c2))
				if err != nil {
					t.Fatal(err)
				}
				second, err := r2.GetRateForCountryOnDate(ctx, "NL", date, vat.RateReduced)
				if err != nil {
					t.Fatal(err)
				}
				entries, err := os.ReadDir(dir)
				if err != nil {
					t.Fatal(err)
				}
				leftover := 0
				for _, e := range entries {
					if e.Name() != "rates.json" {
						leftover++
					}
				}
				rawCache, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var decoded map[string]any
				if err := json.Unmarshal(rawCache, &decoded); err != nil {
					t.Fatal(err)
				}
				_, hasNL := decoded["NL"]
				if first != want.FirstStandard || second != want.SecondReduced ||
					c1.calls != want.FirstFetchCalls || c2.calls != want.SecondFetchCalls ||
					leftover != want.LeftoverTmpCount || hasNL != want.CachedHasNL {
					t.Fatalf("roundtrip mismatch: first=%v second=%v calls=(%d,%d) leftover=%d hasNL=%v",
						first, second, c1.calls, c2.calls, leftover, hasNL)
				}
			case "rates.cache_unreadable":
				var want struct {
					Rate                 float64 `json:"rate"`
					FetchCalls           int     `json:"fetch_calls"`
					RewrittenIsValidJSON bool    `json:"rewritten_is_valid_json"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "unreadable.json")
				if err := os.WriteFile(path, []byte(c.Contents), 0o600); err != nil {
					t.Fatal(err)
				}
				client := &staticRatesClient{data: sampleConformanceRates()}
				r, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(time.Hour), vat.WithRatesClient(client))
				if err != nil {
					t.Fatal(err)
				}
				got, err := r.GetRateForCountryOnDate(ctx, "NL", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
				if err != nil {
					t.Fatal(err)
				}
				rawCache, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var decoded map[string]any
				validRewritten := json.Unmarshal(rawCache, &decoded) == nil && decoded["NL"] != nil
				if got != want.Rate || client.calls != want.FetchCalls || validRewritten != want.RewrittenIsValidJSON {
					t.Fatalf("unreadable cache mismatch: rate=%v calls=%d rewritten=%v", got, client.calls, validRewritten)
				}
			case "rates.cache_stale_fallback":
				var want struct {
					OK             bool    `json:"ok"`
					Value          float64 `json:"value"`
					RemoteAttempts int     `json:"remote_attempts"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "stale.json")
				date := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
				r1, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(time.Hour), vat.WithRatesClient(&staticRatesClient{data: sampleConformanceRates()}))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := r1.GetRateForCountryOnDate(ctx, "NL", date); err != nil {
					t.Fatal(err)
				}
				failing := &staticRatesClient{err: &vat.RatesClientError{Message: "Service is down"}}
				r2, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(-time.Second), vat.WithRatesClient(failing))
				if err != nil {
					t.Fatal(err)
				}
				got, err := r2.GetRateForCountryOnDate(ctx, "NL", date)
				if err != nil || got != want.Value || failing.calls != want.RemoteAttempts {
					t.Fatalf("stale fallback = (%v, %v, calls=%d), want (%v, nil, %d)", got, err, failing.calls, want.Value, want.RemoteAttempts)
				}
			case "rates.cache_missing_client_error":
				var want struct {
					OK bool `json:"ok"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(t.TempDir(), "missing.json")
				if err := os.WriteFile(path, []byte("foobar"), 0o600); err != nil {
					t.Fatal(err)
				}
				failing := &staticRatesClient{err: &vat.RatesClientError{Message: "Service is down"}}
				r, err := vat.NewRates(vat.WithStoragePath(path), vat.WithRefreshInterval(time.Hour), vat.WithRatesClient(failing))
				if err != nil {
					t.Fatal(err)
				}
				_, err = r.GetRateForCountryOnDate(ctx, "NL", time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
				if want.OK || !errors.Is(err, vat.ErrRatesClient) {
					t.Fatalf("err = %v, want ErrRatesClient", err)
				}
			case "rates.client_parse":
				var want struct {
					OK   bool `json:"ok"`
					Data map[string][]struct {
						EffectiveFrom string             `json:"effective_from"`
						Rates         map[string]float64 `json:"rates"`
					} `json:"data"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				got, err := vat.ParseRatesResponse([]byte(c.Body))
				if want.OK {
					if err != nil {
						t.Fatalf("ParseRatesResponse() error = %v", err)
					}
					if len(got) != len(want.Data) {
						t.Fatalf("countries len = %d, want %d", len(got), len(want.Data))
					}
					for code, wantPeriods := range want.Data {
						gotPeriods := got[code]
						if len(gotPeriods) != len(wantPeriods) {
							t.Fatalf("%s periods len = %d, want %d", code, len(gotPeriods), len(wantPeriods))
						}
						for i, wp := range wantPeriods {
							wantTime, err := time.Parse(time.RFC3339, wp.EffectiveFrom)
							if err != nil {
								t.Fatal(err)
							}
							if !gotPeriods[i].EffectiveFrom.Equal(wantTime) {
								t.Fatalf("%s[%d] effective_from = %v, want %v", code, i, gotPeriods[i].EffectiveFrom, wantTime)
							}
							for level, wantRate := range wp.Rates {
								gotRate, err := gotPeriods[i].GetRate(level)
								if err != nil || gotRate != wantRate {
									t.Fatalf("%s[%d][%s] = (%v, %v), want (%v, nil)", code, i, level, gotRate, err, wantRate)
								}
							}
						}
					}
				} else if !errors.Is(err, vat.ErrRatesClient) {
					t.Fatalf("ParseRatesResponse(%q) err = %v, want ErrRatesClient", c.Body, err)
				}
			default:
				t.Fatalf("unhandled fn %q", c.Fn)
			}
		})
	}
}

func TestConformanceGeolocation(t *testing.T) {
	cases, expected := loadConformanceGroup(t, "geolocation")
	ctx := context.Background()

	for _, raw := range cases {
		var c struct {
			ID      string  `json:"id"`
			Fn      string  `json:"fn"`
			Service *string `json:"service"`
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			t.Fatalf("decode case: %v", err)
		}
		exp := expected[c.ID]
		t.Run(c.ID, func(t *testing.T) {
			service := ""
			if c.Service != nil {
				service = *c.Service
			}
			switch c.Fn {
			case "geolocation.construct":
				var want struct {
					OK bool `json:"ok"`
				}
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				_, err := vat.NewGeolocator(service)
				if want.OK {
					if err != nil {
						t.Fatalf("NewGeolocator(%q) error = %v", service, err)
					}
				} else if !errors.Is(err, vat.ErrInvalidGeolocationService) {
					t.Fatalf("NewGeolocator(%q) err = %v, want ErrInvalidGeolocationService", service, err)
				}
			case "geolocation.empty_ip":
				var want string
				if err := json.Unmarshal(exp, &want); err != nil {
					t.Fatal(err)
				}
				geo, err := vat.NewGeolocator(service)
				if err != nil {
					t.Fatal(err)
				}
				got, err := geo.LocateIPAddress(ctx, "")
				if err != nil || got != want {
					t.Fatalf("LocateIPAddress(\"\") = (%q, %v), want (%q, nil)", got, err, want)
				}
			default:
				t.Fatalf("unhandled fn %q", c.Fn)
			}
		})
	}
}
