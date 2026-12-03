package backend

import (
	"errors"
	"slices"
	"testing"
)

func TestCurrencyReadKeepsVerifiedRowsWhenOtherResourcesAreUnavailable(t *testing.T) {
	unavailable := errCurrencyValueUnavailable
	got, err := readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		if def.ID == "rupies" || def.ID == "msp" {
			return CurrencyInfo{ID: def.ID, Value: 0}, nil
		}
		return CurrencyInfo{}, unavailable
	})
	if err != nil {
		t.Fatalf("verified rows were lost: %v", err)
	}
	var ids []string
	for _, item := range got {
		ids = append(ids, item.ID)
		if item.Value != 0 {
			t.Fatalf("actual zero changed: %+v", item)
		}
	}
	if !slices.Equal(ids, []string{"rupies", "msp"}) {
		t.Fatalf("expected only verified currency rows, got %v", ids)
	}
}

func TestCurrencyReadWithoutAnyVerifiedRowsReturnsError(t *testing.T) {
	unavailable := errors.New("resource not initialized")
	got, err := readAvailableCurrencies(func(currencyDef) (CurrencyInfo, error) {
		return CurrencyInfo{}, unavailable
	})
	if len(got) != 0 || !errors.Is(err, unavailable) {
		t.Fatalf("empty read must remain an error, got %v / %v", got, err)
	}
}

func TestCurrencyReadDoesNotMaskSharedSetupFailureWithPartialSuccess(t *testing.T) {
	setupFailure := errors.New("shared currency setup could not be verified")
	got, err := readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		if def.ID == "msp" {
			return CurrencyInfo{}, setupFailure
		}
		return CurrencyInfo{ID: def.ID, Value: 1}, nil
	})
	if len(got) != 0 || !errors.Is(err, setupFailure) {
		t.Fatalf("setup failure was masked by readable values: %v / %v", got, err)
	}
}
