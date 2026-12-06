package backend

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

type Summon211CopyRequest struct {
	SourcePath   string           `json:"sourcePath"`
	Exemplar     SummonSaveRecord `json:"exemplar"`
	NewTypeHash  uint32           `json:"newTypeHash"`
	SubParamHash uint32           `json:"subParamHash"`
	SubParamTier uint32           `json:"subParamTier"`
}

type Summon211CopyResult struct {
	Path   string           `json:"path"`
	Record SummonSaveRecord `json:"record"`
}

type summon211CopySource struct {
	save      *SaveData
	inventory SummonSaveInventory
	tables    *naturalDropTables
	rows      map[uint32]naturalDropSummonRow
	digest    [sha256.Size]byte
}

func readSummon211CopySource(path string, expected SummonSaveRecord) (summon211CopySource, error) {
	if path == "" || expected.SlotID == 0 || expected.UnitID >= SummonSaveCapacity {
		return summon211CopySource{}, fmt.Errorf("请先打开存档并选择一颗已有的同系召唤石")
	}
	data, digest, err := readSaveDiffRawFile(path)
	if err != nil {
		return summon211CopySource{}, err
	}
	save, err := newSaveData(path, data)
	if err != nil {
		return summon211CopySource{}, err
	}
	if err := save.FixChecksums(); err != nil || sha256.Sum256(save.data) != digest {
		return summon211CopySource{}, fmt.Errorf("输入存档校验和无法按已核对的格式重现，未生成副本")
	}
	inventory, err := save.InspectSummonInventory()
	if err != nil {
		return summon211CopySource{}, err
	}
	if !inventory.Unlocked {
		return summon211CopySource{}, fmt.Errorf("游戏尚未开放该存档的召唤系统，未生成副本")
	}
	if !slices.Contains(inventory.Records, expected) || summon211SavePreviewOnly(expected.State.TypeHash, expected.State.SubParamHash) {
		return summon211CopySource{}, fmt.Errorf("请选择原有类型的同系实例，或重新读取已变化的存档")
	}
	for _, label := range naturalDropNewSummons211 {
		if _, err := save.summonRegistrationFlags(label.Hash); err != nil {
			return summon211CopySource{}, fmt.Errorf("存档没有完整的 2.1.1 新召唤石登记表: %w", err)
		}
	}
	rules, err := loadSummonNaturalRules()
	if err != nil {
		return summon211CopySource{}, err
	}
	byHash, err := summonNaturalRuleByHash(rules)
	if err != nil {
		return summon211CopySource{}, err
	}
	rule, verified := byHash[expected.State.TypeHash]
	if !verified || expected.State.Rank > 3 ||
		!containsSummonRuleHash(rule.MainTraitHashes, expected.State.MainTraitHash) ||
		!containsSummonRuleLevel(rule.MainTraitLevels, expected.State.MainTraitLevel) {
		return summon211CopySource{}, fmt.Errorf("原实例的主加护、等级或状态值不在已核对范围")
	}
	tables, _, err := loadNaturalDropTables("", true, naturalDropGame211Version)
	if err != nil {
		return summon211CopySource{}, err
	}
	rows, err := naturalDropSummonRows(tables.Summon, naturalDropGame211Version)
	if err != nil {
		return summon211CopySource{}, err
	}
	return summon211CopySource{save: save, inventory: inventory, tables: tables, rows: rows, digest: digest}, nil
}

func (source summon211CopySource) matchingTargets(exemplar SummonSaveRecord) []SummonPreviewLabel {
	row := source.rows[exemplar.State.TypeHash]
	family := func(row naturalDropSummonRow) uint64 {
		return binary.LittleEndian.Uint64(source.tables.Summon[row.Offset+20:])
	}
	var choices []SummonPreviewLabel
	for _, label := range naturalDropNewSummons211 {
		target, ok := source.rows[label.Hash]
		// Same official param, rarity, and exact main pool. Do not predict
		// an unrelated record's raw Rank or choose a different skill.
		if !ok || row.TypeHash != exemplar.State.TypeHash || family(row) != family(target) || row.SkillPool != target.SkillPool {
			continue
		}
		choices = append(choices, SummonPreviewLabel{Hash: label.Hash,
			Name: summon211LocalizedLabel(label.NameZh, label.NameEn), IconTypeHash: label.IconType})
	}
	return choices
}

