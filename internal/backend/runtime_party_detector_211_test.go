package backend

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

type party211FakeIdentity struct {
	*fakeReadOnlyProcessHandle
	digest string
}

func (h *party211FakeIdentity) ExecutableDigest() (string, error) { return h.digest, nil }

type party211FakeBackend struct {
	handle *party211FakeIdentity
	access uint32
}

func (b *party211FakeBackend) FindProcess(string) (uint32, error) { return 100, nil }
func (b *party211FakeBackend) OpenProcess(access uint32, _ uint32) (readOnlyProcessHandle, error) {
	b.access = access
	return b.handle, nil
}

func TestDetector211PermissionScope(t *testing.T) {
	for _, tc := range []struct {
		name                                   string
		onlyDetector, original, validRef, want bool
	}{
		{"recognized original and correct party data", true, true, true, true},
		{"other readers are not granted access", false, true, true, false},
		{"same bytes from a different image", true, false, true, false},
		{"recognized image but bad data reference", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const base = 0x140000000
			m := newFakeRuntimePanelMemory()
			l := partyDetector211Layout()
			putRuntimePatchPartySignatureForLayout(t, m, base, l)
			m.put(base+l.PartyPointerRVA, partyDetector211Guards[0].Bytes)
			if !tc.validRef {
				m.put(base+l.PartyPointerRVA, []byte{0})
			}
			sha := "not-the-same-build"
			if tc.original {
				sha = naturalDropGame211ExecutableSHA
			}
			h := &party211FakeIdentity{&fakeReadOnlyProcessHandle{memory: m, alive: true, moduleBase: base, created: 44, verifyErr: errors.New("not a legacy executable")}, sha}
			b := &party211FakeBackend{handle: h}
			p, e := openReadOnlyLayoutProcess(b, charaProcessName, runtimeCharacterPanelRuntimeLayouts, tc.onlyDetector)
			if b.access != readonlyGameProcessAccess {
				t.Fatal("detector requested more than read-only access")
			}
			if (e == nil) != tc.want || (p != nil) != tc.want {
				t.Fatalf("admission mismatch: %v", e)
			}
			if p != nil {
				if e = p.Validate(); e != nil {
					t.Fatal(e)
				}
				_ = p.Close()
			}
			if !h.closed {
				t.Fatal("leaked process handle")
			}
		})
	}
}

func TestDetector211LocalPE(t *testing.T) {
	path := os.Getenv("GBFR_GAME_EXE_211_TEST")
	if path == "" {
		t.Skip("provide a Steam 2.1.1 executable")
	}
	if sha, err := hashFileSHA256(path); err != nil || !strings.EqualFold(sha, naturalDropGame211ExecutableSHA) {
		t.Fatal("not original Steam 2.1.1")
	}
	sec, err := readRuntimePatchLocalExecutableSections(path)
	if err != nil {
		t.Fatal(err)
	}
	pat, err := parseRuntimePatchPattern(runtimePatchPartyPointerAOB)
	if err != nil {
		t.Fatal(err)
	}
	loc := findRuntimePatchLocalPatternMatches(sec, pat)
	layout := partyDetector211Layout()
	if len(loc) != 1 || uintptr(loc[0].rva) != layout.PartyPointerRVA {
		t.Fatalf("party reference not unique at expected site: %v", loc)
	}
	g := partyDetector211Guards[0]
	if !bytes.Equal(runtimePatchLocalBytesAtRVA(sec, loc[0].rva, len(g.Bytes)), g.Bytes) {
		t.Fatal("changed party data reference")
	}
	if isKnownRuntimeGameLayout(layout) || isSupportedRuntimeExecutableDigest(naturalDropGame211ExecutableSHA) {
		t.Fatal("party-only support allowed generic runtime attachment")
	}
}

