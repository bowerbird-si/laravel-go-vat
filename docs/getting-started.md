# Getting started

Install `laravel-go-vat`, validate EU VAT numbers and reverse-charge rules with the stdlib-only core package, and register the Laravel for Go adapter.

## Prerequisites

- Go 1.27 or newer
- Laravel for Go v0.4.0 when importing the `laravelvat` adapter

## Install

```shellscript
go get github.com/bowerbird-si/laravel-go-vat
```

## Validate format and reverse charge in plain Go

The root `vat` package needs no framework and makes no network requests for format checks, country lookups, or reverse-charge decisions:

```go
package main

import (
	"fmt"

	"github.com/bowerbird-si/laravel-go-vat"
)

func main() {
	fmt.Println(vat.ValidateVATNumberFormat("NL000000000B00"))
	fmt.Println(vat.IsCountryCodeInEU("NL"))

	// Unverified cross-border EU customer (destination VAT applies until VIES confirms a matching VAT number).
	decision, err := vat.EvaluateReverseCharge("NL", "BE", false)
	if err != nil {
		panic(err)
	}
	fmt.Println(decision.Treatment, decision.ReverseCharge, decision.ChargeVAT)
}
```

Output:

```text
true
true
eu_destination_vat false true
```

## Register the Laravel for Go adapter

Add `laravelvat.New()` to `laravel.Options.Packages` so your application loads `VAT_*` environment settings, backs VAT rates with Laravel's cache, and exposes `laravelvat.Rule` for form validation:

```go
app, err := laravel.New(laravel.Options{
	Packages: []laravel.Package{
		laravelvat.New(),
	},
})
```

Attach `laravelvat.NewRule` to any request struct field using `validation.For` and `rule.Field`:

```go
type CheckoutForm struct {
	VATNumber string `json:"vat_number"`
}

func (f *CheckoutForm) Rules() validation.Rules {
	vatRule, err := laravelvat.NewRule(laravelvat.EUMemberOnly())
	if err != nil {
		panic(err)
	}
	return validation.For(f,
		rule.Field(&f.VATNumber, rule.Required, vatRule),
	)
}
```

Pass `laravelvat.VerifyExistence()` to `laravelvat.NewRule` when the form should also confirm the VAT number against VIES using the application's registered client.

## Next

- Configure environment variables and cache storage in [Configuration](configuration.md).
- Follow end-to-end checkout, historical rate, and testing patterns in [Cookbook](cookbook.md).
- Review differences from `ibericode/vat` in [Migrating from PHP](migrating-from-php.md).
