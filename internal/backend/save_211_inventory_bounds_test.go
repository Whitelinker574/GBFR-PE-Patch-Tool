package backend

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGame211ReservedSummonRowsAreNotInventory(t *testing.T) {
	fixture := os.Getenv("GBFR_ROLE_SAVE_211_QA")
	if fixture == "" {
		t.Skip("provide a game-written 2.1.1 role-save copy")
	}
	original, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	raw := bytes.Clone(original)
	save, err := newSaveData("fixture.dat", raw)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := save.InspectSummonInventory()
	if err != nil || len(inv.Records) < 4 {
		t.Fatalf("need four owned summons: %v", err)
	}
	real := inv.Records[0]
	// Model a future/reserved record which looks exactly like a real stone.
	// One auxiliary row collides with a real slot, another claims a slot on its own.
	reservedOnly := inv.MaxSlotID + 100
	set := func(id, unit uint32, kind string, vals ...uint32) {
		t.Helper()
		v, e := locateSaveDiffVector(raw, SaveDiffEntry{Section: "slotData", ValueType: kind, IDType: id, UnitID: unit}, 0)
		if e != nil || v.count != len(vals) || v.width != 4 {
			t.Fatalf("fixture field %d/%d: %v", id, unit, e)
		}
		for i, value := range vals {
			binary.LittleEndian.PutUint32(v.values[4*i:], value)
		}
	}
	for row, slot := range map[uint32]uint32{10000: real.SlotID, 10003: reservedOnly} {
		set(1456, row, "uint32", slot)
		set(1457, row, "uint32", real.State.TypeHash)
		set(1458, row, "uint32", real.State.MainTraitHash, real.State.SubParamHash)
		set(1459, row, "int32", real.State.MainTraitLevel, real.State.SubParamLevel)
		set(1460, row, "uint32", real.State.Rank)
	}
	if err = save.FixChecksums(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Reserved211.dat")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	save, err = LoadSave(path)
	if err != nil {
		t.Fatal(err)
	}
	typed, err := typedSlotDataFromSave(save)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := loadSummonStatCatalog()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("preview", func(t *testing.T) {
		var warnings []string
		got := readSummonInventory(typed, cat, &warnings)
		if len(got) != inv.Occupied {
			t.Errorf("loadout preview shows %d owned summons instead of %d", len(got), inv.Occupied)
		}
		for _, r := range got {
			if r.UnitID >= 1000 {
				t.Errorf("reserved row %d displayed as owned", r.UnitID)
			}
		}
	})
	t.Run("inline targets", func(t *testing.T) {
		n, st, e := exactSummonStateForSlot(save, real.SlotID)
		if e != nil || n != real.UnitID || st != real.State {
			t.Errorf("real slot became ambiguous: %v", e)
		}
		if _, _, e := exactSummonStateForSlot(save, reservedOnly); e == nil {
			t.Error("reserved-only slot accepted for inline editing")
		}
	})
	t.Run("equipped references", func(t *testing.T) {
		slots := []uint32{real.SlotID, inv.Records[1].SlotID, inv.Records[2].SlotID, inv.Records[3].SlotID}
		if _, e := validateLoadoutSummonSlotIDs(save, slots); e != nil {
			t.Errorf("reserved duplicate invalidated real selection: %v", e)
		}
		slots[0] = reservedOnly
		if _, e := validateLoadoutSummonSlotIDs(save, slots); e == nil {
			t.Error("reserved-only reference accepted")
		}
	})
	t.Run("diff", func(t *testing.T) {
		entry := SaveDiffEntry{IDType: 1460, UnitID: 10003, Section: "slotData", Category: "summon", ValueType: "uint32", Status: "changed", SemanticConfidence: "known"}
		idx := newSaveDiffEntityIndex(&SaveGameFile{SlotData: typed})
		enrichSaveDiffEntry(&entry, idx, idx)
		if entry.CopySupported {
			t.Error("auxiliary data treated as transferable owned summon")
		}
	})
	if isolatedSaveDigest(t, fixture) != sha256.Sum256(original) {
		t.Fatal("source fixture changed")
	}
}

// Exercise the inventory generator, not the separate weapon-imbuement writer.
func TestGame211LooseWrightstoneInventoryRoundTrip(t *testing.T) {
	fixture := os.Getenv("GBFR_ROLE_SAVE_211_QA")
	if fixture == "" {
		t.Skip("provide a game-written 2.1.1 role-save copy")
	}
	sourceDigest := isolatedSaveDigest(t, fixture)
	typed, err := LoadSaveFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	format := readSaveSlotFormat(typed)
	if format.Serialization == nil || *format.Serialization != 33 || format.Feature == nil || *format.Feature != 8 {
		t.Fatal("expected a 2.1.1 role save (format 33, feature 8)")
	}
	gen := NewWrightstoneGen()
	initial, err := gen.LoadSaveFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	item := WrightstoneQueueItem{WrightstoneID: "ITEM_26_0131", Quantity: 2,
		FirstTraitID: "SKILL_003_00", FirstLevel: 20,
		SecondTraitID: "SKILL_000_00", SecondLevel: 15,
		ThirdTraitID: "SKILL_001_00", ThirdLevel: 10}
	if err := gen.AddToQueue(item); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "Inventory211.dat")
	result, err := gen.ApplyQueue(out)
	if err != nil || result.CreatedCount != 2 || result.VerifiedCount != 2 {
		t.Fatalf("create and verify two loose stones: %+v, %v", result, err)
	}
	after, err := NewWrightstoneGen().LoadSaveFile(out)
	if err != nil || after.OccupiedWrightstones != initial.OccupiedWrightstones+2 || after.MaxSlotID != initial.MaxSlotID+2 {
		t.Fatalf("unexpected inventory: before=%+v after=%+v err=%v", initial, after, err)
	}
	next, err := LoadSaveFile(out)
	if err != nil {
		t.Fatal(err)
	}
	// Decode through the typed save parser, independently of the generator's verifier.
	idx := newSaveDiffEntityIndex(next)
	found := make(map[uint32]bool)
	check := func(id, unit, want uint32) {
		t.Helper()
		got, ok := idx.scalar("slotData", id, unit)
		if !ok || got != want {
			t.Fatalf("field %d unit %d: got %#x (%v), want %#x", id, unit, got, ok, want)
		}
	}
	for _, row := range next.SlotData.UIntTable {
		if row.IDType != WrightstoneSlotIDType || row.UnitID < WrightstoneSlotBaseID || len(row.ValueData) != 1 {
			continue
		}
		slot := row.ValueData[0]
		if slot != uint32(initial.MaxSlotID+1) && slot != uint32(initial.MaxSlotID+2) {
			continue
		}
		if found[slot] {
			t.Fatalf("duplicate new SlotID %d", slot)
		}
		found[slot] = true
		check(WrightstoneItemIDType, row.UnitID, 0x71173866)
		check(WrightstoneFlagsIDType, row.UnitID, NormalWrightstoneFlags)
		base := uint32(getWrightstoneTraitBase(int(row.UnitID)))
		for i, hash := range []uint32{0x8D78A19B, 0x50079A1C, 0xF372F096} {
			unit := base + uint32(i)
			check(TraitHashIDType, unit, hash)
			level, e := requireIntScalar(next.SlotData, TraitLevelIDType, unit, "wrightstone trait level")
			if e != nil || level != []int{20, 15, 10}[i] {
				t.Fatalf("slot %d trait %d: level %d, %v", slot, i, level, e)
			}
		}
	}
	if len(found) != 2 {
		t.Fatalf("reopened %d distinct new stones, want 2", len(found))
	}
	require211OpaqueSummonsPreserved(t, fixture, out)
	if sourceDigest != isolatedSaveDigest(t, fixture) {
		t.Fatal("source save changed")
	}
	t.Logf("loose stones %d -> %d, distinct new slots %d and %d, all six trait pairs re-read", initial.OccupiedWrightstones, after.OccupiedWrightstones, initial.MaxSlotID+1, initial.MaxSlotID+2)
}

