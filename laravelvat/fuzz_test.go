package laravelvat_test

import (
	"math"
	"strings"
	"testing"

	"github.com/bowerbird-si/laravel-go-vat/laravelvat"
)

func FuzzDecodeCachedRatesSnapshot(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[{"effective_from":"2019-01-01T00:00:00Z","rates":{"standard":21,"reduced":9}}]}}`),
		[]byte(`{"version":2,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[]}}`),
		[]byte(`{"version":1,"updated_at":"0001-01-01T00:00:00Z","periods":{"NL":[]}}`),
		[]byte(`{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[{"effective_from":"2019-01-01T00:00:00Z","rates":{"standard":-1}}]}}`),
		[]byte(`{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[{"effective_from":"2019-01-01T00:00:00Z","rates":{"standard":101}}]}}`),
		[]byte(`{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":null}}`),
		[]byte(`{"version":1,"updated_at":"2026-01-01T00:00:00Z","periods":{"NL":[{"effective_from":"2019-01-01T00:00:00Z","rates":{"standard":null}}]}}`),
		[]byte(`not json`),
		[]byte(``),
		[]byte(strings.Repeat("[", 4096)),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	const maxBytes = 1024
	f.Fuzz(func(t *testing.T, data []byte) {
		snap, ok := laravelvat.DecodeCachedRatesSnapshot(data, maxBytes)
		if int64(len(data)) > maxBytes && ok {
			t.Fatalf("oversized cache payload (%d > %d) decoded", len(data), maxBytes)
		}
		if !ok {
			return
		}
		if snap.UpdatedAt.IsZero() {
			t.Fatal("decoded snapshot has zero UpdatedAt")
		}
		for _, periods := range snap.Periods {
			for _, p := range periods {
				if p.EffectiveFrom.IsZero() {
					t.Fatal("decoded period has zero EffectiveFrom")
				}
				for _, rate := range p.Rates {
					if rate < 0 || rate > 100 || math.IsNaN(rate) || math.IsInf(rate, 0) {
						t.Fatalf("decoded invalid rate %v", rate)
					}
				}
			}
		}
	})
}
