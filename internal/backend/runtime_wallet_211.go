package backend

import (
	"fmt"
	"math"
)

// This file is data-only and intentionally independent of the editing
// connection, currency hook, CP store, save function and writable addresses.
const wallet211AccountSlot = uintptr(0x7D4E450)

type CurrencyWalletReading211 struct {
	GameVersion string `json:"gameVersion"`
	StableReads int    `json:"stableReads"`
	Rupees      *int32 `json:"rupees"`
	MSP         *int32 `json:"msp"`
}

func readStableWallet211(mem runtimePatchPartyMemory, base uintptr) (*CurrencyWalletReading211, error) {
	slot, ok := checkedRuntimePatchMonitorAddress(base, wallet211AccountSlot)
	if !ok {
		return nil, fmt.Errorf("invalid wallet data slot")
	}
	type observation struct {
		value int32
		good  bool
	}
	readAmount := func(owner, field uintptr) observation {
		v, e := readRuntimePatchU32At(mem, owner+field)
		return observation{int32(v), e == nil && v <= math.MaxInt32}
	}
	var gold, msp observation
	var owner uintptr
	for i := 0; i < runtimePatchPartySnapshotCount; i++ {
		p, e := readRuntimePatchPointer(mem, slot)
		if e != nil {
			return nil, e
		}
		if !plausibleRuntimePatchPartyPointer(p) || i > 0 && p != owner {
			return nil, fmt.Errorf("%s", runtimePatchMonitorText("钱包尚未加载或已切换，请重新读取", "Wallet not loaded or changed during capture."))
		}
		g, m := readAmount(p, 0x30), readAmount(p, 0x98)
		check, e := readRuntimePatchPointer(mem, slot)
		if e != nil || check != p {
			return nil, fmt.Errorf("%s", runtimePatchMonitorText("钱包在读取期间发生变化", "Wallet changed during capture."))
		}
		if i == 0 {
			owner = p
			gold = g
			msp = m
		} else {
			gold.good = gold.good && g.good && gold.value == g.value
			msp.good = msp.good && m.good && msp.value == m.value
		}
	}
	out := CurrencyWalletReading211{GameVersion: naturalDropGame211Version, StableReads: runtimePatchPartySnapshotCount}
	if gold.good {
		out.Rupees = &gold.value
	}
	if msp.good {
		out.MSP = &msp.value
	}
	if out.Rupees == nil && out.MSP == nil {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("尚未取得稳定的金币或 MSP 余额", "No stable rupies or MSP balance available."))
	}
	return &out, nil
}

// CurrencyReadWallet211 reads two local balances; no input addresses, raw
// addresses, write lease, screen grab, save-file fallback or network I/O.
func (a *App) CurrencyReadWallet211() (*CurrencyWalletReading211, error) {
	p, e := openReadOnlyLayoutProcess(windowsReadOnlyProcessBackend{}, charaProcessName, runtimeCharacterPanelRuntimeLayouts, true)
	if e != nil {
		return nil, e
	}
	defer p.Close()
	if p.version != naturalDropGame211Version {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("此钱包读取入口适用于原版 2.1.1", "This wallet reader requires the original 2.1.1 game."))
	}
	// Before accepting even a legitimate numerical zero, require evidence of
	// a loaded local actor in the same verified process instance.
	f, e := readEquipmentFrame211(p, p.moduleBase, localPanel211)
	if e != nil {
		return nil, e
	}
	if len(f.Result.Entities) != 1 || !f.Result.Entities[0].Present || f.Result.Entities[0].Loadout == nil || !f.Result.Entities[0].Loadout.Available {
		return nil, fmt.Errorf("%s", runtimePatchMonitorText("请先载入本机角色，再读取钱包", "Load a local character before reading the wallet."))
	}
	out, e := readStableWallet211(p, p.moduleBase)
	if e != nil {
		return nil, e
	}
	if e = p.Validate(); e != nil {
		return nil, e
	}
	return out, nil
}
