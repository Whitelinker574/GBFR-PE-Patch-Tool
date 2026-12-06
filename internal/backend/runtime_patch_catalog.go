package backend

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

const (
	runtimePatchCatalogSchemaVersion   = 3
	runtimePatchCatalogGameVersion     = "2.0.2"
	runtimePatchCatalogGameSHA256      = "63340832BCF731FBC97796F686B05C988418E83D451D4A49B2244A85D00E297F"
	game203ExecutableSHA256            = "1BBBEC61AAB7F75FE328CF6BFE0247EBDBCEC6C404CEC12C032B8FFA41D22102"
	game204ExecutableSHA256            = "F827F3C13CAA90B290FAB2FE7E28165A80448FDE0A3F7A96D79DAC6B8343FF2A"
	game205ExecutableSHA256            = "7189B958FF0FE5238CEA28A2939FFDAD6E3A9ACB14DD274A9FCC8E7E275BD175"
	game206ExecutableSHA256            = "4B3ACE0FD03DF5D3D08C6453E12DF2279C6259ABF7D2FB3622921FCBEA775145"
	game211ExecutableSHA256            = naturalDropGame211ExecutableSHA
	runtimePatchCatalogFeatureCount    = 60
	runtimePatchDamageCapConflictName  = "damage-cap-display"
	stableReleaseCandidateWriteEnabled = true
)

func runtimePatchFeatureAvailableInStableRelease(feature RuntimePatchFeature) bool {
	return stableReleaseCandidateWriteEnabled || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(feature.EvidenceLevel)), "candidate_")
}

//go:embed data/runtime_patch_catalog.json
var runtimePatchCatalogJSON []byte

type RuntimePatchCatalog struct {
	SchemaVersion        int                   `json:"schemaVersion"`
	GameVersion          string                `json:"gameVersion"`
	GameExecutableSHA256 string                `json:"gameExecutableSha256"`
	Features             []RuntimePatchFeature `json:"features"`
}

type RuntimePatchFeature struct {
	ID            string             `json:"id"`
	CatalogID     int                `json:"catalogId"`
	Name          string             `json:"name"`
	DisplayName   string             `json:"displayName"`
	Mode          string             `json:"mode"`
	Category      string             `json:"category"`
	Group         string             `json:"group"`
	GroupPath     []string           `json:"groupPath"`
	Character     string             `json:"character"`
	Conflicts     []string           `json:"conflicts"`
	ConflictGroup string             `json:"conflictGroup"`
	EvidenceLevel string             `json:"evidenceLevel,omitempty"`
	EvidenceNote  string             `json:"evidenceNote,omitempty"`
	Sites         []RuntimePatchSite `json:"sites"`
}

// RuntimePatchSite contains the signature and bytes for one direct patch.
type RuntimePatchSite struct {
	Symbol                 string `json:"symbol"`
	Module                 string `json:"module"`
	AOB                    string `json:"aob"`
	Offset                 int    `json:"offset"`
	PatternValues          []byte `json:"patternValues"`
	PatternMasks           []byte `json:"patternMasks"`
	EnableBytes            []byte `json:"enableBytes"`
	ExpectedOriginalBytes  []byte `json:"expectedOriginalBytes"`
	DisableBytes           []byte `json:"disableBytes"`
	RequiresRuntimeCapture bool   `json:"requiresRuntimeCapture"`
}

type runtimePatchCatalogPatchRange struct {
	start        int
	end          int
	featureID    string
	featureIndex int
	siteIndex    int
}

var (
	runtimePatchCatalogOnce sync.Once
	runtimePatchCatalogData *RuntimePatchCatalog
	runtimePatchCatalogErr  error
)

