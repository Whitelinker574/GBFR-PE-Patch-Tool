package backend

import (
	"encoding/binary"
	"fmt"
	"slices"
)

// Account inventory, not the four records in an actor's equipment view.
// Private to this reader: never used as a runtime editor or commit target.
const (
	summonBag211DataSlot uintptr = 0x7D28C10
	summonBag211Rows     uintptr = 0x1290
	summonBag211Stride           = 0x28
)

type SummonBagReading211 struct {
	GameVersion string             `json:"gameVersion"`
	Capacity    int                `json:"capacity"`
	StableReads int                `json:"stableReads"`
	Records     []SummonSaveRecord `json:"records"`
}

func decodeSummonBag211(raw []byte, known func(uint32) bool) ([]SummonSaveRecord, error) {
	if len(raw) != summonBag211Stride*SummonSaveCapacity {
		return nil, fmt.Errorf("invalid 2.1.1 summon inventory size")
	}
	var out []SummonSaveRecord
	seen := map[uint32]bool{}
	recognized := false
	for i := 0; i < SummonSaveCapacity; i++ {
		b := raw[i*summonBag211Stride : (i+1)*summonBag211Stride]
		u := binary.LittleEndian.Uint32
		typ := u(b)
		if runtimePatchPartyEmptyHash(typ) {
			continue
		}
		slot := u(b[4:])
		if runtimePatchPartyEmptyHash(slot) || seen[slot] {
			return nil, fmt.Errorf("invalid or duplicate summon slot at row %d", i)
		}
		seen[slot] = true
		recognized = recognized || known(typ)
		out = append(out, SummonSaveRecord{UnitID: uint32(i), SlotID: slot, State: SummonTraitState{
			TypeHash: typ, MainTraitHash: u(b[8:]), SubParamHash: u(b[12:]), MainTraitLevel: u(b[16:]), SubParamLevel: u(b[20:]), Rank: u(b[24:]),
		}})
	}
	if !recognized {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("尚未读到可识别的背包实例；请先载入角色再刷新。", "No recognizable backpack instance yet. Load a character and refresh."))
	}
	return out, nil
}

func stableSummonBag211(mem runtimePatchPartyMemory, base uintptr, known func(uint32) bool) ([]SummonSaveRecord, error) {
	addr, ok := checkedRuntimePatchMonitorAddress(base, summonBag211DataSlot)
	if !ok {
		return nil, fmt.Errorf("invalid summon inventory reference")
	}
	var first []SummonSaveRecord
	var owner uintptr
	for i := 0; i < runtimePatchPartySnapshotCount; i++ {
		root, e := readRuntimePatchPointer(mem, addr)
		if e != nil {
			return nil, e
		}
		if !plausibleRuntimePatchPartyPointer(root) || i > 0 && root != owner {
			return nil, fmt.Errorf("%s", runtimePatchMonitorText("背包尚未加载或已切换，请稍后重读。", "The backpack is unavailable or has changed. Refresh after loading."))
		}
		raw, e := readRuntimePatchPartyBlock(mem, root, summonBag211Rows, SummonSaveCapacity*summonBag211Stride)
		if e != nil {
			return nil, e
		}
		rows, e := decodeSummonBag211(raw, known)
		if e != nil {
			return nil, e
		}
		after, e := readRuntimePatchPointer(mem, addr)
		if e != nil || after != root || i > 0 && !slices.Equal(first, rows) {
			return nil, fmt.Errorf("%s", runtimePatchMonitorText("背包在读取期间发生变化，请重新读取。", "The backpack changed during capture. Refresh to try again."))
		}
		if i == 0 {
			first = rows
			owner = root
		}
	}
	return first, nil
}

// SummonReadInventory211 takes no external addresses or paths and returns
// only typed inventory fields. The editor's lease/session is not touched.
func (a *App) SummonReadInventory211() (*SummonBagReading211, error) {
	p, e := openReadOnlyLayoutProcess(windowsReadOnlyProcessBackend{}, charaProcessName, runtimeCharacterPanelRuntimeLayouts, true)
	if e != nil {
		return nil, e
	}
	defer p.Close()
	if p.version != naturalDropGame211Version {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("此背包读取入口适用于原版 2.1.1", "This inventory reader requires the original 2.1.1 game."))
	}
	c, e := loadSummonStatCatalog()
	if e != nil {
		return nil, e
	}
	rows, e := stableSummonBag211(p, p.moduleBase, func(h uint32) bool {
		if _, ok := c.types[h]; ok {
			return true
		}
		_, ok := summon211TypeLabel(h)
		return ok
	})
	if e != nil {
		return nil, e
	}
	if e = p.Validate(); e != nil {
		return nil, e
	}
	return &SummonBagReading211{GameVersion: p.version, Capacity: SummonSaveCapacity, StableReads: runtimePatchPartySnapshotCount, Records: rows}, nil
}
