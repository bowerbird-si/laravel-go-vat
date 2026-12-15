package vat

// TaxTreatment describes the VAT treatment selected by EvaluateReverseCharge.
type TaxTreatment string

const (
	// TaxTreatmentDomestic applies when both countries are the same.
	TaxTreatmentDomestic TaxTreatment = "domestic"
	// TaxTreatmentEUReverseCharge applies to a verified cross-border EU business.
	TaxTreatmentEUReverseCharge TaxTreatment = "eu_reverse_charge"
	// TaxTreatmentEUDestinationVAT applies to an unverified cross-border EU customer.
	TaxTreatmentEUDestinationVAT TaxTreatment = "eu_destination_vat"
	// TaxTreatmentExportOutsideEU applies when only the merchant is in the EU VAT area.
	TaxTreatmentExportOutsideEU TaxTreatment = "export_outside_eu"
	// TaxTreatmentOutsideEU applies to a non-domestic sale by a merchant outside the EU VAT area.
	TaxTreatmentOutsideEU TaxTreatment = "outside_eu"
)

// String returns the treatment identifier.
func (t TaxTreatment) String() string { return string(t) }

// ReverseChargeDecision describes the VAT treatment of the given sale.
type ReverseChargeDecision struct {
	// Treatment identifies the applicable rule.
	Treatment TaxTreatment
	// ReverseCharge reports whether the customer accounts for VAT.
	ReverseCharge bool
	// ChargeVAT reports whether the merchant charges VAT under these rules.
	ChargeVAT bool
	// MerchantCountry is the validated merchant country code.
	MerchantCountry string
	// CustomerCountry is the validated customer country code.
	CustomerCountry string
}

// EvaluateReverseCharge applies general EU B2B reverse-charge rules using the
// upstream 34-entry EU VAT territory list ([IsCountryCodeInEU]).
//
// Callers must pass customerVATVerified = true only after VIES verifies an
// active VAT registration that belongs to the customer and matches
// customerCountry (accounting for Greece's "EL" VAT prefix vs ISO "GR").
// Northern Ireland ("XI") is in the upstream EU list for goods under the
// Windsor Framework; cross-border services involving Northern Ireland follow
// UK rules rather than EU goods rules.
func EvaluateReverseCharge(merchantCountry, customerCountry string, customerVATVerified bool) (ReverseChargeDecision, error) {
	if !HasCountryCode(merchantCountry) || !HasCountryCode(customerCountry) {
		return ReverseChargeDecision{}, ErrInvalidCountryCode
	}
	decision := ReverseChargeDecision{MerchantCountry: merchantCountry, CustomerCountry: customerCountry}
	switch {
	case merchantCountry == customerCountry:
		decision.Treatment, decision.ChargeVAT = TaxTreatmentDomestic, true
	case !IsCountryCodeInEU(merchantCountry):
		decision.Treatment = TaxTreatmentOutsideEU
	case !IsCountryCodeInEU(customerCountry):
		decision.Treatment = TaxTreatmentExportOutsideEU
	case customerVATVerified:
		decision.Treatment, decision.ReverseCharge = TaxTreatmentEUReverseCharge, true
	default:
		decision.Treatment, decision.ChargeVAT = TaxTreatmentEUDestinationVAT, true
	}
	return decision, nil
}

// ShouldReverseCharge reports whether EvaluateReverseCharge selects reverse charge.
// An unknown country code yields false.
func ShouldReverseCharge(merchantCountry, customerCountry string, customerVATVerified bool) bool {
	decision, err := EvaluateReverseCharge(merchantCountry, customerCountry, customerVATVerified)
	return err == nil && decision.ReverseCharge
}
