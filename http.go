package vat

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type httpConfig struct {
	endpoint  string
	allowHTTP bool
	timeout   time.Duration
	maxBytes  int64
	client    *http.Client
}

func (cfg httpConfig) build(redirect func(*http.Request, []*http.Request) error) (*url.URL, *http.Client, error) {
	endpoint, err := url.Parse(cfg.endpoint)
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" ||
		(endpoint.Scheme != "https" && !(endpoint.Scheme == "http" && cfg.allowHTTP)) {
		return nil, nil, fmt.Errorf("%w: invalid HTTP endpoint", ErrInvalidConfig)
	}
	if cfg.timeout <= 0 || cfg.timeout > MaxTimeout {
		return nil, nil, fmt.Errorf("%w: timeout must be greater than zero and at most %s", ErrInvalidConfig, MaxTimeout)
	}
	if cfg.maxBytes <= 0 || cfg.maxBytes == math.MaxInt64 {
		return nil, nil, fmt.Errorf("%w: invalid response byte limit", ErrInvalidConfig)
	}
	client := http.Client{}
	if cfg.client != nil {
		client = *cfg.client
	}
	client.Timeout = cfg.timeout
	if redirect != nil {
		client.CheckRedirect = redirect
	} else {
		client.CheckRedirect = sameOriginRedirect(endpoint)
	}
	return endpoint, &client, nil
}

func sameOriginRedirect(origin *url.URL) func(*http.Request, []*http.Request) error {
	originScheme := asciiLower(origin.Scheme)
	originHost := asciiLower(origin.Hostname())
	originPort := effectivePort(originScheme, origin.Port())

	return func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 {
			return errors.New("redirect limit exceeded")
		}
		if req.URL == nil || req.URL.User != nil {
			return errors.New("invalid redirect destination")
		}
		rawHost := req.URL.Hostname()
		if !isASCII(rawHost) {
			return errors.New("non-ASCII redirect host rejected")
		}
		scheme := asciiLower(req.URL.Scheme)
		host := asciiLower(rawHost)
		port := effectivePort(scheme, req.URL.Port())
		if scheme != originScheme || host != originHost || port != originPort {
			return errors.New("cross-origin redirect rejected")
		}
		return nil
	}
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] > 0x7f {
			return false
		}
	}
	return true
}

func asciiLower(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			if b.Len() == 0 {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c + ('a' - 'A'))
		} else if b.Len() > 0 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}

func effectivePort(scheme, port string) string {
	if port != "" {
		return port
	}
	switch scheme {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func readBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if int64(len(data)) > maxBytes {
		return nil, ErrResponseTooLarge
	}
	return data, err
}

func trimASCII(s string) string {
	start := 0
	for start < len(s) && isASCIIWhitespace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isASCIIWhitespace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func asciiUpper(s string) string {
	var b strings.Builder
	for i := range len(s) {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			if b.Len() == 0 {
				b.Grow(len(s))
				b.WriteString(s[:i])
			}
			b.WriteByte(c - ('a' - 'A'))
		} else if b.Len() > 0 {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return s
	}
	return b.String()
}