var runtimePatch203OriginalBytes = map[string][]byte{
	"GBFR_PATCH_060_1": {0xC5, 0xFA, 0x59, 0x05, 0x44, 0xC4, 0x30, 0x05},
	"GBFR_PATCH_014_1": {0xC5, 0xFA, 0x59, 0x0D, 0x2E, 0xFD, 0xA7, 0x02},
	"GBFR_PATCH_028_1": {0xC5, 0xFA, 0x59, 0x0D, 0x2A, 0x51, 0x31, 0x05},
	"GBFR_PATCH_035_1": {0xC5, 0xFA, 0x59, 0x0D, 0xE4, 0xFA, 0x03, 0x02},
}

var runtimePatch204OriginalBytes = map[string][]byte{
	"GBFR_PATCH_060_1": {0xC5, 0xFA, 0x59, 0x05, 0x44, 0xD4, 0x30, 0x05},
	"GBFR_PATCH_014_1": {0xC5, 0xFA, 0x59, 0x0D, 0x8E, 0xFD, 0xA7, 0x02},
	"GBFR_PATCH_028_1": {0xC5, 0xFA, 0x59, 0x0D, 0x2A, 0x61, 0x31, 0x05},
	"GBFR_PATCH_035_1": {0xC5, 0xFA, 0x59, 0x0D, 0x44, 0xFB, 0x03, 0x02},
}

var runtimePatch205OriginalBytes = map[string][]byte{
	"GBFR_PATCH_060_1": {0xC5, 0xFA, 0x59, 0x05, 0x44, 0xD4, 0x30, 0x05},
	"GBFR_PATCH_014_1": {0xC5, 0xFA, 0x59, 0x0D, 0xDE, 0xFB, 0xA7, 0x02},
	"GBFR_PATCH_028_1": {0xC5, 0xFA, 0x59, 0x0D, 0x2A, 0x61, 0x31, 0x05},
	"GBFR_PATCH_035_1": {0xC5, 0xFA, 0x59, 0x0D, 0x54, 0x91, 0x03, 0x02},
}

type runtimePatchSiteVariant struct {
	AOB         string
	Offset      int
	EnableBytes []byte
}

var runtimePatch203SiteVariants = map[string]runtimePatchSiteVariant{
	"GBFR_PATCH_045_2": {
		AOB:    "48 8B 8D ?? ?? ?? ?? C6 84 01 5C 1C 00 00 01 41 0F B6 C5 B9 04 00 00 00 29 C1",
		Offset: 14,
	},
	"GBFR_PATCH_054_5": {
		AOB:    "41 F7 DD 4C 89 F1 44 89 EA 41 B0 FF E8 ?? ?? ?? ?? 4C 8B B6",
		Offset: 0,
	},
}

func runtimePatchExpectedOriginalBytes(site RuntimePatchSite, executableDigest string) []byte {
	if strings.EqualFold(executableDigest, game211ExecutableSHA256) {
		if original, ok := runtimePatch211OriginalBytes[site.Symbol]; ok {
			return append([]byte(nil), original...)
		}
	}
	if strings.EqualFold(executableDigest, game206ExecutableSHA256) {
		if original, ok := runtimePatch206OriginalBytes[site.Symbol]; ok {
			return append([]byte(nil), original...)
		}
	}
	if strings.EqualFold(executableDigest, game205ExecutableSHA256) {
		if bytes205, exists := runtimePatch205OriginalBytes[site.Symbol]; exists {
			return append([]byte(nil), bytes205...)
		}
	}
	if strings.EqualFold(executableDigest, game204ExecutableSHA256) {
		if bytes204, exists := runtimePatch204OriginalBytes[site.Symbol]; exists {
			return append([]byte(nil), bytes204...)
		}
	}
	if strings.EqualFold(executableDigest, game203ExecutableSHA256) {
		if bytes203, exists := runtimePatch203OriginalBytes[site.Symbol]; exists {
			return append([]byte(nil), bytes203...)
		}
	}
	return append([]byte(nil), site.ExpectedOriginalBytes...)
}

