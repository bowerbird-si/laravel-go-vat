package vat

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidCountryCode indicates an unknown country code. PHP equivalent: Exception from Countries::offsetGet or Rates.
	ErrInvalidCountryCode = errors.New("invalid country code")
	// ErrInvalidVATNumber indicates malformed input to the VIES client.
	ErrInvalidVATNumber = errors.New("invalid VAT number")
	// ErrInvalidRateLevel indicates a missing rate level. PHP equivalent: InvalidArgumentException from Period::getRate.
	ErrInvalidRateLevel = errors.New("invalid VAT rate level")
	// ErrNoRateForDate indicates that no period applies on the given date. PHP equivalent: Exception from Rates.
	ErrNoRateForDate = errors.New("no VAT rate for date")
	// ErrRatesClient identifies a rates feed failure. PHP equivalent: Clients\ClientException.
	ErrRatesClient = errors.New("VAT rates client error")
	// ErrVies identifies any VIES failure. PHP equivalent: Vies\ViesException.
	ErrVies = errors.New("VIES error")
	// ErrViesServiceUnavailable identifies a transient VIES failure. PHP equivalent: Vies\ViesServiceUnavailableException.
	ErrViesServiceUnavailable = errors.New("VIES service unavailable")
	// ErrInvalidGeolocationService indicates an unknown geolocation service. PHP equivalent: InvalidArgumentException from Geolocator.
	ErrInvalidGeolocationService = errors.New("invalid geolocation service")
	// ErrInvalidConfig identifies invalid client or store configuration.
	ErrInvalidConfig = errors.New("invalid VAT configuration")
	// ErrResponseTooLarge indicates that a response exceeded its byte limit.
	ErrResponseTooLarge = errors.New("response exceeds byte limit")
)

// ViesError describes a failed verification. PHP equivalents: Vies\ViesException
// and Vies\ViesServiceUnavailableException.
type ViesError struct {
	// FaultCode is the code supplied by the SOAP service, when present.
	FaultCode string
	// FaultString is the untrusted reason supplied by the SOAP service, when present.
	FaultString string
	// StatusCode is the HTTP status, or zero when no response arrived.
	StatusCode int
	// Transient indicates whether a retry may succeed.
	Transient bool
	// Message is a local description of the failure.
	Message string
	// Err is the underlying cause, when available.
	Err error
}

// Error returns a failure description suitable for logging, omitting SOAP content.
func (e *ViesError) Error() string {
	kind := ErrVies
	if e.Transient {
		kind = ErrViesServiceUnavailable
	}
	return serviceErrorMessage(kind, e.StatusCode, e.Message)
}

// Unwrap returns the underlying cause.
func (e *ViesError) Unwrap() error { return e.Err }

// Is matches ErrVies and, for transient failures, ErrViesServiceUnavailable.
func (e *ViesError) Is(target error) bool {
	return target == ErrVies || (e.Transient && target == ErrViesServiceUnavailable)
}

// RatesClientError describes a feed or parsing failure.
// PHP equivalent: Clients\ClientException.
type RatesClientError struct {
	// StatusCode is the HTTP status, or zero when no response arrived.
	StatusCode int
	// Message is a local description of the failure.
	Message string
	// Err is the underlying cause, when available.
	Err error
}

// Error returns a failure description suitable for logging, omitting feed content.
func (e *RatesClientError) Error() string {
	return serviceErrorMessage(ErrRatesClient, e.StatusCode, e.Message)
}

// Unwrap returns the underlying cause.
func (e *RatesClientError) Unwrap() error { return e.Err }

// Is matches ErrRatesClient.
func (*RatesClientError) Is(target error) bool { return target == ErrRatesClient }

func serviceErrorMessage(kind error, status int, message string) string {
	summary := kind.Error()
	if status != 0 {
		summary = fmt.Sprintf("%s (HTTP %d)", summary, status)
	}
	if message != "" {
		summary += ": " + message
	}
	return summary
}
