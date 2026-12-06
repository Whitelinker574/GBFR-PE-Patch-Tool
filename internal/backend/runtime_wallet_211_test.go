package backend

import (
	"encoding/binary"
	"errors"
	"os"
	"testing"
)

func TestWallet211PartialUnavailableAndOwnerChange(t *testing.T) {
	const base = uintptr(0x140000000)
	const root = uintptr(0x42000000)
	for _, tc := range []string{"both zero", "gold only", "MSP only", "neither", "changed root", "unstable MSP"} {
		t.Run(tc, func(t *testing.T) {
			reads, frames := 0, 0
			mem := summonBagReadFunc(func(addr uintptr, b []byte) error {
				switch addr {
				case base + wallet211AccountSlot:
					reads++
					v := root
					if tc == "changed root" && reads > 1 {
						v += 0x1000
					}
					binary.LittleEndian.PutUint64(b, uint64(v))
				case root + 0x30:
					if tc == "MSP only" || tc == "neither" {
						return errors.New("unavailable")
					}
					binary.LittleEndian.PutUint32(b, 0)
				case root + 0x98:
					frames++
					if tc == "gold only" || tc == "neither" {
						binary.LittleEndian.PutUint32(b, 0xFFFFFFFF)
					} else if tc == "unstable MSP" {
						binary.LittleEndian.PutUint32(b, uint32(frames))
					}
				default:
					t.Fatalf("unexpected field read")
				}
				return nil
			})
			got, e := readStableWallet211(mem, base)
			if tc == "neither" || tc == "changed root" {
				if e == nil || got != nil {
					t.Fatal("invalid snapshot published")
				}
				return
			}
			if e != nil || got == nil || frames != 3 {
				t.Fatal(got, e)
			}
			if (got.Rupees != nil) != (tc != "MSP only") || (got.MSP != nil) != (tc != "gold only" && tc != "unstable MSP") {
				t.Fatalf("wrong availability %+v", got)
			}
			if got.Rupees != nil && *got.Rupees != 0 || got.MSP != nil && *got.MSP != 0 {
				t.Fatal("real zero lost")
			}
		})
	}
}

func TestGame211WalletMatchesLiveMenu(t *testing.T) {
	if os.Getenv("GBFR_211_WALLET_LIVE_QA") != "1" {
		t.Skip("open the real game main menu for an independent observation")
	}
	a := &App{}
	before, err := a.CurrencyReadGameMenu()
	if err != nil {
		t.Fatal(err)
	}
	actual, err := a.CurrencyReadWallet211()
	if err != nil {
		t.Fatal(err)
	}
	after, err := a.CurrencyReadGameMenu()
	if err != nil || *before != *after {
		t.Fatalf("independent display changed: %v", err)
	}
	if actual.GameVersion != "2.1.1" || actual.StableReads != 3 || actual.Rupees == nil || actual.MSP == nil || *actual.Rupees != before.Rupees || *actual.MSP != before.MSP {
		t.Fatalf("typed wallet did not match independent window: %+v / %+v", actual, before)
	}
	t.Logf("3 wallet reads matched both live menu observations: rupies=%d, MSP=%d; CP not attested", *actual.Rupees, *actual.MSP)
}