func require211OpaqueSummonsPreserved(t *testing.T, beforePath, afterPath string) {
	t.Helper()
	before, err := LoadSaveFile(beforePath)
	if err != nil {
		t.Fatal(err)
	}
	fb := readSaveSlotFormat(before)
	if fb.Serialization == nil || *fb.Serialization != 33 {
		return
	}
	after, err := LoadSaveFile(afterPath)
	if err != nil {
		t.Fatal(err)
	}
	fa := readSaveSlotFormat(after)
	if fb.Feature == nil || fa.Serialization == nil || *fa.Serialization != 33 || fa.Feature == nil || *fa.Feature != *fb.Feature {
		t.Fatal("save format changed")
	}
	type key struct {
		kind     string
		id, unit uint32
	}
	snapshot := func(data *SaveDataBinary) map[key][]uint32 {
		t.Helper()
		m := map[key][]uint32{}
		retain := func(id, unit uint32) bool {
			return (id >= 1461 && id <= 1465) || (id >= 1456 && id <= 1460 && !ownedSummonUnit(unit))
		}
		add := func(k key, v []uint32) {
			if _, dup := m[k]; dup {
				t.Fatalf("duplicate extension row %v", k)
			}
			m[k] = v
		}
		for _, v := range data.UIntTable {
			if retain(v.IDType, v.UnitID) {
				add(key{"u32", v.IDType, v.UnitID}, v.ValueData)
			}
		}
		for _, v := range data.IntTable {
			if retain(v.IDType, v.UnitID) {
				words := make([]uint32, len(v.ValueData))
				for i, n := range v.ValueData {
					words[i] = uint32(n)
				}
				add(key{"i32", v.IDType, v.UnitID}, words)
			}
		}
		for _, v := range data.FloatTable {
			if retain(v.IDType, v.UnitID) {
				words := make([]uint32, len(v.ValueData))
				for i, n := range v.ValueData {
					words[i] = math.Float32bits(n)
				}
				add(key{"f32", v.IDType, v.UnitID}, words)
			}
		}
		check := func(kind string, id, unit uint32, width int) {
			if v, ok := m[key{kind, id, unit}]; !ok || len(v) != width {
				t.Fatalf("missing/malformed 2.1.1 extension: %s %d/%d", kind, id, unit)
			}
		}
		check("u32", 1461, 0, 1)
		check("u32", 1464, 0, 4)
		for i := uint32(0); i < 1004; i++ {
			unit := i
			if i >= 1000 {
				unit = 10000 + i - 1000
				check("u32", 1456, unit, 1)
				check("u32", 1457, unit, 1)
				check("u32", 1458, unit, 2)
				check("i32", 1459, unit, 2)
				check("u32", 1460, unit, 1)
			}
			check("i32", 1462, unit, 1)
			check("f32", 1463, unit, 1)
			check("i32", 1465, unit, 1)
		}
		return m
	}
	left, right := snapshot(before.SlotData), snapshot(after.SlotData)
	if len(left) != len(right) {
		t.Fatalf("extension row count changed: %d to %d", len(left), len(right))
	}
	for k, v := range left {
		other, ok := right[k]
		if !ok || !slices.Equal(v, other) {
			t.Fatalf("extension bits changed at %v", k)
		}
	}
}
