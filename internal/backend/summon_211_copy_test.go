package backend

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Exercise a real 2.1.1 save layout containing a tested export, not a claim that
// the game has loaded that generated instance. Only the equipment references
// may change; all summon records must survive without being reconstructed.
func TestGBFR211LoadoutShareReusesOwnedNewSummon(t *testing.T) {
	t.Run("exact fingerprint", func(t *testing.T) { verify211OwnedSummonShare(t, false) })
	t.Run("only viewed flag differs", func(t *testing.T) { verify211OwnedSummonShare(t, true) })
}

func verify211OwnedSummonShare(t *testing.T, differSeen bool) {
	t.Helper()
	fixture := strings.TrimSpace(os.Getenv("GBFR_SUMMON_COPY_211_QA"))
	if fixture == "" {
		t.Skip("set GBFR_SUMMON_COPY_211_QA to a disposable 2.1.1 test export containing a new summon")
	}
	digest := isolatedSaveDigest(t, fixture)
	source, err := LoadSave(fixture)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := source.InspectSummonInventory()
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(inventory.Records, func(record SummonSaveRecord) bool {
		_, found := summon211TypeLabel(record.State.TypeHash)
		return found
	})
	if index < 0 {
		t.Fatal("no new summon in test export")
	}
	owned := inventory.Records[index]
	loadout := firstWritableIoLoadout(t, fixture)
	share, err := buildLoadoutShare(fixture, loadout.UnitID)
	if err != nil {
		t.Fatal(err)
	}
	if len(share.Summons) != 4 {
		t.Fatal("test export lacks a full equipped summon vector")
	}
	state := owned.State
	share.Summons[0] = LoadoutShareSummon{TypeHash: hashText(state.TypeHash), MainTraitHash: hashText(state.MainTraitHash),
		MainTraitLevel: int(state.MainTraitLevel), SubParamHash: hashText(state.SubParamHash),
		SubParamLevel: int(state.SubParamLevel), Rank: int(state.Rank)}
	if differSeen {
		share.Summons[0].Rank ^= 2
	}
	payload, err := marshalLoadoutShare(share)
	if err != nil {
		t.Fatal(err)
	}
	share, err = decodeLoadoutShareFile(payload)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := resolveLoadoutShare(fixture, loadout.CharaHash, share)
	if err != nil {
		t.Fatal(err)
	}
	if differSeen && !slices.ContainsFunc(draft.Warnings, func(v string) bool { return strings.Contains(v, "查看标记") || strings.Contains(v, "seen marker") }) {
		t.Fatal("marker-only match not disclosed in import preview")
	}
	if len(draft.SummonSlotIDs) != 4 || draft.SummonSlotIDs[0] != owned.SlotID || len(draft.MissingByScope["summons"]) != 0 ||
		draft.ApplyPayload == nil || len(draft.ApplyPayload.ConstructedSummons) != 0 {
		t.Fatalf("did not resolve to the existing, exact item: slots=%v missing=%v", draft.SummonSlotIDs, draft.MissingByScope["summons"])
	}
	path := filepath.Join(t.TempDir(), "Equipped211Copy.dat")
	write := loadoutWriteFromEntry(loadout, draft.SummonSlotIDs)
	if _, err := (&App{}).LoadoutApply(fixture, path, []LoadoutWrite{write}); err != nil {
		t.Fatal(err)
	}
	after, err := LoadSave(path)
	if err != nil {
		t.Fatal(err)
	}
	if equipped := readLoadoutEquippedSummonSlotIDs(after); !slices.Equal(equipped, draft.SummonSlotIDs) {
		t.Fatalf("written summon references %v; want %v", equipped, draft.SummonSlotIDs)
	}
	afterInventory, err := after.InspectSummonInventory()
	if err != nil || !slices.Equal(inventory.Records, afterInventory.Records) || afterInventory.MaxSlotID != inventory.MaxSlotID {
		t.Fatalf("changing the equipped references altered the inventory: %v", err)
	}
	if isolatedSaveDigest(t, fixture) != digest {
		t.Fatal("source changed")
	}
	require211OpaqueSummonsPreserved(t, fixture, path)
}

func TestResolveOwnedSummonSlotsReservesExactMatchesFirst(t *testing.T) {
	w := LoadoutShareSummon{TypeHash: "12345678", MainTraitHash: "66666666", MainTraitLevel: 15, SubParamHash: "77777777", SubParamLevel: 2, Rank: 0}
	p := LoadoutSummon{SlotID: 14, TypeHash: w.TypeHash, MainTraitHash: w.MainTraitHash, MainTraitLevel: 15, SubParamHash: w.SubParamHash, SubParamLevel: 2, Rank: 2}
	exact := w
	exact.Rank = 2
	v, s := resolveOwnedSummonSlots([]LoadoutSummon{p}, []LoadoutShareSummon{w, exact}, true)
	if !slices.Equal(v, []uint32{0, 14}) || s[0] || s[1] {
		t.Fatal(v, s)
	}
	for _, test := range []struct {
		seen        bool
		rank, level int
		want        uint32
	}{{false, 0, 2, 0}, {true, 0, 2, 14}, {true, 1, 2, 0}, {true, 6, 2, 0}, {true, 0, 1, 0}, {false, 2, 2, 14}} {
		n := w
		n.Rank = test.rank
		n.SubParamLevel = test.level
		got, _ := resolveOwnedSummonSlots([]LoadoutSummon{p}, []LoadoutShareSummon{n}, test.seen)
		if got[0] != test.want {
			t.Fatalf("%+v: got %v", test, got)
		}
	}
}

