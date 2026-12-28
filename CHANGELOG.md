# Changelog

All notable changes to this package. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow the package standards'
versioning rules: while the version is `0.x`, a minor release may break, a patch never does.

## [Unreleased]

## [0.3.0] - 2026-12-28

Requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.7.0 (was v0.4.0).

### Migration from 0.2

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-vat v0.2.0
    go.laravel.com v0.4.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.7.0 github.com/bowerbird-si/laravel-go-vat@v0.3.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-vat v0.3.0
    go.laravel.com v0.7.0
)
```

No package API changes are needed.

## [0.2.0] - 2026-12-17

Requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Changed

- **Breaking:** requires `go.laravel.com` v0.4.0 (was v0.3.0).

### Migration from 0.1

Before, your application's `go.mod` listed:

```go
require (
    github.com/bowerbird-si/laravel-go-vat v0.1.1
    go.laravel.com v0.3.0
)
```

Update both dependencies:

```sh
go get go.laravel.com@v0.4.0 github.com/bowerbird-si/laravel-go-vat@v0.2.0
go mod tidy
```

After, your `go.mod` should list:

```go
require (
    github.com/bowerbird-si/laravel-go-vat v0.2.0
    go.laravel.com v0.4.0
)
```

No package API changes are needed.

## [0.1.1] - 2026-12-15

### Changed

- Reworded the `geolocation.ip_validation` and `validator.vat_format_trailing_newline` divergence notes in `parity.toml` to neutral descriptions of Go's behaviour.

## [0.1.0] - 2026-12-15

Requires `go.laravel.com` v0.3.0 when using the `laravelvat` adapter (the root `vat` package uses the Go standard library only).

### Added

- Standard-library-only `vat` core package porting `ibericode/vat` v2.2.2:
  - 250 country names (ISO 3166-1 alpha-2 plus `XI`) and the upstream 34-entry EU VAT territory list (`Countries`).
  - EU VAT number format validation across 29 member-state and territory prefixes, country code validation, and public IPv4/IPv6 validation (`Validator`).
  - Fail-closed VIES SOAP 1.1 verification (`ViesClient`) with XML directive rejection, mandatory VIES namespace enforcement, ASCII-only normalization, `<countryCode>`/`<vatNumber>` response binding, `<requestDate>` freshness checks, and transient fault classification (`ErrViesServiceUnavailable`).
  - Historical and current EU VAT rates (`Rates`, `IbericodeRatesClient`, `FileRatesStore`) with date-only calendar-day matching across time zones, bounded same-origin HTTP fetching, atomic `0600` JSON file caching, future-timestamp rejection, and stale-while-error fallback.
  - IP geolocation (`Geolocator`, `IP2CClient`, `IP2CountryClient`) with pre-request IP validation and same-origin redirects.
  - EU B2B reverse-charge helpers (`EvaluateReverseCharge`, `ShouldReverseCharge`).
- `laravelvat` Laravel for Go v0.3.0 adapter with `VAT_*` environment configuration (`Config`), `laravel.Package` registration (`Package`), a cache-backed rates store enforcing pre-decode byte limits and `CACHE_PREFIX` scoping (`CacheRatesStore`), and a fail-closed validation rule (`Rule`).
- Conformance suite verified against 234 PHP 8.4.27 fixtures (23 covered, 3 diverged, 0 planned — `full` parity), seven Go fuzz targets, synthetic test-data scanner, threat model, and user documentation.
