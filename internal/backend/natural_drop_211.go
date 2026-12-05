package backend

import (
	_ "embed"
	"errors"
	"strings"
	"sync"
)

// Steam public build 26700131, verified against the installed files. This
// identity is for offline data.i deployment only, not the live process allowlist.
const (
	naturalDropGame211Version        = "2.1.1"
	naturalDropGame211ExecutableSize = int64(124590048)
	naturalDropGame211ExecutableSHA  = "05D5145ACE3A6F8CB42DFB2FF0FC83BA4607DD821BC5A701F4DEC124F5642F92"
	naturalDropGame211IndexSHA       = "0AB16F8F1C22560E34D76795D074CDDF237BD8E4A13D3EF723A9670D7A463D0B"
)

var naturalDropSummonRequirements211 = []naturalDropTableRequirement{
	{"summon.tbl", 8088, "C177AF925D526E5B7A9CD72B11A80245294A3E8259D6DA09A2C88D5676C48844"},
	{"summon_lot.tbl", 19508, "32D9E0AB6ACB011C9C57E4EC5783702F1D2BAED76EFB0F5C35239FB91C7DED88"},
	{"reward_summon_lot.tbl", 11576, "23D6B5D6871C70BF3ABA0348D7C2D7D4A2C60D7BE8F7DB83E845E4B18620F2FE"},
}

var naturalDropItemRequirements211 = []naturalDropTableRequirement{
	{"reward.tbl", 331820, "1C9BC8BDDD89BFCCDCEB0DD7811E7F2A2F79AE4B3E485EE25AEF9699E0D0DD05"},
	{"reward_lot.tbl", 1509128, "257FE372C1BB8D9AC644676872DD80B1AA5C0DFA5588612386FF404B6C09D1E5"},
	{"endlessmode_package.tbl", 7400, "925FDA21220C52B50A39558F121F984C8B0B6EF060047CB755EA7CA24A2AE758"},
}

//go:embed data/natural_drop_tables_211.zstd.b64
var naturalDropBundledPayload211 string

var naturalDrop211Bundle = sync.OnceValues(func() (map[string][]byte, error) {
	order := append(append([]naturalDropTableRequirement(nil), naturalDropSummonRequirements211...), naturalDropItemRequirements211...)
	return decodeVerifiedNaturalDropBundle(naturalDropBundledPayload211, order)
})

func naturalDropSummonRequirements(version string) []naturalDropTableRequirement {
	if version == naturalDropGame211Version {
		return naturalDropSummonRequirements211
	}
	return naturalDropRequiredTables
}

func naturalDropItemRequirements(version string) []naturalDropTableRequirement {
	if version == naturalDropGame211Version {
		return naturalDropItemRequirements211
	}
	return naturalDropItemRequiredTables
}

func naturalDropSummonRowSize(version string) int {
	if version == naturalDropGame211Version {
		return 40
	}
	return summonTableRowSize
}

func naturalDropEndlessPackageLayout(version string) (rowSize, packageKeyOffset int) {
	if version == naturalDropGame211Version {
		return 112, 52
	}
	return endlessPackageTableRowSize, 64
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
