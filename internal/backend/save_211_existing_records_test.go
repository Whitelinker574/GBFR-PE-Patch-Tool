package backend

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Opt-in for a known newer game-written role save. The source is never the
// write target. This tests old, well-known fields, not creation of new summons.
func TestGBFR211ExistingEnhancementResetRoundTrip(t *testing.T) {
	source := strings.TrimSpace(os.Getenv("GBFR_ROLE_SAVE_211_QA"))
	if source == "" {
		t.Skip("set GBFR_ROLE_SAVE_211_QA to a 2.1.1 role-save copy")
	}
	original, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "Enhancement211Copy.dat")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{}
	snapshot, err := app.CharacterEnhancementInspect(path)
	if err != nil {
		t.Fatal(err)
	}
	var target string
	for _, character := range snapshot.Characters {
		if character.Learned > 0 {
			target = character.Hash
			break
		}
	}
	if target == "" {
		t.Fatal("fixture has no learned enhancement nodes")
	}
	result, err := app.ResetCharacterEnhancement(CharacterEnhancementResetRequest{
		Path: path, ExpectedRevision: snapshot.Revision, CharacterHash: target, Mode: enhancementResetAll,
	})
	if err != nil || result.Changed == 0 || result.Verified == 0 || result.Revision == snapshot.Revision {
		t.Fatalf("copy reset/readback failed: %+v / %v", result, err)
	}
	backup, err := os.ReadFile(result.BackupPath)
	if err != nil || !bytes.Equal(backup, original) {
		t.Fatalf("reset backup was not an exact copy: %v", err)
	}
	current, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(current, original) {
		t.Fatalf("source fixture changed: %v", err)
	}
}
