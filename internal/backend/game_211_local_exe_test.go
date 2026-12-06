package backend

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
	"strings"
	"testing"
)

// Count references only to the already declared data slots. A count is
// corroboration; it does not discover an address, validate an object layout,
// or establish that the object is live.
func game211DeclaredDataRefs(sections []runtimePatchLocalExecutableSection, targets map[uint64]int) {
	for _, s := range sections {
		for i := 0; i+7 <= len(s.data); i++ {
			b := s.data[i : i+7]
			if (b[0] != 0x48 && b[0] != 0x4c) || (b[1] != 0x8b && b[1] != 0x8d) || b[2]&0xc7 != 0x05 {
				continue
			}
			target := int64(s.rva) + int64(i) + 7 + int64(int32(binary.LittleEndian.Uint32(b[3:7])))
			if target >= 0 {
				if _, declared := targets[uint64(target)]; declared {
					targets[uint64(target)]++
				}
			}
		}
	}
}

// An executable-file reference is different from the data it points at. In
// particular, bytes in a zero-initialized data section are not a pointer
// provenance test. The live test below checks the resulting typed records.
func TestGame211PairedPartyDataLayout(t *testing.T) {
	if os.Getenv("GBFR_GAME_EXE_202_CONTROL") == "" || os.Getenv("GBFR_GAME_EXE_211_TEST") == "" {
		t.Skip("both the 2.0.2 control and the 2.1.1 image are required for the paired check")
	}
	for _, tc := range []struct {
		name, env, digest string
		size              int64
		layout            runtimeGameLayout
		bagSlot           uintptr // dedicated data-only slot, not an editor profile
		walletSlot        uintptr // corroborated ordinary-account data reference
	}{
		{"steam-2.0.2-control", "GBFR_GAME_EXE_202_CONTROL", runtimePatchLocalGame202SHA256, runtimePatchLocalGame202Size, runtimeGameLayouts[0], runtimeGameLayouts[0].SummonInventoryPtrRVA, 0x7C49CB0},
		{"steam-2.1.1", "GBFR_GAME_EXE_211_TEST", naturalDropGame211ExecutableSHA, naturalDropGame211ExecutableSize, partyDetector211Layout(), summonBag211DataSlot, wallet211AccountSlot},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := os.Getenv(tc.env)
			if err := verifyRuntimePatchLocalGameIdentityExact(path, tc.size, tc.digest); err != nil {
				t.Fatal(err)
			}
			img, err := pe.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer img.Close()
			if img.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
				t.Fatal("not an amd64 PE")
			}
			sections, err := readRuntimePatchLocalExecutableSections(path)
			if err != nil {
				t.Fatal(err)
			}
			pattern, err := parseRuntimePatchPattern(runtimePatchPartyPointerAOB)
			if err != nil {
				t.Fatal(err)
			}
			matches := findRuntimePatchLocalPatternMatches(sections, pattern)
			if len(matches) != 1 || uintptr(matches[0].rva) != tc.layout.PartyPointerRVA {
				t.Fatal("party accessor is not unique at the expected RVA")
			}
			rva := matches[0].rva
			prologue := runtimePatchLocalBytesAtRVA(sections, rva, 7)
			if len(prologue) != 7 || !bytes.Equal(prologue[:3], []byte{0x48, 0x8b, 0x0d}) {
				t.Fatal("party accessor is not the expected RIP-relative read")
			}
			target := int64(rva) + 7 + int64(int32(binary.LittleEndian.Uint32(prologue[3:])))
			if target != int64(tc.layout.PartySlotTableRVA) {
				t.Fatalf("accessor target %X is not the declared party slot table", target)
			}
			ranges := []struct {
				label         string
				start, length uintptr
			}{
				{"party slots", tc.layout.PartySlotTableRVA, 4 * 8}, {"party handles", tc.layout.PartyHandleTableRVA, 4 * runtimePatchPartyHandleStride},
				{"entity registry pointer", tc.layout.PartyEntityTableRVA, 8}, {"skillboard manager pointer", tc.layout.PartyCharaPowerRVA, 8},
				{"account summon backpack pointer", tc.bagSlot, 8},
				{"ordinary wallet data slot", tc.walletSlot, 8},
			}
			refs := map[uint64]int{}
			for _, v := range ranges {
				refs[uint64(v.start)] = 0
			}
			game211DeclaredDataRefs(sections, refs)
			for _, v := range ranges {
				matches := 0
				for _, section := range img.Sections {
					lo := uint64(section.VirtualAddress)
					hi := lo + uint64(section.VirtualSize)
					start := uint64(v.start)
					if section.Name == ".data" && section.Characteristics&pe.IMAGE_SCN_MEM_EXECUTE == 0 &&
						section.Characteristics&pe.IMAGE_SCN_MEM_READ != 0 && start >= lo && start < hi && uint64(v.length) <= hi-start && v.start%8 == 0 {
						matches++
					}
				}
				if matches != 1 {
					t.Errorf("%s does not have a complete aligned range in data: %X", v.label, v.start)
				}
				t.Logf("%s: aligned data RVA %X, matching direct-reference encodings %d", v.label, v.start, refs[uint64(v.start)])
				if refs[uint64(v.start)] == 0 {
					t.Errorf("%s has no corroborating direct reference", v.label)
				}
			}
			if tc.layout.PartyHandleTableRVA+4*runtimePatchPartyHandleStride > tc.layout.PartySlotTableRVA {
				t.Fatal("handle table overlaps party slots")
			}
		})
	}
}

