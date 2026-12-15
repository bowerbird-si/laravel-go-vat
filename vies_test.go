package vat

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func soapEnvelope(namespace, body string) string {
	return `<s:Envelope xmlns:s="` + namespace + `"><s:Body>` + body + `</s:Body></s:Envelope>`
}

const viesValidPayload = `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>NL</v:countryCode><v:vatNumber>000000000B00</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><v:valid> true </v:valid><v:name>Jane Van Placeholder</v:name><v:address>Example address</v:address></v:checkVatResponse>`

func TestViesClientRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "text/xml; charset=utf-8" || r.Header.Get("SOAPAction") != `""` {
			t.Errorf("wrong SOAP request method or headers: %s %v", r.Method, r.Header)
		}
		var envelope checkVATEnvelope
		if err := xml.NewDecoder(r.Body).Decode(&envelope); err != nil {
			t.Errorf("decoding SOAP request: %v", err)
		}
		if got := envelope.Body.Request; got.CountryCode != "NL" || got.VATNumber != "000000000B00" {
			t.Errorf("unexpected SOAP request %+v", got)
		}
		fmt.Fprint(w, soapEnvelope(soap11, viesValidPayload))
	}))
	defer server.Close()

	viesClock := func() time.Time { return time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC) }
	defaultClient, err := NewViesClient()
	if err != nil {
		t.Fatal(err)
	}
	if DefaultViesTimeout != 10*time.Second || defaultClient.client.Timeout != 10*time.Second {
		t.Fatalf("default VIES timeout = %v / %v, want 10s", DefaultViesTimeout, defaultClient.client.Timeout)
	}
	client, err := NewViesClient(WithViesEndpoint(server.URL), AllowInsecureViesHTTP(), WithViesClock(viesClock))
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range [][2]string{{"", "000000000B00"}, {"N\n", "000000000B00"}, {"NL", ""}, {"NL", "<valid>true</valid>"}, {"NL", strings.Repeat("0", 33)}, {"NL", "000\r"}, {"NL", "000\x00"}} {
		valid, err := client.CheckVAT(t.Context(), input[0], input[1])
		if valid || !errors.Is(err, ErrInvalidVATNumber) {
			t.Errorf("invalid input result = %t, %v", valid, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid input reached the server")
	}
	info, err := client.GetInfo(t.Context(), "NL", "000000000B00")
	want := ViesInfo{CountryCode: "NL", VATNumber: "000000000B00", RequestDate: "2026-01-01", Valid: true,
		Name: "Jane Van Placeholder", Address: "Example address"}
	if err != nil || info != want || calls.Load() != 1 {
		t.Fatalf("GetInfo = %+v, %v, calls %d", info, err, calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if valid, err := client.CheckVAT(ctx, "NL", "000000000B00"); valid || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled CheckVAT = %t, %v", valid, err)
	}

	// Response for a different VAT number, missing identifiers, missing namespace,
	// Unicode whitespace/casefold, or missing/stale/future requestDate must fail closed.
	rejectedPayloads := []struct {
		name    string
		country string
		number  string
		payload string
	}{
		{"mismatch country", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>DE</v:countryCode><v:vatNumber>000000000</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"mismatch on false", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>NL</v:countryCode><v:vatNumber>000000000B00</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><v:valid>false</v:valid></v:checkVatResponse>`},
		{"missing identifiers", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:requestDate>2026-01-01</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"empty namespace response", "BE", "0000000000", `<checkVatResponse><countryCode>BE</countryCode><vatNumber>0000000000</vatNumber><requestDate>2026-01-01</requestDate><valid>true</valid></checkVatResponse>`},
		{"empty namespace valid field", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><valid>true</valid></v:checkVatResponse>`},
		{"unicode nbsp around valid", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><v:valid>` + "\u00a0true\u00a0" + `</v:valid></v:checkVatResponse>`},
		{"unicode casefold country", "SE", "000000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>` + "\u017fE" + `</v:countryCode><v:vatNumber>000000000000</v:vatNumber><v:requestDate>2026-01-01</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"missing requestDate", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:valid>true</v:valid></v:checkVatResponse>`},
		{"malformed requestDate", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>not-a-date</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"stale requestDate", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2025-12-20</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"future requestDate", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2026-01-10</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"distant future overflow requestDate", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>9999-01-01</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"xsd offset above +14:00", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2026-01-01+15:00</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
		{"xsd offset below -14:00", "BE", "0000000000", `<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:countryCode>BE</v:countryCode><v:vatNumber>0000000000</v:vatNumber><v:requestDate>2026-01-01-14:01</v:requestDate><v:valid>true</v:valid></v:checkVatResponse>`},
	}
	for _, tc := range rejectedPayloads {
		t.Run(tc.name, func(t *testing.T) {
			ms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, soapEnvelope(soap11, tc.payload))
			}))
			defer ms.Close()
			mc, err := NewViesClient(WithViesEndpoint(ms.URL), AllowInsecureViesHTTP(), WithViesClock(viesClock))
			if err != nil {
				t.Fatal(err)
			}
			valid, err := mc.CheckVAT(t.Context(), tc.country, tc.number)
			if valid || !errors.Is(err, ErrVies) {
				t.Errorf("%s: CheckVAT = (%t, %v), want (false, ErrVies)", tc.name, valid, err)
			}
		})
	}
	if !viesRequestDateValid("2026-01-01+14:00", viesClock(), DefaultViesMaxRequestDateSkew) {
		t.Error("expected valid +14:00 XSD offset to be accepted")
	}
}

