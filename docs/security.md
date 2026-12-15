# Security

Trust boundaries, network response limits, XML parsing safeguards, fail-closed verification rules, and application responsibilities for `laravel-go-vat`.

## Trust boundaries

`laravel-go-vat` treats all user-supplied VAT numbers, country codes, and IP addresses as untrusted input, and treats all replies from VIES (SOAP XML), the remote VAT rates feed (JSON), IP geolocation endpoints, and on-disk or shared caches as untrusted data. See the full [threat model](../design/threat-model.md) for the threat table and mitigations.

## What the package enforces

- **Fail-closed VIES verification:** Network errors, timeouts, redirects, non-200 HTTP responses, SOAP faults, missing `<valid>` elements, non-boolean `<valid>` values, and `<countryCode>`/`<vatNumber>` identifier mismatches always return `(false, err)`. `laravelvat.Rule` with VIES verification enabled never passes validation on an error.
- **XML parser hardening:** Outbound SOAP envelopes are encoded with `encoding/xml` after rejecting control characters and oversized inputs. Inbound SOAP XML uses `Strict = true` with an empty `Entity` map, explicitly rejects `xml.Directive` (`<!DOCTYPE`, `<!ENTITY`), requires the SOAP 1.1 or 1.2 envelope and VIES namespaces, enforces a `256 KiB` default byte cap (`ErrResponseTooLarge`), and bounds XML nesting depth (`32`) and token count (`4096`).
- **Bounded HTTP and TLS defaults:** VIES, rates, and geolocation clients enforce finite timeouts (default `10s`, maximum `5m`), reject non-`https://` endpoints unless explicitly opted into in Go code, disable redirects on VIES SOAP POSTs, and cap GET redirects at 3 hops while rejecting HTTPS-to-HTTP downgrades.
- **Strict rates validation and safe caching:** Both `ParseRatesResponse` and `laravelvat.CacheRatesStore` bound payload sizes (`4 MiB` default), require valid dates, and reject negative, NaN, infinite, or `> 100` rate percentages. `FileRatesStore` refuses symlinks and writes atomically via a private `0600` temp file in the target directory.
- **Pre-request IP validation:** `Geolocator.LocateIPAddress` validates inputs with `netip.ParseAddr` (rejecting zone IDs and arbitrary strings) before building any outbound URL, preventing path or query injection.
- **Sanitized errors and logs:** Raw SOAP XML and JSON payloads are not included in validation failures or error strings. `laravelvat.Config.String` and `LogValue` format only non-sensitive timeouts and limits.

## What your application must still do

- **Require VIES verification before granting reverse charge:** Pass `customerVATVerified = true` to `vat.EvaluateReverseCharge` or `vat.ShouldReverseCharge` only after `ValidateVATNumber` or `ViesClient.CheckVAT` returned `(true, nil)` — never from `ValidateVATNumberFormat` alone.
- **Rate-limit and queue VIES calls:** Protect public checkout or signup forms with rate limiting and handle `vat.ErrViesServiceUnavailable` with bounded retries rather than synchronous tight loops.
- **Use an application-owned cache directory:** When using `FileRatesStore` instead of Laravel's cache, place the file inside a private application directory (for example `storage/vat-rates.json`), never in `/tmp`.
- **Keep synthetic data in tests:** Do not commit real company VAT numbers to test suites or fixtures.

## Reporting vulnerabilities

Report security vulnerabilities privately following the [security policy](../SECURITY.md).
