package backend

import (
	"encoding/binary"
	"fmt"
	"sort"
)

// Names are joined through the shipped summon_param/text_sum and
// summon_base_param/text_limit_bonus tables. This catalog is deliberately
// limited to offline table generation, not live or save-level encodings.
type summonType211Label struct {
	Hash, IconType uint32
	NameZh, NameEn string
	KindZh, KindEn string
}

var naturalDropNewSummons211 = []summonType211Label{
	{0x28685874, 0x81ECEC7F, "罗兰", "Rolan", "特殊", "Special"},
	{0xD62E130B, 0x1AB77FDF, "猫", "Cat", "支援", "Aid"},
	{0x6AA2D611, 0x48732D1F, "神谕转轮Ⅲ", "Wheel of Fate III", "支援", "Aid"},
	{0xA9DD5819, 0x2F15455C, "别西卜", "Beelzebub", "特殊", "Special"},
	{0x211833B7, 0x439CDB88, "金史莱姆Ⅲ", "Goldslime III", "支援", "Aid"},
	{0x2CAC4E75, 0xA608AECD, "裁判", "Referee", "支援", "Aid"},
	{0x5586721F, 0x90BD4AC0, "路西法", "Lucilius", "特殊", "Special"},
	{0x7A9DEB3D, 0xCE0039D4, "远古巨龙Ⅲ", "Ancient Dragon III", "伤害", "Damage"},
	{0x3F572A17, 0xA34BDECB, "世须良加Ⅲ", "Pyet-A III", "伤害", "Damage"},
	{0xDCE27D2A, 0x855D018C, "莉莉丝", "Lilith", "特殊", "Special"},
	{0x7A3E67C2, 0x9384A5D3, "白龙拉迪斯Ⅲ", "Radis Whitewyrm III", "伤害", "Damage"},
	{0xF052977F, 0x0033943A, "黑龙伊弗欧Ⅲ", "Evyl Blackwyrm III", "伤害", "Damage"},
	{0xC2DCA1EF, 0xF28D0E35, "小钳蟹Ⅲ", "Wee Pincer III", "支援", "Aid"},
}

var naturalDropNewSummonBonuses211 = map[uint32][2]string{
	0x1C02614A: {"攻击力", "Attack Power Up"},
	0xFE898CD5: {"暴击率", "Critical Hit Rate Up"},
	0x60684F1B: {"昏厥值", "Stun Power Up"},
	0x31AE119A: {"能力攻击力", "Skill Attack Up"},
	0x61D46BE4: {"奥义攻击力", "Skybound Art Attack Up"},
	0x6851EBAE: {"奥义连锁攻击力", "Chain Burst Attack Up"},
	0x36A671FF: {"普通攻击伤害上限", "Normal Attack Damage Cap Up"},
	0xD59642C4: {"能力伤害上限", "Skill Damage Cap Up"},
	0x9EEADC57: {"奥义伤害上限", "Skybound Art Damage Cap Up"},
	0x2C0785CC: {"HP", "Health Up"},
	0x61D16DE9: {"HP回复上限", "Healing Cap Up"},
}

type summon211PreviewEffect struct {
	values [3]float64
	unit   string
}

// Display only: summon_base_param.tbl values with its +56 display scale,
// restricted to the three original summon_curve.tbl indices in pool 379BF87A.
// These values do not enter the write catalog, optimizer or runtime.
var summon211PreviewEffects = map[uint32]summon211PreviewEffect{
	0x1C02614A: {[3]float64{3000, 3500, 4000}, "flat"},
	0xFE898CD5: {[3]float64{30, 35, 40}, "pct"},
	0x60684F1B: {[3]float64{20, 21, 22}, "flat"},
	0x31AE119A: {[3]float64{30, 35, 40}, "pct"},
	0x61D46BE4: {[3]float64{30, 35, 40}, "pct"},
	0x6851EBAE: {[3]float64{100, 110, 120}, "pct"},
	0x36A671FF: {[3]float64{100, 110, 120}, "pct"},
	0xD59642C4: {[3]float64{100, 110, 120}, "pct"},
	0x9EEADC57: {[3]float64{100, 110, 120}, "pct"},
	0x2C0785CC: {[3]float64{5000, 5500, 6000}, "flat"},
	0x61D16DE9: {[3]float64{75, 80, 85}, "pct"},
}

