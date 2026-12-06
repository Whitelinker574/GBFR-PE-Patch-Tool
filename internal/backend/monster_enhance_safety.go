package backend

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"unsafe"
)

var monsterEnhanceCaveMarker = []byte{'G', 'B', 'F', 'R', 'M', 'H', '0', '3'}

var (
	monsterDamagePlayerPointerPattern = []byte{
		0xFF, 0x90, 0, 0, 0x00, 0x00, 0, 0, 0, 0, 0, 0, 0, 0, 0x8B, 0, 0, 0, 0x00, 0x00,
		0x48, 0x81, 0xC1, 0, 0, 0x00, 0x00, 0xFF, 0, 0, 0, 0x00, 0x00, 0, 0x39,
	}
	monsterDamagePlayerPointerMask = []bool{
		true, true, false, false, true, true, false, false, false, false, false, false, false, false, true, false, false, false, true, true,
		true, true, true, false, false, true, true, true, false, false, false, true, true, false, true,
	}
)

type monsterEnhanceOwnedPatch struct {
	OwnerToken  string
	Target      uintptr
	Original    []byte
	Patched     []byte
	Cave        uintptr
	CaveSize    uintptr
	AuxTarget   uintptr
	AuxOriginal []byte
	AuxPatched  []byte
	AuxCave     uintptr
	AuxCaveSize uintptr
	ExtraAux    []monsterEnhanceOwnedPatch
}

type monsterEnhanceAuxPreflight struct {
	Target     uintptr
	Original   []byte
	CaveSize   uintptr
	Additional []monsterEnhanceAuxPreflight
}

func monsterEnhanceCaveSize(id string) uintptr {
	switch id {
	case "monster_damage_new":
		return 512
	case "monster_damage":
		return 192
	case "overdrive_state":
		return 128
	case "od_rate":
		return 96
	case "inventory_set_45":
		return 32
	case "monster_hp", "monster_stun":
		return 128
	default:
		return 0
	}
}

func (a *App) prepareMonsterDamageAuxiliaryHook() (*monsterEnhanceAuxPreflight, error) {
	match, err := a.scanPatternUnique(monsterDamagePlayerPointerPattern, monsterDamagePlayerPointerMask, "怪物伤害玩家对象")
	if err != nil {
		return nil, err
	}
	target := match + 0x14
	original, err := a.readMonsterEnhanceEntry(target, 7)
	if err != nil {
		return nil, fmt.Errorf("read monster damage player-pointer instruction: %w", err)
	}
	if original[0] != 0x48 || original[1] != 0x81 || original[2] != 0xC1 || original[5] != 0 || original[6] != 0 {
		return nil, fmt.Errorf("unexpected monster damage player-pointer instruction: %s", bytesToHex(original))
	}
	return &monsterEnhanceAuxPreflight{Target: target, Original: original, CaveSize: 96}, nil
}

var odRateInlineOriginal = []byte{
	0x48, 0x03, 0x7E, 0x18, 0x48, 0xC7, 0xC0, 0xFF, 0xFF, 0xFF,
	0xFF, 0x48, 0x0F, 0x43, 0xC7, 0x48, 0x89, 0x46, 0x18,
}

func (a *App) prepareOdRateInlineAuxiliaryHook() (*monsterEnhanceAuxPreflight, error) {
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game211ExecutableSHA256) {
		return a.prepareOdRate211Auxiliaries()
	}
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) {
		return a.prepareOdRate206Auxiliaries()
	}
	if !isGame203PlusExecutableDigest(a.runtimePatchVerifiedDigest) {
		return nil, fmt.Errorf("巴布类首领 OD 辅助路径仅支持已验证的游戏 2.0.3 / 2.0.4 / 2.0.5 / 2.0.6 / 2.1.1")
	}
	rva := uintptr(0x2B3E7DE)
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game204ExecutableSHA256) {
		rva = 0x2B3F77E
	} else if strings.EqualFold(a.runtimePatchVerifiedDigest, game205ExecutableSHA256) {
		rva = 0x2B3F92E
	}
	target := a.moduleBase + rva
	original, err := a.readMonsterEnhanceEntry(target, len(odRateInlineOriginal))
	if err != nil {
		return nil, fmt.Errorf("读取巴布类首领 OD 辅助路径失败: %w", err)
	}
	if !bytesEqual(original, odRateInlineOriginal) {
		return nil, fmt.Errorf("巴布类首领 OD 辅助路径原字节不符: %s", bytesToHex(original))
	}
	return &monsterEnhanceAuxPreflight{Target: target, Original: original, CaveSize: 128}, nil
}

