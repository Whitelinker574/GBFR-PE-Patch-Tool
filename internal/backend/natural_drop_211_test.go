package backend

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNaturalDrop211OnlyVerifiedOfflineScopes(t *testing.T) {
	for _, request := range []NaturalDropDeployRequest{
		{Selections: []NaturalDropSelection{{}}},
		{Items: []NaturalDropItemSelection{{}}, Sigils: []NaturalDropSigilSelection{{}}},
	} {
		if naturalDropValidateVersionSelections(naturalDropGame211Version, request) == nil {
			t.Fatal("new game accepted old reward tables")
		}
		if err := naturalDropValidateVersionSelections(naturalDropGame206Version, request); err != nil {
			t.Fatalf("older game unexpectedly rejected: %v", err)
		}
	}
	request := NaturalDropDeployRequest{Sigils: []NaturalDropSigilSelection{{}}, Wrightstones: []NaturalDropWrightstoneSelection{{}}}
	if err := naturalDropValidateVersionSelections(naturalDropGame211Version, request); err != nil {
		t.Fatal(err)
	}
	if isSupportedRuntimeExecutableDigest(naturalDropGame211ExecutableSHA) {
		t.Fatal("offline support must not enable live attachment")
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
		if err != nil || workspace.GameVersion != naturalDropGame211Version || !workspace.IndexValid || len(workspace.Tables) != 5 ||
			!workspace.SigilTablesReady || !workspace.WrightstoneTablesReady || workspace.SummonTablesReady || workspace.ItemTablesReady {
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
		Sigils: []NaturalDropSigilSelection{{SigilHash: options[0].SigilHash}},
		Wrightstones: []NaturalDropWrightstoneSelection{{
			MainTrait: stone.MainTrait.Hash, SubTrait1: stone.SubTraits[0].Hash, SubTrait2: stone.SubTraits[1].Hash,
		}},
	})
	if err != nil || result.SelectedSigils != 1 || result.SelectedWrightstones != 1 || len(result.GeneratedFiles) != 6 {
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
