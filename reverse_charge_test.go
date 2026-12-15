package vat

import (
	"errors"
	"testing"
)

func TestEvaluateReverseCharge(t *testing.T) {
	cases := []struct {
		merchant, customer       string
		verified                 bool
		treatment                TaxTreatment
		reverseCharge, chargeVAT bool
	}{
		{"NL", "NL", true, TaxTreatmentDomestic, false, true},
		{"US", "US", false, TaxTreatmentDomestic, false, true},
		{"US", "NL", true, TaxTreatmentOutsideEU, false, false},
		{"NL", "US", true, TaxTreatmentExportOutsideEU, false, false},
		{"NL", "BE", true, TaxTreatmentEUReverseCharge, true, false},
		{"NL", "BE", false, TaxTreatmentEUDestinationVAT, false, true},
		{"NL", "XI", true, TaxTreatmentEUReverseCharge, true, false},
	}
	for _, tc := range cases {
		want := ReverseChargeDecision{Treatment: tc.treatment, ReverseCharge: tc.reverseCharge, ChargeVAT: tc.chargeVAT,
			MerchantCountry: tc.merchant, CustomerCountry: tc.customer}
		got, err := EvaluateReverseCharge(tc.merchant, tc.customer, tc.verified)
		if err != nil || got != want || ShouldReverseCharge(tc.merchant, tc.customer, tc.verified) != tc.reverseCharge {
			t.Errorf("EvaluateReverseCharge(%q, %q, %t) = %+v, %v, want %+v", tc.merchant, tc.customer, tc.verified, got, err, want)
		}
	}
	for _, pair := range [][2]string{{"nl", "NL"}, {"NL", "ZZ"}} {
		if _, err := EvaluateReverseCharge(pair[0], pair[1], true); !errors.Is(err, ErrInvalidCountryCode) {
			t.Errorf("invalid country error = %v", err)
		}
	}
}
