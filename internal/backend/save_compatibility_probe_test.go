package backend

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
)

// TestGBFRSaveCompatibilityProbe is an opt-in, read-only first pass for a
// candidate role save. It never calls the writer and cannot identify which game
// build created the file; the caller must establish that provenance separately.
func TestGBFRSaveCompatibilityProbe(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("GBFR_SAVE_COMPAT_PROBE"))
	if path == "" {
		t.Skip("set GBFR_SAVE_COMPAT_PROBE to a disposable role-save copy")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Size() > saveDiffMaximumFileBytes {
		t.Fatal("fixture must be a regular file of at most 64 MiB")
	}
	raw, err := io.ReadAll(io.LimitReader(f, saveDiffMaximumFileBytes+1))
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(raw)) != info.Size() {
		t.Fatal("fixture changed during read")
	}
	parsed, err := ParseSaveData(raw)
	if err != nil {
		t.Fatalf("role-save parse failed: %v", err)
	}
	if parsed.SlotData == nil {
		t.Fatal("no character slot data; settings/system data is not a role-save sample")
	}
	if len(uintUnitsByType(parsed.SlotData, SaveID_CharacterID)) == 0 {
		t.Fatal("no typed character records in this sample")
	}

	// Mutate an in-memory copy only to check whether the audited checksum
	// algorithm reproduces the stored bytes without editing any save fields.
	view, err := newSaveData(path, bytes.Clone(raw))
	if err != nil {
		t.Fatal(err)
	}
	if err := view.FixChecksums(); err != nil {
		t.Fatalf("in-memory checksum probe failed: %v", err)
	}
	if !bytes.Equal(view.data, raw) {
		t.Fatal("current checksum algorithm does not reproduce this fixture; do not enable writes on this evidence")
	}
	groups, err := (&App{}).loadoutListFromLoaded(view)
	if err != nil {
		t.Fatalf("read-only loadout probe failed: %v", err)
	}
	t.Logf("read-only: %d bytes; container header %d; %d loadout groups; no-op checksum matches",
		len(raw), parsed.SlotData.VersionMaybe, len(groups))
	format := readSaveSlotFormat(parsed)
	if format.Serialization != nil && format.Feature != nil {
		t.Logf("typed slot serialization=%d, feature version=%d", *format.Serialization, *format.Feature)
	}
	if len(uintUnitsByType(parsed.SlotData, SummonSlotIDType)) > 0 {
		inventory, err := view.InspectSummonInventory()
		if err != nil {
			t.Fatalf("read-only summon structure probe failed: %v", err)
		}
		t.Logf("read-only summons: %d/%d occupied; system unlocked=%t", inventory.Occupied, inventory.Capacity, inventory.Unlocked)
		newOwned := 0
		for _, record := range inventory.Records {
			if summon211SavePreviewOnly(record.State.TypeHash, record.State.SubParamHash) {
				newOwned++
			}
		}
		registeredNew := make(map[uint32]bool)
		for _, entry := range view.findAllUnitsByType(SummonCatalogIDType) {
			if entry.ValueCnt == 1 {
				if _, ok := summon211TypeLabel(entry.Uint32()); ok {
					registeredNew[entry.Uint32()] = true
				}
			}
		}
		t.Logf("2.1.1 summon identities: %d catalog entries, %d owned records (catalog presence alone does not validate record encoding)",
			len(registeredNew), newOwned)
	}
	t.Log("This check does not prove the originating game build, save writing, or live compatibility.")
}
