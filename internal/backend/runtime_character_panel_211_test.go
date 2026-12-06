package backend

import (
	"math"
	"testing"
)

func TestLocalEquipmentPanel211RequiresTheRequestedLocalActor(t *testing.T) {
	const char uint32 = 0x4D0A60C3
	s := RuntimePatchPartyMonitor{GameVersion: "2.1.1", Entities: []RuntimePatchPartyEntity{
		{Role: "player", Present: true, Loadout: &RuntimePatchPartyLoadout{
			Available: true, Stable: true, SnapshotCount: 3, CharacterHash: hashText(char),
			Stats: RuntimePatchPartyPanelStats{TotalHP: 12000, TotalAttack: 7532, StunPower: 32.9, CriticalRate: 0},
		}},
	}}
	got, err := localEquipmentPanel211(s, char)
	if err != nil || got.HP != 12000 || got.Attack != 7532 || got.StunPower != 329 || got.RawStunPower != 32.9 || got.CritRate != 0 ||
		!got.Coverage.Panel || got.CurrentWeaponSlotID != 0 || got.Coverage.Growth || got.Growth != nil {
		t.Fatalf("panel or coverage mismatch: %+v / %v", got, err)
	}
	if row, err := localEquipmentPanel211(s, char+1); err == nil || row != nil {
		t.Fatal("returned a different character")
	}
	for _, mutate := range []func(*RuntimePatchPartyEntity){
		func(e *RuntimePatchPartyEntity) { e.Role = "party1" },
		func(e *RuntimePatchPartyEntity) { e.Present = false },
		func(e *RuntimePatchPartyEntity) { e.Loadout.Stable = false },
		func(e *RuntimePatchPartyEntity) { e.Loadout.SnapshotCount = 2 },
		func(e *RuntimePatchPartyEntity) { e.Loadout.Stats.CriticalRate = float32(math.NaN()) },
	} {
		row := s.Entities[0]
		v := *row.Loadout
		row.Loadout = &v
		mutate(&row)
		candidate := s
		candidate.Entities = []RuntimePatchPartyEntity{row}
		if found, err := localEquipmentPanel211(candidate, char); err == nil || found != nil {
			t.Fatal("invalid or unstable local actor returned as a verified panel")
		}
	}
}