// Compare the prevalence of the shipped signatures in the full executable
// sections of BOTH pinned files. Counts do not certify field semantics or
// authorize a runtime operation. No process is opened.
func TestGame211PairedSignatureCoverage(t *testing.T) {
	old, current := os.Getenv("GBFR_GAME_EXE_202_CONTROL"), os.Getenv("GBFR_GAME_EXE_211_TEST")
	if old == "" || current == "" {
		t.Skip("both original game images are required")
	}
	var sections [2][]runtimePatchLocalExecutableSection
	for i, im := range []struct {
		path, digest string
		size         int64
	}{
		{old, runtimePatchLocalGame202SHA256, runtimePatchLocalGame202Size},
		{current, naturalDropGame211ExecutableSHA, naturalDropGame211ExecutableSize},
	} {
		if err := verifyRuntimePatchLocalGameIdentityExact(im.path, im.size, im.digest); err != nil {
			t.Fatal(err)
		}
		var err error
		sections[i], err = readRuntimePatchLocalExecutableSections(im.path)
		if err != nil {
			t.Fatal(err)
		}
	}
	// These are read-only legacy panel identity checks, not data offsets.
	// Mask only decoded rel32/RIP operands for the two relocation-sensitive
	// controls. Their disappearance is more informative than a stale RVA.
	for _, guard := range []struct {
		index    int
		operands []int
		newRVA   uint32
	}{
		{0, nil, 0}, // short function with two relative operands; exact match only
		{1, nil, 0x2D2C41},
		{2, []int{12}, 0},
		{3, []int{19, 41}, 0},
	} {
		g := runtimeCharacterPanelVersionGuards[guard.index]
		sig := exactRuntimePatchPattern(g.Bytes)
		for _, pos := range guard.operands {
			clear(sig.Mask[pos : pos+4])
			clear(sig.Values[pos : pos+4])
		}
		if err := validateRuntimePatchPattern(sig); err != nil {
			t.Fatalf("panel guard %d: %v", guard.index+1, err)
		}
		oldHits := findRuntimePatchLocalPatternMatches(sections[0], sig)
		newHits := findRuntimePatchLocalPatternMatches(sections[1], sig)
		if len(oldHits) != 1 || uintptr(oldHits[0].rva) != g.RVA {
			t.Fatalf("invalid panel control %d", guard.index+1)
		}
		if guard.newRVA == 0 && len(newHits) != 0 || guard.newRVA != 0 && (len(newHits) != 1 || newHits[0].rva != guard.newRVA) {
			t.Fatalf("legacy panel guard %d: unexpected matches %v", guard.index+1, newHits)
		}
	}
	fromMask := func(b []byte, m []bool) runtimePatchPattern {
		t.Helper()
		if len(b) != len(m) {
			t.Fatal("mask length differs from signature length")
		}
		p := exactRuntimePatchPattern(b)
		for i, fixed := range m {
			if !fixed {
				p.Mask[i] = 0
				p.Values[i] = 0
			}
		}
		return p
	}
	parse := func(s string) runtimePatchPattern {
		t.Helper()
		p, err := parseRuntimePatchPattern(s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, tc := range []struct {
		name string
		p    runtimePatchPattern
		want [2]int
	}{
		{"party", parse(runtimePatchPartyPointerAOB), [2]int{1, 1}},
		{"selected-material", parse(runtimePatchSelectedMaterialAOB), [2]int{1, 1}},
		{"selected-key-item", parse(runtimePatchSelectedKeyItemAOB), [2]int{1, 1}},
		{"material-inventory", parse(runtimeInventoryMaterialAOB), [2]int{1, 1}},
		{"sigil", parse(runtimeSigilHookAOB), [2]int{1, 1}},
		{"wrightstone", parse(runtimeWrightstoneHookAOB), [2]int{1, 1}},
		{"weapon-focus", exactRuntimePatchPattern(weaponMemoryGuardBytes), [2]int{1, 1}},
		{"item-save", parse(runtimeItemSaveFunctionAOB), [2]int{1, 1}},
		{"gravity", exactRuntimePatchPattern(runtimeSpatialGravityContext), [2]int{1, 1}},
		{"face-accessory", fromMask(faceAccessoryPattern, faceAccessoryMask), [2]int{}},
		{"continuous-challenge", fromMask(infiniteChallengePattern, infiniteChallengeMask), [2]int{1, 0}},
		{"trophy", fromMask(unlockAllTrophyPattern, unlockAllTrophyMask), [2]int{}},
		{"terminus-drop", fromMask(terminusDropPattern, terminusDropMask), [2]int{1, 1}},
		{"conflux-currency", fromMask(cpStorePattern, cpStoreMask), [2]int{1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateRuntimePatchPattern(tc.p); err != nil {
				t.Fatal(err)
			}
			got := [2]int{len(findRuntimePatchLocalPatternMatches(sections[0], tc.p)), len(findRuntimePatchLocalPatternMatches(sections[1], tc.p))}
			t.Logf("whole-file counts 2.0.2/2.1.1 = %v", got)
			if got != tc.want {
				t.Errorf("want %v", tc.want)
			}
		})
	}
}

// Compare existing checkpoints AT THEIR OLD POSITIONS. No search for
// alternative patch or call sites. No enabling writes from a matching prefix.
func TestGame211PreviousCheckpointsAtOldPositions(t *testing.T) {
	path := os.Getenv("GBFR_GAME_EXE_211_TEST")
	if path == "" {
		t.Skip("set GBFR_GAME_EXE_211_TEST")
	}
	if err := verifyRuntimePatchLocalGameIdentityExact(path, naturalDropGame211ExecutableSize, naturalDropGame211ExecutableSHA); err != nil {
		t.Fatal(err)
	}
	sections, err := readRuntimePatchLocalExecutableSections(path)
	if err != nil {
		t.Fatal(err)
	}
	l := runtimeGameLayouts[4]
	if l.Version != "2.0.6" {
		t.Fatal("expected 2.0.6 control layout")
	}
	check := func(label string, addr uintptr, p runtimePatchPattern) {
		t.Helper()
		b := runtimePatchLocalBytesAtRVA(sections, uint32(addr), len(p.Values))
		if len(b) != len(p.Values) {
			t.Errorf("%s: old location not backed by executable file bytes", label)
			return
		}
		if matchRuntimePatchPattern(b, p) {
			t.Errorf("%s: old context matches at its old position; requires separate semantic review", label)
			return
		}
		checked, different := 0, 0
		for i, mask := range p.Mask {
			if mask == 0 {
				continue
			}
			checked++
			if (b[i]^p.Values[i])&mask != 0 {
				different++
			}
		}
		sum := sha256.Sum256(b)
		t.Logf("%s: old RVA=%X, changed compared byte positions=%d/%d, on-disk window SHA256 prefix=%X", label, addr, different, checked, sum[:6])
	}
	for _, v := range []struct {
		name    string
		addr    uintptr
		pattern string
	}{
		{"party accessor", l.PartyPointerRVA, runtimePatchPartyPointerAOB},
		{"selected material", l.SelectedMaterialRVA, runtimePatchSelectedMaterialAOB},
		{"selected key item", l.SelectedKeyItemRVA, runtimePatchSelectedKeyItemAOB},
		{"inventory material", l.InventoryMaterialRVA, runtimeInventoryMaterialAOB},
		{"sigil", l.SigilHookRVA, runtimeSigilHookAOB},
		{"wrightstone", l.WrightstoneHookRVA, runtimeWrightstoneHookAOB},
		{"item save", l.SaveFunctionRVA, runtimeItemSaveFunctionAOB},
	} {
		p, e := parseRuntimePatchPattern(v.pattern)
		if e != nil {
			t.Fatal(e)
		}
		check(v.name, v.addr, p)
	}
	check("weapon focus", l.WeaponHookRVA, exactRuntimePatchPattern(weaponMemoryGuardBytes))
	check("gravity context", l.SpatialGravityRVA-runtimeSpatialGravityContextBack, exactRuntimePatchPattern(runtimeSpatialGravityContext))
	for i, g := range runtimeCharacterPanel206VersionGuards {
		check(fmt.Sprintf("legacy character panel %d", i+1), g.RVA, exactRuntimePatchPattern(g.Bytes))
	}
}

// Use an independent observation of the in-game equipment screen, never a
// synthetic save value or the same process layout as its own expected value.
func TestGame211EquippedActorPanelCrossCheck(t *testing.T) {
	want := os.Getenv("GBFR_211_OBSERVED_PANEL")
	if want == "" {
		t.Skip("set GBFR_211_OBSERVED_PANEL to characterHash,HP,attack,displayStun,crit from the equipment screen")
	}
	chara, _, ok := strings.Cut(want, ",")
	if !ok {
		t.Fatal("missing expected panel values")
	}
	stats, err := (&App{}).LoadoutRuntimePanelStats(chara)
	if err != nil {
		t.Fatal(err)
	}
	if stats.GameVersion != "2.1.1" || !stats.RuntimeVerified || !stats.Coverage.Panel || stats.StunField.StableReads != 3 {
		t.Fatalf("expected a verified 2.1.1 panel, got version %s, verification %q", stats.GameVersion, stats.Verification)
	}
	got := fmt.Sprintf("%s,%d,%d,%g,%g", stats.CharacterHash, stats.HP, stats.Attack, stats.StunPower, stats.CritRate)
	if got != want {
		t.Fatalf("actor equipment block=%s; independently observed panel=%s; do not use the two as interchangeable", got, want)
	}
	t.Logf("three stable actor reads matched the observed panel: %s", got)
	other := runtimeOwnerCharacterHash["PL0000"]
	if hashText(other) == stats.CharacterHash {
		other = runtimeOwnerCharacterHash["PL0400"]
	}
	if other == 0 {
		t.Fatal("no alternate character identity for negative control")
	}
	if row, e := (&App{}).LoadoutRuntimePanelStats(hashText(other)); e == nil || row != nil {
		t.Fatal("returned the active local actor's panel for a different identity")
	}
}

// Compare consumers of the old timer *data pointer*, not code addresses. Two
// different current data slots share long unchanged tails; neither alone is
// evidence of the current timer's layout or even that a timer is loaded.
func TestGame211ConfluxTimerDataAmbiguity(t *testing.T) {
	old, next := os.Getenv("GBFR_GAME_EXE_202_CONTROL"), os.Getenv("GBFR_GAME_EXE_211_TEST")
	if old == "" || next == "" {
		t.Skip("requires both original PE images")
	}
	ctx := map[[51]byte]bool{}
	counts := map[uint32]int{}
	for i, im := range []struct {
		path, digest string
		size         int64
	}{
		{old, runtimePatchLocalGame202SHA256, runtimePatchLocalGame202Size},
		{next, naturalDropGame211ExecutableSHA, naturalDropGame211ExecutableSize},
	} {
		if err := verifyRuntimePatchLocalGameIdentityExact(im.path, im.size, im.digest); err != nil {
			t.Fatal(err)
		}
		p, err := pe.Open(im.path)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		code, data := p.Section(".text"), p.Section(".data")
		if code == nil || data == nil {
			t.Fatal("missing PE sections")
		}
		b, err := code.Data()
		if err != nil {
			t.Fatal(err)
		}
		b = b[:min(uint64(len(b)), uint64(code.VirtualSize))]
		for n := 0; n+55 <= len(b); n++ {
			if (b[n] != 0x48 && b[n] != 0x4c) || b[n+1] != 0x8b || b[n+2]&0xc7 != 5 {
				continue
			}
			dest := int64(code.VirtualAddress) + int64(n) + 7 + int64(int32(binary.LittleEndian.Uint32(b[n+3:])))
			if dest%8 != 0 || dest < int64(data.VirtualAddress) || dest+8 > int64(data.VirtualAddress)+int64(data.VirtualSize) {
				continue
			}
			if i == 0 && dest != int64(confluxTimerManagerPointerRVA202) {
				continue
			}
			var key [51]byte
			copy(key[:3], b[n:n+3])
			copy(key[3:], b[n+7:n+55])
			if i == 0 {
				ctx[key] = true
			} else if ctx[key] {
				counts[uint32(dest)]++
			}
		}
	}
	if len(ctx) != 2129 || len(counts) != 2 || counts[0x7d29198] != 8 || counts[0x7d28a60] != 5 {
		t.Fatalf("unexpected data cross-references: %d control contexts; new %v", len(ctx), counts)
	}
	t.Log("two different current data slots share the old timer consumer context; no unique manager proven")
}

// Fixed old data slots only. In particular, a .data entry (or a zero read in
// town) cannot tell us that a live, mode-specific timer is available.
func TestGame211LegacyInventoryAndConfluxDataControls(t *testing.T) {
	oldPath, newPath := os.Getenv("GBFR_GAME_EXE_202_CONTROL"), os.Getenv("GBFR_GAME_EXE_211_TEST")
	if oldPath == "" || newPath == "" {
		t.Skip("both pinned images required")
	}
	if err := verifyRuntimePatchLocalGameIdentityExact(oldPath, runtimePatchLocalGame202Size, runtimePatchLocalGame202SHA256); err != nil {
		t.Fatal(err)
	}
	if err := verifyRuntimePatchLocalGameIdentityExact(newPath, naturalDropGame211ExecutableSize, naturalDropGame211ExecutableSHA); err != nil {
		t.Fatal(err)
	}
	oldSecs, err := readRuntimePatchLocalExecutableSections(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	newSecs, err := readRuntimePatchLocalExecutableSections(newPath)
	if err != nil {
		t.Fatal(err)
	}
	timer206, err := confluxTimerManagerPointerRVAForDigest(game206ExecutableSHA256)
	if err != nil {
		t.Fatal(err)
	}
	oldRefs := map[uint64]int{uint64(runtimeGameLayouts[0].SummonInventoryPtrRVA): 0, uint64(confluxTimerManagerPointerRVA202): 0}
	newRefs := map[uint64]int{uint64(runtimeGameLayouts[4].SummonInventoryPtrRVA): 0, uint64(timer206): 0}
	game211DeclaredDataRefs(oldSecs, oldRefs)
	game211DeclaredDataRefs(newSecs, newRefs)
	for _, v := range []struct {
		label           string
		control, old206 uintptr
	}{{"summon inventory", runtimeGameLayouts[0].SummonInventoryPtrRVA, runtimeGameLayouts[4].SummonInventoryPtrRVA}, {"Conflux timer", confluxTimerManagerPointerRVA202, timer206}} {
		old, new := oldRefs[uint64(v.control)], newRefs[uint64(v.old206)]
		t.Logf("%s: fixed old slot direct-read/LEA encodings: 2.0.2 control=%d; 2.1.1 at 2.0.6 slot=%d (not runtime validation)", v.label, old, new)
		if old == 0 {
			t.Errorf("no positive control for %s with this encoding check", v.label)
		}
	}
}

// Establish semantic evidence for the skillboard data pointer and the local
// four equipped summons. A preset can differ from the game's active mastery
// route; verify only the independently observed degree of overlap.
func TestGame211LiveSkillboardAndSummonControls(t *testing.T) {
	path := os.Getenv("GBFR_PARTY_211_PRESET_SAVE_QA")
	wantOverlap := os.Getenv("GBFR_211_EXPECTED_MASTERY_OVERLAP")
	if os.Getenv("GBFR_PARTY_211_LIVE_QA") != "1" || path == "" || wantOverlap == "" {
		t.Skip("requires a loaded actor, a matching save copy and an independent expected overlap (e.g. 49/50)")
	}
	p, err := openReadOnlyLayoutProcess(windowsReadOnlyProcessBackend{}, charaProcessName, runtimeCharacterPanelRuntimeLayouts, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.version != "2.1.1" {
		t.Fatal("not the 2.1.1 actor reader")
	}
	f, err := readStableRuntimePatchPartySnapshots(func() (runtimePatchPartySnapshot, error) { return detector211Snapshot(p, p.moduleBase) })
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(f.Entities) != 4 || f.Entities[0].Loadout == nil {
		t.Fatal("no local record")
	}
	me := f.Entities[0].Loadout
	if !me.Stable || !me.Available || !me.MasteryAvailable || len(me.Mastery) == 0 || len(me.Summons) != 4 {
		t.Fatal("need populated mastery and four local summons for this check")
	}
	app := &App{}
	ctx, err := app.LoadoutStatContext(path, me.CharacterHash)
	if err != nil {
		t.Fatal(err)
	}
	if len(ctx.EquippedSummons) != 4 {
		t.Fatal("save does not have four equipped summons")
	}
	for i, s := range me.Summons {
		other := ctx.EquippedSummons[i]
		if s.Index != i || !strings.EqualFold(s.TypeHashHex, other.TypeHash) || !strings.EqualFold(s.MainTraitHex, other.MainTraitHash) || !strings.EqualFold(s.SubParamHex, other.SubParamHash) || int(s.MainTraitLevel) != other.MainTraitLevel || int(s.SubParamLevel) != other.SubParamLevel {
			t.Fatalf("summon slot %d does not match save evidence", i)
		}
	}
	unique := map[string]bool{}
	for _, n := range me.Mastery {
		if n.Hash == "" || unique[n.Hash] {
			t.Fatal("empty or duplicate read-only skillboard node")
		}
		unique[n.Hash] = true
	}
	groups, err := app.LoadoutList(path)
	if err != nil {
		t.Fatal(err)
	}
	best := 0
	for _, g := range groups {
		for _, l := range g.Loadouts {
			if !strings.EqualFold(l.CharaHash, me.CharacterHash) || !strings.EqualFold(l.WeaponHash, me.Weapon.HashHex) {
				continue
			}
			keys := map[string]bool{}
			for _, n := range l.Mastery {
				keys[n.Hash] = true
			}
			count := 0
			for k := range unique {
				if keys[k] {
					count++
				}
			}
			best = max(best, count)
		}
	}
	got := fmt.Sprintf("%d/%d", best, len(unique))
	if got != wantOverlap {
		t.Fatalf("mastery overlap %s does not match expected %s (check selected actor and save copy)", got, wantOverlap)
	}
	t.Logf("stable local actor; equipped summons 4/4 in slot order, best same-character/weapon mastery overlap %s (not proof of exact route)", got)
}
