package laravelvat_test

import (
	"context"
	"fmt"

	"github.com/bowerbird-si/laravel-go-vat/laravelvat"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

// ExampleNewRule checks the format of a synthetic Dutch VAT number.
func ExampleNewRule() {
	vatRule, err := laravelvat.NewRule(laravelvat.Countries("NL"))
	if err != nil {
		panic(err)
	}
	form := struct{ VATNumber string }{VATNumber: "NL000000000B00"}
	failures, err := validation.Validate(context.Background(), &form, rule.Field(&form.VATNumber, vatRule))
	fmt.Println(len(failures) == 0 && err == nil)
	// Output: true
}