func monsterEnhanceCaveMarkerAddress(cave, caveSize uintptr) uintptr {
	if cave == 0 || caveSize < uintptr(len(monsterEnhanceCaveMarker)) {
		return 0
	}
	return cave + caveSize - uintptr(len(monsterEnhanceCaveMarker))
}

func monsterEnhanceRelJumpTarget(source uintptr, entry []byte) (uintptr, bool) {
	if len(entry) < 5 || entry[0] != 0xE9 {
		return 0, false
	}
	delta := int64(int32(binary.LittleEndian.Uint32(entry[1:5])))
	target := int64(source) + 5 + delta
	if target <= 0 {
		return 0, false
	}
	return uintptr(target), true
}

func (a *App) verifyMonsterEnhanceCaveMarker(record monsterEnhanceOwnedPatch) error {
	if record.Cave == 0 || record.CaveSize == 0 {
		return nil
	}
	markerAddr := monsterEnhanceCaveMarkerAddress(record.Cave, record.CaveSize)
	if markerAddr == 0 {
		return fmt.Errorf("monster cave marker address is invalid")
	}
	marker := make([]byte, len(monsterEnhanceCaveMarker))
	if err := readProcessMemory(a.hProcess, markerAddr, unsafe.Pointer(&marker[0]), uintptr(len(marker))); err != nil {
		return fmt.Errorf("read monster cave marker: %w", err)
	}
	if !bytesEqual(marker, monsterEnhanceCaveMarker) {
		return fmt.Errorf("monster cave marker mismatch: %s", bytesToHex(marker))
	}
	return nil
}

func (a *App) readMonsterEnhanceEntry(target uintptr, size int) ([]byte, error) {
	if target == 0 || size <= 0 {
		return nil, fmt.Errorf("monster patch entry is invalid")
	}
	current := make([]byte, size)
	if err := readProcessMemory(a.hProcess, target, unsafe.Pointer(&current[0]), uintptr(len(current))); err != nil {
		return nil, err
	}
	return current, nil
}

func (a *App) writeAndVerifyMonsterEnhanceEntry(target uintptr, desired []byte, label string) error {
	if err := writeCodeMemory(a.hProcess, target, desired); err != nil {
		return fmt.Errorf("write %s: %w", label, err)
	}
	actual, err := a.readMonsterEnhanceEntry(target, len(desired))
	if err != nil {
		return fmt.Errorf("read back %s: %w", label, err)
	}
	if !bytesEqual(actual, desired) {
		return fmt.Errorf("%s readback mismatch: got %s", label, bytesToHex(actual))
	}
	return nil
}

func (a *App) monsterEnhanceOwnerForCompatibilityCall() string {
	if a.charaOwnerToken != "" {
		return a.charaOwnerToken
	}
	return "compatibility"
}

