# Threat model

`laravel-go-vat` validates EU VAT numbers, verifies VAT registrations against the European Commission VIES SOAP service, fetches EU VAT rates from a remote JSON source (`ibericode/vat-rates`), resolves country metadata, evaluates B2B reverse-charge eligibility, and optionally geo-locates IP addresses through third-party HTTP services.

## Trust boundaries

| Trusted | Untrusted |
| --- | --- |
| Application configuration (`ViesClient` options, `Rates` options, `Geolocator` options, `laravelvat.Config`, `VAT_*` environment variables, merchant country code) | User-supplied VAT numbers, country codes, IP addresses, and form fields submitted in HTTP requests |
| Local application cache store (`go.laravel.com/cache`) or application-owned cache directory | Network replies from VIES (SOAP XML), remote VAT rate feeds (JSON), and IP geolocation endpoints (plain text or JSON), as well as previously written or corrupted cache files on disk |

Adversaries:

- A remote user submitting crafted VAT numbers (XML injection payloads, control characters, trailing newlines, oversized strings, or unverified format-only numbers), crafted IP addresses (URL/path/query injection or private/reserved addresses), or arbitrary form values to validation rules.
- A misbehaving, MITM'd, stalled, or compromised VIES endpoint returning SOAP faults, HTTP 5xx responses, redirects, XML external entity declarations (`<!DOCTYPE` / `<!ENTITY`), deeply nested or oversized XML, missing `<valid>` elements, or non-boolean `<valid>` values.
- A compromised or unavailable VAT rates endpoint returning oversized JSON, malformed structures, invalid dates, negative/NaN/Inf rates, or redirect chains downgrading HTTPS to HTTP.
- A malicious or compromised IP geolocation service returning oversized bodies, redirects downgrading HTTPS to HTTP, or invalid country codes.
- A local attacker or corrupt process leaving truncated, non-JSON, oversized, or symlinked cache files at the configured storage path.

## Assets

- Integrity of VAT validation and tax treatment: a VIES outage, timeout, transport error, SOAP fault, or malformed XML response must never be treated as a valid VAT number or trigger a B2B reverse-charge exemption.
- Availability and memory safety: untrusted XML, JSON, and text responses are strictly bounded in size, nesting depth, redirect hops, and total HTTP request timeout.
- Request integrity (SSRF / injection prevention): outbound VIES requests XML-escape all parameters via `encoding/xml` and reject invalid input before dialing; geolocation requests parse and validate IP addresses before constructing URLs and never concatenate raw user strings into request URLs; HTTPS endpoints never silently downgrade to HTTP on redirects.
- Confidentiality of company identifiers and internals: tests, synced conformance cases/fixtures, examples, and documentation contain only synthetic unassignable VAT numbers and synthetic/documentation/private/reserved IPs (plus the three allowlisted public IPv4 boundary values `1.0.0.0`, `172.15.255.255`, and `172.32.0.0` used in PHP parity fixtures), checked across `.go`, `.md`, `.toml`, synced conformance `.json`, and `testdata/` files by `synthetic_testdata_test.go`, while both test binaries block non-loopback dialing on `http.DefaultTransport`; raw untrusted XML/JSON payloads are not echoed back into validation errors.
- Cache file integrity: atomic temp-file-and-rename writes with `0600` permissions, bounded cache reads, and symlink checks prevent partial reads and arbitrary file clobbering.

## Threats and mitigations

