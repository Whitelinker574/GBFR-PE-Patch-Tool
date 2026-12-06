package backend

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// Only the party detector and the local player's equipment-panel read consume
// this profile. It is not a general status-manager, observer or writer layout.
var partyDetector211Guards = []runtimeCharacterPanelVersionGuard{
	{RVA: 0x2319340, Bytes: []byte{0x48, 0x8B, 0x0D, 0x19, 0x66, 0xE1, 0x04}},
}

func partyDetector211Layout() runtimeGameLayout {
	return runtimeGameLayout{Version: "2.1.1", PartyPointerRVA: 0x2319340, PartySlotTableRVA: 0x712F960,
		PartyHandleTableRVA: 0x712F900, PartyEntityTableRVA: 0x711A548, PartyHandleRootOffset: 0x58, PartyCharaPowerRVA: 0x7D284F8}
}

func detector211Snapshot(mem runtimePatchPartyMemory, base uintptr) (runtimePatchPartySnapshot, error) {
	return readEquipmentFrame211(mem, base, partyEquipment211)
}

type equipmentFrameScope211 uint8

const (
	partyEquipment211 equipmentFrameScope211 = iota
	localPanel211
	localMastery211
)

// The panel refreshes frequently. It needs neither the other party slots nor
// the per-actor skillboard, abilities, and summons used by the detector.
func readEquipmentFrame211(mem runtimePatchPartyMemory, base uintptr, scope equipmentFrameScope211) (runtimePatchPartySnapshot, error) {
	var frame runtimePatchPartySnapshot
	layout := partyDetector211Layout()
	table, err := verifyRuntimePatchPartyPointerSignatureForLayout(mem, base, layout)
	if err != nil {
		return frame, err
	}
	frame.Topology.Root = table
	frame.Result.GameVersion = layout.Version
	frame.Result.Source = "game_party_equipment_read_only_2.1.1"
	seen := map[uintptr]bool{}
	for i, role := range []string{"player", "party1", "party2", "party3"} {
		if scope != partyEquipment211 && i != 0 {
			break
		}
		ent, err := readRuntimePatchPointer(mem, table+uintptr(i)*8)
		if err != nil {
			return frame, err
		}
		record := emptyRuntimePatchPartyEntity(role)
		if ent != 0 {
			if !plausibleRuntimePatchPartyPointer(ent) || seen[ent] {
				return frame, fmt.Errorf("party slot %d has invalid or duplicate identity", i)
			}
			seen[ent] = true
			ref, err := resolveRuntimePatchPartyLoadoutHandleWithLayout(mem, base, layout, i)
			if err != nil {
				return frame, fmt.Errorf("party slot %d: %w", i, err)
			}
			if ref.Entity != ent || ref.Specified != ent {
				return frame, fmt.Errorf("party slot %d: equipment owner and roster entity differ", i)
			}
			frame.Topology.EntityTable = ref.EntityTable
			frame.Topology.Entities[i] = ent
			frame.Topology.LoadoutHandleEntities[i] = ref.HandleEntity
			frame.Topology.LoadoutHandleIDs[i] = ref.ID
			frame.Topology.LoadoutBases[i] = ref.Specified
			record.Present = true
			loadout, fingerprint, err := readParty211Record(mem, base, ref.Specified, i, scope)
			if err != nil {
				record.Loadout = unavailableRuntimePatchPartyLoadout(err)
			} else {
				frame.Topology.LoadoutFingerprints[i] = fingerprint
				record.Loadout = &loadout
				record.Capabilities.Loadout = true
			}
		}
		frame.Result.Entities = append(frame.Result.Entities, record)
	}
	return frame, nil
}