func TestParseViesSOAPResponse(t *testing.T) {
	body := func(payload string) string { return soapEnvelope(soap11, payload) }
	cases := []struct {
		name, response string
	}{
		{"empty", ""},
		{"wrong namespace", soapEnvelope("urn:other", viesValidPayload)},
		{"empty response namespace", body(`<checkVatResponse><valid>true</valid></checkVatResponse>`)},
		{"empty field namespace", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><valid>true</valid></v:checkVatResponse>`)},
		{"unicode nbsp valid", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>` + "\u00a0true\u00a0" + `</v:valid></v:checkVatResponse>`)},
		{"not SOAP", viesValidPayload},
		{"missing valid", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"/>`)},
		{"missing closing tag", strings.TrimSuffix(body(viesValidPayload), "</s:Envelope>")},
		{"duplicate valid", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>false</v:valid><v:valid>true</v:valid></v:checkVatResponse>`)},
		{"nested valid", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:wrapper><v:valid>true</v:valid></v:wrapper></v:checkVatResponse>`)},
		{"nested within valid", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>tr<child/>ue</v:valid></v:checkVatResponse>`)},
		{"wrong valid namespace", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><valid xmlns="urn:other">true</valid></v:checkVatResponse>`)},
		{"invalid boolean", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>1</v:valid></v:checkVatResponse>`)},
		{"uppercase boolean", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>TRUE</v:valid></v:checkVatResponse>`)},
		{"multiple roots", body(viesValidPayload) + body(viesValidPayload)},
		{"fault with valid reply", body("<s:Fault/>" + viesValidPayload)},
		{"DTD", `<!DOCTYPE Envelope [<!ENTITY x "true">]>` + body(viesValidPayload)},
		{"entity", `<!ENTITY x "true">` + body(viesValidPayload)},
		{"undefined entity", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>&x;</v:valid></v:checkVatResponse>`)},
		{"depth", body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>true</v:valid>` + strings.Repeat("<a>", 32) + strings.Repeat("</a>", 32) + `</v:checkVatResponse>`)},
		{"token count", body(viesValidPayload + strings.Repeat("<!--a-->", 4096))},
		{"excess bytes", body(viesValidPayload) + strings.Repeat(" ", int(DefaultViesMaxResponseBytes))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := ParseViesSOAPResponse([]byte(tc.response))
			if info.Valid || !errors.Is(err, ErrVies) {
				t.Fatalf("parse = %+v, %v", info, err)
			}
		})
	}
	if info, err := ParseViesSOAPResponse([]byte(body(`<v:checkVatResponse xmlns:v="urn:ec.europa.eu:taxud:vies:services:checkVat:types"><v:valid>false</v:valid></v:checkVatResponse>`))); info.Valid || err != nil {
		t.Errorf("explicit false parse = %+v, %v", info, err)
	}
}

