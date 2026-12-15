package vat

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCountries(t *testing.T) {
	countries := NewCountries()
	if countries.Len() != 250 {
		t.Fatalf("country count = %d, want 250", countries.Len())
	}
	names := map[string]string{
		"AX": "Åland Islands", "CI": "Côte d’Ivoire", "CW": "Curaçao", "RE": "Réunion",
		"BL": "St. Barthélemy", "ST": "São Tomé & Príncipe", "TR": "Türkiye", "XI": "Northern Ireland",
	}
	for code, want := range names {
		got, err := CountryName(code)
		if err != nil || got != want || !HasCountryCode(code) {
			t.Errorf("CountryName(%q) = %q, %v, want %q", code, got, err, want)
		}
	}
	list := countries.List()
	count := 0
	for code, name := range countries.All() {
		if entry := list[count]; entry.Code != code || entry.Name != name {
			t.Fatalf("iterator at %d = %q %q, list has %+v", count, code, name, entry)
		}
		got, ok := LookupCountry(code)
		if !ok || got != name {
			t.Errorf("lookup of %q = %q, %t", code, got, ok)
		}
		count++
	}
	if count != len(list) {
		t.Errorf("iterator count = %d, list count = %d", count, len(list))
	}
	list[0].Name = "changed"
	for code, name := range countries.All() {
		if code != "AD" || name != "Andorra" {
			t.Errorf("first entry = %q %q", code, name)
		}
		break
	}
	if _, err := countries.Name("nl"); !errors.Is(err, ErrInvalidCountryCode) {
		t.Errorf("lowercase country error = %v", err)
	}
}

func TestCountryCodesInEU(t *testing.T) {
	want := strings.Fields("AT AX BE BG CY CZ DE DK EE ES FI FR GF GP GR HU HR IE IT LT LU LV MT MQ NL PL PT RE RO SE SI SK XI YT")
	got := CountryCodesInEU()
	if !slices.Equal(got, want) {
		t.Fatalf("EU codes = %v, want %v", got, want)
	}
	got[0] = "US"
	for _, code := range want {
		if !IsCountryCodeInEU(code) {
			t.Errorf("%s missing from EU territory list", code)
		}
	}
	for _, code := range []string{"US", "GB", "EL", "nl", ""} {
		if IsCountryCodeInEU(code) {
			t.Errorf("%q unexpectedly in EU territory list", code)
		}
	}
}
