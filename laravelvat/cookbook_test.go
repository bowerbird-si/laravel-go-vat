package laravelvat_test

import (
	"context"
	"testing"
	"time"

	vat "github.com/bowerbird-si/laravel-go-vat"
	"github.com/bowerbird-si/laravel-go-vat/laravelvat"
	laravel "go.laravel.com"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type cookbookCheckoutForm struct {
	VATNumber string `json:"vat_number"`
}

func (f *cookbookCheckoutForm) Rules() validation.Rules {
	vatRule, err := laravelvat.NewRule(laravelvat.EUMemberOnly())
	if err != nil {
		panic(err)
	}
	return validation.For(f,
		rule.Field(&f.VATNumber, rule.Required, vatRule),
	)
}

type cookbookBillingForm struct {
	Country   string `json:"country"`
	VATNumber string `json:"vat_number"`
}

func (f *cookbookBillingForm) Rules() validation.Rules {
	vatRule, err := laravelvat.NewRule(
		laravelvat.EUMemberOnly(),
		laravelvat.VerifyExistence(),
		laravelvat.Message("The :attribute could not be verified as an active EU VAT number."),
	)
	if err != nil {
		panic(err)
	}
	return validation.For(f,
		rule.Field(&f.Country, rule.Required),
		rule.Field(&f.VATNumber, rule.Required, vatRule),
	)
}

type cookbookViesStub struct {
	valid bool
	err   error
}

func (s cookbookViesStub) CheckVAT(context.Context, string, string) (bool, error) {
	return s.valid, s.err
}

func TestCookbookFormsAndPackage(t *testing.T) {
	ctx := t.Context()

	t.Run("getting started checkout form", func(t *testing.T) {
		form := &cookbookCheckoutForm{VATNumber: "NL000000000B00"}
		if failures, err := validation.Validate(ctx, form); err != nil || len(failures) != 0 {
			t.Fatalf("expected valid EU VAT number, got failures=%v err=%v", failures, err)
		}
		nonMember := &cookbookCheckoutForm{VATNumber: "EU000000000"}
		if failures, err := validation.Validate(ctx, nonMember); err != nil || len(failures) == 0 {
			t.Fatalf("expected EU OSS prefix to fail EUMemberOnly, got failures=%v err=%v", failures, err)
		}
	})

	t.Run("billing form with app VIES client", func(t *testing.T) {
		t.Setenv("APP_ENV", "testing")
		t.Setenv("CACHE_STORE", "memory")
		app, err := laravel.New(laravel.Options{
			Packages: []laravel.Package{
				laravelvat.New(func(cfg *laravelvat.Config) {
					cfg.ViesTimeout = 5 * time.Second
					cfg.RatesCacheStore = "memory"
					cfg.RatesCacheKey = "billing:vat-rates"
					cfg.RatesRefreshInterval = 6 * time.Hour
					cfg.ViesClient = cookbookViesStub{valid: true}
				}),
			},
		})
		if err != nil {
			t.Fatalf("laravel.New: %v", err)
		}
		appCtx := app.Context(ctx)

		form := &cookbookBillingForm{Country: "NL", VATNumber: "NL000000000B00"}
		if failures, err := validation.Validate(appCtx, form); err != nil || len(failures) != 0 {
			t.Fatalf("expected valid billing form, got failures=%v err=%v", failures, err)
		}
	})

	t.Run("billing form fails closed on VIES outage", func(t *testing.T) {
		t.Setenv("APP_ENV", "testing")
		t.Setenv("CACHE_STORE", "memory")
		app, err := laravel.New(laravel.Options{
			Packages: []laravel.Package{
				laravelvat.New(func(cfg *laravelvat.Config) {
					cfg.ViesClient = cookbookViesStub{err: vat.ErrViesServiceUnavailable}
				}),
			},
		})
		if err != nil {
			t.Fatalf("laravel.New: %v", err)
		}
		appCtx := app.Context(ctx)

		form := &cookbookBillingForm{Country: "NL", VATNumber: "NL000000000B00"}
		if failures, err := validation.Validate(appCtx, form); err != nil || len(failures) == 0 {
			t.Fatalf("expected billing form to fail closed on VIES outage, got failures=%v err=%v", failures, err)
		}
	})
}
