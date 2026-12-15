package vat

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultViesEndpoint is the VIES SOAP service endpoint. PHP equivalent: the service in Vies\Client's WSDL.
	DefaultViesEndpoint = "https://ec.europa.eu/taxation_customs/vies/services/checkVatService"
	// DefaultViesTimeout is the VIES request timeout. PHP equivalent: the default timeout in Vies\Client.
	DefaultViesTimeout = 10 * time.Second
	// DefaultViesMaxResponseBytes is the default VIES response byte limit.
	DefaultViesMaxResponseBytes int64 = 256 * 1024
	// DefaultViesMaxRequestDateSkew is the maximum allowed difference between a positive
	// VIES response's requestDate and the client clock.
	DefaultViesMaxRequestDateSkew = 48 * time.Hour
	// MaxViesRequestDateSkew is the upper bound for WithViesMaxRequestDateSkew.
	MaxViesRequestDateSkew = 7 * 24 * time.Hour
	// MaxTimeout is the largest supported HTTP timeout for the package's clients.
	MaxTimeout = 5 * time.Minute

	soap11        = "http://schemas.xmlsoap.org/soap/envelope/"
	soap12        = "http://www.w3.org/2003/05/soap-envelope"
	viesNamespace = "urn:ec.europa.eu:taxud:vies:services:checkVat:types"
)

var viesDatePattern = regexp.MustCompile(`\A([0-9]{4}-[0-9]{2}-[0-9]{2})(Z|[+-](?:(?:0[0-9]|1[0-3]):[0-5][0-9]|14:00))?\z`)

// ViesInfo holds the result of a VIES registration lookup.
// PHP equivalent: the object returned by Vies\Client::getInfo.
type ViesInfo struct {
	// CountryCode is the country prefix returned by VIES. PHP equivalent: countryCode.
	CountryCode string
	// VATNumber is the registration body returned by VIES. PHP equivalent: vatNumber.
	VATNumber string
	// RequestDate is the date returned by VIES. PHP equivalent: requestDate.
	RequestDate string
	// Valid is the registration status. PHP equivalent: valid.
	Valid bool
	// Name is the registered business name, when supplied. PHP equivalent: name.
	Name string
	// Address is the registered business address, when supplied. PHP equivalent: address.
	Address string
}

// ViesClient verifies VAT registrations using SOAP. PHP equivalent: Vies\Client.
// Use NewViesClient to construct it.
type ViesClient struct {
	endpoint           string
	client             *http.Client
	maxBytes           int64
	clock              func() time.Time
	maxRequestDateSkew time.Duration
}

type viesConfig struct {
	http               httpConfig
	clock              func() time.Time
	maxRequestDateSkew time.Duration
}

// ViesOption configures a ViesClient.
type ViesOption func(*viesConfig)

// WithViesEndpoint overrides the VIES SOAP endpoint.
func WithViesEndpoint(rawURL string) ViesOption {
	return func(cfg *viesConfig) { cfg.http.endpoint = rawURL }
}

// AllowInsecureViesHTTP allows a configured plain HTTP endpoint.
func AllowInsecureViesHTTP() ViesOption {
	return func(cfg *viesConfig) { cfg.http.allowHTTP = true }
}

// WithViesTimeout sets the total request timeout.
// PHP equivalent: the timeout parameter of Vies\Client::__construct.
func WithViesTimeout(d time.Duration) ViesOption {
	return func(cfg *viesConfig) { cfg.http.timeout = d }
}

// WithViesMaxResponseBytes sets the response byte limit.
func WithViesMaxResponseBytes(n int64) ViesOption {
	return func(cfg *viesConfig) { cfg.http.maxBytes = n }
}

// WithViesHTTPClient uses a copy of client with the configured timeout and VIES redirect policy.
func WithViesHTTPClient(client *http.Client) ViesOption {
	return func(cfg *viesConfig) { cfg.http.client = client }
}

// WithViesClock sets the clock used to validate VIES requestDate freshness on positive verdicts.
func WithViesClock(now func() time.Time) ViesOption {
	return func(cfg *viesConfig) { cfg.clock = now }
}

// WithViesMaxRequestDateSkew sets the maximum allowed difference between a positive
// VIES response's requestDate and the client clock (default 48h, max 7d).
func WithViesMaxRequestDateSkew(d time.Duration) ViesOption {
	return func(cfg *viesConfig) { cfg.maxRequestDateSkew = d }
}

