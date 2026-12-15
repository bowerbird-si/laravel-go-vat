package laravelvat

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	"go.laravel.com/cache"
)

const cacheSnapshotVersion = 1

// CacheRatesStore persists rate snapshots using Laravel's cache. Create it
// with [NewCacheRatesStore]. PHP equivalent: the persistent cache used by Rates.
type CacheRatesStore struct {
	cache     *cache.Cache
	storeName string
	key       string
	staleTTL  time.Duration
	maxBytes  int64
}

// CacheRatesStoreOption configures [NewCacheRatesStore], for example with [WithCacheKey].
type CacheRatesStoreOption func(*CacheRatesStore)

// WithCache uses the supplied cache, for example cache.New(cache.NewMemoryStore(), "").
func WithCache(c *cache.Cache) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.cache = c }
}

// WithCacheStoreName selects a named Laravel store, for example "memory".
// An explicit cache from [WithCache] takes precedence.
func WithCacheStoreName(name string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.storeName = name }
}

// WithCacheKey sets the snapshot key, which defaults to "vat:rates".
func WithCacheKey(key string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.key = key }
}

// WithStaleTTL sets the snapshot retention period, which defaults to seven days.
func WithStaleTTL(ttl time.Duration) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.staleTTL = ttl }
}

// WithMaxCacheBytes bounds the encoded snapshot size, which defaults to
// [vat.DefaultRatesMaxResponseBytes].
func WithMaxCacheBytes(n int64) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.maxBytes = n }
}

// NewCacheRatesStore creates a store. By default, Load and Save resolve the
// default cache from the Laravel application in their context.
func NewCacheRatesStore(options ...CacheRatesStoreOption) (*CacheRatesStore, error) {
	s := &CacheRatesStore{
		key: defaultRatesCacheKey, staleTTL: defaultRatesStaleTTL, maxBytes: vat.DefaultRatesMaxResponseBytes,
	}
	for _, option := range options {
		if option == nil {
			return nil, fmt.Errorf("%w: nil rates cache option", vat.ErrInvalidConfig)
		}
		option(s)
	}
	if strings.TrimSpace(s.key) == "" || s.staleTTL <= 0 || s.maxBytes <= 0 {
		return nil, fmt.Errorf("%w: rates cache requires a key, positive TTL, and positive size limit", vat.ErrInvalidConfig)
	}
	return s, nil
}

var _ vat.RatesStore = (*CacheRatesStore)(nil)

type cachedRatesSnapshot struct {
	Version   int                       `json:"version"`
	UpdatedAt time.Time                 `json:"updated_at"`
	Periods   map[string][]cachedPeriod `json:"periods"`
}

type cachedPeriod struct {
	EffectiveFrom time.Time           `json:"effective_from"`
	Rates         map[string]*float64 `json:"rates"`
}

func (s *CacheRatesStore) resolve(ctx context.Context) (c *cache.Cache, err error) {
	// Laravel's cache lookups panic on a missing scope or an unavailable named
	// store. Limit recovery to lookup so backend operation failures stay visible.
	defer func() {
		if recover() != nil {
			c = nil
			err = fmt.Errorf("%w: rates cache requires a Laravel context with an available cache store", vat.ErrInvalidConfig)
		}
	}()
	switch {
	case s.cache != nil:
		return s.cache.Resolve(ctx), nil
	case s.storeName != "":
		return cache.Use(s.storeName).Resolve(ctx), nil
	default:
		return cache.From(ctx), nil
	}
}

// Load returns the cached snapshot. Expired, malformed, and oversized entries
// are misses. PHP equivalent: Rates::loadFromFile.
func (s *CacheRatesStore) Load(ctx context.Context) (vat.RatesSnapshot, bool, error) {
	var miss vat.RatesSnapshot
	if err := ctx.Err(); err != nil {
		return miss, false, err
	}
	c, err := s.resolve(ctx)
	if err != nil {
		return miss, false, err
	}
	raw, found, err := c.Get[jsontext.Value](ctx, s.key)
	if err != nil {
		var syntax *jsontext.SyntacticError
		if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) {
			return miss, false, nil
		}
		return miss, false, err
	}
	if !found || int64(len(raw)) > s.maxBytes {
		return miss, false, nil
	}
	var entry cachedRatesSnapshot
	if json.Unmarshal(raw, &entry) != nil || entry.Version != cacheSnapshotVersion ||
		entry.UpdatedAt.IsZero() || entry.Periods == nil {
		return miss, false, nil
	}
	periods := make(map[string][]vat.Period, len(entry.Periods))
	for country, history := range entry.Periods {
		if history == nil {
			return miss, false, nil
		}
		decoded := make([]vat.Period, 0, len(history))
		for _, period := range history {
			if period.EffectiveFrom.IsZero() || period.Rates == nil {
				return miss, false, nil
			}
			rates := make(map[string]float64, len(period.Rates))
			for level, rate := range period.Rates {
				if rate == nil || !validRate(*rate) {
					return miss, false, nil
				}
				rates[level] = *rate
			}
			decoded = append(decoded, vat.Period{EffectiveFrom: period.EffectiveFrom, Rates: rates})
		}
		periods[country] = decoded
	}
	return vat.RatesSnapshot{UpdatedAt: entry.UpdatedAt, Periods: periods}, true, nil
}

// Save writes a versioned JSON snapshot with the configured TTL.
// PHP equivalent: Rates::writeStorageAtomic.
func (s *CacheRatesStore) Save(ctx context.Context, snapshot vat.RatesSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if snapshot.UpdatedAt.IsZero() || snapshot.Periods == nil {
		return errors.New("invalid VAT rates snapshot")
	}
	entry := cachedRatesSnapshot{
		Version: cacheSnapshotVersion, UpdatedAt: snapshot.UpdatedAt,
		Periods: make(map[string][]cachedPeriod, len(snapshot.Periods)),
	}
	for country, history := range snapshot.Periods {
		encoded := make([]cachedPeriod, 0, len(history))
		for _, period := range history {
			if period.EffectiveFrom.IsZero() {
				return errors.New("invalid VAT effective date")
			}
			rates := make(map[string]*float64, len(period.Rates))
			for level, rate := range period.Rates {
				if !validRate(rate) {
					return errors.New("invalid VAT rate")
				}
				rates[level] = &rate
			}
			encoded = append(encoded, cachedPeriod{EffectiveFrom: period.EffectiveFrom, Rates: rates})
		}
		entry.Periods[country] = encoded
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return errors.New("cannot encode VAT rates snapshot")
	}
	if int64(len(raw)) > s.maxBytes {
		return vat.ErrResponseTooLarge
	}
	c, err := s.resolve(ctx)
	if err != nil {
		return err
	}
	return c.Put(ctx, s.key, jsontext.Value(raw), s.staleTTL)
}

func validRate(rate float64) bool { return rate >= 0 && rate <= 100 }
