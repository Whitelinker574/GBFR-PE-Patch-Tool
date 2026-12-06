package backend

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestSummon211BonusPreviewReturnsOriginalTableValues(t *testing.T) {
	wire, err := json.Marshal(NewSummonSaveGen().GetPreviewLabels().SubParams)
	if err != nil {
		t.Fatal(err)
	}
	var entries []struct {
		Hash   uint32     `json:"hash"`
		Values [3]float64 `json:"values"`
		Unit   string     `json:"unit"`
	}
	if err := json.Unmarshal(wire, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != 11 {
		t.Fatalf("got %d bonus types, want 11", len(entries))
	}
	for _, entry := range entries {
		if entry.Unit != "flat" && entry.Unit != "pct" || entry.Values[0] <= 0 ||
			entry.Values[0] >= entry.Values[1] || entry.Values[1] >= entry.Values[2] {
			t.Fatalf("missing or invalid natural bonus curve: %+v", entry)
		}
		switch entry.Hash {
		case 0x1C02614A:
			if entry.Unit != "flat" || entry.Values != [3]float64{3000, 3500, 4000} {
				t.Fatalf("unexpected attack preview: %+v", entry)
			}
		case 0x60684F1B:
			if entry.Unit != "flat" || entry.Values != [3]float64{20, 21, 22} {
				t.Fatalf("stun display scale not applied: %+v", entry)
			}
		case 0x36A671FF:
			if entry.Unit != "pct" || entry.Values != [3]float64{100, 110, 120} {
				t.Fatalf("damage cap must not become flat attack: %+v", entry)
			}
		}
	}
}

func TestNewSummon211LabelKeepsRawSaveIdentity(t *testing.T) {
	const typeHash = 0x3F572A17
	const bonusHash = 0x1C02614A
	const mainHash = 0x74AA75D6
	const unitID = 10
	const slotID = 91
	data := &SaveDataBinary{
		UIntTable: []UIntSaveDataUnit{
			{IDType: SummonSlotIDType, UnitID: unitID, ValueData: []uint32{slotID}},
			{IDType: SummonTypeIDType, UnitID: unitID, ValueData: []uint32{typeHash}},
			{IDType: SummonTraitsIDType, UnitID: unitID, ValueData: []uint32{mainHash, bonusHash}},
			{IDType: SummonRankIDType, UnitID: unitID, ValueData: []uint32{2}},
		},
		IntTable: []IntSaveDataUnit{
			{IDType: SummonLevelsIDType, UnitID: unitID, ValueData: []int32{15, 2}},
		},
	}
	catalog, err := loadSummonStatCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := catalog.types[typeHash]; exists {
		t.Fatal("a read-only label must not grant write-catalog membership")
	}
	if _, exists := catalog.sub[bonusHash]; exists {
		t.Fatal("a read-only label must not install a speculative numeric curve")
	}
	var warnings []string
	inventory := readSummonInventory(data, catalog, &warnings)
	if len(inventory) != 1 {
		t.Fatalf("expected one exact record, got %+v", inventory)
	}
	record := inventory[0]
	if record.TypeHash != "3F572A17" || record.SlotID != slotID || record.Name != summon211LocalizedLabel("世须良加Ⅲ", "Pyet-A III") ||
		record.SubParamHash != "1C02614A" || record.SubParamName != summon211LocalizedLabel("攻击力", "Attack Power Up") || record.SubParamLevel != 2 ||
		record.SubParamUnit != "" || !record.PreviewOnly || record.IconTypeHash != "A34BDECB" {
		t.Fatalf("record lost raw identity or fabricated a numeric effect: %+v", record)
	}
	want := LoadoutShareSummon{TypeHash: "3F572A17", MainTraitHash: "74AA75D6", MainTraitLevel: 15, SubParamHash: "1C02614A", SubParamLevel: 2, Rank: 2}
	if !sameSharedSummon(record, want) {
		t.Fatal("sharing an already owned instance must still match all raw fields")
	}
	entity := saveDiffSummonEntity(newSaveDiffEntityIndex(&SaveGameFile{SlotData: data}), "slotData", unitID)
	if entity.NameZh != "世须良加Ⅲ" || entity.NameEn != "Pyet-A III" || entity.Key != "summon:3F572A17" {
		t.Fatalf("save diff did not use exact bilingual identity: %+v", entity)
	}
}

func TestNewSummon211CannotBeMaterializedFromLabelOnly(t *testing.T) {
	cases := []SummonTraitState{{TypeHash: 0x3F572A17}, {TypeHash: 0xA34BDECB, SubParamHash: 0x1C02614A}}
	for _, draft := range cases {
		if _, err := (&SaveData{}).CreateSummonRecord(draft); err == nil || !strings.Contains(err.Error(), "仅能预览") {
			t.Fatalf("name-only record did not reject write before touching the save: %v", err)
		}
	}
	gen := NewSummonSaveGen()
	labels := gen.GetPreviewLabels()
	if len(labels.Types) != 13 || len(labels.SubParams) != 11 {
		t.Fatal("2.1.1 preview only catalog missing")
	}
	options, err := gen.GetOptions()
	if err != nil {
		t.Fatal(err)
	}
	for _, option := range options.Types {
		if option.Hash == 0x3F572A17 {
			t.Fatal("preview type leaked into editable options")
		}
	}
}

func TestExistingNewSummon211IsNotReplacedOnSaveCopy(t *testing.T) {
	path := copyStatsSave(t)
	save, err := LoadSave(path)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := save.InspectSummonInventory()
	if err != nil || len(inventory.Records) == 0 {
		t.Fatalf("fixture has no owned summons: %v", err)
	}
	original := inventory.Records[0]
	newType, err := save.requireStrictSummonUnit(SummonTypeIDType, original.UnitID, 1)
	if err != nil {
		t.Fatal(err)
	}
	// Synthetic forward record in a disposable fixture, not a claim about
	// the 2.1.1 writer. Exercise preservation of the typed old-layout record.
	newType.SetUint32(0x3F572A17)
	expected := original
	expected.State.TypeHash = 0x3F572A17
	before := bytes.Clone(save.data)
	if _, err := save.UpdateSummonRecord(expected, original.State); err == nil || !strings.Contains(err.Error(), "仅能预览") {
		t.Fatalf("preview-only record could be converted to an older type: %v", err)
	}
	if !bytes.Equal(before, save.data) {
		t.Fatal("rejecting the update altered the save")
	}
}

func TestMissingNewSummon211IsReportedWithoutBlockingOtherImportScopes(t *testing.T) {
	path := copyStatsSave(t)
	group, source := isolatedIoLoadout(t, path)
	share, err := buildLoadoutShare(path, source.UnitID)
	if err != nil {
		t.Fatal(err)
	}
	if len(share.Summons) != 4 {
		t.Fatal("fixture must have a complete four-summon share")
	}
	share.Summons[0] = LoadoutShareSummon{
		TypeHash: "3F572A17", Name: "Pyet-A III", MainTraitHash: "74AA75D6", MainTraitLevel: 15,
		SubParamHash: "1C02614A", SubParamLevel: 2, Rank: 2,
	}
	draft, err := resolveLoadoutShare(path, group.CharaHash, share)
	if err != nil {
		t.Fatalf("one unsupported summon discarded the parseable share: %v", err)
	}
	missing := draft.MissingByScope["summons"]
	if draft.SummonSlotIDs[0] != 0 || len(missing) != 1 || !strings.Contains(missing[0], "2.1.1") || !strings.Contains(missing[0], "Pyet-A III") {
		t.Fatalf("missing 2.1.1 instance not reported under its scope: %+v", draft)
	}
	for _, pending := range draft.ApplyPayload.ConstructedSummons {
		if pending.Index == 0 {
			t.Fatal("unsupported missing summon must not become a construction request")
		}
	}
	if len(draft.ConstructedSigils) == 0 {
		t.Fatal("summon failure must not discard the other import scopes")
	}
}
