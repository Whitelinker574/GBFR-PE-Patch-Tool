package backend

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCurrencyRefreshKeepsIndependentCPWhenOrdinaryRootIsNotReady(t *testing.T) {
	cpCalls := 0
	rows, err := readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		if def.ID == "cp_extreme_void" {
			cpCalls++
			return CurrencyInfo{ID: def.ID, Value: 0}, nil
		}
		return CurrencyInfo{}, errCurrencyRootNotReady
	})
	if err != nil || cpCalls != 1 || len(rows) != 1 || rows[0].ID != "cp_extreme_void" || rows[0].Value != 0 {
		t.Fatalf("CP-only balance lost: %+v, CP attempts=%d, err=%v", rows, cpCalls, err)
	}
}

func TestCurrencyRefreshRejectsSnapshotIfOrdinaryRootDisappears(t *testing.T) {
	rows, err := readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		if def.ID == "rupies" {
			return CurrencyInfo{ID: def.ID, Value: 387}, nil
		}
		return CurrencyInfo{}, errCurrencyRootNotReady
	})
	if len(rows) != 0 || !errors.Is(err, errCurrencyRootNotReady) {
		t.Fatalf("published a balance from a discarded snapshot: %+v / %v", rows, err)
	}
}

func TestCurrencyRefreshRetriesOrdinaryResourcesOnNextRequest(t *testing.T) {
	ready := false
	read := func(def currencyDef) (CurrencyInfo, error) {
		if def.AOB {
			return CurrencyInfo{}, errCurrencyValueUnavailable
		}
		if !ready {
			return CurrencyInfo{}, errCurrencyRootNotReady
		}
		return CurrencyInfo{ID: def.ID, Value: 0}, nil
	}
	first, err := readAvailableCurrencies(read)
	if len(first) != 0 || !errors.Is(err, errCurrencyRootNotReady) {
		t.Fatalf("empty snapshot became spendable: %+v / %v", first, err)
	}
	ready = true
	next, err := readAvailableCurrencies(read)
	if len(next) != len(currencyDefs)-1 || err != nil {
		t.Fatalf("a prior pending result masked real zero balances: %+v / %v", next, err)
	}
}

func TestCurrencyRefreshDoesNotPublishNegativeBalances(t *testing.T) {
	rows, err := readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		if def.ID == "cp_extreme_void" {
			return CurrencyInfo{ID: def.ID, Value: -1}, nil
		}
		return CurrencyInfo{ID: def.ID, Value: 0}, nil
	})
	if err != nil || len(rows) != len(currencyDefs)-1 || slices.ContainsFunc(rows, func(row CurrencyInfo) bool { return row.Value < 0 }) {
		t.Fatalf("an invalid field was published, or valid zeroes were discarded: %+v / %v", rows, err)
	}
	rows, err = readAvailableCurrencies(func(def currencyDef) (CurrencyInfo, error) {
		return CurrencyInfo{ID: def.ID, Value: -1}, nil
	})
	if len(rows) != 0 || err == nil || !strings.Contains(err.Error(), "负值") {
		t.Fatalf("no valid balance must return a diagnostic: %+v / %v", rows, err)
	}
}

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