func runtimePatchSiteForExecutable(site RuntimePatchSite, executableDigest string) (RuntimePatchSite, error) {
	resolved := site
	if !strings.EqualFold(executableDigest, game203ExecutableSHA256) &&
		!strings.EqualFold(executableDigest, game204ExecutableSHA256) &&
		!strings.EqualFold(executableDigest, game205ExecutableSHA256) &&
		!strings.EqualFold(executableDigest, game206ExecutableSHA256) &&
		!strings.EqualFold(executableDigest, game211ExecutableSHA256) {
		return resolved, nil
	}
	if strings.EqualFold(executableDigest, game211ExecutableSHA256) {
		if variant, exists := runtimePatch211SiteVariants[site.Symbol]; exists {
			if variant.AOB != "" {
				pattern, err := parseRuntimePatchPattern(variant.AOB)
				if err != nil {
					return RuntimePatchSite{}, fmt.Errorf("parse RuntimePatch 2.1.1 variant %s: %w", site.Symbol, err)
				}
				resolved.AOB = canonicalRuntimePatchAOB(pattern)
				resolved.Offset = variant.Offset
				resolved.PatternValues = append([]byte(nil), pattern.Values...)
				resolved.PatternMasks = append([]byte(nil), pattern.Mask...)
			}
			if len(variant.EnableBytes) > 0 {
				resolved.EnableBytes = append([]byte(nil), variant.EnableBytes...)
			}
		}
		resolved.ExpectedOriginalBytes = runtimePatchExpectedOriginalBytes(site, executableDigest)
		if len(resolved.DisableBytes) != 0 {
			resolved.DisableBytes = append([]byte(nil), resolved.ExpectedOriginalBytes...)
		}
		return resolved, nil
	}
	if variant, exists := runtimePatch203SiteVariants[site.Symbol]; exists {
		pattern, err := parseRuntimePatchPattern(variant.AOB)
		if err != nil {
			return RuntimePatchSite{}, fmt.Errorf("parse RuntimePatch 2.0.3+ variant %s: %w", site.Symbol, err)
		}
		resolved.AOB = canonicalRuntimePatchAOB(pattern)
		resolved.Offset = variant.Offset
		resolved.PatternValues = append([]byte(nil), pattern.Values...)
		resolved.PatternMasks = append([]byte(nil), pattern.Mask...)
	}
	resolved.ExpectedOriginalBytes = runtimePatchExpectedOriginalBytes(site, executableDigest)
	if strings.EqualFold(executableDigest, game206ExecutableSHA256) && site.Symbol == "GBFR_PATCH_054_11" {
		pattern, err := parseRuntimePatchPattern("8B 80 98 00 00 00 C5 FA 10 8E 98 05 00 00 C5 E8 57 D2 C5 F8 2E CA 75")
		if err != nil {
			return RuntimePatchSite{}, err
		}
		resolved.AOB = canonicalRuntimePatchAOB(pattern)
		resolved.PatternValues, resolved.PatternMasks = pattern.Values, pattern.Mask
	}
	return resolved, nil
}

var runtimePatch206OriginalBytes = map[string][]byte{
	"GBFR_PATCH_060_1": {0xC5, 0xFA, 0x59, 0x05, 0x44, 0xE4, 0x30, 0x05},
	"GBFR_PATCH_014_1": {0xC5, 0xFA, 0x59, 0x0D, 0x0E, 0x05, 0xA8, 0x02},
	"GBFR_PATCH_028_1": {0xC5, 0xFA, 0x59, 0x0D, 0x2A, 0x71, 0x31, 0x05},
	"GBFR_PATCH_035_1": {0xC5, 0xFA, 0x59, 0x0D, 0x14, 0x9A, 0x03, 0x02},
}

