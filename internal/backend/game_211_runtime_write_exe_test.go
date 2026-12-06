package backend

import (
	"bytes"
	"encoding/binary"
	"os"
	"regexp"
	"sort"
	"testing"
)

func loadLocalGame211Sections(t *testing.T) (string, []runtimePatchLocalExecutableSection) {
	t.Helper()
	path := os.Getenv("GBFR_GAME_EXE_211_TEST")
	if path == "" {
		t.Skip("set GBFR_GAME_EXE_211_TEST to the local 2.1.1 granblue_fantasy_relink.exe path")
	}
	if err := verifyRuntimePatchLocalGameIdentityExact(path, naturalDropGame211ExecutableSize, naturalDropGame211ExecutableSHA); err != nil {
		t.Fatal(err)
	}
	sections, err := readRuntimePatchLocalExecutableSections(path)
	if err != nil {
		t.Fatal(err)
	}
	return path, sections
}

func TestGame211NativeCompanionSignaturesAreUnique(t *testing.T) {
	_, sections := loadLocalGame211Sections(t)
	source, err := os.ReadFile("../../src_dll/patch_core/dllmain.cpp")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`"((?:[0-9A-F?]{2} ){4,}[0-9A-F?]{2})"`)
	unique := map[string]struct{}{}
	for _, match := range literal.FindAllSubmatch(source, -1) {
		unique[string(match[1])] = struct{}{}
	}
	patterns := make([]string, 0, len(unique))
	for raw := range unique {
		patterns = append(patterns, raw)
	}
	sort.Strings(patterns)
	for _, raw := range patterns {
		pattern, err := parseRuntimePatchPattern(raw)
		if err != nil {
			t.Fatalf("parse native signature %q: %v", raw, err)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, pattern)
		if len(matches) != 1 {
			t.Errorf("2.1.1 native signature %q matches=%s", raw, formatRuntimePatchLocalMatchLocations(matches))
		}
	}
	if len(patterns) < 30 {
		t.Fatalf("native signature coverage=%d, want at least 30", len(patterns))
	}
	if path202 := os.Getenv("GBFR_GAME_EXE_202_TEST"); path202 != "" {
		sec202, err := readRuntimePatchLocalExecutableSections(path202)
		if err != nil {
			t.Fatal(err)
		}
		for _, raw := range patterns {
			pattern, _ := parseRuntimePatchPattern(raw)
			matches := findRuntimePatchLocalPatternMatches(sec202, pattern)
			if len(matches) != 1 {
				t.Errorf("2.0.2 control native signature %q matches=%s", raw, formatRuntimePatchLocalMatchLocations(matches))
			}
		}
	}
	t.Logf("verified %d native companion AOB literals on 2.1.1", len(patterns))
}

