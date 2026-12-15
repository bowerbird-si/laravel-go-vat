package vat

import (
	"context"
	"net/netip"
	"regexp"
	"strings"
)

// Patterns from ibericode/vat v2.2.2, with strict full-string anchors.
var vatPatterns = map[string]*regexp.Regexp{
	"AT": regexp.MustCompile(`\A(?:U[A-Z\d]{8})\z`),
	"BE": regexp.MustCompile(`\A(?:(0|1)\d{9})\z`),
	"BG": regexp.MustCompile(`\A(?:\d{9,10})\z`),
	"CY": regexp.MustCompile(`\A(?:\d{8}[A-Z])\z`),
	"CZ": regexp.MustCompile(`\A(?:\d{8,10})\z`),
	"DE": regexp.MustCompile(`\A(?:\d{9})\z`),
	"DK": regexp.MustCompile(`\A(?:(\d{2} ?){3}\d{2})\z`),
	"EE": regexp.MustCompile(`\A(?:\d{9})\z`),
	"EL": regexp.MustCompile(`\A(?:\d{9})\z`),
	"ES": regexp.MustCompile(`\A(?:([A-Z]\d{7}[A-Z]|\d{8}[A-Z]|[A-Z]\d{8}))\z`),
	"EU": regexp.MustCompile(`\A(?:\d{9})\z`),
	"FI": regexp.MustCompile(`\A(?:\d{8})\z`),
	"FR": regexp.MustCompile(`\A(?:[A-Z\d]{2}\d{9})\z`),
	"HR": regexp.MustCompile(`\A(?:\d{11})\z`),
	"HU": regexp.MustCompile(`\A(?:\d{8})\z`),
	"IE": regexp.MustCompile(`\A(?:((\d{7}[A-Z]{1,2})|(\d[A-Z]\d{5}[A-Z])))\z`),
	"IT": regexp.MustCompile(`\A(?:\d{11})\z`),
	"LT": regexp.MustCompile(`\A(?:(\d{9}|\d{12}))\z`),
	"LU": regexp.MustCompile(`\A(?:\d{8})\z`),
	"LV": regexp.MustCompile(`\A(?:\d{11})\z`),
	"MT": regexp.MustCompile(`\A(?:\d{8})\z`),
	"NL": regexp.MustCompile(`\A(?:\d{9}B\d{2})\z`),
	"PL": regexp.MustCompile(`\A(?:\d{10})\z`),
	"PT": regexp.MustCompile(`\A(?:\d{9})\z`),
	"RO": regexp.MustCompile(`\A(?:\d{2,10})\z`),
	"SE": regexp.MustCompile(`\A(?:\d{12})\z`),
	"SI": regexp.MustCompile(`\A(?:\d{8})\z`),
	"SK": regexp.MustCompile(`\A(?:\d{10})\z`),
	"XI": regexp.MustCompile(`\A(?:(\d{3} ?\d{4} ?\d{2}( ?\d{3})?|[A-Z\d]{5}))\z`),
}

var excludedIPRanges = [...]netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("::ffff:0:0/96"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// ViesChecker checks whether a VAT number is registered.
// PHP equivalent: Vies\Client::checkVat.
type ViesChecker interface {
	// CheckVAT verifies a country prefix and registration body. PHP equivalent: Vies\Client::checkVat.
	CheckVAT(ctx context.Context, countryCode, vatNumber string) (bool, error)
}

// Validator checks country codes, IP addresses, and VAT numbers.
// PHP equivalent: Validator. The zero value uses the default VIES client.
type Validator struct {
	client ViesChecker
}

// ValidatorOption configures a Validator.
type ValidatorOption func(*Validator)

// WithViesClient sets the verification client. A nil client uses the default.
// PHP equivalent: the client parameter of Validator::__construct.
func WithViesClient(client ViesChecker) ValidatorOption {
	return func(v *Validator) { v.client = client }
}

// NewValidator constructs a Validator. PHP equivalent: Validator::__construct.
func NewValidator(options ...ValidatorOption) *Validator {
	v := &Validator{}
	for _, opt := range options {
		if opt != nil {
			opt(v)
		}
	}
	return v
}

// ValidateCountryCode checks the exact country code. PHP equivalent: Validator::validateCountryCode.
func (*Validator) ValidateCountryCode(countryCode string) bool {
	return ValidateCountryCode(countryCode)
}

// ValidateIPAddress applies PHP's private and reserved range filters.
// PHP equivalent: Validator::validateIpAddress.
func (*Validator) ValidateIPAddress(ipAddress string) bool { return ValidateIPAddress(ipAddress) }

// ValidateVATNumberFormat checks the syntax of a VAT number.
// PHP equivalent: Validator::validateVatNumberFormat.
func (*Validator) ValidateVATNumberFormat(vatNumber string) bool {
	return ValidateVATNumberFormat(vatNumber)
}

// ValidateVATNumber checks format first, then verifies registration with VIES.
// PHP equivalent: Validator::validateVatNumber.
func (v *Validator) ValidateVATNumber(ctx context.Context, vatNumber string) (bool, error) {
	country, number, ok := SplitVATNumber(vatNumber)
	if !ok {
		return false, nil
	}
	client := v.client
	if client == nil {
		client = defaultViesClient()
	}
	valid, err := client.CheckVAT(ctx, country, number)
	return valid && err == nil, err
}

// ValidateCountryCode checks the exact country code. PHP equivalent: Validator::validateCountryCode.
func ValidateCountryCode(countryCode string) bool { return HasCountryCode(countryCode) }

// ValidateIPAddress applies PHP's private and reserved range filters.
// PHP equivalent: Validator::validateIpAddress.
func ValidateIPAddress(ipAddress string) bool {
	addr, err := netip.ParseAddr(ipAddress)
	if err != nil || addr.Zone() != "" || (addr.Is6() && strings.Contains(ipAddress, ".")) {
		return false
	}
	for _, prefix := range excludedIPRanges {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// ValidateVATNumberFormat checks VAT number syntax. Use Validator.ValidateVATNumber
// to verify a registration. PHP equivalent: Validator::validateVatNumberFormat.
func ValidateVATNumberFormat(vatNumber string) bool {
	_, _, ok := SplitVATNumber(vatNumber)
	return ok
}

// SplitVATNumber validates and returns the ASCII-uppercase prefix and body.
// PHP equivalent: the normalization in Validator::validateVatNumberFormat.
func SplitVATNumber(vatNumber string) (countryCode, number string, ok bool) {
	const maxLength = 17 // XI with a branch suffix and all optional spaces.
	if len(vatNumber) < 3 || len(vatNumber) > maxLength {
		return "", "", false
	}
	for i := range len(vatNumber) {
		if vatNumber[i] < ' ' || vatNumber[i] > '~' {
			return "", "", false
		}
	}
	upper := strings.ToUpper(vatNumber)
	country, body := upper[:2], upper[2:]
	if pattern := vatPatterns[country]; pattern != nil && pattern.MatchString(body) {
		return country, body, true
	}
	return "", "", false
}