| Threat | Mitigation | Where |
| --- | --- | --- |
| Fail-open VAT verification during a VIES outage, rate limit, timeout, response swap, replay, or malformed reply | Fail closed everywhere: transport errors, non-200 HTTP responses, SOAP faults (`ErrVies` / `ErrViesServiceUnavailable`), missing `<valid>` tags, non-ASCII whitespace or non-boolean `<valid>` values, missing VIES namespaces, responses whose `<countryCode>` or `<vatNumber>` does not match the requested VAT number (ASCII-normalized), and positive responses with missing, malformed, or out-of-window `<requestDate>` (default ±48 hours) return `(false, err)`. Within the allowed date window, replay protection relies on TLS authentication of the trusted HTTPS VIES endpoint. `laravelvat.Rule` with VIES verification enabled never passes validation on any error. | `vies.go`, `validator.go`, `laravelvat/rule.go` |
| XML External Entity (XXE), DTD expansion, billion-laughs, or XML injection in VIES SOAP | Outbound SOAP envelopes are marshaled with `encoding/xml` after rejecting control characters and oversized inputs. Inbound SOAP XML is scanned with `Strict = true`, an empty `Entity` map, explicit rejection of any `xml.Directive` (`<!DOCTYPE`, `<!ENTITY`), mandatory SOAP 1.1/1.2 and VIES namespaces, bounded response size (`DefaultViesMaxResponseBytes = 256 KiB`), and bounded XML nesting depth (`32`) and token count (`4096`). | `vies.go`, `fuzz_test.go` |
| Memory or goroutine exhaustion and cross-origin redirect SSRF from VIES, rates, or geolocation responses | Every outbound HTTP client enforces finite positive timeouts (default 10 s, bounded by `MaxTimeout = 5 m`), honors `context.Context` cancellation, reads bodies through `io.LimitReader(body, maxBytes+1)` failing with `ErrResponseTooLarge` on overflow, disables redirects on VIES SOAP POSTs, and restricts redirects on rates and geolocation GETs to at most 3 hops on the exact configured origin (scheme, host, and port). | `http.go`, `vies.go`, `rates_client.go`, `geolocator.go` |
| SSRF or URL/query injection via untrusted IP input to geolocation services | `Geolocator.LocateIPAddress` validates non-empty inputs with `netip.ParseAddr` (and rejects zone IDs) before constructing request URLs using canonical IP formatting and `url.PathEscape` / `url.QueryEscape`. Invalid inputs return `""` without making any outbound request. | `geolocator.go` |
| Malformed, negative, NaN/Inf, oversized, or future-dated VAT rates corrupting tax calculations or suppressing refresh | `ParseRatesResponse` and `laravelvat.CacheRatesStore` check byte limits (`DefaultRatesMaxResponseBytes = 4 MiB`) on raw bytes before JSON decoding, require valid ISO dates (`YYYY-MM-DD` or RFC3339), and enforce finite rate bounds (`0 <= rate <= 100`). `Rates` rejects future-dated snapshots (> 5 minutes ahead of the clock) so a poisoned cache cannot suppress refresh. Corrupt or oversized cache entries are treated as cache misses and never panic. Fuzz targets cover both `ParseRatesResponse` and `DecodeCachedRatesSnapshot`. | `rates_client.go`, `rates_store.go`, `rates.go`, `laravelvat/cache_store.go`, `fuzz_test.go`, `laravelvat/fuzz_test.go` |
| Partial writes or symlink attacks on the local rates cache file | `FileRatesStore` writes to a random temp file in the target directory with `0600` permissions, syncs and closes it, cleans up on failure, refuses to overwrite or read symlinks, and atomically renames into place. | `rates_store.go` |
| Trailing newline or non-ASCII bypass in VAT format validation | `ValidateVATNumberFormat` performs strict ASCII uppercasing, rejects control characters including `\n` and `\r`, and anchors every pattern to exact start/end of input (`\A...\z` / Go full-string `^...$`). | `validator.go` |
| Accidental publication of real company VAT numbers or live network calls in tests | Tests, synced conformance cases/fixtures, examples, and docs use synthetic unassignable VAT numbers (all-zero registration digits / `B00` Dutch suffixes) and synthetic/documentation/private/reserved IPs (plus the three allowlisted public IPv4 boundary values `1.0.0.0`, `172.15.255.255`, and `172.32.0.0` in PHP parity fixtures). `synthetic_testdata_test.go` scans `.go`, `.md`, `.toml`, synced conformance `.json`, and `testdata/` files (including split country/number pairs) for non-synthetic VAT numbers, non-allowlisted IPv4s, and live service URLs, and `TestMain` in both `vat` and `laravelvat` restricts `http.DefaultTransport` dialing to loopback addresses. | `synthetic_testdata_test.go`, `laravelvat/testmain_test.go` |

## Assumptions

- Applications that use `EvaluateReverseCharge` or `ShouldReverseCharge` pass `customerVATVerified = true` only after a successful VIES check (not after format-only validation).
- Operators configuring custom endpoints via `VAT_VIES_ENDPOINT` or `VAT_RATES_URL` use trusted HTTPS endpoints; insecure `http://` endpoints are rejected by default unless explicitly opted into for local testing.
- Outbound rate limiting and retry backoff around VIES `ErrViesServiceUnavailable` are orchestrated by the calling application or background job queue.

## Pre-release verification

Before releasing, run the independent `review-port` audit, the independent `gpt-6.2-astra` security review at `xhigh`, all conformance and synthetic-data scan tests, and the Go fuzz targets over their committed seed corpora.
