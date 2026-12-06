package backend

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

type summonBagReadFunc func(uintptr, []byte) error

func (f summonBagReadFunc) ReadAt(a uintptr, b []byte) error { return f(a, b) }

func TestReadOnlyBagRejectsChangingOwnerOrRows(t *testing.T) {
	const base = uintptr(0x140000000)
	const owner = uintptr(0x42000000)
	known := func(h uint32) bool { return h == 123 }
	for _, tc := range []string{"stable", "changed owner", "changed instance"} {
		t.Run(tc, func(t *testing.T) {
			ownerReads, frames := 0, 0
			mem := summonBagReadFunc(func(a uintptr, b []byte) error {
				switch a {
				case base + summonBag211DataSlot:
					ownerReads++
					ptr := owner
					if tc == "changed owner" && ownerReads > 1 {
						ptr += 0x10000
					}
					binary.LittleEndian.PutUint64(b, uint64(ptr))
				case owner + summonBag211Rows:
					frames++
					binary.LittleEndian.PutUint32(b, 123)
					binary.LittleEndian.PutUint32(b[4:], 8)
					if tc == "changed instance" && frames > 1 {
						binary.LittleEndian.PutUint32(b[16:], 12)
					}
				default:
					return fmt.Errorf("unexpected read")
				}
				return nil
			})
			got, e := stableSummonBag211(mem, base, known)
			if tc == "stable" {
				if e != nil || frames != 3 || len(got) != 1 || got[0].SlotID != 8 {
					t.Fatalf("stable bag: %v / %v", got, e)
				}
				payload, e := json.Marshal(got)
				if e != nil || bytes.Contains(bytes.ToLower(payload), []byte("address")) {
					t.Fatal("read returned location metadata")
				}
			} else if e == nil || got != nil {
				t.Fatal("returned a mixed or stale inventory")
			}
		})
	}
}

func TestReadOnlyBagPreservesSparseRowsAndRejectsAmbiguity(t *testing.T) {
	raw := make([]byte, SummonSaveCapacity*summonBag211Stride)
	known := func(h uint32) bool { return h == 123 }
	put := func(index int, typ, slot uint32) {
		b := raw[index*summonBag211Stride:]
		binary.LittleEndian.PutUint32(b, typ)
		binary.LittleEndian.PutUint32(b[4:], slot)
	}
	if _, e := decodeSummonBag211(raw, known); e == nil {
		t.Fatal("uninitialized records returned as an empty bag")
	}
	put(5, 123, 80)
	put(998, 456, 998)
	r, e := decodeSummonBag211(raw, known)
	if e != nil || len(r) != 2 || r[0].UnitID != 5 || r[0].SlotID != 80 || r[1].UnitID != 998 || r[1].State.TypeHash != 456 {
		t.Fatalf("unknown or sparse record lost: %v / %v", r, e)
	}
	put(999, 123, 80)
	if _, e := decodeSummonBag211(raw, known); e == nil {
		t.Fatal("duplicate slot accepted")
	}
	if _, e := decodeSummonBag211(raw[:len(raw)-1], known); e == nil {
		t.Fatal("truncated table accepted")
	}
}

func TestGame211ReadOnlySummonBagAgainstSave(t *testing.T) {
	path := os.Getenv("GBFR_211_SUMMON_BAG_SAVE_QA")
	if os.Getenv("GBFR_211_SUMMON_BAG_LIVE_QA") != "1" || path == "" {
		t.Skip("requires an open 2.1.1 character and independent save copy")
	}
	snap, e := (&App{}).SummonReadInventory211()
	if e != nil {
		t.Fatal(e)
	}
	if snap.GameVersion != "2.1.1" || snap.StableReads != 3 || snap.Capacity != 1000 || len(snap.Records) == 0 {
		t.Fatal("not a verified inventory")
	}
	save, e := LoadSave(path)
	if e != nil {
		t.Fatal(e)
	}
	inv, e := save.InspectSummonInventory()
	if e != nil {
		t.Fatal(e)
	}
	if len(snap.Records) != inv.Occupied {
		t.Fatalf("live=%d save=%d", len(snap.Records), inv.Occupied)
	}
	expected := map[uint32]SummonSaveRecord{}
	for _, r := range inv.Records {
		expected[r.UnitID] = r
	}
	var diffs []string
	for _, r := range snap.Records {
		s, ok := expected[r.UnitID]
		if !ok || s.SlotID != r.SlotID {
			t.Fatalf("unmatched unit %d", r.UnitID)
		}
		want := s.State
		if want.Rank != r.State.Rank {
			diffs = append(diffs, fmt.Sprintf("%d:%d/%d", r.SlotID, r.State.Rank, want.Rank))
		}
		want.Rank = r.State.Rank
		if r.State != want {
			t.Fatalf("slot %d type, trait, or tier differs: live=%+v save=%+v", r.SlotID, r.State, s.State)
		}
	}
	got := strings.Join(diffs, ",")
	if got != os.Getenv("GBFR_211_EXPECTED_SUMMON_RAW_DIFFS") {
		t.Fatalf("raw-state differences (slot:live/save) %q", got)
	}
	t.Logf("stable inventory %d/%d; %d identities + both traits and levels match; raw-state differences: %s", len(snap.Records), snap.Capacity, len(expected), got)
}
