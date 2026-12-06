package backend

import (
	"os"
	"sort"
	"strings"
	"testing"
)

// Independent saved entries are evidence, never input to the live reader.
// Report every tied nearest entry; an intersection alone hides what differed.
func TestGame211MasterySetDifference(t *testing.T) {
	path, character := os.Getenv("GBFR_PARTY_211_PRESET_SAVE_QA"), os.Getenv("GBFR_211_MASTERY_CHARACTER")
	if os.Getenv("GBFR_PARTY_211_LIVE_QA") != "1" || path == "" || character == "" {
		t.Skip("requires an explicitly selected local actor and an independent role-save copy")
	}
	a := &App{}
	live, err := a.LoadoutRuntimeMastery(character)
	if err != nil {
		t.Fatal(err)
	}
	if live.CharacterHash != strings.ToUpper(character) || len(live.Nodes) == 0 || live.StableReads != 3 {
		t.Fatalf("unexpected live mastery identity/count: %s %d %d", live.CharacterHash, len(live.Nodes), live.StableReads)
	}
	groups, err := a.LoadoutList(path)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		entry              LoadoutEntry
		matched            int
		onlyLive, onlySave []string
	}
	var best []result
	for _, g := range groups {
		for _, entry := range g.Loadouts {
			if !strings.EqualFold(entry.CharaHash, live.CharacterHash) || !strings.EqualFold(entry.WeaponHash, live.WeaponHash) {
				continue
			}
			counts := map[string]int{}
			for _, node := range entry.Mastery {
				counts[node.Hash]++
			}
			r := result{entry: entry}
			for _, node := range live.Nodes {
				if counts[node.Hash] > 0 {
					counts[node.Hash]--
					r.matched++
				} else {
					r.onlyLive = append(r.onlyLive, node.Hash)
				}
			}
			for k, n := range counts {
				for j := 0; j < n; j++ {
					r.onlySave = append(r.onlySave, k)
				}
			}
			sort.Strings(r.onlySave)
			sort.Strings(r.onlyLive)
			if len(best) == 0 || r.matched > best[0].matched {
				best = []result{r}
			} else if r.matched == best[0].matched {
				best = append(best, r)
			}
		}
	}
	if len(best) == 0 {
		t.Fatal("no independent matching owner/weapon for comparison")
	}
	for _, r := range best {
		if want := os.Getenv("GBFR_211_EXPECTED_NODE_DIFFERENCE"); want != "" {
			got := strings.Join(r.onlyLive, ",") + "/" + strings.Join(r.onlySave, ",")
			if got != want {
				t.Fatalf("preset %d differences: got %s want %s", r.entry.UnitID, got, want)
			}
		}
		t.Logf("preset slot=%d unit=%d party=%t matched=%d/%d saveNodes=%d onlyLive=%v onlySave=%v", r.entry.Slot, r.entry.UnitID, r.entry.IsParty, r.matched, len(live.Nodes), len(r.entry.Mastery), r.onlyLive, r.onlySave)
		for _, set := range [][]string{r.onlyLive, r.onlySave} {
			for _, h := range set {
				key, e := ParseHashHex(h)
				if e != nil {
					t.Fatal(e)
				}
				n, ok := loadoutMasteryNodeForHash(key)
				t.Logf("node=%s known=%t rank=%s cat=%s grp=%s name=%q desc=%q", h, ok, n.Rank, n.Cat, n.Grp, n.Name, n.Desc)
			}
		}
	}
	if _, e := a.LoadoutRuntimeMastery("DEADBEEF"); e == nil {
		t.Fatal("unrelated character accepted")
	}
}

func TestMasteryReadingRequiresStableLocalOwner(t *testing.T) {
	const hash uint32 = 0x4d0a60c3
	actor := RuntimePatchPartyLoadout{CharacterHash: hashText(hash), Available: true, Stable: true, SnapshotCount: 3, MasteryAvailable: true, Mastery: []LoadoutMasteryNode{{Hash: "2BE0D486"}}}
	f := RuntimePatchPartyMonitor{GameVersion: "2.1.1", Entities: []RuntimePatchPartyEntity{{Role: "player", Present: true, Loadout: &actor}}}
	if m, e := masteryReadingFromFrame211(f, hash); e != nil || len(m.Nodes) != 1 {
		t.Fatal(m, e)
	}
	if m, e := masteryReadingFromFrame211(f, hash+1); e == nil || m != nil {
		t.Fatal("borrowed another actor")
	}
	actor.MasteryAvailable = false
	if m, e := masteryReadingFromFrame211(f, hash); e == nil || m != nil {
		t.Fatal("unavailable route appeared as an observation")
	}
}