var runtimePatch211OriginalBytes = map[string][]byte{
	"GBFR_PATCH_007_1": {0x0F, 0x84, 0x50, 0x01, 0x00, 0x00},
	"GBFR_PATCH_013_1": {0x8B, 0x86, 0x7C, 0xCE, 0x01, 0x00},
	"GBFR_PATCH_014_1": {0xC5, 0xFA, 0x59, 0x0D, 0x7E, 0xA5, 0xAD, 0x02},
	"GBFR_PATCH_019_1": {0x03, 0x9E, 0x48, 0xCE, 0x01, 0x00},
	"GBFR_PATCH_028_1": {0xC5, 0xFA, 0x59, 0x0D, 0x89, 0x50, 0x3D, 0x05},
	"GBFR_PATCH_030_1": {0xC5, 0xFA, 0x2C, 0xBE, 0xD4, 0xD0, 0x01, 0x00},
	"GBFR_PATCH_035_1": {0xC5, 0xFA, 0x59, 0x0D, 0xE4, 0xD9, 0x07, 0x02},
	"GBFR_PATCH_041_1": {0x0F, 0x87, 0x86, 0x00, 0x00, 0x00},
	"GBFR_PATCH_045_1": {0x8B, 0xAC, 0xAF, 0xD0, 0x1C, 0x00, 0x00},
	"GBFR_PATCH_045_3": {0x0F, 0x8C, 0x9C, 0xFE, 0xFF, 0xFF},
	"GBFR_PATCH_054_5": {0x41, 0xF7, 0xDE},
	"GBFR_PATCH_054_7": {0x44, 0x8B, 0x70, 0x24},
	"GBFR_PATCH_056_1": {0x0F, 0x8E, 0x26, 0xFF, 0xFF, 0xFF},
	"GBFR_PATCH_056_2": {0x41, 0x29, 0x46, 0x24},
	"GBFR_PATCH_060_1": {0xC5, 0xFA, 0x59, 0x05, 0xBA, 0xBF, 0x3C, 0x05},
}

var runtimePatch211SiteVariants = map[string]runtimePatchSiteVariant{
	"GBFR_PATCH_022_1": {
		AOB:    "C5 EA 58 C0 C5 FA 11 86 1C CF 01 00 C5 F8 2E C8 76 ?? C7 86 1C CF 01 00 00 00 00 00 8B 8E 50 CE 01 00 85 C9 0F 84",
		Offset: 0,
	},
	"GBFR_PATCH_026_1": {
		AOB:    "C5 EA 58 C0 C5 FA 11 86 0C CF 01 00 C5 F8 2E C8 0F 86 ?? ?? ?? ?? C7 86 0C CF 01 00 00 00 00 00 E9 ?? ?? ?? ?? 4C 3B 48 68",
		Offset: 0,
	},
	"GBFR_PATCH_032_1": {
		AOB:    "C5 F2 5C C0 C5 FA 11 86 0C D0 01 00 C5 F0 57 C9 C5 F8 2E C8 0F 86 ?? ?? ?? ?? C7 86 0C D0 01 00 00 00 00 00 E9",
		Offset: 0,
	},
	"GBFR_PATCH_045_1": {
		AOB:         "8B AC AF D0 1C 00 00 4C 89 F9 E8 ?? ?? ?? ?? 48 85 C0 74 ?? 49 89 C5 48 8B 88 D8 BB 00 00",
		Offset:      0,
		EnableBytes: []byte{0x31, 0xED, 0x90, 0x90, 0x90, 0x90, 0x90},
	},
	"GBFR_PATCH_045_2": {
		AOB:    "48 8B 8D ?? ?? ?? ?? C6 84 01 CC 1C 00 00 01 41 0F B6 C5 B9 04 00 00 00 29 C1",
		Offset: 14,
	},
	"GBFR_PATCH_045_3": {
		AOB:    "44 39 AF B0 1F 00 00 0F 8C 9C FE FF FF 48 8B 44 24 68 41 8B 94 84 80 02 00 00",
		Offset: 7,
	},
	"GBFR_PATCH_051_1": {
		AOB:    "48 83 EC 28 48 8B 0D ?? ?? ?? ?? 48 8D 54 24 24 E8 ?? ?? ?? ?? 8B 4C 24 24 89 C8 C1 E8 14 89 C2 80 E2 0F 80 FA 06 74 63",
		Offset: 0,
	},
	"GBFR_PATCH_054_5": {
		AOB:         "41 F7 DE 48 8B 4C 24 70 44 89 F2 41 B0 FF E8 ?? ?? ?? ?? 4C 8B BE",
		Offset:      0,
		EnableBytes: []byte{0x4D, 0x31, 0xF6},
	},
	"GBFR_PATCH_054_7": {
		EnableBytes: []byte{0x4D, 0x31, 0xF6, 0x90},
	},
	"GBFR_PATCH_055_1": {
		AOB:    "31 D2 41 F7 F1 44 29 C2 0F 9D C0 39 CA 0F 9C C1 20 C1 0F B6 C1 89 85",
		Offset: 16,
	},
	"GBFR_PATCH_056_1": {
		AOB:         "48 8B 82 58 51 00 00 48 8B 00 8B 10 B8 02 00 00 00 39 CA 0F 8E ?? ?? ?? ?? B8 03 00 00 00 C3",
		Offset:      19,
		EnableBytes: []byte{0xE9, 0x27, 0xFF, 0xFF, 0xFF, 0x90},
	},
	"GBFR_PATCH_056_2": {
		AOB:         "49 8D 4E 24 B8 FF E0 F5 05 41 29 46 24 E8 ?? ?? ?? ?? 41 8B 7E 24",
		Offset:      9,
		EnableBytes: []byte{0x90, 0x90, 0x90, 0x90},
	},
	"GBFR_PATCH_056_4": {
		AOB:    "49 8B 8E 58 51 00 00 B8 2C 02 00 00 48 03 01 8B 00 85 C0 74 0B 49 8D 4E 24 29 01 E8",
		Offset: 25,
	},
	"GBFR_PATCH_060_1": {
		AOB:    "4C 8B 25 ?? ?? ?? ?? C5 FA 10 05 ?? ?? ?? ?? C5 FA 59 05 ?? ?? ?? ?? C4 C1 7A 10 8C 24 ?? ?? 00 00 C5 FA 10 35 ?? ?? ?? ?? C5 F8 2E F1 C5 F8 28 D0 0F 86",
		Offset: 15,
	},
}