// Actor-owned 2.1.1 equipment record. Do not fall back to another actor or
// join local account-wide mastery/summons to a remote player.
func readParty211Record(mem runtimePatchPartyMemory, moduleBase, actor uintptr, slot int, scope equipmentFrameScope211) (RuntimePatchPartyLoadout, [32]byte, error) {
	var empty RuntimePatchPartyLoadout
	var zero [32]byte
	rec, ok := checkedRuntimePatchMonitorAddress(actor, 0x153B0)
	if !ok {
		return empty, zero, fmt.Errorf("equipment record overflow")
	}
	stats, err := readRuntimePatchPartyBlock(mem, rec, 0, runtimePatchPartyStatsSize)
	if err != nil {
		return empty, zero, err
	}
	weapon, err := readRuntimePatchPartyBlock(mem, rec, 0x50, runtimePatchPartyWeaponSize)
	if err != nil {
		return empty, zero, err
	}
	om, err := readRuntimePatchPartyBlock(mem, rec, 0x58B8, runtimePatchPartyOvermasterySize)
	if err != nil {
		return empty, zero, err
	}
	p, err := readRuntimePatchPartyBlock(mem, rec, 0x5EA0, 8)
	if err != nil {
		return empty, zero, err
	}
	sigil := uintptr(binary.LittleEndian.Uint64(p))
	if !plausibleRuntimePatchPartyPointer(sigil) {
		return empty, zero, fmt.Errorf("sigil list unavailable")
	}
	sigils, err := readRuntimePatchPartyBlock(mem, sigil, 0, runtimePatchPartySigilListSize)
	if err != nil {
		return empty, zero, err
	}
	obj, err := decodeRuntimePatchPartyLoadout(stats, weapon, sigils, om, "2.1.1 actor equipment")
	if err != nil {
		return empty, zero, err
	}
	if err := validateRuntimePatchPartyLoadoutSlot(obj, slot); err != nil {
		return empty, zero, err
	}
	character, err := readRuntimePatchPartyBlock(mem, rec, 0x5B20, 4)
	if err != nil {
		return empty, zero, err
	}
	if id, known := runtimeOwnerCharacterHash[obj.CharacterCode]; !known || id != binary.LittleEndian.Uint32(character) {
		return empty, zero, fmt.Errorf("character identity does not match equipment")
	}
	if def, known := progressionWeaponDefForHash(obj.Weapon.Hash); !known || def.OwnerCode != obj.CharacterCode {
		return empty, zero, fmt.Errorf("weapon owner does not match actor")
	}
	hash := sha256.New()
	for _, b := range [][]byte{stats, weapon, om, p, sigils[:12*runtimePatchPartySigilEntrySize], character} {
		hash.Write(b)
	}
	if scope == localPanel211 {
		copy(zero[:], hash.Sum(nil))
		return obj, zero, nil
	}
	abilities, err := readRuntimePatchPartyBlock(mem, rec, 0x5B04, 16)
	if err != nil {
		return empty, zero, err
	}
	loadSkillNameCatalog()
	for i := 0; i < 4; i++ {
		h := binary.LittleEndian.Uint32(abilities[i*4:])
		if runtimePatchPartyEmptyHash(h) {
			continue
		}
		if !skillBelongsToOwner(h, obj.CharacterCode) {
			return empty, zero, fmt.Errorf("ability slot %d does not belong to the recorded actor", i)
		}
		obj.Abilities = append(obj.Abilities, RuntimePatchPartyAbility{Hash: h, HashHex: fmt.Sprintf("%08X", h), Key: skillKeyForHash(h), Name: skillNameForHash(h)})
	}
	mlv, err := readRuntimePatchPartyBlock(mem, rec, 0x5B74, 4)
	if err != nil {
		return empty, zero, err
	}
	obj.MasterLevel = binary.LittleEndian.Uint32(mlv)
	if obj.MasterLevel > 55 {
		return empty, zero, fmt.Errorf("unrecognized master level")
	}
	obj.MasteryUnavailableReason = runtimePatchMonitorText("未取得该角色的专精路线", "The actor's mastery route was not recorded.")
	// The map supplies shared game definitions; the unlocks come exclusively
	// from THIS actor's record. Missing/empty is not a verified empty route.
	if nodes, _, e := readPartySkillboardAt(mem, moduleBase, rec, obj.CharacterCode, binary.LittleEndian.Uint32(character), partyDetector211Layout().PartyCharaPowerRVA, 0x138); e == nil && len(nodes) > 0 {
		obj.Mastery = nodes
		obj.MasteryAvailable = true
		obj.MasteryUnavailableReason = ""
		hashes := make([]uint32, 0, len(nodes))
		for _, n := range nodes {
			if h, e := ParseHashHex(n.Hash); e == nil {
				hashes = append(hashes, h)
			}
		}
		obj.MasterySummary, _ = summarizeMasteryHashes(obj.CharacterCode, hashes)
	}
	// The four summons in local party records are account-wide. Only
	// associate them with the local player, never fill a teammate from them.
	if scope == partyEquipment211 && slot == 0 && !obj.Online {
		if b, e := readRuntimePatchPartyBlock(mem, rec, 0x5DE8, 4*0x28); e == nil {
			obj.Summons = party211LocalSummons(b)
		}
	}
	obj.Evidence = runtimePatchMonitorText("2.1.1 只读装备记录", "2.1.1 read-only equipment record")
	obj.CombinedSkills = runtimePatchPartyCombinedSkills(obj)
	// Hash validated semantic inputs only, not unused player names, display
	// pointers or unrelated bytes at the end of the game sigil structure.
	for _, b := range [][]byte{abilities, mlv} {
		hash.Write(b)
	}
	for _, n := range obj.Mastery {
		hash.Write([]byte(n.Hash))
	}
	for _, s := range obj.Summons {
		var b [24]byte
		for i, v := range []uint32{uint32(s.Index), s.TypeHash, s.MainTraitHash, s.MainTraitLevel, s.SubParamHash, s.SubParamLevel} {
			binary.LittleEndian.PutUint32(b[i*4:], v)
		}
		hash.Write(b[:])
	}
	copy(zero[:], hash.Sum(nil))
	return obj, zero, nil
}

