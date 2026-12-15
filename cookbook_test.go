package vat_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
)

func quoteTaxRate(
	ctx context.Context,
	validator *vat.Validator,
	rates *vat.Rates,
	merchantCountry string,
	customerCountry string,
	customerVAT string,
	invoiceDate time.Time,
) (vat.ReverseChargeDecision, float64, error) {
	verified := false
	if customerVAT != "" {
		vatPrefix, _, ok := vat.SplitVATNumber(customerVAT)
		expectedPrefix := customerCountry
		if customerCountry == "GR" {
			expectedPrefix = "EL"
		}
		if ok && vatPrefix == expectedPrefix {
			valid, err := validator.ValidateVATNumber(ctx, customerVAT)
			if err != nil {
				return vat.ReverseChargeDecision{}, 0, err
			}
			verified = valid
		}
	}

	decision, err := vat.EvaluateReverseCharge(merchantCountry, customerCountry, verified)
	if err != nil {
		return vat.ReverseChargeDecision{}, 0, err
	}
	if !decision.ChargeVAT {
		return decision, 0, nil
	}

	rate, err := rates.GetRateForCountryOnDate(ctx, customerCountry, invoiceDate, vat.RateStandard)
	if err != nil {
		return vat.ReverseChargeDecision{}, 0, err
	}
	return decision, rate, nil
}

func lookupHistoricalRates(ctx context.Context, cachePath string, client vat.RatesClient) (float64, float64, error) {
	rates, err := vat.NewRates(
		vat.WithStoragePath(cachePath),
		vat.WithRefreshInterval(12*time.Hour),
		vat.WithRatesClient(client),
	)
	if err != nil {
		return 0, 0, err
	}

	past := time.Date(2018, 6, 1, 0, 0, 0, 0, time.UTC)
	standard2018, err := rates.GetRateForCountryOnDate(ctx, "NL", past, vat.RateStandard)
	if err != nil {
		return 0, 0, err
	}
	reduced2018, err := rates.GetRateForCountryOnDate(ctx, "NL", past, vat.RateReduced)
	if err != nil {
		return 0, 0, err
	}
	return standard2018, reduced2018, nil
}

func testViesWithMockServer(ctx context.Context, soapBody string) (bool, error) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		_, _ = io.WriteString(w, soapBody)
	}))
	defer srv.Close()

	client, err := vat.NewViesClient(
		vat.WithViesEndpoint(srv.URL),
		vat.AllowInsecureViesHTTP(),
		vat.WithViesTimeout(2*time.Second),
	)
	if err != nil {
		return false, err
	}
	validator := vat.NewValidator(vat.WithViesClient(client))
	return validator.ValidateVATNumber(ctx, "NL000000000B00")
}

func TestCookbookRecipes(t *testing.T) {
	ctx := t.Context()

	t.Run("quote tax rate reverse charge and destination vat", func(t *testing.T) {
		rates, err := vat.NewRates(vat.WithRatesClient(&staticRatesClient{data: sampleConformanceRates()}))
		if err != nil {
			t.Fatal(err)
		}
		validVies := vat.NewValidator(vat.WithViesClient(&mockViesChecker{mode: "valid"}))
		date := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)

		decision, rate, err := quoteTaxRate(ctx, validVies, rates, "NL", "BE", "BE0000000000", date)
		if err != nil || !decision.ReverseCharge || decision.ChargeVAT || rate != 0 {
			t.Fatalf("reverse charge quote = (%+v, %v, %v)", decision, rate, err)
		}

		decision, rate, err = quoteTaxRate(ctx, validVies, rates, "NL", "BE", "", date)
		if err != nil || decision.ReverseCharge || !decision.ChargeVAT || rate != 21.0 {
			t.Fatalf("destination quote = (%+v, %v, %v)", decision, rate, err)
		}
	})

	t.Run("historical rates with file cache", func(t *testing.T) {
		cachePath := filepath.Join(t.TempDir(), "vat-rates.json")
		std, red, err := lookupHistoricalRates(ctx, cachePath, &staticRatesClient{data: sampleConformanceRates()})
		if err != nil || std != 21.0 || red != 6.0 {
			t.Fatalf("historical rates = (%v, %v, %v), want (21, 6, nil)", std, red, err)
		}
	})

	t.Run("mocked VIES valid and outage", func(t *testing.T) {
		validSOAP := `<?xml version="1.0" encoding="UTF-8"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><checkVatResponse xmlns="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><countryCode>NL</countryCode><vatNumber>000000000B00</vatNumber><requestDate>` + time.Now().UTC().Format("2006-01-02") + `</requestDate><valid>true</valid></checkVatResponse></soap:Body></soap:Envelope>`
		ok, err := testViesWithMockServer(ctx, validSOAP)
		if err != nil || !ok {
			t.Fatalf("valid SOAP = (%v, %v), want (true, nil)", ok, err)
		}

		faultSOAP := `<?xml version="1.0" encoding="UTF-8"?><soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/"><soap:Body><soap:Fault><faultcode>soap:Server</faultcode><faultstring>MS_UNAVAILABLE</faultstring></soap:Fault></soap:Body></soap:Envelope>`
		ok, err = testViesWithMockServer(ctx, faultSOAP)
		if ok || !errors.Is(err, vat.ErrViesServiceUnavailable) {
			t.Fatalf("outage SOAP = (%v, %v), want (false, ErrViesServiceUnavailable)", ok, err)
		}
	})
}