func TestGame211CoreAndRuntimeWriteSites(t *testing.T) {
	_, sections := loadLocalGame211Sections(t)
	layout := runtimeGameLayouts[len(runtimeGameLayouts)-1]
	if layout.Version != "2.1.1" {
		t.Fatalf("last runtimeGameLayouts entry=%q, want 2.1.1", layout.Version)
	}

	checks := []struct {
		name     string
		aob      string
		rva      uintptr
		original []byte
	}{
		{name: "party pointer", aob: runtimePatchPartyPointerAOB, rva: layout.PartyPointerRVA},
		{name: "selected material", aob: runtimePatchSelectedMaterialAOB, rva: layout.SelectedMaterialRVA, original: runtimePatchSelectedMaterialOriginal},
		{name: "selected key item", aob: runtimePatchSelectedKeyItemAOB, rva: layout.SelectedKeyItemRVA, original: runtimePatchSelectedKeyItemOriginal},
		{name: "inventory material", aob: runtimeInventoryMaterialAOB, rva: layout.InventoryMaterialRVA},
		{name: "sigil hook", aob: runtimeSigilHookAOB, rva: layout.SigilHookRVA, original: sigilMemoryOriginalBytes},
		{name: "wrightstone hook", aob: runtimeWrightstoneHookAOB, rva: layout.WrightstoneHookRVA, original: wrightstoneMemoryOriginalBytes},
		{name: "weapon hook", aob: runtimeWeaponHookAOB, rva: layout.WeaponHookRVA, original: weaponMemoryGuardBytes},
		{name: "save function", aob: runtimeItemSaveFunctionAOB, rva: layout.SaveFunctionRVA, original: gameSaveFunctionPrologue},
		{name: "summon duration", aob: summonDurationAOB, rva: summonDurationRVAForDigest(game211ExecutableSHA256), original: summonDurationOriginalForDigest(game211ExecutableSHA256)},
		{name: "task score", aob: taskScoreAOB, rva: taskScoreRVAForDigest(game211ExecutableSHA256), original: taskScoreOriginal},
	}
	for _, check := range checks {
		pattern, err := parseRuntimePatchPattern(check.aob)
		if err != nil {
			t.Fatal(err)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, pattern)
		if len(matches) != 1 || uintptr(matches[0].rva) != check.rva {
			t.Errorf("%s matches=%s, want RVA 0x%X", check.name, formatRuntimePatchLocalMatchLocations(matches), check.rva)
			continue
		}
		if len(check.original) != 0 {
			actual := runtimePatchLocalBytesAtRVA(sections, matches[0].rva, len(check.original))
			if !bytes.Equal(actual, check.original) {
				t.Errorf("%s original=% X, want=% X", check.name, actual, check.original)
			}
		}
		if check.name == "party pointer" {
			entry := runtimePatchLocalBytesAtRVA(sections, matches[0].rva, 7)
			resolved := int64(matches[0].rva) + 7 + int64(int32(binary.LittleEndian.Uint32(entry[3:7])))
			if resolved != int64(layout.PartySlotTableRVA) {
				t.Errorf("party slot table RVA=0x%X, want 0x%X", resolved, layout.PartySlotTableRVA)
			}
		}
	}

	// Free consumption (11/11)
	for i, spec := range freeConsumptionSites {
		pattern, err := parseRuntimePatchPattern(spec.AOB)
		if err != nil {
			t.Fatal(err)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, pattern)
		wantRVA := freeConsumptionRVAForDigest(i, game211ExecutableSHA256)
		if len(matches) != 1 || uintptr(matches[0].rva) != wantRVA {
			t.Errorf("free consumption[%d] %s matches=%s, want 0x%X", i, spec.Label, formatRuntimePatchLocalMatchLocations(matches), wantRVA)
		}
	}

	// Side quests (2/2)
	for i, spec := range taskSideQuestSpecs {
		pattern, err := parseRuntimePatchPattern(spec.AOB)
		if err != nil {
			t.Fatal(err)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, pattern)
		wantRVA := taskSideQuestRVAForDigest(i, game211ExecutableSHA256)
		if len(matches) != 1 || uintptr(matches[0].rva) != wantRVA {
			t.Errorf("side quest[%d] matches=%s, want 0x%X", i, formatRuntimePatchLocalMatchLocations(matches), wantRVA)
		}
	}

	// Spatial gravity, flight, jump
	if got := runtimePatchLocalBytesAtRVA(sections, uint32(layout.SpatialGravityRVA-4), len(runtimeSpatialGravityContext)); !bytes.Equal(got, runtimeSpatialGravityContext) {
		t.Errorf("spatial gravity context mismatch at 0x%X", layout.SpatialGravityRVA-4)
	}
	if got := runtimePatchLocalBytesAtRVA(sections, uint32(runtimeSpatialFlightRVAForLayout(layout)), len(runtimeSpatialFlightHookOriginal)); !bytes.Equal(got, runtimeSpatialFlightHookOriginal) {
		t.Errorf("spatial flight prologue mismatch at 0x%X", runtimeSpatialFlightRVAForLayout(layout))
	}
	gateRVA, checkRVA, ok := runtimeSpatialJumpRVAs(layout)
	if !ok {
		t.Fatal("missing 2.1.1 jump RVAs")
	}
	if got := runtimePatchLocalBytesAtRVA(sections, uint32(gateRVA-7), len(runtimeSpatialJumpGateContext)); !bytes.Equal(got, runtimeSpatialJumpGateContextForLayout(layout)) {
		t.Errorf("jump gate context mismatch at 0x%X", gateRVA-7)
	}
	if got := runtimePatchLocalBytesAtRVA(sections, uint32(checkRVA-22), len(runtimeSpatialJumpCheckContext)); !bytes.Equal(got, runtimeSpatialJumpCheckContextForLayout(layout)) {
		t.Errorf("jump check context mismatch at 0x%X", checkRVA-22)
	}

	// Infinite challenge 2.1.1, CP store 2.1.1, Overlimit, Currency capture
	masked := func(name string, pat []byte, mask []bool) uint32 {
		p := exactRuntimePatchPattern(pat)
		for i, exact := range mask {
			if !exact {
				p.Values[i] = 0
				p.Mask[i] = 0
			}
		}
		matches := findRuntimePatchLocalPatternMatches(sections, p)
		if len(matches) != 1 {
			t.Errorf("%s matches=%s", name, formatRuntimePatchLocalMatchLocations(matches))
			return 0
		}
		return matches[0].rva
	}
	icPat, icMask, _, _ := infiniteChallengeSpecForDigest(game211ExecutableSHA256)
	if rva := masked("infinite challenge 2.1.1", icPat, icMask); rva != 0x3173CA5 {
		t.Errorf("infinite challenge 2.1.1 RVA=0x%X, want 0x3173CA5", rva)
	}
	if rva := masked("CP store 2.1.1", cpStorePattern211, cpStoreMask211); rva != 0x422E22D {
		t.Errorf("CP store 2.1.1 RVA=0x%X, want 0x422E22D", rva)
	}
	if rva := masked("overlimit", overLimitSelectedPattern, overLimitSelectedMask); rva != 0x1C14AB4 {
		t.Errorf("overlimit 2.1.1 RVA=0x%X, want 0x1C14AB4", rva)
	}
	if rva := masked("currency capture", currencyCapturePattern, currencyCaptureMask); rva != 0x932B06 {
		t.Errorf("currency capture 2.1.1 RVA=0x%X, want 0x932B06", rva)
	}

	// Monster patch points + 2.1.1 shared dual-boss HP/OD contexts
	for _, point := range monsterPatchPoints {
		if !point.Available || point.ID == "inventory_set_45" || point.AOB == "" {
			continue
		}
		pattern, err := parseRuntimePatchPattern(point.AOB)
		if err != nil {
			t.Fatal(err)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, pattern)
		if len(matches) != 1 || uintptr(matches[0].rva)+point.AOBOffset != point.RVA211 {
			t.Errorf("monster point %s matches=%s, want 0x%X", point.ID, formatRuntimePatchLocalMatchLocations(matches), point.RVA211)
		}
	}
	if !bytes.Equal(runtimePatchLocalBytesAtRVA(sections, uint32(monsterODShared211RVA-6), 6), monsterODShared206Prefix) {
		t.Fatal("2.1.1 shared OD prefix mismatch")
	}
	for _, row := range []struct {
		name           string
		rva            uintptr
		original, tail []byte
	}{
		{"monster_hp_shared_211", monsterHPShared211RVA, monsterHPShared211Original, monsterHPShared211Tail},
		{"monster_od_shared_211", monsterODShared211RVA, monsterODShared206Original, odInline211Sites[0].Tail},
	} {
		want := append(append([]byte(nil), row.original...), row.tail...)
		got := runtimePatchLocalBytesAtRVA(sections, uint32(row.rva), len(want))
		if !bytes.Equal(got, want) {
			t.Errorf("%s bytes mismatch at 0x%X", row.name, row.rva)
		}
		matches := findRuntimePatchLocalPatternMatches(sections, exactRuntimePatchPattern(want))
		if len(matches) != 1 || uintptr(matches[0].rva) != row.rva {
			t.Errorf("%s not unique at 0x%X: %s", row.name, row.rva, formatRuntimePatchLocalMatchLocations(matches))
		}
	}
	for _, site := range odInline211Sites {
		want := append(append([]byte(nil), odRateInlineOriginal...), site.Tail...)
		got := runtimePatchLocalBytesAtRVA(sections, uint32(site.RVA), len(want))
		if !bytes.Equal(got, want) {
			t.Errorf("2.1.1 OD inline site 0x%X mismatch", site.RVA)
		}
	}
}

