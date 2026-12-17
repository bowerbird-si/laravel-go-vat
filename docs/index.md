# laravel-go-vat

Go port of `ibericode/vat` for EU VAT number validation, VIES verification, VAT rate lookup, country metadata, B2B reverse charge, and IP geolocation.

The root module `github.com/bowerbird-si/laravel-go-vat` uses the Go standard library only and works in any Go service, worker, or CLI. The `laravelvat` subpackage integrates with Laravel for Go v0.4.0 by adding `VAT_*` configuration, per-application services, a cache-backed rates store, and a validation rule.

## Reading order

| If you want to... | Read |
| --- | --- |
| Install the module and validate your first VAT number or rate | [Getting started](getting-started.md) |
| Configure `VAT_*` environment variables, timeouts, and caching | [Configuration](configuration.md) |
| Ship checkout rules, B2B reverse-charge invoices, and mocked tests | [Cookbook](cookbook.md) |
| Map `ibericode/vat` PHP classes and methods to Go | [Migrating from PHP](migrating-from-php.md) |
| Diagnose VIES outages, rate lookup errors, or cache issues | [Troubleshooting](troubleshooting.md) |
| Review trust boundaries, XML parsing limits, and fail-closed rules | [Security](security.md) |

Community package, not affiliated with Laravel.