func decodeRuntimePatchCatalog(raw []byte) (*RuntimePatchCatalog, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()

	var catalog RuntimePatchCatalog
	if err := decoder.Decode(&catalog); err != nil {
		return nil, fmt.Errorf("decode RuntimePatch catalog: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("decode RuntimePatch catalog: unexpected trailing JSON value")
		}
		return nil, fmt.Errorf("decode RuntimePatch catalog trailing data: %w", err)
	}
	if err := validateRuntimePatchCatalog(&catalog); err != nil {
		return nil, err
	}
	return &catalog, nil
}

func loadRuntimePatchCatalog() (*RuntimePatchCatalog, error) {
	runtimePatchCatalogOnce.Do(func() {
		runtimePatchCatalogData, runtimePatchCatalogErr = decodeRuntimePatchCatalog(runtimePatchCatalogJSON)
		if runtimePatchCatalogErr == nil {
			runtimePatchCatalogErr = applyRuntimePatchRuntimeOverrides(runtimePatchCatalogData, runtimePatchRuntimeOverridesJSON)
		}
	})
	if runtimePatchCatalogErr != nil {
		return nil, runtimePatchCatalogErr
	}
	return cloneRuntimePatchCatalog(runtimePatchCatalogData), nil
}

// RuntimePatchGetCatalog returns an independently mutable copy for the Wails caller.
func (a *App) RuntimePatchGetCatalog() ([]RuntimePatchFeature, error) {
	catalog, err := loadRuntimePatchCatalog()
	if err != nil {
		return nil, err
	}
	return catalog.Features, nil
}