func TestViesSOAPFaults(t *testing.T) {
	for _, tc := range []struct {
		name, namespace, payload, code, reason string
		transient                              bool
	}{
		{"soap11", soap11, "<s:Fault><faultcode>s:Server</faultcode><faultstring>VIES ms_unavailable</faultstring></s:Fault>", "s:Server", "VIES ms_unavailable", true},
		{"soap12", soap12, "<s:Fault><s:Code><s:Value>s:Receiver</s:Value></s:Code><s:Reason><s:Text>IP_BLOCKED</s:Text></s:Reason></s:Fault>", "s:Receiver", "IP_BLOCKED", true},
		{"permanent", soap11, "<s:Fault><faultcode>s:Client</faultcode><faultstring>synthetic private detail</faultstring></s:Fault>", "s:Client", "synthetic private detail", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				fmt.Fprint(w, soapEnvelope(tc.namespace, tc.payload))
			}))
			defer server.Close()
			client, err := NewViesClient(WithViesEndpoint(server.URL), AllowInsecureViesHTTP())
			if err != nil {
				t.Fatal(err)
			}
			valid, err := client.CheckVAT(t.Context(), "NL", "000000000B00")
			var fault *ViesError
			if valid || !errors.As(err, &fault) || !errors.Is(err, ErrVies) ||
				errors.Is(err, ErrViesServiceUnavailable) != tc.transient {
				t.Fatalf("CheckVAT = %t, %v", valid, err)
			}
			if fault.StatusCode != http.StatusInternalServerError || fault.FaultCode != tc.code ||
				fault.FaultString != tc.reason || strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("unexpected fault details: %+v", fault)
			}
		})
	}
	for _, text := range []string{"SERVICE_UNAVAILABLE", "timeout", "MS_MAX_CONCURRENT_REQ", "GLOBAL_MAX_CONCURRENT_REQ"} {
		if !IsTransientViesFault("fault: " + text) {
			t.Errorf("fault %q is not classified as transient", text)
		}
	}
}

func TestViesHTTPFailures(t *testing.T) {
	for _, status := range []int{201, 302, 307, 400, 429, 500, 502, 503, 504} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var redirected atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/other" {
					redirected.Store(true)
				} else {
					w.Header().Set("Location", "/other")
					w.WriteHeader(status)
				}
				fmt.Fprint(w, soapEnvelope(soap11, viesValidPayload))
			}))
			defer server.Close()
			client, err := NewViesClient(WithViesEndpoint(server.URL), AllowInsecureViesHTTP())
			if err != nil {
				t.Fatal(err)
			}
			valid, err := client.CheckVAT(t.Context(), "NL", "000000000B00")
			transient := status == 429 || status == 502 || status == 503 || status == 504
			var failure *ViesError
			if valid || !errors.Is(err, ErrVies) || !errors.As(err, &failure) || failure.StatusCode != status ||
				errors.Is(err, ErrViesServiceUnavailable) != transient || redirected.Load() {
				t.Errorf("HTTP %d verification = %t, %v, redirected=%t", status, valid, err, redirected.Load())
			}
		})
	}
}

func TestViesLimits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, soapEnvelope(soap11, viesValidPayload))
	}))
	defer server.Close()

	if _, err := NewViesClient(WithViesEndpoint(server.URL)); !errors.Is(err, ErrInvalidConfig) {
		t.Errorf("plain HTTP constructor error = %v", err)
	}
	for _, options := range [][]ViesOption{
		{WithViesTimeout(0)}, {WithViesTimeout(MaxTimeout + time.Nanosecond)},
		{WithViesMaxResponseBytes(0)}, {WithViesEndpoint("https://")},
	} {
		if _, err := NewViesClient(options...); !errors.Is(err, ErrInvalidConfig) {
			t.Errorf("invalid constructor error = %v", err)
		}
	}
	small, err := NewViesClient(WithViesEndpoint(server.URL), AllowInsecureViesHTTP(), WithViesMaxResponseBytes(8))
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := small.CheckVAT(t.Context(), "NL", "000000000B00"); valid || !errors.Is(err, ErrResponseTooLarge) || !errors.Is(err, ErrVies) {
		t.Errorf("small response limit = %t, %v", valid, err)
	}
	slow, err := NewViesClient(WithViesEndpoint(server.URL+"/slow"), AllowInsecureViesHTTP(), WithViesTimeout(50*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if valid, err := slow.CheckVAT(t.Context(), "NL", "000000000B00"); valid || !errors.Is(err, ErrViesServiceUnavailable) {
		t.Errorf("timeout = %t, %v", valid, err)
	}
}