func TestGame211RuntimeCatalog(t *testing.T) {
	_, sections := loadLocalGame211Sections(t)
	catalog, err := decodeRuntimePatchCatalog(runtimePatchCatalogJSON)
	if err != nil {
		t.Fatal(err)
	}
	verified := 0
	for _, feature := range catalog.Features {
		for siteIndex, catalogSite := range feature.Sites {
			site, err := runtimePatchSiteForExecutable(catalogSite, game211ExecutableSHA256)
			if err != nil {
				t.Fatalf("%s site[%d]: %v", feature.ID, siteIndex, err)
			}
			pattern, err := parseRuntimePatchPattern(site.AOB)
			if err != nil {
				t.Fatalf("%s site[%d]: parse AOB: %v", feature.ID, siteIndex, err)
			}
			matches := findRuntimePatchLocalPatternMatches(sections, pattern)
			if len(matches) != 1 {
				t.Errorf("%s/%s[%d]: matches=%s", feature.ID, site.Symbol, siteIndex, formatRuntimePatchLocalMatchLocations(matches))
				continue
			}
			actual := runtimePatchLocalBytesAtRVA(sections, matches[0].rva+uint32(site.Offset), len(site.ExpectedOriginalBytes))
			if !bytes.Equal(actual, site.ExpectedOriginalBytes) {
				t.Errorf("%s/%s[%d]: actual=% X, expected=% X", feature.ID, site.Symbol, siteIndex, actual, site.ExpectedOriginalBytes)
				continue
			}
			if len(site.EnableBytes) != len(site.ExpectedOriginalBytes) {
				t.Errorf("%s/%s[%d]: enableLen=%d != origLen=%d", feature.ID, site.Symbol, siteIndex, len(site.EnableBytes), len(site.ExpectedOriginalBytes))
				continue
			}
			if len(site.DisableBytes) != 0 && !bytes.Equal(site.DisableBytes, site.ExpectedOriginalBytes) {
				t.Errorf("%s/%s[%d]: disableBytes=% X != expected=% X", feature.ID, site.Symbol, siteIndex, site.DisableBytes, site.ExpectedOriginalBytes)
				continue
			}
			verified++
		}
	}
	if verified != 83 {
		t.Fatalf("verified %d/83 runtime patch catalog sites on 2.1.1", verified)
	}
	t.Logf("verified all %d/83 runtime patch catalog sites on Steam 2.1.1", verified)
}