// NewViesClient configures a SOAP client that refuses redirects.
// PHP equivalent: Vies\Client::__construct.
func NewViesClient(options ...ViesOption) (*ViesClient, error) {
	cfg := viesConfig{
		http:               httpConfig{endpoint: DefaultViesEndpoint, timeout: DefaultViesTimeout, maxBytes: DefaultViesMaxResponseBytes},
		clock:              time.Now,
		maxRequestDateSkew: DefaultViesMaxRequestDateSkew,
	}
	for _, opt := range options {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.clock == nil {
		return nil, fmt.Errorf("%w: VIES clock must not be nil", ErrInvalidConfig)
	}
	if cfg.maxRequestDateSkew <= 0 || cfg.maxRequestDateSkew > MaxViesRequestDateSkew {
		return nil, fmt.Errorf("%w: VIES request date skew must be positive and at most %s", ErrInvalidConfig, MaxViesRequestDateSkew)
	}
	endpoint, client, err := cfg.http.build(func(*http.Request, []*http.Request) error {
		// Keep the original reply available for status and SOAP fault handling.
		return http.ErrUseLastResponse
	})
	if err != nil {
		return nil, err
	}
	return &ViesClient{
		endpoint:           endpoint.String(),
		client:             client,
		maxBytes:           cfg.http.maxBytes,
		clock:              cfg.clock,
		maxRequestDateSkew: cfg.maxRequestDateSkew,
	}, nil
}

var defaultViesClient = sync.OnceValue(func() *ViesClient {
	client, err := NewViesClient()
	if err != nil {
		panic(err) // The default configuration is constant.
	}
	return client
})

type checkVATEnvelope struct {
	XMLName xml.Name     `xml:"http://schemas.xmlsoap.org/soap/envelope/ Envelope"`
	Body    checkVATBody `xml:"http://schemas.xmlsoap.org/soap/envelope/ Body"`
}

type checkVATBody struct {
	Request checkVATRequest `xml:"urn:ec.europa.eu:taxud:vies:services:checkVat:types checkVat"`
}

type checkVATRequest struct {
	CountryCode string `xml:"countryCode"`
	VATNumber   string `xml:"vatNumber"`
}

func validViesInput(countryCode, vatNumber string) bool {
	if !isCountryCode(countryCode) || len(vatNumber) == 0 || len(vatNumber) > 32 ||
		vatNumber[0] == ' ' || vatNumber[len(vatNumber)-1] == ' ' {
		return false
	}
	for i := range len(vatNumber) {
		b := vatNumber[i]
		if b != ' ' && !(b >= '0' && b <= '9') && !(b >= 'A' && b <= 'Z') && !(b >= 'a' && b <= 'z') {
			return false
		}
	}
	return true
}

func isCountryCode(code string) bool {
	return len(code) == 2 && code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z'
}

// CheckVAT reports the result of the registration check. Any failure returns false.
// PHP equivalent: Vies\Client::checkVat.
func (c *ViesClient) CheckVAT(ctx context.Context, countryCode, vatNumber string) (bool, error) {
	info, err := c.GetInfo(ctx, countryCode, vatNumber)
	return info.Valid, err
}

// GetInfo checks a country prefix and registration body against VIES.
// PHP equivalent: Vies\Client::getInfo.
func (c *ViesClient) GetInfo(ctx context.Context, countryCode, vatNumber string) (ViesInfo, error) {
	if !validViesInput(countryCode, vatNumber) {
		return ViesInfo{}, &ViesError{Message: "invalid request parameters", Err: ErrInvalidVATNumber}
	}
	payload, err := xml.Marshal(checkVATEnvelope{Body: checkVATBody{
		Request: checkVATRequest{CountryCode: countryCode, VATNumber: vatNumber},
	}})
	if err != nil {
		return ViesInfo{}, &ViesError{Message: "cannot encode request", Err: err}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return ViesInfo{}, &ViesError{Message: "cannot create request", Err: err}
	}
	req.Header.Set("Content-Type", "text/xml; charset=utf-8")
	req.Header.Set("SOAPAction", `""`)
	resp, err := c.client.Do(req)
	if err != nil {
		return ViesInfo{}, &ViesError{Message: "request failed", Err: err, Transient: isTimeout(err)}
	}
	defer resp.Body.Close()

	status := resp.StatusCode
	transient := status == http.StatusBadGateway || status == http.StatusServiceUnavailable ||
		status == http.StatusGatewayTimeout || status == http.StatusTooManyRequests
	data, err := readBounded(resp.Body, c.maxBytes)
	if err != nil {
		return ViesInfo{}, &ViesError{StatusCode: status, Message: "cannot read response", Err: err, Transient: transient || isTimeout(err)}
	}
	info, parseErr := parseViesSOAPResponse(data)
	if parseErr != nil && (status == http.StatusOK || parseErr.FaultCode != "" || parseErr.FaultString != "") {
		parseErr.StatusCode = status
		parseErr.Transient = parseErr.Transient || transient
		return ViesInfo{}, parseErr
	}
	if status != http.StatusOK {
		return ViesInfo{}, &ViesError{StatusCode: status, Message: "unexpected HTTP status", Transient: transient}
	}
	if !viesResponseMatches(info, countryCode, vatNumber) {
		return ViesInfo{}, &ViesError{StatusCode: status, Message: "VIES response VAT identifier mismatch"}
	}
	if info.Valid && !viesRequestDateValid(info.RequestDate, c.clock(), c.maxRequestDateSkew) {
		return ViesInfo{}, &ViesError{StatusCode: status, Message: "missing, malformed, or stale VIES request date"}
	}
	return info, nil
}

func viesResponseMatches(info ViesInfo, countryCode, vatNumber string) bool {
	respCountry := asciiUpper(trimASCII(info.CountryCode))
	respNumber := normalizeViesNumber(info.VATNumber)
	reqCountry := asciiUpper(trimASCII(countryCode))
	reqNumber := normalizeViesNumber(vatNumber)
	if info.Valid {
		return respCountry == reqCountry && respNumber == reqNumber
	}
	if respCountry != "" && respCountry != reqCountry {
		return false
	}
	if respNumber != "" && respNumber != reqNumber {
		return false
	}
	return true
}

func normalizeViesNumber(number string) string {
	return strings.ReplaceAll(asciiUpper(trimASCII(number)), " ", "")
}

func viesRequestDateValid(raw string, now time.Time, maxSkew time.Duration) bool {
	reqDate, ok := parseViesRequestDate(raw)
	if !ok {
		return false
	}
	return !reqDate.Before(now.Add(-maxSkew)) && !reqDate.After(now.Add(maxSkew))
}

func parseViesRequestDate(raw string) (time.Time, bool) {
	trimmed := trimASCII(raw)
	matches := viesDatePattern.FindStringSubmatch(trimmed)
	if matches == nil {
		return time.Time{}, false
	}
	datePart, tzPart := matches[1], matches[2]
	if tzPart == "" || tzPart == "Z" {
		t, err := time.Parse(time.DateOnly, datePart)
		return t, err == nil
	}
	t, err := time.Parse("2006-01-02T15:04:05Z07:00", datePart+"T00:00:00"+tzPart)
	return t, err == nil
}

func isTimeout(err error) bool {
	var timeout net.Error
	return errors.As(err, &timeout) && timeout.Timeout()
}

// IsTransientViesFault reports whether faultString contains a retryable VIES fault code.
// PHP equivalent: Vies\ViesServiceUnavailableException::isTransientFault.
func IsTransientViesFault(faultString string) bool {
	upper := asciiUpper(faultString)
	for _, code := range [...]string{
		"MS_UNAVAILABLE", "SERVICE_UNAVAILABLE", "TIMEOUT",
		"MS_MAX_CONCURRENT_REQ", "GLOBAL_MAX_CONCURRENT_REQ", "IP_BLOCKED",
	} {
		if strings.Contains(upper, code) {
			return true
		}
	}
	return false
}

// ParseViesSOAPResponse decodes a bounded SOAP reply or returns a ViesError.
// PHP equivalent: SOAP response handling in Vies\Client::getInfo and ::checkVat.
func ParseViesSOAPResponse(data []byte) (ViesInfo, error) {
	if int64(len(data)) > DefaultViesMaxResponseBytes {
		return ViesInfo{}, &ViesError{Message: "cannot read response", Err: ErrResponseTooLarge}
	}
	info, err := parseViesSOAPResponse(data)
	if err != nil {
		return ViesInfo{}, err
	}
	return info, nil
}

func parseViesSOAPResponse(data []byte) (ViesInfo, *ViesError) {
	const maxDepth, maxTokens = 32, 4096
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	dec.Strict = true
	dec.Entity = map[string]string{}
	var path []xml.Name
	fields := make(map[string]string)
	var field string
	var value strings.Builder
	var envelope, body, header bool
	var payload string

	malformed := &ViesError{Message: "malformed SOAP response"}
	for count := 0; ; count++ {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil || count >= maxTokens {
			return ViesInfo{}, malformed
		}
		switch token := token.(type) {
		case xml.Directive:
			return ViesInfo{}, &ViesError{Message: "XML directives are forbidden"}
		case xml.ProcInst:
			if count != 0 || token.Target != "xml" {
				return ViesInfo{}, malformed
			}
		case xml.StartElement:
			if len(path) == maxDepth || field != "" {
				return ViesInfo{}, malformed
			}
			path = append(path, token.Name)
			switch len(path) {
			case 1:
				if envelope || token.Name.Local != "Envelope" || (token.Name.Space != soap11 && token.Name.Space != soap12) {
					return ViesInfo{}, malformed
				}
				envelope = true
			case 2:
				if token.Name.Space != path[0].Space || body {
					return ViesInfo{}, malformed
				}
				switch token.Name.Local {
				case "Body":
					body = true
				case "Header":
					if header {
						return ViesInfo{}, malformed
					}
					header = true
				default:
					return ViesInfo{}, malformed
				}
			case 3:
				if path[1].Local != "Body" {
					continue
				}
				if payload != "" {
					return ViesInfo{}, malformed
				}
				switch {
				case token.Name.Local == "Fault" && token.Name.Space == path[0].Space:
					payload = "Fault"
				case token.Name.Local == "checkVatResponse" && viesFieldNamespace(token.Name.Space):
					payload = "checkVatResponse"
				default:
					return ViesInfo{}, malformed
				}
			default:
				field = viesResponseField(path)
				if field == "invalid" {
					return ViesInfo{}, malformed
				}
				if field != "" {
					if _, exists := fields[field]; exists {
						return ViesInfo{}, malformed
					}
				}
			}
		case xml.EndElement:
			if field != "" {
				fields[field] = value.String()
				value.Reset()
				field = ""
			}
			path = path[:len(path)-1]
		case xml.CharData:
			if field != "" {
				value.Write(token)
			} else if (len(path) < 3 || (len(path) == 3 && path[1].Local == "Body")) && len(bytes.Trim(token, " \t\n\r")) != 0 {
				return ViesInfo{}, malformed
			}
		}
	}
	if payload == "Fault" {
		code, reason := trimASCII(fields["faultcode"]), trimASCII(fields["faultstring"])
		return ViesInfo{}, &ViesError{FaultCode: code, FaultString: reason, Message: "SOAP fault",
			Transient: IsTransientViesFault(code) || IsTransientViesFault(reason)}
	}
	valid := trimASCII(fields["valid"])
	if payload != "checkVatResponse" || (valid != "true" && valid != "false") {
		return ViesInfo{}, &ViesError{Message: "missing or invalid SOAP validity field"}
	}
	return ViesInfo{
		CountryCode: fields["countryCode"], VATNumber: fields["vatNumber"], RequestDate: fields["requestDate"],
		Valid: valid == "true", Name: fields["name"], Address: fields["address"],
	}, nil
}

func viesFieldNamespace(namespace string) bool {
	return namespace == viesNamespace
}

func viesResponseField(path []xml.Name) string {
	if path[1].Local != "Body" {
		return ""
	}
	name := path[len(path)-1]
	if path[2].Local == "checkVatResponse" && len(path) == 4 {
		switch name.Local {
		case "countryCode", "vatNumber", "requestDate", "valid", "name", "address":
			if !viesFieldNamespace(name.Space) {
				return "invalid"
			}
			return name.Local
		}
	}
	if path[2].Local == "Fault" {
		if path[0].Space == soap11 && len(path) == 4 && (name.Space == "" || name.Space == soap11) {
			if name.Local == "faultcode" || name.Local == "faultstring" {
				return name.Local
			}
		}
		if path[0].Space == soap12 && len(path) == 5 && path[3].Space == soap12 && name.Space == soap12 {
			switch {
			case path[3].Local == "Code" && name.Local == "Value":
				return "faultcode"
			case path[3].Local == "Reason" && name.Local == "Text":
				return "faultstring"
			}
		}
	}
	return ""
}
