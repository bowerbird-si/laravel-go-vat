package vat

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"
)

const (
	// RateStandard is the standard VAT rate level. PHP equivalent: Rates::RATE_STANDARD.
	RateStandard = "standard"
	// RateReduced is the reduced rate level from the Ibericode feed.
	RateReduced = "reduced"
	// RateReduced1 is the first reduced rate level from the Ibericode feed.
	RateReduced1 = "reduced1"
	// RateReduced2 is the second reduced rate level from the Ibericode feed.
	RateReduced2 = "reduced2"
	// RateSuperReduced is the super-reduced rate level from the Ibericode feed.
	RateSuperReduced = "super_reduced"
	// RateParking is the parking rate level from the Ibericode feed.
	RateParking = "parking"
	// DefaultRatesRefreshInterval is the default cache freshness period.
	// PHP equivalent: the refresh interval in Rates::__construct.
	DefaultRatesRefreshInterval = 12 * time.Hour

	maxCacheFutureSkew = 5 * time.Minute
)

// Period contains rate levels effective starting at a given instant or calendar date.
// PHP equivalent: Period.
type Period struct {
	// EffectiveFrom is the start of the period. PHP equivalent: Period::getEffectiveFrom.
	EffectiveFrom time.Time
	// DateOnly reports whether EffectiveFrom came from a date-only string ("YYYY-MM-DD")
	// rather than an explicit timestamp.
	DateOnly bool
	// Rates maps levels to rate percentages. PHP equivalent: Period::getRates.
	Rates map[string]float64
}

// GetRate returns the percentage for level. PHP equivalent: Period::getRate.
func (p Period) GetRate(level string) (float64, error) {
	rate, ok := p.Rates[level]
	if !ok {
		return 0, ErrInvalidRateLevel
	}
	return rate, nil
}

// Clone returns a period with an independent rate map.
func (p Period) Clone() Period {
	p.Rates = maps.Clone(p.Rates)
	return p
}

// Rates loads and caches VAT rate history. Construct it with NewRates.
// PHP equivalent: Rates.
type Rates struct {
	mu       sync.RWMutex
	periods  map[string][]Period
	loadedAt time.Time
	loading  chan struct{}
	clock    func() time.Time
	interval time.Duration
	store    RatesStore
	client   RatesClient
}

type ratesConfig struct {
	path     string
	store    RatesStore
	client   RatesClient
	interval time.Duration
	clock    func() time.Time
}

// RatesOption configures Rates.
type RatesOption func(*ratesConfig)

// WithStoragePath caches rates at path. An empty path disables persistence.
// PHP equivalent: the storagePath parameter of Rates::__construct.
func WithStoragePath(path string) RatesOption {
	return func(cfg *ratesConfig) { cfg.path, cfg.store = path, nil }
}

// WithRatesStore uses a custom cache store in place of a storage path.
func WithRatesStore(store RatesStore) RatesOption {
	return func(cfg *ratesConfig) { cfg.store, cfg.path = store, "" }
}

// WithRefreshInterval sets the cache freshness period. A nonpositive interval
// makes a new Rates instance attempt a refresh even when the file is fresh.
// PHP equivalent: the refreshInterval parameter of Rates::__construct.
func WithRefreshInterval(d time.Duration) RatesOption {
	return func(cfg *ratesConfig) { cfg.interval = d }
}

// WithRatesClient sets the rate feed client. A nil client selects the default.
// PHP equivalent: the client parameter of Rates::__construct.
func WithRatesClient(client RatesClient) RatesOption {
	return func(cfg *ratesConfig) { cfg.client = client }
}

// WithClock sets the clock for cache age and the current date.
func WithClock(now func() time.Time) RatesOption {
	return func(cfg *ratesConfig) { cfg.clock = now }
}

// NewRates configures VAT rate lookup. PHP equivalent: Rates::__construct.
func NewRates(options ...RatesOption) (*Rates, error) {
	cfg := ratesConfig{interval: DefaultRatesRefreshInterval, clock: time.Now}
	for _, opt := range options {
		if opt != nil {
			opt(&cfg)
		}
	}
	if cfg.clock == nil {
		return nil, ErrInvalidConfig
	}
	if cfg.path != "" {
		store, err := NewFileRatesStore(cfg.path)
		if err != nil {
			return nil, err
		}
		cfg.store = store
	}
	if cfg.client == nil {
		client, err := NewIbericodeRatesClient()
		if err != nil {
			return nil, err
		}
		cfg.client = client
	}
	return &Rates{clock: cfg.clock, interval: cfg.interval, store: cfg.store, client: cfg.client}, nil
}