func summon211TypeLabel(hash uint32) (summonType211Label, bool) {
	for _, label := range naturalDropNewSummons211 {
		if label.Hash == hash {
			return label, true
		}
	}
	return summonType211Label{}, false
}

// Knowing the localized label and offline drop pool is not proof of a
// live/save record encoding or an effective stat curve.
func summon211SavePreviewOnly(typeHash, subParamHash uint32) bool {
	_, newType := summon211TypeLabel(typeHash)
	_, newBonus := naturalDropNewSummonBonuses211[subParamHash]
	return newType || newBonus
}

func summon211LocalizedLabel(zh, en string) string {
	if useChinese() {
		return zh
	}
	return en
}

func naturalDropNamedHashes(names map[uint32][2]string) []string {
	result := make([]string, 0, len(names))
	for hash, labels := range names {
		if labels[0] != "" && labels[1] != "" {
			result = append(result, fmt.Sprintf("0x%08X", hash))
		}
	}
	sort.Strings(result)
	return result
}

func buildNaturalDropNewSummonCatalog211(tables *naturalDropTables, rows map[uint32]naturalDropSummonRow, rewardTypes map[uint32]int, mainNames map[uint32][2]string) ([]NaturalDropSummonOption, error) {
	const newBonusPool = 0x379BF87A
	bonusRows, err := naturalDropLotRows(tables.SummonLot, newBonusPool)
	if err != nil {
		return nil, err
	}
	bonusOptions := naturalDropTraitOptions(naturalDropNamedHashes(naturalDropNewSummonBonuses211), bonusRows, naturalDropNewSummonBonuses211)
	if len(bonusOptions) != len(naturalDropNewSummonBonuses211) {
		return nil, fmt.Errorf("2.1.1 新召唤石附加词条与原表不匹配")
	}
	mainHashes := naturalDropNamedHashes(mainNames)
	result := make([]NaturalDropSummonOption, 0, len(naturalDropNewSummons211))
	for _, item := range naturalDropNewSummons211 {
		row, ok := rows[item.Hash]
		if !ok || row.EquipPool != newBonusPool || rewardTypes[item.Hash] != 2 {
			return nil, fmt.Errorf("2.1.1 新召唤石 0x%08X 的词条池或掉落记录不匹配", item.Hash)
		}
		mainRows, err := naturalDropLotRows(tables.SummonLot, row.SkillPool)
		if err != nil {
			return nil, err
		}
		main := naturalDropTraitOptions(mainHashes, mainRows, mainNames)
		if len(main) == 0 {
			return nil, fmt.Errorf("2.1.1 新召唤石 0x%08X 没有已核对的主加护", item.Hash)
		}
		var iconHash string
		if iconRow, ok := rows[item.IconType]; ok {
			// The parameter record owns the art; match both parameter ID and
			// rarity before reusing the mapped official inventory icon.
			match := func(start int) uint64 { return binary.LittleEndian.Uint64(tables.Summon[start+20:]) }
			if match(row.Offset) == match(iconRow.Offset) {
				iconHash = fmt.Sprintf("0x%08X", item.IconType)
			}
		}
		result = append(result, NaturalDropSummonOption{
			TypeHash: fmt.Sprintf("0x%08X", item.Hash), IconTypeHash: iconHash,
			NameZh: item.NameZh, NameEn: item.NameEn, Tier: "III",
			TypeNameZh: item.KindZh + " · 2.1.1 新版掉落", TypeNameEn: item.KindEn + " · 2.1.1 drop",
			RewardPools: rewardTypes[item.Hash], MainTraits: main, SubParams: bonusOptions,
		})
	}
	return result, nil
}
