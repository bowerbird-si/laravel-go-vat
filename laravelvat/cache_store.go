package laravelvat

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	"go.laravel.com/cache"
	"go.laravel.com/config"
)

const cacheSnapshotVersion = 1

// CacheRatesStore persists rate snapshots using Laravel's cache. Create it
// with [NewCacheRatesStore]. PHP equivalent: the persistent cache used by Rates.
type CacheRatesStore struct {
	cache     *cache.Cache
	store     cache.Store
	storeName string
	prefix    string
	hasPrefix bool
	key       string
	staleTTL  time.Duration
	maxBytes  int64
}

// CacheRatesStoreOption configures [NewCacheRatesStore], for example with [WithCacheKey].
type CacheRatesStoreOption func(*CacheRatesStore)

// WithCache uses the supplied cache with its explicit key prefix, for example
// WithCache(cache.New(cache.NewMemoryStore(), ""), ""). Supplying prefix
// explicitly keeps raw pre-decode byte limits aligned with c's key scope.
func WithCache(c *cache.Cache, prefix string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.cache, s.store, s.prefix, s.hasPrefix = c, nil, prefix, true }
}

// WithCacheStore uses a raw [cache.Store] with prefix prepended to the snapshot
// key, enforcing [WithMaxCacheBytes] before any JSON parsing occurs.
func WithCacheStore(store cache.Store, prefix string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.store, s.cache, s.prefix, s.hasPrefix = store, nil, prefix, true }
}

// WithCacheStoreName selects a named Laravel store, for example "memory".
// An explicit cache from [WithCache] or [WithCacheStore] takes precedence.
func WithCacheStoreName(name string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.storeName = name }
}

// WithCachePrefix sets the key prefix prepended when reading or writing raw
// bytes on the underlying [cache.Store]. [Package.Register] sets this
// automatically from the application's CACHE_PREFIX configuration.
func WithCachePrefix(prefix string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.prefix, s.hasPrefix = prefix, true }
}

// WithCacheKey sets the snapshot key, which defaults to "vat:rates".
func WithCacheKey(key string) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.key = key }
}

// WithStaleTTL sets the snapshot retention period, which defaults to seven days.
func WithStaleTTL(ttl time.Duration) CacheRatesStoreOption {
	return func(s *CacheRatesStore) { s.staleTTL = ttl }
}

// WithMaxCacheBytes bounds the encoded snapshot size before JSON decoding,
// defaulting to [vat.DefaultRatesMaxResponseBytes]. Operators should also
// configure backend-level value size limits (for example Redis proto-max-bulk-len
// or database column limits) to bound raw retrieval from the store itself.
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
	DateOnly      bool                `json:"date_only,omitempty"`
	Rates         map[string]*float64 `json:"rates"`
}

func (s *CacheRatesStore) resolveStore(ctx context.Context) (store cache.Store, prefix string, err error) {
	prefix = s.prefix
	if s.store != nil {
		return s.store, prefix, nil
	}
	// Laravel's cache and config lookups panic on a missing scope or an unavailable
	// named store. Limit recovery to lookup so backend operation failures stay visible.
	defer func() {
		if recover() != nil {
			store = nil
			prefix = ""
			err = fmt.Errorf("%w: rates cache requires a Laravel context with an available cache store", vat.ErrInvalidConfig)
		}
	}()
	if !s.hasPrefix && s.cache == nil {
		prefix = config.From(ctx).Cache.Prefix
	}
	var c *cache.Cache
	switch {
	case s.cache != nil:
		c = s.cache.Resolve(ctx)
	case s.storeName != "":
		c = cache.Use(s.storeName).Resolve(ctx)
	default:
		c = cache.From(ctx)
	}
	st := c.Store()
	if st == nil {
		return nil, "", fmt.Errorf("%w: rates cache store is nil", vat.ErrInvalidConfig)
	}
	return st, prefix, nil
}

// DecodeCachedRatesSnapshot enforces maxBytes before JSON decoding and validates
// the version, timestamp, and rate bounds (0..=100, finite). Invalid or
// oversized payloads return (zero, false).
func DecodeCachedRatesSnapshot(raw []byte, maxBytes int64) (vat.RatesSnapshot, bool) {
	var miss vat.RatesSnapshot
	if len(raw) == 0 || maxBytes <= 0 || int64(len(raw)) > maxBytes {
		return miss, false
	}
	var entry cachedRatesSnapshot
	if json.Unmarshal(raw, &entry) != nil || entry.Version != cacheSnapshotVersion ||
		entry.UpdatedAt.IsZero() || entry.Periods == nil {
		return miss, false
	}
	periods := make(map[string][]vat.Period, len(entry.Periods))
	for country, history := range entry.Periods {
		if history == nil {
			return miss, false
		}
		decoded := make([]vat.Period, 0, len(history))
		for _, period := range history {
			if period.EffectiveFrom.IsZero() || period.Rates == nil {
				return miss, false
			}
			rates := make(map[string]float64, len(period.Rates))
			for level, rate := range period.Rates {
				if rate == nil || !validRate(*rate) {
					return miss, false
				}
				rates[level] = *rate
			}
			decoded = append(decoded, vat.Period{EffectiveFrom: period.EffectiveFrom, DateOnly: period.DateOnly, Rates: rates})
		}
		periods[country] = decoded
	}
	return vat.RatesSnapshot{UpdatedAt: entry.UpdatedAt, Periods: periods}, true
}

// Load reads raw bytes from the backing cache store, checks maxBytes before
// JSON decoding, and validates the snapshot. Expired, malformed, and oversized
// entries are misses. PHP equivalent: Rates::loadFromFile.
func (s *CacheRatesStore) Load(ctx context.Context) (vat.RatesSnapshot, bool, error) {
	var miss vat.RatesSnapshot
	if err := ctx.Err(); err != nil {
		return miss, false, err
	}
	store, prefix, err := s.resolveStore(ctx)
	if err != nil {
		return miss, false, err
	}
	raw, err := store.Get(ctx, prefix+s.key)
	if err != nil {
		return miss, false, err
	}
	if raw == nil {
		return miss, false, nil
	}
	snap, ok := DecodeCachedRatesSnapshot(raw, s.maxBytes)
	return snap, ok, nil
}

// Save writes a versioned JSON snapshot with the configured TTL and key prefix.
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
			encoded = append(encoded, cachedPeriod{EffectiveFrom: period.EffectiveFrom, DateOnly: period.DateOnly, Rates: rates})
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
	store, prefix, err := s.resolveStore(ctx)
	if err != nil {
		return err
	}
	return store.Put(ctx, prefix+s.key, raw, s.staleTTL)
}

func validRate(rate float64) bool { return rate >= 0 && rate <= 100 }