func (a *App) prepareMonsterEnhanceEnable(ownerToken string, point *monsterPatchPoint) ([]byte, error) {
	if point == nil {
		return nil, fmt.Errorf("monster patch point is nil")
	}
	if existing, ok := a.monsterEnhanceOwned[point.ID]; ok {
		if existing.OwnerToken != ownerToken {
			return nil, fmt.Errorf("%s is owned by another runtime page", point.Name)
		}
		current, err := a.readMonsterEnhanceEntry(existing.Target, len(existing.Patched))
		if err != nil {
			return nil, fmt.Errorf("read owned %s: %w", point.Name, err)
		}
		if !bytesEqual(current, existing.Patched) {
			return nil, fmt.Errorf("owned %s entry changed: %s", point.Name, bytesToHex(current))
		}
		if err := a.verifyMonsterEnhanceCaveMarker(existing); err != nil {
			return nil, fmt.Errorf("owned %s cave validation failed: %w", point.Name, err)
		}
		return nil, fmt.Errorf("%s is already enabled; disable it before changing its value", point.Name)
	}
	target := a.moduleBase + point.RVA
	current, err := a.readMonsterEnhanceEntry(target, len(point.Original))
	if err != nil {
		return nil, fmt.Errorf("read %s before injection: %w", point.Name, err)
	}
	if !bytesEqual(current, point.Original) {
		return nil, fmt.Errorf("%s is not in its original state and is not owned by this tool instance: %s", point.Name, bytesToHex(current))
	}
	return current, nil
}

func (a *App) claimMonsterEnhancePatch(ownerToken string, point *monsterPatchPoint, original []byte) error {
	return a.claimMonsterEnhancePatchWithAux(ownerToken, point, original, nil)
}

func (a *App) claimMonsterEnhancePatchWithAux(ownerToken string, point *monsterPatchPoint, original []byte, aux *monsterEnhanceAuxPreflight) error {
	if point == nil || len(original) == 0 {
		return fmt.Errorf("cannot claim an empty monster patch")
	}
	target := a.moduleBase + point.RVA
	patched, err := a.readMonsterEnhanceEntry(target, len(point.Original))
	if err != nil {
		return fmt.Errorf("read %s after injection: %w", point.Name, err)
	}
	record := monsterEnhanceOwnedPatch{
		OwnerToken: ownerToken,
		Target:     target,
		Original:   append([]byte(nil), original...),
		Patched:    append([]byte(nil), patched...),
	}
	if point.Hook {
		cave, ok := monsterEnhanceRelJumpTarget(target, patched)
		if !ok {
			return fmt.Errorf("%s did not install a complete rel32 jump: %s", point.Name, bytesToHex(patched))
		}
		record.Cave = cave
		record.CaveSize = monsterEnhanceCaveSize(point.ID)
		if record.CaveSize == 0 {
			return fmt.Errorf("%s has no registered cave size", point.Name)
		}
		if err := a.verifyMonsterEnhanceCaveMarker(record); err != nil {
			return fmt.Errorf("%s cave ownership validation failed: %w", point.Name, err)
		}
	} else if point.ID == "sba_chain_timer" {
		if len(patched) < 2 || patched[0] != 0x48 || patched[1] != 0xB8 {
			return fmt.Errorf("%s patch bytes are invalid: %s", point.Name, bytesToHex(patched))
		}
	} else if !bytesEqual(patched, point.Patch) {
		return fmt.Errorf("%s patch bytes are invalid: %s", point.Name, bytesToHex(patched))
	}
	if a.monsterEnhanceOwned == nil {
		a.monsterEnhanceOwned = make(map[string]monsterEnhanceOwnedPatch)
	}
	a.monsterEnhanceOwned[point.ID] = record

	if aux != nil {
		current, readErr := a.readMonsterEnhanceEntry(aux.Target, len(aux.Original))
		if readErr != nil {
			return fmt.Errorf("read monster damage auxiliary hook: %w", readErr)
		}
		cave, ok := monsterEnhanceRelJumpTarget(aux.Target, current)
		if !ok {
			return fmt.Errorf("monster damage auxiliary hook is incomplete: %s", bytesToHex(current))
		}
		markerRecord := monsterEnhanceOwnedPatch{Cave: cave, CaveSize: aux.CaveSize}
		if err := a.verifyMonsterEnhanceCaveMarker(markerRecord); err != nil {
			return fmt.Errorf("monster damage auxiliary cave ownership validation failed: %w", err)
		}
		record.AuxTarget = aux.Target
		record.AuxOriginal = append([]byte(nil), aux.Original...)
		record.AuxCaveSize = aux.CaveSize
		record.AuxPatched = append([]byte(nil), current...)
		record.AuxCave = cave
	}

	if aux != nil {
		for _, extra := range aux.Additional {
			captured, err := a.captureMonsterAuxiliary(extra, true)
			if err != nil {
				a.monsterEnhanceOwned[point.ID] = record
				return err
			}
			record.ExtraAux = append(record.ExtraAux, captured)
		}
	}
	a.monsterEnhanceOwned[point.ID] = record
	return nil
}

