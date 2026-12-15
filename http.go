package vat

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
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
	client.CheckRedirect = redirect
	return endpoint, &client, nil
}

func boundedRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > 3 {
		return errors.New("redirect limit exceeded")
	}
	if req.URL.User != nil || (req.URL.Scheme != "https" && req.URL.Scheme != "http") {
		return errors.New("invalid redirect destination")
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("HTTPS downgrade rejected")
	}
	return nil
}

func readBounded(r io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if int64(len(data)) > maxBytes {
		return nil, ErrResponseTooLarge
	}
	return data, err
}
