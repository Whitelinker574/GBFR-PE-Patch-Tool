package backend

import (
	"errors"
	"strings"
)

// Steam public build 26700131, verified against the installed files. This
// identity is for offline data.i deployment only, not the live process allowlist.
const (
	naturalDropGame211Version        = "2.1.1"
	naturalDropGame211ExecutableSize = int64(124590048)
	naturalDropGame211ExecutableSHA  = "05D5145ACE3A6F8CB42DFB2FF0FC83BA4607DD821BC5A701F4DEC124F5642F92"
	naturalDropGame211IndexSHA       = "0AB16F8F1C22560E34D76795D074CDDF237BD8E4A13D3EF723A9670D7A463D0B"
)

func naturalDropValidateVersionSelections(version string, request NaturalDropDeployRequest) error {
	if version == naturalDropGame211Version && (len(request.Selections) > 0 || len(request.Items) > 0) {
		return errors.New("游戏 2.1.1 的召唤石和普通物品奖励表已更改；本版仅可部署因子和祝福石炼成。请从待部署清单移除召唤石和普通物品")
	}
	return nil
}

// Reject unrecognized indices on the new build, even if an old tool-owned
// manifest knows those bytes. Never restore a previous build over 2.1.1.
func naturalDropValidate211Index(version, digest string, manifest *naturalDropManifest) error {
	if version != naturalDropGame211Version || strings.EqualFold(digest, naturalDropGame211IndexSHA) {
		return nil
	}
	if manifest != nil && manifest.GameVersion == naturalDropGame211Version &&
		strings.EqualFold(manifest.GameExecutableSHA, naturalDropGame211ExecutableSHA) &&
		strings.EqualFold(manifest.OriginalIndexSHA, naturalDropGame211IndexSHA) &&
		strings.EqualFold(manifest.DeployedIndexSHA, digest) {
		return nil
	}
	return errors.New("无法确认当前 data.i 属于原版 2.1.1 或本工具在 2.1.1 的部署；已保留现有文件，拒绝覆盖或写回旧版索引")
}