func validateRuntimePatchCatalog(catalog *RuntimePatchCatalog) error {
	if catalog == nil {
		return fmt.Errorf("RuntimePatch catalog is nil")
	}
	if catalog.SchemaVersion != runtimePatchCatalogSchemaVersion {
		return fmt.Errorf("RuntimePatch catalog schemaVersion=%d, want %d", catalog.SchemaVersion, runtimePatchCatalogSchemaVersion)
	}
	if catalog.GameVersion != runtimePatchCatalogGameVersion {
		return fmt.Errorf("runtime patch catalog gameVersion=%q, want %q", catalog.GameVersion, runtimePatchCatalogGameVersion)
	}
	if !strings.EqualFold(catalog.GameExecutableSHA256, runtimePatchCatalogGameSHA256) {
		return fmt.Errorf("runtime patch catalog executable identity mismatch")
	}
	if len(catalog.Features) != runtimePatchCatalogFeatureCount {
		return fmt.Errorf("RuntimePatch catalog has %d features, want %d", len(catalog.Features), runtimePatchCatalogFeatureCount)
	}

	byID := make(map[string]*RuntimePatchFeature, len(catalog.Features))
	seenCatalogIDs := make(map[int]string, len(catalog.Features))
	patchRanges := make(map[[3]string][]runtimePatchCatalogPatchRange)
	for featureIndex := range catalog.Features {
		feature := &catalog.Features[featureIndex]
		label := fmt.Sprintf("feature[%d] %q", featureIndex, feature.ID)
		wantID := fmt.Sprintf("runtime-patch-%03d", feature.CatalogID)
		if feature.ID != wantID {
			return fmt.Errorf("%s: id must be %q", label, wantID)
		}
		if previous, exists := byID[feature.ID]; exists {
			return fmt.Errorf("%s: duplicate id also used by catalog entry %d", label, previous.CatalogID)
		}
		if previousID, exists := seenCatalogIDs[feature.CatalogID]; exists {
			return fmt.Errorf("%s: duplicate catalogId also used by %q", label, previousID)
		}
		byID[feature.ID] = feature
		seenCatalogIDs[feature.CatalogID] = feature.ID

		if strings.TrimSpace(feature.Name) == "" {
			return fmt.Errorf("%s: name is empty", label)
		}
		if feature.DisplayName != feature.Name {
			return fmt.Errorf("%s: displayName must match name", label)
		}
		switch feature.Mode {
		case "combat", "characters", "quest":
		default:
			return fmt.Errorf("%s: invalid mode %q", label, feature.Mode)
		}
		if feature.Category != feature.Mode {
			return fmt.Errorf("%s: category must match mode", label)
		}
		if strings.TrimSpace(feature.Group) == "" {
			return fmt.Errorf("%s: group is empty", label)
		}
		if (strings.TrimSpace(feature.EvidenceLevel) == "") != (strings.TrimSpace(feature.EvidenceNote) == "") {
			return fmt.Errorf("%s: evidenceLevel and evidenceNote must be provided together", label)
		}
		if len(feature.Sites) == 0 {
			return fmt.Errorf("%s: patch sites are empty", label)
		}
		if err := validateRuntimePatchSites(feature, featureIndex, label, patchRanges); err != nil {
			return err
		}
	}

	for featureIndex := range catalog.Features {
		feature := &catalog.Features[featureIndex]
		label := fmt.Sprintf("feature[%d] %q", featureIndex, feature.ID)
		seen := make(map[string]struct{}, len(feature.Conflicts))
		for _, targetID := range feature.Conflicts {
			if targetID == feature.ID {
				return fmt.Errorf("%s: conflict target cannot reference itself", label)
			}
			if _, duplicate := seen[targetID]; duplicate {
				return fmt.Errorf("%s: duplicate conflict target %q", label, targetID)
			}
			seen[targetID] = struct{}{}
			target, exists := byID[targetID]
			if !exists {
				return fmt.Errorf("%s: conflict target %q does not exist", label, targetID)
			}
			if !containsRuntimePatchString(target.Conflicts, feature.ID) {
				return fmt.Errorf("%s: conflict with %q is not symmetric", label, targetID)
			}
		}
	}

	return validateRuntimePatchDamageCapConflicts(byID)
}