// GetRateForCountry returns the rate effective at midnight in the clock's time zone.
// The default level is RateStandard. PHP equivalent: Rates::getRateForCountry.
func (r *Rates) GetRateForCountry(ctx context.Context, countryCode string, level ...string) (float64, error) {
	now := r.clock()
	year, month, day := now.Date()
	return r.GetRateForCountryOnDate(ctx, countryCode, time.Date(year, month, day, 0, 0, 0, 0, now.Location()), level...)
}

// GetRateForCountryOnDate returns the rate effective on date.
// The default level is RateStandard. PHP equivalent: Rates::getRateForCountryOnDate.
func (r *Rates) GetRateForCountryOnDate(ctx context.Context, countryCode string, date time.Time, level ...string) (float64, error) {
	rateLevel := RateStandard
	switch len(level) {
	case 0:
	case 1:
		rateLevel = level[0]
	default:
		return 0, ErrInvalidRateLevel
	}
	periods, err := r.load(ctx)
	if err != nil {
		return 0, err
	}
	history, ok := periods[countryCode]
	if !ok {
		return 0, ErrInvalidCountryCode
	}
	for _, period := range history {
		if dateAtOrAfter(date, period) {
			return period.GetRate(rateLevel)
		}
	}
	return 0, ErrNoRateForDate
}

func dateAtOrAfter(date time.Time, period Period) bool {
	if period.DateOnly {
		y, m, d := date.Date()
		effY, effM, effD := period.EffectiveFrom.UTC().Date()
		if y != effY {
			return y > effY
		}
		if m != effM {
			return m > effM
		}
		return d >= effD
	}
	return !date.Before(period.EffectiveFrom)
}

func (r *Rates) isFreshLocked(now time.Time) bool {
	if r.periods == nil {
		return false
	}
	age := now.Sub(r.loadedAt)
	if age < -maxCacheFutureSkew {
		return false
	}
	if r.interval <= 0 {
		return true
	}
	return age < r.interval
}

func (r *Rates) load(ctx context.Context) (map[string][]Period, error) {
	for {
		now := r.clock()
		r.mu.RLock()
		if r.isFreshLocked(now) {
			periods := r.periods
			r.mu.RUnlock()
			return periods, nil
		}
		r.mu.RUnlock()
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		r.mu.Lock()
		if r.isFreshLocked(r.clock()) {
			periods := r.periods
			r.mu.Unlock()
			return periods, nil
		}
		loading := r.loading
		if loading == nil {
			r.loading = make(chan struct{})
			existing := r.periods
			r.mu.Unlock()
			return r.loadAndPublish(ctx, existing)
		}
		r.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-loading:
		}
	}
}

func (r *Rates) loadAndPublish(ctx context.Context, existing map[string][]Period) (periods map[string][]Period, err error) {
	updatedAt := r.clock()
	defer func() {
		r.mu.Lock()
		if periods != nil {
			r.periods = periods
			r.loadedAt = updatedAt
		}
		close(r.loading)
		r.loading = nil
		r.mu.Unlock()
	}()

	var stale RatesSnapshot
	now := r.clock()
	if r.store != nil {
		if snap, found, err := r.store.Load(ctx); err == nil && found && snap.Periods != nil {
			if !snap.UpdatedAt.IsZero() && !snap.UpdatedAt.After(now.Add(maxCacheFutureSkew)) {
				age := now.Sub(snap.UpdatedAt)
				if r.interval > 0 && age >= -maxCacheFutureSkew && age < r.interval {
					updatedAt = snap.UpdatedAt
					return sortedPeriods(snap.Periods), nil
				}
				stale = snap
			}
		}
	}
	fetched, err := r.client.Fetch(ctx)
	if err != nil {
		if stale.Periods != nil {
			return sortedPeriods(stale.Periods), nil
		}
		if existing != nil {
			return existing, nil
		}
		return nil, err
	}
	updatedAt = r.clock()
	periods = sortedPeriods(fetched)
	if r.store != nil {
		_ = r.store.Save(ctx, RatesSnapshot{Periods: clonePeriods(periods), UpdatedAt: updatedAt})
	}
	return periods, nil
}

func clonePeriods(source map[string][]Period) map[string][]Period {
	result := make(map[string][]Period, len(source))
	for code, history := range source {
		periods := make([]Period, len(history))
		for i, period := range history {
			periods[i] = period.Clone()
		}
		result[code] = periods
	}
	return result
}

func sortedPeriods(source map[string][]Period) map[string][]Period {
	result := clonePeriods(source)
	for _, periods := range result {
		slices.SortStableFunc(periods, func(a, b Period) int {
			return b.EffectiveFrom.Compare(a.EffectiveFrom)
		})
	}
	return result
}
