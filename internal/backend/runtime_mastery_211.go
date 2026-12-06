package backend

import "fmt"

type RuntimeMasteryReading struct {
	GameVersion   string               `json:"gameVersion"`
	CharacterHash string               `json:"characterHash"`
	WeaponHash    string               `json:"weaponHash"`
	MasterLevel   uint32               `json:"masterLevel"`
	StableReads   int                  `json:"stableReads"`
	Nodes         []LoadoutMasteryNode `json:"nodes"`
}

// LoadoutRuntimeMastery is a one-shot read of the current local actor. No
// save path or draft is passed in; neither can fill gaps in the observation.
func (a *App) LoadoutRuntimeMastery(character string) (*RuntimeMasteryReading, error) {
	hash, err := ParseHashHex(character)
	if err != nil || hash == 0 || hash == EmptyHash {
		return nil, fmt.Errorf("invalid character hash")
	}
	p, err := openReadOnlyLayoutProcess(windowsReadOnlyProcessBackend{}, charaProcessName, runtimeCharacterPanelRuntimeLayouts, true)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	if p.version != naturalDropGame211Version {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("此专精读取入口适用于游戏 2.1.1", "This mastery reader requires game 2.1.1."))
	}
	f, err := readStableRuntimePatchPartySnapshots(func() (runtimePatchPartySnapshot, error) {
		return readEquipmentFrame211(p, p.moduleBase, localMastery211)
	})
	if err != nil {
		return nil, err
	}
	if err = p.Validate(); err != nil {
		return nil, err
	}
	return masteryReadingFromFrame211(f, hash)
}

func masteryReadingFromFrame211(f RuntimePatchPartyMonitor, hash uint32) (*RuntimeMasteryReading, error) {
	if f.GameVersion != naturalDropGame211Version || len(f.Entities) != 1 || !f.Entities[0].Present || f.Entities[0].Role != "player" {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("未读取到本机角色", "No local actor was observed."))
	}
	m := f.Entities[0].Loadout
	if m == nil || !m.Available || !m.Stable || m.SnapshotCount != runtimePatchPartySnapshotCount || m.CharacterHash != hashText(hash) {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("当前操控角色与选择不一致，或场景尚未稳定", "The selected character is not the active local actor, or the scene is unstable."))
	}
	if !m.MasteryAvailable || len(m.Mastery) == 0 {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("未读取到可核对的专精路线；未将缺失记录当作空路线", "No verified mastery route was available; missing records are not an empty route."))
	}
	return &RuntimeMasteryReading{GameVersion: f.GameVersion, CharacterHash: m.CharacterHash, WeaponHash: m.Weapon.HashHex, MasterLevel: m.MasterLevel, StableReads: m.SnapshotCount, Nodes: m.Mastery}, nil
}