func validateRuntimePatchSites(feature *RuntimePatchFeature, featureIndex int, featureLabel string, ranges map[[3]string][]runtimePatchCatalogPatchRange) error {
	for siteIndex := range feature.Sites {
		site := &feature.Sites[siteIndex]
		label := fmt.Sprintf("%s site[%d]", featureLabel, siteIndex)
		if strings.TrimSpace(site.Symbol) == "" {
			return fmt.Errorf("%s: symbol is empty", label)
		}
		if strings.TrimSpace(site.Module) == "" {
			return fmt.Errorf("%s: module is empty", label)
		}
		if strings.TrimSpace(site.AOB) == "" {
			return fmt.Errorf("%s: AOB is empty", label)
		}

		pattern, err := parseRuntimePatchPattern(site.AOB)
		if err != nil {
			return fmt.Errorf("%s: invalid AOB: %w", label, err)
		}
		if err := validateRuntimePatchPattern(pattern); err != nil {
			return fmt.Errorf("%s: invalid AOB: %w", label, err)
		}
		if canonicalRuntimePatchAOB(pattern) != site.AOB {
			return fmt.Errorf("%s: AOB is not canonical", label)
		}
		if !bytes.Equal(site.PatternValues, pattern.Values) {
			return fmt.Errorf("%s: patternValues do not match AOB", label)
		}
		if !bytes.Equal(site.PatternMasks, pattern.Mask) {
			return fmt.Errorf("%s: patternMasks do not match AOB", label)
		}
		if err := validateRuntimePatchPattern(runtimePatchPattern{Values: site.PatternValues, Mask: site.PatternMasks}); err != nil {
			return fmt.Errorf("%s: noncanonical pattern arrays: %w", label, err)
		}
		if site.Offset < 0 {
			return fmt.Errorf("%s: offset=%d is negative", label, site.Offset)
		}
		if len(site.EnableBytes) == 0 {
			return fmt.Errorf("%s: enableBytes are empty", label)
		}
		if len(site.ExpectedOriginalBytes) != len(site.EnableBytes) {
			return fmt.Errorf("%s: expectedOriginalBytes length=%d, want %d", label, len(site.ExpectedOriginalBytes), len(site.EnableBytes))
		}
		if bytes.Equal(site.ExpectedOriginalBytes, site.EnableBytes) {
			return fmt.Errorf("%s: expectedOriginalBytes already equal enableBytes", label)
		}
		if site.Offset > len(pattern.Values) || len(site.EnableBytes) > len(pattern.Values)-site.Offset {
			return fmt.Errorf("%s: patch range [%d,%d) exceeds AOB length %d", label, site.Offset, site.Offset+len(site.EnableBytes), len(pattern.Values))
		}
		for byteIndex, expected := range site.ExpectedOriginalBytes {
			patternIndex := site.Offset + byteIndex
			if expected&pattern.Mask[patternIndex] != pattern.Values[patternIndex] {
				return fmt.Errorf("%s: expectedOriginalBytes[%d] contradicts exact AOB bits", label, byteIndex)
			}
		}
		if site.RequiresRuntimeCapture {
			if len(site.DisableBytes) != 0 {
				return fmt.Errorf("%s: runtime-capture site must not contain disableBytes", label)
			}
		} else if len(site.DisableBytes) != len(site.EnableBytes) {
			return fmt.Errorf("%s: disableBytes length=%d, want %d", label, len(site.DisableBytes), len(site.EnableBytes))
		} else if !bytes.Equal(site.DisableBytes, site.ExpectedOriginalBytes) {
			return fmt.Errorf("%s: disableBytes do not match expectedOriginalBytes", label)
		}

		key := [3]string{site.Module, site.Symbol, site.AOB}
		current := runtimePatchCatalogPatchRange{
			start:        site.Offset,
			end:          site.Offset + len(site.EnableBytes),
			featureID:    feature.ID,
			featureIndex: featureIndex,
			siteIndex:    siteIndex,
		}
		for _, previous := range ranges[key] {
			if current.start < previous.end && previous.start < current.end {
				return fmt.Errorf(
					"%s: patch range overlaps feature[%d] %q site[%d] for the same module/symbol/AOB",
					label, previous.featureIndex, previous.featureID, previous.siteIndex,
				)
			}
		}
		ranges[key] = append(ranges[key], current)
	}
	return nil
}