func TestGBFR211OwnSummonCopyExport(t *testing.T) {
	fixture := strings.TrimSpace(os.Getenv("GBFR_ROLE_SAVE_211_QA"))
	if fixture == "" {
		t.Skip("set GBFR_ROLE_SAVE_211_QA to a game-written 2.1.1 role-save copy")
	}
	original, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	t.Setenv("TMP", workspace)
	t.Setenv("TEMP", workspace)
	t.Setenv("TMPDIR", workspace)
	path := filepath.Join(workspace, "Source.dat")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	gen := NewSummonSaveGen()
	if _, err := gen.LoadSaveFile(path); err != nil {
		t.Fatal(err)
	}
	save, err := LoadSave(path)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := save.InspectSummonInventory()
	if err != nil {
		t.Fatal(err)
	}
	var request Summon211CopyRequest
	for _, record := range inventory.Records {
		targets, err := gen.Get211CopyTargets(path, record)
		if err != nil {
			t.Logf("exemplar type %08X rejected: %v", record.State.TypeHash, err)
			continue
		}
		if len(targets) > 0 {
			request = Summon211CopyRequest{SourcePath: path, Exemplar: record, NewTypeHash: targets[0].Hash, SubParamHash: 0x1C02614A, SubParamTier: 2}
			break
		}
	}
	if request.NewTypeHash == 0 {
		t.Fatalf("none of the %d owned summons is a verified same-family exemplar", len(inventory.Records))
	}
	bad := request
	bad.SubParamTier = 3
	if result, err := gen.Export211TestCopy(bad); err == nil || result != nil {
		t.Fatalf("invalid tier accepted: %+v / %v", result, err)
	}
	bad = request
	bad.NewTypeHash = request.Exemplar.State.TypeHash
	if result, err := gen.Export211TestCopy(bad); err == nil || result != nil {
		t.Fatalf("non-candidate target accepted: %+v / %v", result, err)
	}
	bad = request
	bad.SourcePath = filepath.Join(workspace, "Different.dat")
	if result, err := gen.Export211TestCopy(bad); err == nil || result != nil {
		t.Fatalf("stale path accepted: %+v / %v", result, err)
	}
	entries, err := os.ReadDir(workspace)
	if err != nil || len(entries) != 1 {
		t.Fatalf("rejected requests wrote files: %v / %v", entries, err)
	}
	result, err := gen.Export211TestCopy(request)
	if err != nil {
		t.Fatal(err)
	}
	if result.Path == path || filepath.Dir(filepath.Dir(result.Path)) != workspace || result.Record.SlotID <= inventory.MaxSlotID {
		t.Fatalf("unexpected output path or slot: %+v", result)
	}
	want := request.Exemplar.State
	want.TypeHash, want.SubParamHash, want.SubParamLevel = request.NewTypeHash, request.SubParamHash, request.SubParamTier
	if result.Record.State != want {
		t.Fatalf("unexpected record: got %+v want %+v", result.Record.State, want)
	}
	output, err := LoadSave(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := output.VerifySummonRecord(result.Record); err != nil {
		t.Fatal(err)
	}
	// Read the real typed tables, independently of the writer's byte index.
	catalogScalars := func(s *SaveData, id uint32) map[uint32]uint32 {
		t.Helper()
		data, e := typedSlotDataFromSave(s)
		if e != nil {
			t.Fatal(e)
		}
		m := map[uint32]uint32{}
		for _, u := range uintUnitsByType(data, id) {
			_, duplicate := m[u.UnitID]
			if u.UnitID >= 500 || duplicate || len(u.ValueData) != 1 {
				t.Fatalf("unexpected 2.1.1 catalog row %d/%d", id, u.UnitID)
			}
			m[u.UnitID] = u.ValueData[0]
		}
		if len(m) != 500 {
			t.Fatalf("%d contains %d rows, want 500", id, len(m))
		}
		return m
	}
	keys, flags := catalogScalars(save, SummonCatalogIDType), catalogScalars(save, SummonRegisteredIDType)
	outKeys, outFlags := catalogScalars(output, SummonCatalogIDType), catalogScalars(output, SummonRegisteredIDType)
	populated, matches := 0, 0
	for unit, key := range keys {
		if key != EmptyHash {
			populated++
		}
		wantFlag := flags[unit]
		if key == request.NewTypeHash {
			matches++
			wantFlag = 1
		}
		if outKeys[unit] != key || outFlags[unit] != wantFlag {
			t.Fatalf("unexpected catalog mutation at unit %d", unit)
		}
	}
	if populated != 202 || matches != 1 {
		t.Fatalf("unexpected 2.1.1 catalog: populated=%d target rows=%d", populated, matches)
	}
	before, beforeErr := readSummon211Equipped(save)
	after, afterErr := readSummon211Equipped(output)
	if beforeErr != nil || afterErr != nil || before != after {
		t.Fatalf("equipped summons changed: %v → %v / %v / %v", before, after, beforeErr, afterErr)
	}
	if err := output.FixChecksums(); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(result.Path)
	if err != nil || !bytes.Equal(written, output.data) {
		t.Fatalf("output checksum did not round-trip: %v", err)
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, original) {
		t.Fatalf("source changed: %v", err)
	}
	t.Logf("verified a separate copy: type %08X → %08X, bonus %08X tier %d, an independent slot", request.Exemplar.State.TypeHash, request.NewTypeHash, request.SubParamHash, request.SubParamTier)
	require211OpaqueSummonsPreserved(t, path, result.Path)
}
