package backend

import (
	"os"
	"testing"
)

func TestCurrencyHUDRejectsMissingAndAmbiguousRows(t *testing.T) {
	for _, raw := range []string{`{}`, `{"msp":0}`, `{"rupees":null,"msp":5}`, `{"rupees":-2,"msp":3}`, `{"rupees":4,"msp":0.6}`, `{"error":"HUD_MENU","rupees":5,"msp":2}`} {
		if row, err := parseCurrencyGameMenu([]byte(raw)); err == nil || row != nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if row, err := parseCurrencyGameMenu([]byte(`{"msp":0,"rupees":0}`)); err != nil || row == nil || row.MSP != 0 || row.Rupees != 0 {
		t.Fatal("dropped a valid zero")
	}
}

func TestCurrencyHUDCurrentGameWindow(t *testing.T) {
	if os.Getenv("GBFR_MENU_HUD_QA") != "1" {
		t.Skip("explicitly enable with 2.1.1 game menu open")
	}
	row, err := (&App{}).CurrencyReadGameMenu()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("game window: rupies=%d, MSP=%d", row.Rupees, row.MSP)
}
