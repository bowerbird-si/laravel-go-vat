package vat

import (
	"bytes"
	"encoding/xml"
	"math"
	"strings"
	"testing"
)

func FuzzParseViesSOAPResponse(f *testing.F) {
	for _, seed := range []string{
		soapEnvelope(soap11, viesValidPayload),
		soapEnvelope(soap12, "<checkVatResponse><valid>false</valid></checkVatResponse>"),
		soapEnvelope(soap11, "<checkVatResponse/>"),
		soapEnvelope(soap11, "<s:Fault><faultstring>MS_UNAVAILABLE</faultstring></s:Fault>"),
		`<!DOCTYPE Envelope [<!ENTITY x "true">]>` + soapEnvelope(soap11, viesValidPayload),
		"<malformed>",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		info, err := ParseViesSOAPResponse(data)
		if err != nil && info.Valid {
			t.Fatal("malformed SOAP verified a registration")
		}
		if err != nil {
			return
		}

		// Independently check the token stream for directives, and inspect
		// the immediate SOAP Body children for faults and the validity field.
		dec := xml.NewDecoder(bytes.NewReader(data))
		for {
			token, err := dec.Token()
			if err != nil {
				break
			}
			if _, ok := token.(xml.Directive); ok {
				t.Fatal("accepted a directive")
			}
		}
		var envelope struct {
			Body struct {
				Fault    *struct{} `xml:"Fault"`
				Response struct {
					Valid *string `xml:"valid"`
				} `xml:"checkVatResponse"`
			} `xml:"Body"`
		}
		if err := xml.Unmarshal(data, &envelope); err != nil || envelope.Body.Fault != nil {
			t.Fatal("accepted malformed XML or a SOAP fault")
		}
		if info.Valid && (envelope.Body.Response.Valid == nil || strings.TrimSpace(*envelope.Body.Response.Valid) != "true") {
			t.Fatal("verified a registration without a true validity field")
		}
	})
}

func FuzzParseRatesResponse(f *testing.F) {
	f.Add([]byte(syntheticRatesFeed))
	f.Add([]byte(`{"items":{"NL":[{"effective_from":"2019-01-01","rates":{"standard":-1}}]}}`))
	f.Add([]byte(`{"items":null}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		periods, _ := ParseRatesResponse(data)
		for _, history := range periods {
			for _, period := range history {
				for _, value := range period.Rates {
					if value < 0 || value > 100 || math.IsNaN(value) || math.IsInf(value, 0) {
						t.Errorf("accepted invalid rate %g", value)
					}
				}
			}
		}
	})
}

func FuzzParseIP2CResponse(f *testing.F) {
	f.Add([]byte("1;NL;NLD;Netherlands"))
	f.Add([]byte("1;ZZ;ZZZ;Unknown"))
	f.Add([]byte(""))
	f.Fuzz(func(t *testing.T, data []byte) {
		assertGeolocationCode(t, ParseIP2CResponse(data))
	})
}

func FuzzParseIP2CountryResponse(f *testing.F) {
	f.Add([]byte(`{"countryCode":"NL"}`))
	f.Add([]byte(`{"countryCode":"ZZ"}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		assertGeolocationCode(t, ParseIP2CountryResponse(data))
	})
}

func assertGeolocationCode(t *testing.T, code string) {
	t.Helper()
	if code != "" && (len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' || code == "ZZ") {
		t.Errorf("accepted invalid geolocation code %q", code)
	}
}

func FuzzValidateVATNumberFormat(f *testing.F) {
	for _, seed := range []string{"NL000000000B00", "DK00 00 00 00", "XI000 0000 00 000", "GR000000000", "DE000000000\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if ValidateVATNumberFormat(input) && strings.ContainsFunc(input, func(r rune) bool { return r < ' ' || r > '~' }) {
			t.Fatal("accepted VAT input with a control character or non-ASCII text")
		}
	})
}

func FuzzValidateIPAddress(f *testing.F) {
	for _, seed := range []string{"192.0.2.1", "2001:db8::1", "2001:db8::1%test", "192.0.2.1\n", "2001:db8::192.0.2.1"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if ValidateIPAddress(input) && strings.ContainsFunc(input, func(r rune) bool { return r <= ' ' || r > '~' || r == '%' }) {
			t.Fatal("accepted IP input with a control character, whitespace, non-ASCII text or a zone")
		}
	})
}
