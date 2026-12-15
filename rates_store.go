package vat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// RatesSnapshot contains rate history and its cache timestamp.
// PHP equivalent: the data and file modification time used by Rates.
type RatesSnapshot struct {
	// Periods contains VAT rate periods keyed by country.
	Periods map[string][]Period
	// UpdatedAt is the time the rates were cached.
	UpdatedAt time.Time
}

// RatesStore persists VAT rate snapshots.
type RatesStore interface {
	// Load returns the cached snapshot and whether it exists. PHP equivalent: Rates::loadFromFile.
	Load(ctx context.Context) (RatesSnapshot, bool, error)
	// Save persists a snapshot. PHP equivalent: Rates::writeStorageAtomic.
	Save(ctx context.Context, snapshot RatesSnapshot) error
}

// FileRatesStore persists the PHP-compatible rates JSON format in an application-owned directory.
// PHP equivalent: the file cache in Rates.
type FileRatesStore struct {
	path     string
	maxBytes int64
}

// FileRatesStoreOption configures a FileRatesStore.
type FileRatesStoreOption func(*FileRatesStore)

// WithFileRatesMaxBytes sets the file cache size limit up to the default limit.
func WithFileRatesMaxBytes(n int64) FileRatesStoreOption {
	return func(s *FileRatesStore) { s.maxBytes = n }
}

// NewFileRatesStore configures a JSON cache at path.
// PHP equivalent: the file cache setup in Rates::__construct.
func NewFileRatesStore(path string, options ...FileRatesStoreOption) (*FileRatesStore, error) {
	if path == "" || strings.ContainsRune(path, 0) {
		return nil, fmt.Errorf("%w: invalid rates cache path", ErrInvalidConfig)
	}
	store := &FileRatesStore{path: path, maxBytes: DefaultRatesMaxResponseBytes}
	for _, opt := range options {
		if opt != nil {
			opt(store)
		}
	}
	if store.maxBytes <= 0 || store.maxBytes > DefaultRatesMaxResponseBytes {
		return nil, fmt.Errorf("%w: invalid rates cache size limit", ErrInvalidConfig)
	}
	return store, nil
}

// Load reads a snapshot. Missing, oversized, or malformed files are cache misses.
// PHP equivalent: Rates::loadFromFile.
func (s *FileRatesStore) Load(ctx context.Context) (RatesSnapshot, bool, error) {
	if err := ctx.Err(); err != nil {
		return RatesSnapshot{}, false, err
	}
	info, err := regularCacheFile(s.path)
	if err != nil || info == nil {
		return RatesSnapshot{}, false, err
	}
	if info.Size() > s.maxBytes {
		return RatesSnapshot{}, false, nil
	}
	file, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return RatesSnapshot{}, false, nil
	}
	if err != nil {
		return RatesSnapshot{}, false, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return RatesSnapshot{}, false, err
	}
	current, err := regularCacheFile(s.path)
	if err != nil {
		return RatesSnapshot{}, false, err
	}
	if current == nil || !os.SameFile(opened, current) {
		// An atomic replacement raced this read. Treat it as a miss.
		return RatesSnapshot{}, false, nil
	}
	data, err := readBounded(file, s.maxBytes)
	if errors.Is(err, ErrResponseTooLarge) {
		return RatesSnapshot{}, false, nil
	}
	if err != nil {
		return RatesSnapshot{}, false, err
	}
	periods, err := decodePeriods(data)
	if err != nil {
		return RatesSnapshot{}, false, nil
	}
	return RatesSnapshot{Periods: periods, UpdatedAt: opened.ModTime()}, true, nil
}

type jsonPeriod struct {
	EffectiveFrom string             `json:"effective_from"`
	Rates         map[string]float64 `json:"rates"`
}

// Save writes a snapshot with an atomic rename and private file permissions.
// PHP equivalent: Rates::writeStorageAtomic.
func (s *FileRatesStore) Save(ctx context.Context, snapshot RatesSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := regularCacheFile(s.path); err != nil {
		return err
	}
	entries := make(map[string][]jsonPeriod, len(snapshot.Periods))
	for country, periods := range snapshot.Periods {
		history := make([]jsonPeriod, 0, len(periods))
		for _, p := range periods {
			rates := p.Rates
			if rates == nil {
				rates = map[string]float64{}
			}
			effective := p.EffectiveFrom.Format(time.RFC3339)
			if p.DateOnly {
				effective = p.EffectiveFrom.UTC().Format(time.DateOnly)
			}
			history = append(history, jsonPeriod{EffectiveFrom: effective, Rates: rates})
		}
		entries[country] = history
	}
	payload, err := json.Marshal(entries)
	if err != nil {
		return errors.New("cannot encode VAT rate cache")
	}
	if int64(len(payload)) > s.maxBytes {
		return ErrResponseTooLarge
	}
	temp, err := os.CreateTemp(filepath.Dir(s.path), ".vat-rates-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if _, err := temp.Write(payload); err != nil {
		return err
	}
	if !snapshot.UpdatedAt.IsZero() {
		if err := os.Chtimes(temp.Name(), snapshot.UpdatedAt, snapshot.UpdatedAt); err != nil {
			return err
		}
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := regularCacheFile(s.path); err != nil {
		return err
	}
	return os.Rename(temp.Name(), s.path)
}

func regularCacheFile(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: rates cache path must be a regular file", ErrInvalidConfig)
	}
	return info, nil
}
