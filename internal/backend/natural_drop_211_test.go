package backend

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNaturalDrop211BonusPreviewMatchesInstalledTables(t *testing.T) {
	root := os.Getenv("GBFR_TABLES_211_TEST")
	if root == "" {
		t.Skip("set GBFR_TABLES_211_TEST to verified original extracted tables")
	}
	readTable := func(name, expected string, stride int) []byte {
		t.Helper()
		path := filepath.Join(root, name)
		if digest, err := hashFileSHA256(path); err != nil || digest != expected {
			t.Fatalf("%s is not the verified original 2.1.1 table: %s / %v", name, digest, err)
		}
		data, err := os.ReadFile(path)
		if err != nil || len(data) < 8 || len(data) != 8+stride*int(binary.LittleEndian.Uint32(data)) {
			t.Fatalf("%s table shape mismatch: %v", name, err)
		}
		return data
	}
	curves := readTable("summon_curve.tbl", "125A87ADC7CE74B42BBE5BFD0D87A1ADD4D95650F542A0503B81311D0CE62559", 12)
	var rawTiers []uint32
	for i := 8; i < len(curves); i += 12 {
		if binary.LittleEndian.Uint32(curves[i:]) == 0x9AFF0D87 {
			rawTiers = append(rawTiers, binary.LittleEndian.Uint32(curves[i+4:]))
		}
	}
	if len(rawTiers) != 3 || rawTiers[0] != 0 || rawTiers[1] != 1 || rawTiers[2] != 2 {
		t.Fatalf("natural 2.1.1 tier indexes differ: %v", rawTiers)
	}
	params := readTable("summon_base_param.tbl", "1366304CCF77256F8F0BCDAB588847609F80A961104AB4363DE40D9CA3FEAC68", 64)
	seen := map[uint32]bool{}
	for i := 8; i < len(params); i += 64 {
		row := params[i : i+64]
		hash := binary.LittleEndian.Uint32(row[40:])
		effect, ok := summon211PreviewEffects[hash]
		if !ok {
			continue
		}
		scale := float64(binary.LittleEndian.Uint32(row[56:]))
		unit := "flat"
		if binary.LittleEndian.Uint32(row[60:]) == 1 {
			unit = "pct"
		}
		if effect.unit != unit {
			t.Fatalf("%08X: unit %q differs from original %q", hash, effect.unit, unit)
		}
		for _, index := range rawTiers {
			expected := float64(math.Float32frombits(binary.LittleEndian.Uint32(row[index*4:]))) * scale
			if math.Abs(effect.values[index]-expected) >= 0.0001 {
				t.Fatalf("%08X: tier %d has %g, expected %g", hash, index, effect.values[index], expected)
			}
		}
		seen[hash] = true
	}
	if len(seen) != len(naturalDropNewSummonBonuses211) {
		t.Fatalf("found %d of %d bonus rows", len(seen), len(naturalDropNewSummonBonuses211))
	}
}

