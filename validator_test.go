package vat

import (
	"context"
	"errors"
	"testing"
)

func TestValidateVATNumberFormat(t *testing.T) {
	valid := []string{
		"ATU00000000", "BE0000000000", "BE1000000000", "BG000000000", "BG0000000000",
		"CY00000000A", "CZ00000000", "DE000000000", "DK00000000", "DK00 00 00 00",
		"EE000000000", "EL000000000", "ESX00000000", "ES00000000A", "ESA0000000A",
		"EU000000000", "FI00000000", "FR00000000000", "FRAA000000000", "HR00000000000",
		"HU00000000", "IE0000000A", "IE0A00000A", "IE0000000AA", "IT00000000000",
		"LT000000000", "LT000000000000", "LU00000000", "LV00000000000", "MT00000000",
		"NL000000000B00", "PL0000000000", "PT000000000", "RO00", "RO0000000000",
		"SE000000000000", "SI00000000", "SK0000000000", "XI000000000", "XI000 0000 00",
		"XI000 0000 00 000", "XIA0000", "nl000000000b00",
	}
	for _, number := range valid {
		if !ValidateVATNumberFormat(number) {
			t.Errorf("expected valid format for %q", number)
		}
	}
	for _, number := range []string{
		"", "DE", "GR000000000", "DE00000000", "BE2000000000", "NL00000000B00",
		"DE000000000\n", "DE000000000\r", "DE000000000\x00", "DE000000000\x7f",
		" DE000000000", "DE000000000 ", "ſI00000000", "CŽ00000000",
	} {
		if ValidateVATNumberFormat(number) {
			t.Errorf("accepted malformed number %q", number)
		}
	}
}

type viesCheckFunc func(context.Context, string, string) (bool, error)

func (f viesCheckFunc) CheckVAT(ctx context.Context, code, number string) (bool, error) {
	return f(ctx, code, number)
}

func TestValidatorVerification(t *testing.T) {
	calls := 0
	verificationErr := &ViesError{Transient: true}
	ctx := t.Context()
	validator := NewValidator(WithViesClient(viesCheckFunc(func(gotCtx context.Context, code, number string) (bool, error) {
		calls++
		if gotCtx != ctx || code != "NL" || number != "000000000B00" {
			t.Errorf("check called with %v, %q, %q", gotCtx, code, number)
		}
		return true, verificationErr
	})))
	if valid, err := validator.ValidateVATNumber(ctx, "GR000000000"); valid || err != nil || calls != 0 {
		t.Fatalf("malformed VAT check = %t, %v, calls %d", valid, err, calls)
	}
	valid, err := validator.ValidateVATNumber(ctx, "nl000000000b00")
	if valid || !errors.Is(err, ErrViesServiceUnavailable) || !errors.Is(err, ErrVies) || calls != 1 {
		t.Fatalf("failed verification = %t, %v, calls %d", valid, err, calls)
	}
}

func TestValidateIPAddress(t *testing.T) {
	for _, ip := range []string{"192.0.2.1", "198.51.100.1", "203.0.113.1", "2001:db8::1", "2001:db8:0:1::"} {
		if !ValidateIPAddress(ip) {
			t.Errorf("rejected %q", ip)
		}
	}
	for _, ip := range []string{
		"", " 192.0.2.1", "192.0.2.1\n", "192.000.2.1", "2001:db8::1%test",
		"0.0.0.0", "10.0.0.0", "127.0.0.0", "169.254.0.0", "172.16.0.0", "192.168.0.0", "240.0.0.0",
		"::", "::1", "::ffff:c000:201", "::192.0.2.1", "fc00::", "fd00::", "fe80::", "febf::",
	} {
		if ValidateIPAddress(ip) {
			t.Errorf("accepted %q", ip)
		}
	}
}