func (sg *SummonSaveGen) Get211CopyTargets(path string, exemplar SummonSaveRecord) ([]SummonPreviewLabel, error) {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	if path != sg.savePath {
		return nil, fmt.Errorf("当前存档已切换，请重新读取")
	}
	source, err := readSummon211CopySource(path, exemplar)
	if err != nil {
		return nil, err
	}
	return source.matchingTargets(exemplar), nil
}

// Export211TestCopy deliberately does not accept an output path. The only disk
// write is a fresh file in a unique temporary directory; normal source-path
// editing, byte guards and the running game's files are unaffected.
func (sg *SummonSaveGen) Export211TestCopy(request Summon211CopyRequest) (*Summon211CopyResult, error) {
	sg.mu.Lock()
	defer sg.mu.Unlock()
	if request.SourcePath != sg.savePath {
		return nil, fmt.Errorf("当前存档已切换，请重新读取")
	}
	offlineSaveMutationMu.Lock()
	defer offlineSaveMutationMu.Unlock()
	source, err := readSummon211CopySource(sg.savePath, request.Exemplar)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(source.matchingTargets(request.Exemplar), func(label SummonPreviewLabel) bool {
		return label.Hash == request.NewTypeHash
	}) {
		return nil, fmt.Errorf("目标类型与实际拥有的同系实例不匹配")
	}
	if _, ok := naturalDropNewSummonBonuses211[request.SubParamHash]; !ok || request.SubParamTier > 2 {
		return nil, fmt.Errorf("附加词条或原始档位不在 2.1.1 已核对的天然范围（0–2）")
	}
	bonusPoolRows, err := naturalDropLotRows(source.tables.SummonLot, source.rows[request.NewTypeHash].EquipPool)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(bonusPoolRows, func(row []byte) bool {
		return binary.LittleEndian.Uint32(row[4:]) == request.SubParamHash &&
			binary.LittleEndian.Uint32(row[8:]) == 0x9AFF0D87
	}) {
		return nil, fmt.Errorf("所选附加词条不在目标类型的原版掉落池")
	}
	draft := request.Exemplar.State
	draft.TypeHash, draft.SubParamHash, draft.SubParamLevel = request.NewTypeHash, request.SubParamHash, request.SubParamTier
	equipped, err := readSummon211Equipped(source.save)
	if err != nil {
		return nil, err
	}
	record, err := source.save.appendSummonSaveRecord(source.inventory, draft)
	if err != nil {
		return nil, err
	}
	if err := source.save.FixChecksums(); err != nil {
		return nil, err
	}
	_, current, err := readSaveDiffRawFile(sg.savePath)
	if err != nil || current != source.digest {
		return nil, fmt.Errorf("导出期间源存档发生变化，请重新读取")
	}
	dir, err := os.MkdirTemp("", "GBFR-summon211-test-")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "Summon211TestCopy.dat")
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
			_ = os.Remove(dir)
		}
	}()
	if err := writeFileAtomicVerified(path, source.save.data); err != nil {
		return nil, err
	}
	reopened, err := LoadSave(path)
	if err != nil {
		return nil, err
	}
	if err := reopened.VerifySummonRecord(record); err != nil {
		return nil, err
	}
	inventory, err := reopened.InspectSummonInventory()
	if err != nil {
		return nil, err
	}
	if len(inventory.Records) != len(source.inventory.Records)+1 ||
		inventory.MaxSlotID != record.SlotID || inventory.Unlocked != source.inventory.Unlocked ||
		!slices.Equal(source.inventory.Records, inventory.Records[:len(source.inventory.Records)]) {
		return nil, fmt.Errorf("导出副本中存在非预期的背包变更")
	}
	if actual, err := readSummon211Equipped(reopened); err != nil || actual != equipped {
		return nil, fmt.Errorf("导出副本的已装备召唤石与源存档不一致")
	}
	ok = true
	return &Summon211CopyResult{Path: path, Record: record}, nil
}

func readSummon211Equipped(save *SaveData) ([4]uint32, error) {
	var equipped [4]uint32
	entry, err := save.requireStrictSummonUnit(SummonEquippedIDType, 0, len(equipped))
	if err != nil {
		return equipped, err
	}
	for i := range equipped {
		equipped[i], err = entry.Uint32At(i)
		if err != nil {
			return equipped, err
		}
	}
	return equipped, nil
}
