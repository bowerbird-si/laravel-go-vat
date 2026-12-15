# Troubleshooting

Diagnose common VIES outages, validation rule failures, VAT rate lookup errors, and cache issues with exact Go sentinel errors and fixes.

## VIES verification returns `ErrViesServiceUnavailable`

- **Symptom:** `ValidateVATNumber` or `ViesClient.CheckVAT` returns `(false, err)` where `errors.Is(err, vat.ErrViesServiceUnavailable)` is `true`.
- **Cause:** A member-state tax node is temporarily down or throttling requests (`MS_UNAVAILABLE`, `SERVICE_UNAVAILABLE`, `TIMEOUT`, `MS_MAX_CONCURRENT_REQ`, `GLOBAL_MAX_CONCURRENT_REQ`, `IP_BLOCKED`), the VIES endpoint returned HTTP 429/502/503/504, or the HTTP request timed out.
- **Fix:** Never treat this error as a valid VAT number. Retry with exponential backoff (for example in a queued job), or return a temporary error to the user. In `laravelvat.NewRule`, add `laravelvat.PropagateViesErrors()` if your handler needs to inspect `vat.ErrViesServiceUnavailable` directly instead of receiving a validation failure.

## VIES verification fails with `VIES response VAT identifier mismatch`

- **Symptom:** `ViesClient.GetInfo` or `CheckVAT` fails with `vat.ErrVies` and message `VIES response VAT identifier mismatch` against a local mock or proxy.
- **Cause:** The SOAP `<checkVatResponse>` returned `<valid>true</valid>` with missing or different `<countryCode>` / `<vatNumber>` elements.
- **Fix:** Ensure your test server or proxy echoes the requested `<countryCode>` and `<vatNumber>` inside `<checkVatResponse>`.

## Greek VAT numbers fail validation with `GR` prefix

- **Symptom:** `ValidateVATNumberFormat("GR000000000")` returns `false` or `laravelvat.Countries("GR")` returns `vat.ErrInvalidCountryCode`.
- **Cause:** The EU VIES registry uses `EL` for Greek VAT numbers rather than the ISO 3166-1 alpha-2 country code `GR`.
- **Fix:** Pass `EL` as the VAT number prefix (`EL000000000`) and in `laravelvat.Countries("EL")`. Continue using `GR` with `vat.HasCountryCode("GR")`, `vat.IsCountryCodeInEU("GR")`, and `rates.GetRateForCountry(ctx, "GR")`.

## `laravelvat.NewRule(laravelvat.VerifyExistence())` fails outside a Laravel request

- **Symptom:** Calling `rule.Validate(context.Background(), field)` rejects a syntactically valid VAT number or returns `VAT verification requires a VIES client`.
- **Cause:** `VerifyExistence()` resolves the VIES client from the registered `laravelvat` service on `ctx` when no explicit client was supplied, and fails closed if none is available.
- **Fix:** Run validation with a context carrying a booted Laravel application that registered `laravelvat.New()`, or pass an explicit client via `laravelvat.WithViesClient(client)`.

## `GetRateForCountryOnDate` returns `ErrNoRateForDate` or `ErrInvalidRateLevel`

- **Symptom:** Lookup fails with `vat.ErrNoRateForDate` or `vat.ErrInvalidRateLevel`.
- **Cause:** `ErrNoRateForDate` means the requested date precedes the earliest period in the rates feed for that country. `ErrInvalidRateLevel` means that country's active period does not define the requested level (for example `super_reduced` or `parking`, which only some member states have).
- **Fix:** Inspect the error with `errors.Is` and fall back to `vat.RateStandard` or report the unsupported historical date to the caller.

## Plain `http://` endpoint rejected with `ErrInvalidConfig`

- **Symptom:** `NewViesClient`, `NewIbericodeRatesClient`, `NewGeolocator`, or `laravelvat.Package.Register` fails with `vat.ErrInvalidConfig`.
- **Cause:** All outbound HTTP clients require `https://` endpoints by default.
- **Fix:** Use an `https://` URL in production. In tests targeting a local `httptest.Server`, opt in explicitly with `vat.AllowInsecureViesHTTP()`, `vat.AllowInsecureRatesHTTP()`, or `vat.AllowInsecureGeolocationHTTP()` (or the matching boolean fields on `laravelvat.Config`).

## `FileRatesStore` refuses to read or write a cache path

- **Symptom:** `FileRatesStore.Load` or `Save` returns `vat.ErrInvalidConfig`.
- **Cause:** The configured path points to a symlink, directory, or non-regular file.
- **Fix:** Point `WithStoragePath` / `VAT_RATES_STORAGE_PATH` at a regular file inside an application-owned directory, never at a symlink or shared `/tmp` directory.