func (a *App) rollbackMonsterEnhanceFailedEnable(ownerToken string, point *monsterPatchPoint, original []byte) error {
	return a.rollbackMonsterEnhanceFailedEnableWithAux(ownerToken, point, original, nil)
}

func (a *App) rollbackMonsterEnhanceFailedEnableWithAux(ownerToken string, point *monsterPatchPoint, original []byte, aux *monsterEnhanceAuxPreflight) error {
	if point == nil || len(original) == 0 {
		return fmt.Errorf("failed monster enable has no rollback metadata")
	}
	record, err := a.captureMonsterAuxiliary(monsterEnhanceAuxPreflight{Target: a.moduleBase + point.RVA, Original: original, CaveSize: monsterEnhanceCaveSize(point.ID)}, false)
	if !point.Hook {
		current, readErr := a.readMonsterEnhanceEntry(a.moduleBase+point.RVA, len(original))
		if readErr != nil {
			return readErr
		}
		if !bytesEqual(current, original) && !bytesEqual(current, point.Patch) {
			return fmt.Errorf("failed direct monster patch is not owned")
		}
		record = monsterEnhanceOwnedPatch{Target: a.moduleBase + point.RVA, Original: append([]byte(nil), original...), Patched: current}
		err = nil
	}
	if err != nil {
		return err
	}
	record.OwnerToken = ownerToken
	if a.monsterEnhanceOwned == nil {
		a.monsterEnhanceOwned = make(map[string]monsterEnhanceOwnedPatch)
	}
	a.monsterEnhanceOwned[point.ID] = record
	if aux != nil {
		all := append([]monsterEnhanceAuxPreflight{*aux}, aux.Additional...)
		for _, preflight := range all {
			captured, err := a.captureMonsterAuxiliary(preflight, false)
			if err != nil {
				a.monsterEnhanceOwned[point.ID] = record
				return err
			}
			record.ExtraAux = append(record.ExtraAux, captured)
		}
	}
	a.monsterEnhanceOwned[point.ID] = record
	return a.restoreMonsterEnhanceOwned(ownerToken, point.ID, false)
}

func (a *App) monsterEnhanceHookMarked(point *monsterPatchPoint, entry []byte) bool {
	if point == nil || !point.Hook {
		return false
	}
	cave, ok := monsterEnhanceRelJumpTarget(a.moduleBase+point.RVA, entry)
	if !ok {
		return false
	}
	record := monsterEnhanceOwnedPatch{Cave: cave, CaveSize: monsterEnhanceCaveSize(point.ID)}
	return record.CaveSize != 0 && a.verifyMonsterEnhanceCaveMarker(record) == nil
}