func TestDetector211LiveEquipment(t *testing.T) {
	if os.Getenv("GBFR_PARTY_211_LIVE_QA") != "1" {
		t.Skip("explicit opt-in; a loaded 2.1.1 character is required")
	}
	p, err := openReadOnlyLayoutProcess(windowsReadOnlyProcessBackend{}, charaProcessName, runtimeCharacterPanelRuntimeLayouts, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if p.version != "2.1.1" || p.managerRVA != 0 {
		t.Fatal("not the scoped 2.1.1 equipment reader")
	}
	frames, err := readStableRuntimePatchPartySnapshots(func() (runtimePatchPartySnapshot, error) { return detector211Snapshot(p, p.moduleBase) })
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Validate(); err != nil {
		t.Fatal(err)
	}
	if len(frames.Entities) != 4 {
		t.Fatal("missing fixed party slots")
	}
	me := frames.Entities[0].Loadout
	if me == nil || !me.Available || !me.Stable || me.Weapon.Hash == 0 || len(me.Sigils) == 0 {
		t.Fatalf("no populated local equipment: %+v", me)
	}
	t.Logf("PID=%d, %s level %d, weapon %08X, %d sigils, %d abilities, MLv%d; eligible teammates=%d", p.pid, me.CharacterCode, me.Stats.Level, me.Weapon.Hash, len(me.Sigils), len(me.Abilities), me.MasterLevel, len(runtimeLoadoutDetectorMembers(frames)))
	t.Logf("local actor: mastery route available=%t nodes=%d; local account summons=%d; overmastery slots=%d", me.MasteryAvailable, len(me.Mastery), len(me.Summons), len(me.OverLimit))
	for key, requireEquipped := range map[string]bool{"GBFR_PARTY_211_EQUIPPED_SAVE_QA": true, "GBFR_PARTY_211_PRESET_SAVE_QA": false} {
		path := os.Getenv(key)
		if path == "" {
			continue
		}
		groups, err := (&App{}).LoadoutList(path)
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, group := range groups {
			for _, lo := range group.Loadouts {
				if lo.IsParty != requireEquipped || !strings.EqualFold(lo.CharaHash, me.CharacterHash) || !strings.EqualFold(lo.WeaponHash, me.Weapon.HashHex) || len(lo.Sigils) != len(me.Sigils) {
					continue
				}
				ok := true
				for _, s := range me.Sigils {
					found := false
					for _, v := range lo.Sigils {
						if !v.Missing && s.Index == v.Index && strings.EqualFold(s.HashHex, v.Hash) && int(s.Level) == v.Level &&
							strings.EqualFold(s.PrimaryTraitHashHex, v.PrimaryTraitHash) && int(s.PrimaryTraitLevel) == v.PrimaryTraitLevel &&
							((s.SecondaryTraitHash == 0 && (v.SecondaryTraitHash == "" || v.SecondaryTraitLevel == 0)) || strings.EqualFold(s.SecondaryTraitHashHex, v.SecondaryTraitHash) && int(s.SecondaryTraitLevel) == v.SecondaryTraitLevel) {
							found = true
							break
						}
					}
					ok = ok && found
				}
				if ok {
					matches++
				}
			}
		}
		if matches != 1 {
			t.Fatalf("%s: expected one independent matching save entry; got %d", key, matches)
		}
		t.Logf("%s matched character, weapon and all %d indexed sigils / primary / secondary skills and levels", key, len(me.Sigils))
	}
}

// Synthetic cross-slot check: not evidence of a real remote player. Use two
// slots of the SAME character and different equipment; the local slot is not
// a fallback for a missing or mismatched remote equipment record.
func TestDetector211SlotsAndStability(t *testing.T) {
	m := newFakeRuntimePanelMemory()
	l := partyDetector211Layout()
	const module = 0x10000000
	putRuntimePatchPartySignatureForLayout(t, m, module, l)
	m.put(module+l.PartySlotTableRVA, make([]byte, 32))
	for i := 0; i < 2; i++ {
		actor := uintptr(0x50000000 + i*0x100000)
		handleEntity := actor + 0x60000
		sigils := actor + 0x40000
		m.putPtr(module+l.PartySlotTableRVA+uintptr(i)*8, actor)
		putRuntimePatchPartyValidatedHandleForLayout(m, module, l, i, uint32(i+1), handleEntity, uint64(500+i), actor)
		m.putPtr(handleEntity+l.PartyHandleRootOffset, actor)
		// Build well-formed known equipment bytes, then place each field at its
		// independently recorded 2.1.1 location.
		tmp := newFakeRuntimePanelMemory()
		putRuntimePatchPartyLoadout(tmp, actor, sigils, uint32(i))
		rec := actor + 0x153B0
		for _, v := range []struct {
			src, dst uintptr
			n        int
		}{{actor + runtimePatchPartyStatsOffset, rec, runtimePatchPartyStatsSize}, {actor + runtimePatchPartyWeaponOffset, rec + 0x50, runtimePatchPartyWeaponSize}, {actor + runtimePatchPartyOvermasteryOffset, rec + 0x58B8, runtimePatchPartyOvermasterySize}, {sigils, sigils, runtimePatchPartySigilListSize}} {
			b := make([]byte, v.n)
			if err := tmp.ReadAt(v.src, b); err != nil {
				t.Fatal(err)
			}
			m.put(v.dst, b)
		}
		m.putPtr(rec+0x5EA0, sigils)
		m.putU32(rec+0x5B20, runtimeOwnerCharacterHash["PL1600"])
		m.put(rec+0x5B04, make([]byte, 16))
		m.putU32(rec+0x5B74, 55)
		m.putU32(sigils+0x1C8, uint32(i))
		m.putU32(sigils+0x18, uint32(12+i))
	}
	read := func() (runtimePatchPartySnapshot, error) { return detector211Snapshot(m, module) }
	a, e := readStableRuntimePatchPartySnapshots(read)
	if e != nil {
		t.Fatal(e)
	}
	ms := runtimeLoadoutDetectorMembers(a)
	if len(ms) != 1 || ms[0].Role != "party1" || !ms[0].Loadout.Stable || ms[0].Loadout.Sigils[0].Level != 13 {
		t.Fatalf("unexpected remote subset: %+v", ms)
	}
	const remoteSigils = 0x50140000
	m.putU32(remoteSigils+0x22C, 0)
	a, e = readStableRuntimePatchPartySnapshots(read)
	if e != nil {
		t.Fatal(e)
	}
	if len(runtimeLoadoutDetectorMembers(a)) != 0 {
		t.Fatal("slot-mismatched teammate accepted")
	}
	m.putU32(remoteSigils+0x22C, 1)
	n := 0
	_, e = readStableRuntimePatchPartySnapshots(func() (runtimePatchPartySnapshot, error) { n++; m.putU32(remoteSigils+0x18, uint32(n)); return read() })
	if e == nil {
		t.Fatal("unstable equipment accepted")
	}
	m.putU64(0x43000000+8, 333)
	if _, e = read(); e == nil {
		t.Fatal("recycled handle generation accepted")
	}
}
