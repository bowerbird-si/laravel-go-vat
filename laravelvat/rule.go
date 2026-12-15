package laravelvat

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	vat "github.com/bowerbird-si/laravel-go-vat"
	"go.laravel.com/validation"
)

// DefaultValidationMessage is the fallback template for a VAT rule failure.
const DefaultValidationMessage = "The :attribute must be a valid VAT number."

// Rule validates a VAT number. Its zero value checks format only.
// PHP equivalent: Validator::validateVatNumberFormat, with optional VIES verification.
type Rule struct {
	countries       map[string]struct{}
	message         string
	vies            vat.ViesChecker
	verifyExistence bool
	propagateErrors bool
	euMemberOnly    bool
}

var _ validation.Rule = Rule{}

// RuleOption configures [NewRule], for example with [EUMemberOnly].
type RuleOption interface{ apply(*Rule) error }

type ruleOption func(*Rule) error

func (option ruleOption) apply(rule *Rule) error { return option(rule) }

// NewRule builds an immutable rule. For example, NewRule(Countries("NL"))
// checks the format and requires a Dutch VAT number.
func NewRule(options ...RuleOption) (Rule, error) {
	rule := Rule{}
	for _, option := range options {
		if option == nil {
			return Rule{}, errors.New("nil VAT rule option")
		}
		if err := option.apply(&rule); err != nil {
			return Rule{}, err
		}
	}
	return rule, nil
}

// VerifyExistence requires a positive VIES verdict from an explicit client
// or the VAT package in the validation context.
func VerifyExistence() RuleOption {
	return ruleOption(func(rule *Rule) error {
		rule.verifyExistence = true
		return nil
	})
}

// WithViesClient enables existence verification using client, for example a
// [*vat.ViesClient] configured for a local proxy.
func WithViesClient(client vat.ViesChecker) RuleOption {
	return ruleOption(func(rule *Rule) error {
		if client == nil || isTypedNil(client) {
			return errors.New("VAT rule requires a non-nil VIES client")
		}
		rule.vies = client
		rule.verifyExistence = true
		return nil
	})
}

// PropagateViesErrors returns sanitized VIES errors to the caller. An outage
// matches [vat.ErrViesServiceUnavailable]. Other errors match [vat.ErrVies].
func PropagateViesErrors() RuleOption {
	return ruleOption(func(rule *Rule) error {
		rule.propagateErrors = true
		return nil
	})
}

// Countries restricts the rule to one or more VAT prefixes, for example "BE"
// and "NL". Codes are case-insensitive. Greece's VAT prefix is "EL".
// Multiple Countries options intersect their sets.
func Countries(codes ...string) RuleOption {
	captured := append([]string(nil), codes...)
	return ruleOption(func(rule *Rule) error {
		if len(captured) == 0 {
			return errors.New("VAT country filter requires at least one prefix")
		}
		allowed := make(map[string]struct{}, len(captured))
		for _, prefix := range captured {
			code := strings.ToUpper(prefix)
			switch code {
			case "AT", "BE", "BG", "CY", "CZ", "DE", "DK", "EE", "EL", "ES",
				"EU", "FI", "FR", "HR", "HU", "IE", "IT", "LT", "LU", "LV",
				"MT", "NL", "PL", "PT", "RO", "SE", "SI", "SK", "XI":
			default:
				return vat.ErrInvalidCountryCode
			}
			if _, found := rule.countries[code]; rule.countries == nil || found {
				allowed[code] = struct{}{}
			}
		}
		rule.countries = allowed
		return nil
	})
}

// EUMemberOnly accepts VAT prefixes from EU member states and Northern
// Ireland ("XI"), excluding the OSS/MOSS prefix "EU".
func EUMemberOnly() RuleOption {
	return ruleOption(func(rule *Rule) error {
		rule.euMemberOnly = true
		return nil
	})
}

// Message overrides the rule failure template, for example "Check the :attribute.".
func Message(template string) RuleOption {
	return ruleOption(func(rule *Rule) error {
		if strings.TrimSpace(template) == "" {
			return errors.New("VAT rule message is blank")
		}
		rule.message = template
		return nil
	})
}

// Validate checks a Laravel field's VAT number, such as the synthetic
// "NL000000000B00". VIES verification fails closed if enabled.
func (rule Rule) Validate(ctx context.Context, field validation.Field) error {
	value := reflect.ValueOf(field.Value)
	if value.Kind() != reflect.String {
		return rule.failure(ctx)
	}
	country, number, ok := vat.SplitVATNumber(value.String())
	if !ok || (rule.euMemberOnly && country == "EU") {
		return rule.failure(ctx)
	}
	if _, allowed := rule.countries[country]; rule.countries != nil && !allowed {
		return rule.failure(ctx)
	}
	if !rule.verifyExistence {
		return nil
	}
	client := rule.vies
	if client == nil {
		if svc := tryServiceFrom(ctx); svc != nil {
			client = svc.vies
		}
	}
	if client == nil {
		if rule.propagateErrors {
			return fmt.Errorf("VAT verification requires a VIES client: %w", vat.ErrVies)
		}
		return rule.failure(ctx)
	}
	valid, err := client.CheckVAT(ctx, country, number)
	if err != nil && rule.propagateErrors {
		if errors.Is(err, vat.ErrViesServiceUnavailable) {
			return fmt.Errorf("VAT verification failed: %w", vat.ErrViesServiceUnavailable)
		}
		return fmt.Errorf("VAT verification failed: %w", vat.ErrVies)
	}
	if err != nil || !valid {
		return rule.failure(ctx)
	}
	return nil
}

func (rule Rule) failure(ctx context.Context) error {
	message := rule.message
	if message == "" {
		message = DefaultValidationMessage
		if svc := tryServiceFrom(ctx); svc != nil {
			message = svc.config.Message
		}
	}
	return &validation.Failure{Rule: "vat", Message: message}
}

func isTypedNil(value any) bool {
	ref := reflect.ValueOf(value)
	switch ref.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return ref.IsNil()
	default:
		return false
	}
}