func (a *App) adoptMonsterEnhanceMarkedHook(ownerToken string, point *monsterPatchPoint, entry []byte) error {
	if point == nil || !a.monsterEnhanceHookMarked(point, entry) {
		return fmt.Errorf("%s不是本工具可识别的 Hook", point.Name)
	}
	target := a.moduleBase + point.RVA
	cave, _ := monsterEnhanceRelJumpTarget(target, entry)
	record := monsterEnhanceOwnedPatch{
		OwnerToken: ownerToken,
		Target:     target,
		Original:   append([]byte(nil), point.Original...),
		Patched:    append([]byte(nil), entry...),
		Cave:       cave,
		CaveSize:   monsterEnhanceCaveSize(point.ID),
	}
	if point.ID == "monster_damage_new" {
		// The party-damage command installs a second player-pointer hook. Its
		// 2.0.3 target and seven original bytes are version-locked just like the
		// main entry, so a restarted UI can restore both halves atomically.
		if !isGame203PlusExecutableDigest(a.runtimePatchVerifiedDigest) {
			return fmt.Errorf("%s的旧版辅助 Hook 缺少可恢复的版本化地址，请先重启游戏", point.Name)
		}
		auxiliaryRVA := uintptr(0x2607DDE)
		if strings.EqualFold(a.runtimePatchVerifiedDigest, game204ExecutableSHA256) {
			auxiliaryRVA = 0x2608D7E
		}
		if strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) {
			auxiliaryRVA = 0x26095DE
		}
		auxOriginal := []byte{0x48, 0x81, 0xC1, 0x50, 0x01, 0x00, 0x00}
		auxTarget := a.moduleBase + auxiliaryRVA
		auxEntry, err := a.readMonsterEnhanceEntry(auxTarget, len(auxOriginal))
		if err != nil {
			return fmt.Errorf("读取%s辅助 Hook 失败: %w", point.Name, err)
		}
		auxCave, ok := monsterEnhanceRelJumpTarget(auxTarget, auxEntry)
		if !ok {
			return fmt.Errorf("%s辅助 Hook 不是完整的 rel32 跳转: %s", point.Name, bytesToHex(auxEntry))
		}
		auxMarker := monsterEnhanceOwnedPatch{Cave: auxCave, CaveSize: 96}
		if err := a.verifyMonsterEnhanceCaveMarker(auxMarker); err != nil {
			return fmt.Errorf("%s辅助 Hook 所有权标记无效: %w", point.Name, err)
		}
		record.AuxTarget = auxTarget
		record.AuxOriginal = auxOriginal
		record.AuxPatched = append([]byte(nil), auxEntry...)
		record.AuxCave = auxCave
		record.AuxCaveSize = 96
	} else if point.ID == "od_rate" {
		auxiliary, err := a.prepareOdRateInlineAuxiliaryHook()
		if err != nil {
			return err
		}
		auxEntry, err := a.readMonsterEnhanceEntry(auxiliary.Target, len(auxiliary.Original))
		if err != nil {
			return fmt.Errorf("读取%s辅助 Hook 失败: %w", point.Name, err)
		}
		auxCave, ok := monsterEnhanceRelJumpTarget(auxiliary.Target, auxEntry)
		if !ok {
			return fmt.Errorf("%s辅助 Hook 不是完整的 rel32 跳转: %s", point.Name, bytesToHex(auxEntry))
		}
		if err := a.verifyMonsterEnhanceCaveMarker(monsterEnhanceOwnedPatch{Cave: auxCave, CaveSize: auxiliary.CaveSize}); err != nil {
			return fmt.Errorf("%s辅助 Hook 所有权标记无效: %w", point.Name, err)
		}
		record.AuxTarget = auxiliary.Target
		record.AuxOriginal = append([]byte(nil), auxiliary.Original...)
		record.AuxPatched = append([]byte(nil), auxEntry...)
		record.AuxCave = auxCave
		record.AuxCaveSize = auxiliary.CaveSize
	}
	if a.monsterEnhanceOwned == nil {
		a.monsterEnhanceOwned = make(map[string]monsterEnhanceOwnedPatch)
	}
	if point.ID == "od_rate" && strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) {
		preflight, err := a.prepareOdRate206Auxiliaries()
		if err != nil {
			return err
		}
		for _, extra := range preflight.Additional {
			// Older releases did not install the shared dual-boss entry. An
			// already-original auxiliary must not prevent restoring their hooks.
			captured, err := a.captureMonsterAuxiliary(extra, false)
			if err != nil {
				return err
			}
			record.ExtraAux = append(record.ExtraAux, captured)
		}
	}
	if point.ID == "monster_hp" && strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) {
		preflight, err := a.prepareSharedMonster206(false)
		if err != nil {
			return err
		}
		captured, err := a.captureMonsterAuxiliary(*preflight, false)
		if err != nil {
			return err
		}
		record.ExtraAux = append(record.ExtraAux, captured)
	}
	a.monsterEnhanceOwned[point.ID] = record
	return nil
}

