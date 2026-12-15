# Cookbook

Task-oriented recipes for checkout VAT validation, B2B reverse-charge billing, historical rate lookups, file-backed caching, and deterministic tests without live network calls.

## Validate an EU B2B VAT number in a checkout form

**Goal:** Validate a customer's VAT number format, restrict it to EU member states, and verify registration against VIES before accepting the checkout payload.

**Setup:** Register `laravelvat.New()` on your Laravel for Go application and import `go.laravel.com/validation` and `go.laravel.com/validation/rule`.

```go
type BillingForm struct {
	Country   string `json:"country"`
	VATNumber string `json:"vat_number"`
}

func (f *BillingForm) Rules() validation.Rules {
	vatRule, err := laravelvat.NewRule(
		laravelvat.EUMemberOnly(),
		laravelvat.VerifyExistence(),
		laravelvat.Message("The :attribute could not be verified as an active EU VAT number."),
	)
	if err != nil {
		panic(err)
	}
	return validation.For(f,
		rule.Field(&f.Country, rule.Required),
		rule.Field(&f.VATNumber, rule.Required, vatRule),
	)
}
```

**How it works and pitfalls:** `EUMemberOnly()` accepts the 27 EU member-state VAT prefixes (including Greece's `EL`) and Northern Ireland (`XI`), while rejecting the non-EU OSS prefix `EU`. `VerifyExistence()` resolves the VIES client from the application context and fails closed if VIES returns an error or outage. Add `laravelvat.PropagateViesErrors()` if you want transient outages (`errors.Is(err, vat.ErrViesServiceUnavailable)`) to bubble out of `validation.Validate` so your handler can return HTTP 503 and retry later instead of a 422 validation error.

## Decide EU B2B reverse charge and compute invoice tax

**Goal:** Combine a verified VIES check with `vat.EvaluateReverseCharge` and `vat.Rates` to decide whether to apply domestic VAT, destination EU VAT, or a B2B reverse charge.

**Setup:** Requires an initialized `*vat.Validator` and `*vat.Rates` (either directly from package `vat` or from `laravelvat.ValidatorFrom(ctx)` and `laravelvat.RatesFrom(ctx)`).

```go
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
```

**How it works and pitfalls:** Establish `customerCountry` from your application's place-of-supply rules (billing address, shipping destination, or evidence rules for digital services) and verify that `customerVAT`'s prefix matches `customerCountry` (mapping ISO `GR` to Greece's `EL` VAT prefix) before treating VIES verification as proof for that customer. Never pass `verified = true` from `ValidateVATNumberFormat` alone. Note also that `EvaluateReverseCharge` uses the upstream 34-entry EU territory list, where Northern Ireland (`XI`) is treated as EU for goods under the Windsor Framework; cross-border services involving Northern Ireland follow UK rules instead. If VIES returns an error (`errors.Is(err, vat.ErrViesServiceUnavailable)`), abort or retry the quote instead of assuming reverse charge applies.

## Look up historical and reduced VAT rates with an application-owned file cache

**Goal:** Use the stdlib-only core package in a worker or CLI to query historical rates and keep working during an upstream feed outage.

**Setup:** Choose an application-owned directory such as `storage/vat-rates.json` (never a shared `/tmp` path).

```go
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
```

**How it works and pitfalls:** `FileRatesStore` writes JSON snapshots to a private `0600` temporary file in the same directory, syncs it, and renames it atomically into place. If the cache file is expired and the remote feed fails, `vat.Rates` serves the stale snapshot rather than failing the request. If the file is missing or corrupt and the remote feed also fails, `GetRateForCountryOnDate` returns an error matching `vat.ErrRatesClient`.

## Test VIES validation and outages without live network calls

**Goal:** Exercise valid, invalid, and transient VIES outage paths in unit and integration tests using synthetic VAT numbers and a local `httptest.Server`.

**Setup:** Use provably synthetic all-zero VAT numbers (`NL000000000B00`, `DE000000000`) and enable `vat.AllowInsecureViesHTTP()` only against your local `httptest.Server`.

```go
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
```

**How it works and pitfalls:** Your mock SOAP reply must include the VIES XML namespace (`urn:ec.europa.eu:taxud:vies:services:checkVat:types`), matching `<countryCode>NL</countryCode>` and `<vatNumber>000000000B00</vatNumber>` elements, and a current `<requestDate>` (within 48 hours of the client clock by default) whenever `<valid>true</valid>` is returned. To test transient outages, return a SOAP `<Fault>` with `<faultstring>MS_UNAVAILABLE</faultstring>` and assert `errors.Is(err, vat.ErrViesServiceUnavailable)`.