func validateRuntimePatchDamageCapConflicts(byID map[string]*RuntimePatchFeature) error {
	ids := []string{"runtime-patch-015", "runtime-patch-021", "runtime-patch-029"}
	for _, id := range ids {
		feature, exists := byID[id]
		if !exists {
			return fmt.Errorf("required damage-cap feature %q is missing", id)
		}
		if feature.ConflictGroup != runtimePatchDamageCapConflictName {
			return fmt.Errorf("feature %q: conflictGroup=%q, want %q", id, feature.ConflictGroup, runtimePatchDamageCapConflictName)
		}
		for _, otherID := range ids {
			if id != otherID && !containsRuntimePatchString(feature.Conflicts, otherID) {
				return fmt.Errorf("feature %q: missing required conflict with %q", id, otherID)
			}
		}
	}
	return nil
}

func canonicalRuntimePatchAOB(pattern runtimePatchPattern) string {
	tokens := make([]string, len(pattern.Values))
	const hex = "0123456789ABCDEF"
	for index, value := range pattern.Values {
		switch pattern.Mask[index] {
		case 0xff:
			tokens[index] = string([]byte{hex[value>>4], hex[value&0x0f]})
		case 0xf0:
			tokens[index] = string([]byte{hex[value>>4], '?'})
		case 0x0f:
			tokens[index] = string([]byte{'?', hex[value&0x0f]})
		case 0x00:
			tokens[index] = "??"
		}
	}
	return strings.Join(tokens, " ")
}

func cloneRuntimePatchCatalog(source *RuntimePatchCatalog) *RuntimePatchCatalog {
	if source == nil {
		return nil
	}
	cloned := *source
	cloned.Features = make([]RuntimePatchFeature, len(source.Features))
	for featureIndex := range source.Features {
		cloned.Features[featureIndex] = source.Features[featureIndex]
		feature := &cloned.Features[featureIndex]
		feature.GroupPath = make([]string, len(source.Features[featureIndex].GroupPath))
		copy(feature.GroupPath, source.Features[featureIndex].GroupPath)
		feature.Conflicts = make([]string, len(source.Features[featureIndex].Conflicts))
		copy(feature.Conflicts, source.Features[featureIndex].Conflicts)
		feature.Sites = make([]RuntimePatchSite, len(source.Features[featureIndex].Sites))
		for siteIndex := range source.Features[featureIndex].Sites {
			feature.Sites[siteIndex] = source.Features[featureIndex].Sites[siteIndex]
			site := &feature.Sites[siteIndex]
			sourceSite := &source.Features[featureIndex].Sites[siteIndex]
			site.PatternValues = make([]byte, len(sourceSite.PatternValues))
			copy(site.PatternValues, sourceSite.PatternValues)
			site.PatternMasks = make([]byte, len(sourceSite.PatternMasks))
			copy(site.PatternMasks, sourceSite.PatternMasks)
			site.EnableBytes = make([]byte, len(sourceSite.EnableBytes))
			copy(site.EnableBytes, sourceSite.EnableBytes)
			site.ExpectedOriginalBytes = make([]byte, len(sourceSite.ExpectedOriginalBytes))
			copy(site.ExpectedOriginalBytes, sourceSite.ExpectedOriginalBytes)
			site.DisableBytes = make([]byte, len(sourceSite.DisableBytes))
			copy(site.DisableBytes, sourceSite.DisableBytes)
		}
	}
	return &cloned
}

func containsRuntimePatchString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
