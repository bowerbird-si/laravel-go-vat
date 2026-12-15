# laravel-go-vat

<!-- kit:badges -->
[![CI](https://img.shields.io/github/actions/workflow/status/bowerbird-si/laravel-go-vat/ci.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=CI)](https://github.com/bowerbird-si/laravel-go-vat/actions/workflows/ci.yml) [![status: pre-release](https://img.shields.io/badge/status-pre--release-orange?style=flat)](#status-and-licence) [![docs](https://img.shields.io/badge/docs-guide-blue?style=flat&logo=readthedocs)](https://github.com/bowerbird-si/laravel-go-vat/blob/main/docs/index.md) [![PHP parity: full](https://img.shields.io/badge/parity-full%20%C2%B7%20234%20fixtures-brightgreen?style=flat&logo=php)](#php-parity) [![Go 1.27](https://img.shields.io/badge/Go-1.27-blue?style=flat&logo=go)](#compatibility) [![Licence: MIT AND Unicode-3.0](https://img.shields.io/badge/licence-MIT%20AND%20Unicode--3.0-blue?style=flat)](#status-and-licence)
<!-- /kit:badges -->

Go port of [`ibericode/vat`](https://github.com/ibericode/vat): EU VAT number validation, VIES verification, VAT rates, country helpers and IP geolocation for Go and Laravel for Go.

It aims to produce the same output as the PHP package on Laravel for Go, and is tested against fixtures
that PHP itself generates.

**Status:** in development, not released yet.

## Quick start

```sh
go get github.com/bowerbird-si/laravel-go-vat
```

```go
package vat_test

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-vat"
)

func Example() {
	fmt.Println(vat.ValidateVATNumberFormat("NL000000000B00"))
	fmt.Println(vat.IsCountryCodeInEU("NL"))
	fmt.Println(vat.ShouldReverseCharge("BE", "NL", false))
	// Output:
	// true
	// true
	// false
}
```

The same code is in [`example_test.go`](example_test.go); CI compiles it, and runs it when it has an `// Output:` line.

## PHP parity

<!-- kit:parity -->
Follows [ibericode/vat](https://github.com/ibericode/vat) 2.2.2 (commit `bfe46f42edf5`).

| Parity level | Abilities | Covered | Diverged | Planned | PHP fixtures | Last verified |
| --- | --- | --- | --- | --- | --- | --- |
| full | 26 | 23 | 3 | 0 | 234 | 2026-12-15 |

Every ability is listed in [`parity.toml`](https://github.com/bowerbird-si/laravel-go-vat/blob/main/parity.toml), with the tests that cover it or the reason it differs.
<!-- /kit:parity -->

## Differences from PHP

- **Read-only country registry (`countries.immutable`):** `vat.Countries` exposes read-only lookup and iteration methods that return copies rather than PHP's `ArrayAccess` mutators that throw at runtime.
- **Strict full-string VAT patterns (`validator.vat_format_trailing_newline`):** `ValidateVATNumberFormat` anchors every pattern to the exact start and end of input and rejects trailing newlines and control characters.
- **Pre-request IP validation and transport errors (`geolocation.ip_validation`):** `Geolocator.LocateIPAddress` validates inputs with `netip.ParseAddr` (rejecting zone IDs and non-IP strings) before building outbound URLs, enforces same-origin redirects, validates returned 2-letter uppercase country codes, and returns explicit Go errors on transport, cancellation, or response-size failures.
- **Direct SOAP 1.1 requests with strict verification:** `ViesClient` posts a static SOAP 1.1 XML envelope directly to the EC VIES endpoint instead of fetching and disk-caching `checkVatService.wsdl` at runtime, requires the VIES XML namespace and ASCII-only boolean/identifier normalization, verifies `<countryCode>` and `<vatNumber>` match the requested VAT number, and checks `<requestDate>` freshness on positive replies.

## Installation and configuration

```sh
go get github.com/bowerbird-si/laravel-go-vat
```

Import `github.com/bowerbird-si/laravel-go-vat` for the stdlib-only core (`Countries`, `Validator`, `ViesClient`, `Rates`, `Geolocator`, and B2B reverse-charge evaluation). Import `github.com/bowerbird-si/laravel-go-vat/laravelvat` to register `laravelvat.New()` in `laravel.Options.Packages`, back VAT rates with Laravel's cache, and attach `laravelvat.NewRule` to validated forms.

See [Getting started](docs/getting-started.md) and [Configuration](docs/configuration.md) for `VAT_*` environment variables, caching options, and security details.

## Compatibility

<!-- kit:compatibility -->
| Module | Framework | Lowest supported | Latest tested | Go |
| --- | --- | --- | --- | --- |
| `github.com/bowerbird-si/laravel-go-vat` | `go.laravel.com` v0.3.0 | v0.3.0 | v0.3.0 | 1.27 |
<!-- /kit:compatibility -->

<!-- kit:counts -->
52 tests · 234 PHP fixtures · 7 fuzz targets (counted by `kit readme`)
<!-- /kit:counts -->

<!-- kit:related -->
## Related packages

- [`laravel-rust-vat`](https://github.com/bowerbird-si/laravel-rust-vat): the Rust version of this package.
- [`laravel-go-iban`](https://github.com/bowerbird-si/laravel-go-iban) ([docs](https://oss.bowerbird.si/go-iban/)): validate and format IBAN bank account numbers.
- [`laravel-go-countries`](https://github.com/bowerbird-si/laravel-go-countries): country metadata, currencies, and Laravel validation rules.
<!-- /kit:related -->

## Contributing

Issues and pull requests are welcome, of any size: bug reports, failing test cases, docs fixes, new
features. Contributions written with AI coding agents are welcome too; please say what you checked. Run
`scripts/kit ci` before opening a pull request, and see [CONTRIBUTING.md](CONTRIBUTING.md). If you aren't
sure, open an issue first.

## Credits

Based on [ibericode/vat](https://github.com/ibericode/vat). Its licence notice is in [NOTICE](NOTICE).

## Status and licence

Maintenance status: active.

<!-- kit:licence -->
Licence: `MIT AND Unicode-3.0`. The [MIT licence](LICENSE) covers the code. See [NOTICE](NOTICE) and [LICENSES/](LICENSES/) for bundled data.
<!-- /kit:licence -->

Community package, not affiliated with Laravel.