func (a *App) restoreMonsterEnhanceOwned(ownerToken, id string, forceAllOwners bool) error {
	if len(a.monsterEnhanceOwned) == 0 {
		return nil
	}
	ids := make([]string, 0, len(a.monsterEnhanceOwned))
	for patchID, record := range a.monsterEnhanceOwned {
		if id != "all" && patchID != id {
			continue
		}
		if !forceAllOwners && record.OwnerToken != ownerToken {
			continue
		}
		ids = append(ids, patchID)
	}
	sort.Strings(ids)
	for _, patchID := range ids {
		record := a.monsterEnhanceOwned[patchID]
		current, err := a.readMonsterEnhanceEntry(record.Target, len(record.Patched))
		if err != nil {
			return fmt.Errorf("monster %s entry read failed: %w", patchID, err)
		}
		if !bytesEqual(current, record.Original) {
			if !bytesEqual(current, record.Patched) {
				return fmt.Errorf("monster %s entry is no longer owned: %s", patchID, bytesToHex(current))
			}
			if record.Cave != 0 {
				cave, ok := monsterEnhanceRelJumpTarget(record.Target, current)
				if !ok || cave != record.Cave {
					return fmt.Errorf("monster %s jump target changed", patchID)
				}
				if err := a.verifyMonsterEnhanceCaveMarker(record); err != nil {
					return fmt.Errorf("monster %s cave ownership failed: %w", patchID, err)
				}
			}
			if err := a.writeAndVerifyMonsterEnhanceEntry(record.Target, record.Original, "monster "+patchID+" entry restore"); err != nil {
				return err
			}
		}
		if record.AuxTarget != 0 {
			aux, readErr := a.readMonsterEnhanceEntry(record.AuxTarget, len(record.AuxPatched))
			if readErr != nil {
				return fmt.Errorf("monster %s auxiliary read failed: %w", patchID, readErr)
			}
			if !bytesEqual(aux, record.AuxOriginal) {
				if !bytesEqual(aux, record.AuxPatched) {
					return fmt.Errorf("monster %s auxiliary entry is no longer owned: %s", patchID, bytesToHex(aux))
				}
				if record.AuxCave != 0 {
					cave, ok := monsterEnhanceRelJumpTarget(record.AuxTarget, aux)
					if !ok || cave != record.AuxCave {
						return fmt.Errorf("monster %s auxiliary jump target changed", patchID)
					}
					if err := a.verifyMonsterEnhanceCaveMarker(monsterEnhanceOwnedPatch{Cave: record.AuxCave, CaveSize: record.AuxCaveSize}); err != nil {
						return fmt.Errorf("monster %s auxiliary cave ownership failed: %w", patchID, err)
					}
				}
				if err := a.writeAndVerifyMonsterEnhanceEntry(record.AuxTarget, record.AuxOriginal, "monster "+patchID+" auxiliary restore"); err != nil {
					return err
				}
			}
		}
		for _, extra := range record.ExtraAux {
			if err := a.restoreMonsterAuxiliary(extra); err != nil {
				return err
			}
		}
		delete(a.monsterEnhanceOwned, patchID)
	}
	if len(a.monsterEnhanceOwned) == 0 {
		a.monsterEnhanceOwned = nil
	}
	return nil
}