func TestNaturalDrop211BundleUsesExactTablesAndPreservesNewRewards(t *testing.T) {
	if !isSupportedRuntimeExecutableDigest(naturalDropGame211ExecutableSHA) {
		t.Fatal("verified Steam 2.1.1 executable should be recognized for live runtime support")
	}
	if isSupportedRuntimeExecutableDigest(strings.Repeat("0", 64)) {
		t.Fatal("unverified executable digest must not be granted live attachment")
	}
	source, statuses, err := loadNaturalDropTables("", true, naturalDropGame211Version)
	if err != nil || len(statuses) != 3 {
		t.Fatalf("2.1.1 bundle: %v", err)
	}
	rows, err := naturalDropSummonRows(source.Summon, naturalDropGame211Version)
	if err != nil || len(rows) != 202 || rows[0xA34BDECB].SkillPool != 0x3BFD89DE || rows[0xA34BDECB].EquipPool != 0x439EA421 {
		t.Fatalf("unexpected 2.1.1 Pyet-A row: %+v / %v", rows[0xA34BDECB], err)
	}
	catalog, err := buildNaturalDropCatalog(source)
	if err != nil || len(catalog) != 157 {
		t.Fatalf("unexpected 2.1.1 certified picker scope: %d / %v", len(catalog), err)
	}
	for _, spec := range naturalDropNewSummons211 {
		found := false
		for _, option := range catalog {
			if hash, err := ParseHashHex(option.TypeHash); err == nil && hash == spec.Hash {
				icon, err := ParseHashHex(option.IconTypeHash)
				if err != nil || icon != spec.IconType || option.NameZh != spec.NameZh || option.NameEn != spec.NameEn || len(option.SubParams) != 11 {
					t.Fatalf("new summon labels, bonus scope, or matched art did not round-trip: %+v", option)
				}
				found = true
			}
		}
		if !found {
			t.Fatalf("missing verified new summon %08X", spec.Hash)
		}
	}
	selection := NaturalDropSelection{TypeHash: "0xA34BDECB", MainTrait: "0x74AA75D6", SubParam: "0xBC4E92CB"}
	patched, affected, err := patchNaturalDropTables(source, []NaturalDropSelection{selection})
	if err != nil || affected != 4 {
		t.Fatalf("expected four verified reward pools: %d / %v", affected, err)
	}
	newSelection := NaturalDropSelection{TypeHash: "0x3F572A17", MainTrait: selection.MainTrait, SubParam: "0x1C02614A"}
	patchedNew, affectedNew, err := patchNaturalDropTables(source, []NaturalDropSelection{newSelection})
	if err != nil || affectedNew != 2 {
		t.Fatalf("expected exactly two new-variant reward pools: %d / %v", affectedNew, err)
	}
	newRows, err := naturalDropSummonRows(patchedNew.Summon, naturalDropGame211Version)
	if err != nil || newRows[0x3F572A17].EquipPool == rows[0x3F572A17].EquipPool ||
		newRows[0xA34BDECB] != rows[0xA34BDECB] {
		t.Fatalf("new variant must use a private pool without altering the legacy variant: %v", err)
	}
	newSelection.SubParam = selection.SubParam
	if _, _, err := patchNaturalDropTables(source, []NaturalDropSelection{newSelection}); err == nil {
		t.Fatal("accepted a legacy bonus in a new variant's bonus pool")
	}
	removedSelection := NaturalDropSelection{TypeHash: "0xDFAB70B7", MainTrait: selection.MainTrait, SubParam: selection.SubParam}
	if _, _, err := patchNaturalDropTables(source, []NaturalDropSelection{removedSelection}); err == nil {
		t.Fatal("accepted a summon removed from the direct 2.1.1 reward pools")
	}
	// Every byte of the original summon pool rows, including the 249 newer
	// rows, must survive. The selected stone receives new private rows only.
	if !bytes.Equal(patched.SummonLot[4:len(source.SummonLot)], source.SummonLot[4:]) {
		t.Fatal("summon generation overwrote original bonus pools")
	}
	offset := rows[0xA34BDECB].Offset
	if !bytes.Equal(patched.Summon[:offset], source.Summon[:offset]) ||
		!bytes.Equal(patched.Summon[offset+40:], source.Summon[offset+40:]) {
		t.Fatal("summon generation modified a neighboring stone")
	}
	verifiedPools := map[uint32]bool{0xE184D5DA: true, 0x6F6D86B1: true, 0x042F0DCD: true, 0xEF0F5BCB: true}
	for pos := 8; pos < len(source.RewardSummonLot); pos += rewardSummonLotRowSize {
		pool := binary.LittleEndian.Uint32(source.RewardSummonLot[pos:])
		if !verifiedPools[pool] && !bytes.Equal(source.RewardSummonLot[pos:pos+rewardSummonLotRowSize], patched.RewardSummonLot[pos:pos+rewardSummonLotRowSize]) {
			t.Fatalf("unselected reward pool %#x was overwritten", pool)
		}
	}
	items, statuses, err := loadNaturalDropItemTables("", true, naturalDropGame211Version)
	if err != nil || len(statuses) != 3 {
		t.Fatalf("2.1.1 item bundle: %v", err)
	}
	pool, err := resolveNaturalDropItemRewardPool(items)
	if err != nil || pool != naturalDropDefaultItemPool {
		t.Fatalf("2.1.1 reward link: %08X / %v", pool, err)
	}
	itemCatalog, err := buildNaturalDropItemCatalog()
	if err != nil || len(itemCatalog) == 0 {
		t.Fatalf("reward item choices: %v", err)
	}
	itemHash, err := ParseHashHex(itemCatalog[0].Hash)
	if err != nil {
		t.Fatal(err)
	}
	modifiedItems, err := patchNaturalDropItemTable(items, []NaturalDropItemSelection{{ItemHash: itemCatalog[0].Hash, Quantity: 7, Weight: 10000}}, 1)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for pos := 8; pos < len(modifiedItems); pos += rewardLotTableRowSize {
		row := modifiedItems[pos : pos+rewardLotTableRowSize]
		if binary.LittleEndian.Uint32(row[8:]) == pool && binary.LittleEndian.Uint32(row[12:]) == itemHash {
			found = binary.LittleEndian.Uint32(row) == 7
			continue
		}
		if pos >= len(items.RewardLots) || !bytes.Equal(row, items.RewardLots[pos:pos+rewardLotTableRowSize]) {
			t.Fatalf("item generation overwrote unrelated reward row at %d", pos)
		}
	}
	if !found {
		t.Fatal("did not read back new quantity")
	}
}