func party211LocalSummons(raw []byte) []RuntimePatchPartySummon {
	if len(raw) != 4*0x28 {
		return nil
	}
	c, err := loadSummonStatCatalog()
	if err != nil {
		return nil
	}
	out := make([]RuntimePatchPartySummon, 0, 4)
	for i := 0; i < 4; i++ {
		b := raw[i*0x28:]
		typ := binary.LittleEndian.Uint32(b)
		if runtimePatchPartyEmptyHash(typ) {
			continue
		}
		main, sub := binary.LittleEndian.Uint32(b[8:]), binary.LittleEndian.Uint32(b[12:])
		ml, sl := binary.LittleEndian.Uint32(b[16:]), binary.LittleEndian.Uint32(b[20:])
		kind, known := c.types[typ]
		name := kind.Name
		if label, newType := summon211TypeLabel(typ); newType {
			name = summon211LocalizedLabel(label.NameZh, label.NameEn)
			known = true
		}
		mt, mok := c.main[main]
		sb, sok := c.sub[sub]
		subName := sb.Name
		maxSub := sb.MaxLevel
		if label, newBonus := naturalDropNewSummonBonuses211[sub]; newBonus {
			subName = summon211LocalizedLabel(label[0], label[1])
			maxSub = 2
			sok = true
		}
		if !known || !mok || !sok || ml > uint32(max(mt.MaxLevel, 0)) || sl > uint32(max(maxSub, 0)) {
			return nil
		}
		out = append(out, RuntimePatchPartySummon{Index: i, TypeHash: typ, TypeHashHex: hashText(typ), Name: name, MainTraitHash: main, MainTraitHex: hashText(main), MainTraitName: mt.Name, MainTraitLevel: ml, SubParamHash: sub, SubParamHex: hashText(sub), SubParamName: subName, SubParamLevel: sl})
	}
	return out
}
