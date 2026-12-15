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

func ExampleValidateVATNumberFormat() {
	fmt.Println(vat.ValidateVATNumberFormat("NL000000000B00"))
	fmt.Println(vat.ValidateVATNumberFormat("NL00000000B00"))
	// Output:
	// true
	// false
}

func ExampleEvaluateReverseCharge() {
	// The verified flag is true after a successful VIES check.
	decision, err := vat.EvaluateReverseCharge("NL", "BE", true)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(decision.Treatment, decision.ReverseCharge, decision.ChargeVAT)
	// Output: eu_reverse_charge true false
}
