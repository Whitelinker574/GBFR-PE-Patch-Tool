package backend

import (
	"fmt"
	"math"
)

// The actor equipment view is not the legacy status-object table. In
// particular it does not establish an inventory slot ID or permanent growth.
func localEquipmentPanel211(snapshot RuntimePatchPartyMonitor, target uint32) (*RuntimeCharacterPanelStats, error) {
	if snapshot.GameVersion != naturalDropGame211Version || len(snapshot.Entities) == 0 {
		return nil, fmt.Errorf("2.1.1: %s", runtimePatchMonitorText("没有本机角色快照", "No local actor snapshot"))
	}
	player := snapshot.Entities[0]
	obj := player.Loadout
	if player.Role != "player" || !player.Present || obj == nil || !obj.Available || !obj.Stable || obj.SnapshotCount != runtimePatchPartySnapshotCount ||
		obj.CharacterHash != hashText(target) {
		return nil, fmt.Errorf("2.1.1: %s", runtimePatchMonitorText("未读到所选角色的稳定本机面板；请在游戏中切换到该角色后再读取。", "No stable local panel for the selected character. Switch to that character in game before reading."))
	}
	x := obj.Stats
	if x.TotalHP == 0 || x.TotalHP > uint32(runtimeCharacterPanelMaxHPAttack) || x.TotalAttack == 0 || x.TotalAttack > uint32(runtimeCharacterPanelMaxHPAttack) ||
		!finiteRuntimePatchFloat(x.StunPower) || x.StunPower < 0 || x.StunPower > runtimeCharacterPanelMaxStun ||
		!finiteRuntimePatchFloat(x.CriticalRate) || x.CriticalRate < 0 || x.CriticalRate > runtimeCharacterPanelMaxCrit {
		return nil, fmt.Errorf("2.1.1: %s", runtimePatchMonitorText("面板数值不在已核对范围", "The panel values are outside the verified range"))
	}
	stats := RuntimeCharacterPanelStats{
		CharacterHash: obj.CharacterHash, CandidateObjectHash: obj.CharacterHash, IdentitySource: "local_party_handle_and_actor_equipment",
		GameVersion: snapshot.GameVersion, Source: "game_actor_equipment_2.1.1", Verification: runtimeCharacterPanelVerification,
		HP: int32(x.TotalHP), Attack: int32(x.TotalAttack), RawStunPower: x.StunPower, StunPower: runtimeCharacterPanelDisplayStun(x.StunPower), CritRate: x.CriticalRate,
		HPField: runtimeCharacterPanelField("u32", 0x04, x.TotalHP, 1), AttackField: runtimeCharacterPanelField("u32", 0x08, x.TotalAttack, 1),
		StunField:                runtimeCharacterPanelField("f32", 0x10, math.Float32bits(x.StunPower), runtimeCharacterPanelStunDisplayScale),
		CritField:                runtimeCharacterPanelField("f32", 0x14, math.Float32bits(x.CriticalRate), 1),
		CurrentWeaponHash:        obj.Weapon.HashHex,
		Coverage:                 RuntimeCharacterSnapshotCoverage{Panel: true, Factors: true, Notes: []string{runtimePatchMonitorText("仅当前操控角色；未读取库存实例编号、永久成长或伤害上限。", "Active local character only; inventory instance IDs, permanent growth and damage caps were not read.")}},
		CurrentFactorStableReads: obj.SnapshotCount,
	}
	for _, s := range obj.Sigils {
		stats.CurrentFactors = append(stats.CurrentFactors, RuntimeCharacterFactorReading{Index: s.Index, ItemHash: s.HashHex, Level: int(s.Level), PrimaryTraitHash: s.PrimaryTraitHashHex, PrimaryTraitLevel: int(s.PrimaryTraitLevel), SecondaryTraitHash: s.SecondaryTraitHashHex, SecondaryTraitLevel: int(s.SecondaryTraitLevel)})
	}
	stats = markRuntimeCharacterPanelStable(stats, obj.SnapshotCount)
	return &stats, nil
}