func TestNaturalDrop211RejectsMixedVersionTemplates(t *testing.T) {
	dir := t.TempDir()
	// Each request accepts only whole-version fingerprints, not a valid table
	// from an earlier game with a coincidentally compatible record stride.
	for _, name := range []string{"summon.tbl", "reward.tbl"} {
		data, err := naturalDropBundledTable(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, statuses, err := loadNaturalDropTables(dir, true, naturalDropGame211Version); err == nil || len(statuses) != 1 || statuses[0].Valid {
		t.Fatalf("wrong summon table version accepted: %v / %v", statuses, err)
	}
	if _, statuses, err := loadNaturalDropItemTables(dir, true, naturalDropGame211Version); err == nil || len(statuses) != 1 || statuses[0].Valid {
		t.Fatalf("wrong item table version accepted: %v / %v", statuses, err)
	}
}

func TestNaturalDrop211RejectsLegacyOrForeignIndex(t *testing.T) {
	manifest := &naturalDropManifest{
		GameVersion: naturalDropGame206Version, GameExecutableSHA: game206ExecutableSHA256,
		OriginalIndexSHA: strings.Repeat("A", 64), DeployedIndexSHA: strings.Repeat("B", 64),
	}
	for _, digest := range []string{manifest.OriginalIndexSHA, manifest.DeployedIndexSHA} {
		if naturalDropValidate211Index(naturalDropGame211Version, digest, manifest) == nil {
			t.Fatal("legacy index must not be adopted by new game")
		}
	}
	if err := naturalDropValidate211Index(naturalDropGame211Version, naturalDropGame211IndexSHA, manifest); err != nil {
		t.Fatalf("clean new baseline must remain eligible for migration: %v", err)
	}
	manifest.GameVersion = naturalDropGame211Version
	manifest.GameExecutableSHA = naturalDropGame211ExecutableSHA
	manifest.OriginalIndexSHA = naturalDropGame211IndexSHA
	if err := naturalDropValidate211Index(naturalDropGame211Version, manifest.DeployedIndexSHA, manifest); err != nil {
		t.Fatalf("new owned index rejected before file ownership checks: %v", err)
	}
}

func TestNaturalDrop211RejectsLegacyRecoveryJournal(t *testing.T) {
	gameDir := t.TempDir()
	index := naturalDropTestIndex(t, nil)
	if err := os.WriteFile(filepath.Join(gameDir, "data.i"), index, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := naturalDropBeginPreparedTransaction(gameDir, index, index, nil, nil, nil, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := naturalDropRecoverPreparedTransaction(gameDir, naturalDropGame211Version); err == nil || !strings.Contains(err.Error(), "旧版游戏遗留") {
		t.Fatalf("legacy journal must halt without applying the snapshot: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, naturalDropPrepareJournalName)); err != nil {
		t.Fatalf("legacy journal not preserved: %v", err)
	}
}

// Uses only copies of the installed EXE/index and the independently extracted
// tables. No production deployment API is called with the game running.
func TestNaturalDrop211OfficialCopies(t *testing.T) {
	exe, dataIndex, tableDir := os.Getenv("GBFR_GAME_EXE_211_TEST"), os.Getenv("GBFR_DATA_INDEX_211_TEST"), os.Getenv("GBFR_TABLES_211_TEST")
	if exe == "" || dataIndex == "" || tableDir == "" {
		t.Skip("set GBFR_GAME_EXE_211_TEST, GBFR_DATA_INDEX_211_TEST and GBFR_TABLES_211_TEST to audit the official Steam files")
	}
	dir := t.TempDir()
	exeCopy, indexCopy := filepath.Join(dir, gameExeName), filepath.Join(dir, "data.i")
	copyNaturalDropTestFile(t, exe, exeCopy)
	copyNaturalDropTestFile(t, dataIndex, indexCopy)
	index, err := os.ReadFile(indexCopy)
	if err != nil {
		t.Fatal(err)
	}
	if err := naturalDropValidate211Index(naturalDropGame211Version, fileSHA256(index), nil); err != nil {
		t.Fatal(err)
	}
	app := &App{configPathOverride: filepath.Join(t.TempDir(), "config.json")}
	for _, source := range []string{"", tableDir} {
		workspace, err := app.GetNaturalDropWorkspace(source, exeCopy)
		if err != nil || workspace.GameVersion != naturalDropGame211Version || !workspace.IndexValid || len(workspace.Tables) != 11 ||
			!workspace.SigilTablesReady || !workspace.WrightstoneTablesReady || !workspace.SummonTablesReady || !workspace.ItemTablesReady {
			t.Fatalf("wrong 2.1.1 workspace: %v", err)
		}
	}
	shared, _, err := loadNaturalWrightstoneTables(tableDir, true)
	if err != nil {
		t.Fatal(err)
	}
	sigil, _, err := loadNaturalSigilTables(tableDir, true)
	if err != nil {
		t.Fatal(err)
	}
	options, err := buildNaturalSigilCatalog(shared.Lots, sigil.Gem)
	if err != nil || len(options) == 0 {
		t.Fatalf("no sigil test selections: %v", err)
	}
	shared, sigil, _, err = patchNaturalSigilTables(shared, sigil, []NaturalDropSigilSelection{{SigilHash: options[0].SigilHash}}, false)
	if err != nil {
		t.Fatal(err)
	}
	stones, err := buildNaturalWrightstoneCatalog()
	if err != nil || len(stones) == 0 || len(stones[0].SubTraits) < 2 {
		t.Fatalf("no wrightstone test selections: %v", err)
	}
	stone := stones[0]
	itemCatalog, err := buildNaturalDropItemCatalog()
	if err != nil || len(itemCatalog) == 0 {
		t.Fatalf("no item test selections: %v", err)
	}
	shared, _, err = patchNaturalWrightstoneTables(shared, []NaturalDropWrightstoneSelection{{
		MainTrait: stone.MainTrait.Hash, SubTrait1: stone.SubTraits[0].Hash, SubTrait2: stone.SubTraits[1].Hash,
	}}, false)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		naturalDropSigilTablePaths[0]:       sigil.Gem,
		naturalDropWrightstoneTablePaths[0]: shared.Items,
		naturalDropWrightstoneTablePaths[1]: shared.Lots,
		naturalDropWrightstoneTablePaths[2]: shared.RateGroups,
		naturalDropWrightstoneTablePaths[3]: shared.Gacha,
	}
	deployed, err := naturalDropBuildIndex(index, files)
	if err != nil {
		t.Fatal(err)
	}
	identity := naturalDropGameIdentityRecord{Version: naturalDropGame211Version, SHA256: naturalDropGame211ExecutableSHA}
	before, after := map[string][]byte{}, map[string][]byte{}
	for gamePath, data := range files {
		target := naturalDropRelativeTarget(gamePath)
		before[target], after[target] = nil, data
	}
	if err := naturalDropBeginPreparedTransaction(dir, index, deployed, before, nil, after, true, nil, identity); err != nil {
		t.Fatal(err)
	}
	if err := naturalDropCreateBackup(filepath.Join(dir, naturalDropBackupName), index); err != nil {
		t.Fatal(err)
	}
	for gamePath, data := range files {
		if err := naturalDropWriteAtomic(naturalDropTargetPath(dir, gamePath), data); err != nil {
			t.Fatal(err)
		}
	}
	if err := naturalDropWriteAtomic(indexCopy, deployed); err != nil {
		t.Fatal(err)
	}
	if err := naturalDropRecoverPreparedTransaction(dir, naturalDropGame211Version); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(indexCopy)
	if err != nil || !bytes.Equal(restored, index) {
		t.Fatalf("copy rollback did not restore the exact 2.1.1 index: %v", err)
	}
	for gamePath := range files {
		if _, err := os.Stat(naturalDropTargetPath(dir, gamePath)); !os.IsNotExist(err) {
			t.Fatalf("rollback left a generated table: %s / %v", gamePath, err)
		}
	}

	// Exercise the same file transactions the UI uses, only inside t.TempDir.
	// Test code has no path to a write in the active Steam installation.
	deploy, restore := app.DeployNaturalDropMod, app.RestoreNaturalDropDefaults
	if stoppedErr := naturalDropRequireStoppedProcesses(); stoppedErr != nil {
		t.Log("Game or mod manager is running; exercising only the isolated file transaction")
		deploy = func(request NaturalDropDeployRequest) (*NaturalDropDeployResult, error) {
			app.naturalDropMu.Lock()
			defer app.naturalDropMu.Unlock()
			return app.deployNaturalDropFilesLocked(request)
		}
		restore = func(request NaturalDropRestoreRequest) error {
			app.naturalDropMu.Lock()
			defer app.naturalDropMu.Unlock()
			return app.restoreNaturalDropFilesLocked(request)
		}
	} else {
		t.Log("Game is closed; exercising the public deployment and restore APIs")
	}
	result, err := deploy(NaturalDropDeployRequest{
		SourceDir: tableDir, GameExePath: exeCopy,
		Sigils:         []NaturalDropSigilSelection{{SigilHash: options[0].SigilHash}},
		Selections:     []NaturalDropSelection{{TypeHash: "0x3F572A17", MainTrait: "0x74AA75D6", SubParam: "0x1C02614A"}},
		Items:          []NaturalDropItemSelection{{ItemHash: itemCatalog[0].Hash, Quantity: 7, Weight: 10000}},
		ItemMultiplier: 1,
		Wrightstones: []NaturalDropWrightstoneSelection{{
			MainTrait: stone.MainTrait.Hash, SubTrait1: stone.SubTraits[0].Hash, SubTrait2: stone.SubTraits[1].Hash,
		}},
	})
	if err != nil || result.SelectedSummons != 1 || result.SelectedItems != 1 || result.SelectedSigils != 1 || result.SelectedWrightstones != 1 || len(result.GeneratedFiles) != 10 {
		t.Fatalf("2.1.1 file deployment failed: %+v / %v", result, err)
	}
	workspace, err := app.GetNaturalDropWorkspace("", exeCopy)
	if err != nil || !workspace.Installed || !workspace.Owned {
		t.Fatalf("2.1.1 deployment could not be reopened: %v", err)
	}
	err = restore(NaturalDropRestoreRequest{GameExePath: exeCopy})
	if err != nil {
		t.Fatal(err)
	}
	restored, err = os.ReadFile(indexCopy)
	if err != nil || !bytes.Equal(restored, index) {
		t.Fatalf("restore did not return the original 2.1.1 index: %v", err)
	}

	legacyIndex := naturalDropTestIndex(t, nil)
	target := naturalDropRelativeTarget(naturalDropWrightstoneTablePaths[0])
	legacyTable := []byte("legacy deployment fixture")
	legacyManifest, err := json.Marshal(naturalDropManifest{
		SchemaVersion: 4, Owner: naturalDropModID, GameVersion: naturalDropGame206Version,
		GameExecutableSHA: game206ExecutableSHA256, OriginalIndexSHA: fileSHA256(legacyIndex),
		// Even a previous-generation manifest that records this hash must not
		// make its old backup an acceptable restore target on 2.1.1.
		DeployedIndexSHA: fileSHA256(index), GeneratedFiles: map[string]string{target: fileSHA256(legacyTable)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		naturalDropBackupName: legacyIndex, naturalDropManifestName: legacyManifest, target: legacyTable,
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := naturalDropWriteAtomic(path, data); err != nil {
			t.Fatal(err)
		}
	}
	err = restore(NaturalDropRestoreRequest{GameExePath: exeCopy})
	if err != nil {
		t.Fatal(err)
	}
	restored, err = os.ReadFile(indexCopy)
	if err != nil || !bytes.Equal(restored, index) {
		t.Fatalf("legacy migration replaced the current 2.1.1 index: %v", err)
	}
	archives, err := filepath.Glob(filepath.Join(dir, naturalDropHistoryDirectoryName, "migration-*", naturalDropBackupName))
	if err != nil || len(archives) != 1 {
		t.Fatalf("legacy backup was not archived: %v", err)
	}
	archived, err := os.ReadFile(archives[0])
	if err != nil || !bytes.Equal(archived, legacyIndex) {
		t.Fatalf("legacy backup was not preserved intact: %v", err)
	}
}
