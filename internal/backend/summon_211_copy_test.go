package backend

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
}
