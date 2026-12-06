package backend

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	steamAppID  = "881020"
	gameExeName = "granblue_fantasy_relink.exe"
	gameFolder  = "Granblue Fantasy Relink"
	appVersion  = "v2.0.31"
	repoOwner   = "Whitelinker574"
	repoName    = "GBFR-PE-Patch-Tool"
)

//go:embed resources/patch_core.dll
var patchCoreDLL []byte

// ── 状态结构 ──

type StatusInfo struct {
	ExePath      string `json:"exePath"`
	FileExists   bool   `json:"fileExists"`
	FileSize     int64  `json:"fileSize"`
	BackupExists bool   `json:"backupExists"`
	BackupSize   int64  `json:"backupSize"`
}

type UpdateAsset struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type UpdateInfo struct {
	CurrentVersion string        `json:"currentVersion"`
	LatestVersion  string        `json:"latestVersion"`
	HasUpdate      bool          `json:"hasUpdate"`
	Body           string        `json:"body"`
	Assets         []UpdateAsset `json:"assets"`
}

type AppConfig struct {
	LastSavePath                 string `json:"lastSavePath"`
	NaturalDropGameExePath       string `json:"naturalDropGameExePath,omitempty"`
	WindowWidth                  int    `json:"windowWidth"`
	WindowHeight                 int    `json:"windowHeight"`
	RuntimeLoadoutDetectorActive bool   `json:"runtimeLoadoutDetectorActive,omitempty"`
}

const (
	defaultAppWidth  = 1280
	defaultAppHeight = 800
	minAppWidth      = 960
	minAppHeight     = 620
	// Persist real desktop sizes instead of forcing every restored/maximised
	// window back into the old 1320×820 review canvas. The upper bound only
	// rejects corrupted configuration values and still covers dual-4K setups.
	maxAppWidth  = 7680
	maxAppHeight = 4320
	// Restored sizes are logical pixels. Leave a small work-area margin so a
	// size captured while maximised cannot be scaled beyond the monitor on the
	// next launch when Windows DPI scaling is 125% or 150%.
	maxRestoredScreenWidthPercent  = 95
	maxRestoredScreenHeightPercent = 90
)

// ── App ──

type App struct {
	ctx           context.Context
	exePath       string
	hProcess      windows.Handle
	moduleBase    uintptr
	managerPtr    uintptr
	charaListBase uintptr
	charaPID      uint32
	charaCreated  uint64
	// Runtime acquire generations and owner tokens are protected by procMu. The
	// request generation is global across features, so an older async Acquire
	// cannot finish late and replace a newer page's owner or runtime resource.
	latestRuntimeAcquireRequestID uint64
	runtimeOwnerSequence          uint64
	charaOwnerToken               string
	sigilMemoryOwnerToken         string
	wrightstoneMemoryOwnerToken   string
	weaponMemoryOwnerToken        string
	overLimitOwnerToken           string
	// liveMemoryIndeterminateProcess poisons runtime item writes after a remote
	// save thread times out. Creation time is part of the identity because
	// Windows may reuse a PID after the old game process exits.
	liveMemoryIndeterminateProcess processInstanceID
	countdownAddr                  uintptr
	faceAccessoryAddr              uintptr
	overLimitHookAddr              uintptr
	overLimitCaveAddr              uintptr
	unlockAllTrophyAddr            uintptr
	terminusDropAddr               uintptr
	terminusDropOrig               []byte
	collectibleTaskBase            uintptr
	sigilMemoryHookAddr            uintptr
	sigilMemoryCaveAddr            uintptr
	sigilMemoryOriginal            []byte
	wrightstoneMemoryHookAddr      uintptr
	wrightstoneMemoryCaveAddr      uintptr
	wrightstoneMemoryOriginal      []byte
	weaponMemoryHookAddr           uintptr
	weaponMemoryCaveAddr           uintptr
	weaponMemoryOriginal           []byte
	itemSaveFunctionAddr           uintptr
	currencyHookAddr               uintptr
	currencyCaveAddr               uintptr
	currencyOriginal               []byte
	// monsterEnhanceOwned contains only patches installed and fully verified by
	// this App instance. Exact entry bytes, rel32 cave and an in-cave marker are
	// retained until restoration succeeds, so detach can fail closed and retry.
	monsterEnhanceOwned map[string]monsterEnhanceOwnedPatch
	// monsterEnhanceResolved pins each unique AOB result for the connected
	// process. A live hook replaces the signature bytes, so status/restore must
	// keep using the preflight address until detach clears the process state.
	monsterEnhanceResolved map[string]uintptr
	// runtimePatchPatchLeases owns only independently verified direct patches. The
	// process identity and exact bytes make every record a retryable recovery
	// lease; runtimePatchPatchOrder preserves reverse installation order on detach.
	runtimePatchPatchLeases       map[string]runtimePatchPatchLease
	runtimePatchPatchOrder        []string
	confluxTimerLease             *confluxTimerLease
	runtimeSpatialGravityLease    *runtimePatchPatchLease
	runtimeSpatialJumpLease       *runtimePatchPatchLease
	runtimeSpatialFlightHookLease *runtimeSpatialFlightHookLease
	taskRewardMultiplierLease     *taskRewardMultiplierLease
	runtimePatchVerifiedProcess   processInstanceID
	runtimePatchVerifiedDigest    string
	// The selected-item monitor uses two independent read-only address-capture
	// hooks. Keep exact recovery evidence until both entry restoration and
	// tool-owned cave-pointer clearing are proven.
	runtimePatchSelectedMaterialHook runtimePatchSelectedCaptureLease
	runtimePatchSelectedKeyItemHook  runtimePatchSelectedCaptureLease
	// retiredRuntimeCaves were reachable from a published entry whose original
	// bytes are now proven restored. They intentionally remain mapped until the
	// game exits because entry restoration cannot quiesce an in-flight thread.
	// The metadata is dropped only when this process connection is detached.
	retiredRuntimeCaves            []retiredRuntimeCave
	materialConsumeAddr            uintptr
	materialConsumeLease           *materialConsumeHookLease
	combatTuningCooldownAddrs      []uintptr
	combatTuningChargeAddr         uintptr
	combatTuningActionSpeedAddr    uintptr
	combatTuningCooldownLease      *combatTuningLease
	combatTuningChargeLease        *combatTuningLease
	combatTuningActionSpeedLease   *combatTuningLease
	freeConsumptionSiteAddrs       []uintptr
	freeConsumptionLease           *freeConsumptionLease
	taskScoreMultiplierAddr        uintptr
	taskScoreMultiplierLease       *taskRuleLease
	taskSideQuestAutoCompleteAddrs []uintptr
	taskSideQuestAutoCompleteLease *taskRuleLease
	summonDurationAddr             uintptr
	summonDurationLease            *summonDurationLease
	infiniteChallengeAddr          uintptr
	infiniteChallengeOwnerToken    string
	// runtimePatchMu serializes the two features sharing the versioned inventory
	// material entry (2.0.2 RVA 0x356621; 2.0.3 RVA 0x34F8F1). Their
	// read/validate/write sequence must be atomic or concurrent Wails calls can
	// both observe the original bytes and then overwrite each other.
	runtimePatchMu sync.Mutex
	// procMu serializes the game-process handle lifecycle (open/close/swap) so
	// two Wails-dispatched goroutines cannot double-close the handle, leak a
	// handle via a check-then-act race in ensureGameProcess, or observe a torn
	// hProcess/moduleBase/{PID, Created} transition. Held only by lifecycle
	// transitions (CharaAttach/CharaDetach/ensureGameProcess); the unexported
	// charaDetachLocked variant runs the detach body without re-locking.
	procMu sync.Mutex
	// formulaSamplerMu protects a separate strict read-only process handle and
	// its A/B/A/B evidence state. It never shares the editor lifecycle above.
	formulaSamplerMu         sync.Mutex
	formulaSamplerSession    *formulaSamplerSession
	formulaSamplerGeneration uint64
	// The loadout detector owns a separate query/read-only process handle. It is
	// deliberately independent from every editor and patch ownership token.
	runtimeLoadoutDetectorMu sync.Mutex
	runtimeLoadoutDetector   *runtimeLoadoutDetectorSession
	// The battle archive and loadout importer share one read-only SQLite
	// connection. Holding the mutex across a query also prevents a database
	// switch or disconnect from closing the handle underneath an active read.
	logsArchiveMu                sync.Mutex
	logsArchivePath              string
	logsArchiveDB                *sql.DB
	logsArchiveColumns           map[string]bool
	saveDiffMu                   sync.Mutex
	saveDiffSession              *saveDiffSession
	naturalDropMu                sync.Mutex
	emergencyStopMu              sync.Mutex
	emergencyWatcherMu           sync.Mutex
	emergencyWatcher             context.CancelFunc
	emergencyWatcherWG           sync.WaitGroup
	runtimeSpatialHotkeyMu       sync.Mutex
	runtimeSpatialHotkey         runtimeSpatialHotkeyConfig
	runtimeSpatialFlightMu       sync.Mutex
	qolSessionWatcherMu          sync.Mutex
	qolSessionWatcher            *runtimeQOLSessionWatcher
	runtimeCompanionOwnerMu      sync.Mutex
	runtimeCompanionOwnerIDValue string
	runtimeCompanionLeaseMu      sync.Mutex
	runtimeCompanionLeases       map[string]runtimeCompanionLease
	runtimeCompanionSupervisorMu sync.Mutex
	runtimeCompanionSupervisor   context.CancelFunc
	runtimeCompanionSupervisorWG sync.WaitGroup
	naturalDropRecoveryStatusMu  sync.Mutex
	naturalDropRecoveryStatus    NaturalDropStartupRecoveryStatus
	configMu                     sync.Mutex
	config                       AppConfig
	configLoaded                 bool
	configPathOverride           string
}

var (
	liveMemoryWriteMu             sync.Mutex
	errLiveMemoryRollbackUnproven = errors.New("实时内存事务回滚未能完成并回读验证")
	errRuntimeAcquireRequestStale = errors.New("运行时连接请求已过期")
	errRuntimeOwnerLeaseStale     = errors.New("运行时页面所有权已过期")
	closeMessageDialog            = runtime.MessageDialog
)

func NewApp() *App { return &App{} }

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	config, err := a.configSnapshot()
	if err != nil {
		return
	}
	if err := recoverNaturalDropTransactionsAtStartup(config.NaturalDropGameExePath); err != nil {
		a.setNaturalDropStartupRecoveryError(err)
		runtime.LogErrorf(ctx, "启动时恢复未完成的天然掉落部署失败：%v", err)
	} else {
		a.clearNaturalDropStartupRecoveryError()
	}
	a.startRuntimeEmergencyWatcher()
	a.startPersistentRuntimeCompanionSupervisor()
	if config.RuntimeLoadoutDetectorActive {
		_, _ = a.startRuntimeLoadoutDetector(false)
	}
	width, height := config.windowSize()
	if screenWidth, screenHeight := currentLogicalScreenSize(ctx); screenWidth > 0 && screenHeight > 0 {
		width, height = config.windowSizeForScreen(screenWidth, screenHeight)
	}
	if width > 0 && height > 0 {
		runtime.WindowSetSize(ctx, width, height)
	}
	runtime.WindowCenter(ctx)
}

func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.stopRuntimeEmergencyWatcher()
	a.stopPersistentRuntimeCompanionSupervisor()
	a.stopRuntimeQOLSessionWatcher()
	_ = a.closeFormulaSampler()
	a.CloseLogsBattleArchive()
	a.runtimeLoadoutDetectorMu.Lock()
	detectorWasRunning := a.runtimeLoadoutDetector != nil
	a.runtimeLoadoutDetectorMu.Unlock()
	_ = a.closeRuntimeLoadoutDetector(false)
	restoreErr := errors.Join(a.closeRuntimeCompanions(), a.CharaDetach())
	if handleDetachBeforeClose(ctx, restoreErr) {
		a.startRuntimeEmergencyWatcher()
		a.startPersistentRuntimeCompanionSupervisor()
		a.startRuntimeQOLSessionWatcherForCurrent()
		if detectorWasRunning {
			_, _ = a.startRuntimeLoadoutDetector(false)
		}
		return true
	}
	a.saveWindowSize(ctx)
	return false
}

func (a *App) shutdown(ctx context.Context) {
	a.stopRuntimeEmergencyWatcher()
	a.stopPersistentRuntimeCompanionSupervisor()
	a.stopRuntimeQOLSessionWatcher()
	a.saveWindowSize(ctx)
	_ = a.closeFormulaSampler()
	a.CloseLogsBattleArchive()
	_ = a.closeRuntimeLoadoutDetector(false)
	if err := errors.Join(a.closeRuntimeCompanions(), a.CharaDetach()); err != nil {
		logPath := appendDiagnosticError("shutdown hook restoration", err)
		runtime.LogErrorf(ctx, "关闭时恢复运行时 Hook 失败；诊断日志：%s；错误：%v", logPath, err)
	}
}

func handleDetachBeforeClose(ctx context.Context, detachErr error) bool {
	if detachErr == nil {
		return false
	}
	logPath := appendDiagnosticError("before-close hook restoration", detachErr)
	_, _ = closeMessageDialog(ctx, runtime.MessageDialogOptions{
		Type:  runtime.ErrorDialog,
		Title: "无法安全关闭碧蓝幻想：Relink 空域工坊",
		Message: fmt.Sprintf(
			"工具未能恢复游戏进程中的运行时 Hook，因此已阻止关闭，以免游戏继续跳转到工具管理的内存。\n\n请保持工具开启，退出游戏后再关闭工具，或再次尝试关闭。\n\n错误：%v\n\n诊断日志：%s",
			detachErr, logPath,
		),
		Buttons:       []string{"确定"},
		DefaultButton: "确定",
	})
	return true
}

func (a *App) saveWindowSize(ctx context.Context) {
	width, height := runtime.WindowGetSize(ctx)
	if width <= 0 || height <= 0 {
		return
	}
	_ = a.updateConfig(func(config *AppConfig) {
		config.WindowWidth = width
		config.WindowHeight = height
	})
}

func (c AppConfig) windowSize() (int, int) {
	if c.WindowWidth < 400 || c.WindowHeight < 300 {
		return 0, 0
	}
	return max(minAppWidth, min(c.WindowWidth, maxAppWidth)), max(minAppHeight, min(c.WindowHeight, maxAppHeight))
}

func (c AppConfig) windowSizeForScreen(screenWidth, screenHeight int) (int, int) {
	width, height := c.windowSize()
	if width == 0 || height == 0 || screenWidth <= 0 || screenHeight <= 0 {
		return width, height
	}
	maxWidth := max(minAppWidth, screenWidth*maxRestoredScreenWidthPercent/100)
	maxHeight := max(minAppHeight, screenHeight*maxRestoredScreenHeightPercent/100)
	return min(width, maxWidth), min(height, maxHeight)
}

func currentLogicalScreenSize(ctx context.Context) (int, int) {
	screens, err := runtime.ScreenGetAll(ctx)
	if err != nil && len(screens) == 0 {
		return 0, 0
	}
	for _, screen := range screens {
		if screen.IsCurrent {
			return screen.Size.Width, screen.Size.Height
		}
	}
	for _, screen := range screens {
		if screen.IsPrimary {
			return screen.Size.Width, screen.Size.Height
		}
	}
	if len(screens) > 0 {
		return screens[0].Size.Width, screens[0].Size.Height
	}
	return 0, 0
}

func (a *App) configFilePath() (string, error) {
	if a.configPathOverride != "" {
		return a.configPathOverride, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "gbfr-player-info-edit", "config.json"), nil
}

func (a *App) loadConfigLocked() error {
	if a.configLoaded {
		return nil
	}
	a.configLoaded = true
	path, err := a.configFilePath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			a.config = AppConfig{}
			return nil
		}
		return err
	}
	if len(data) == 0 {
		a.config = AppConfig{}
		return nil
	}
	if err := json.Unmarshal(data, &a.config); err != nil {
		a.config = AppConfig{}
		return nil
	}
	return nil
}

func (a *App) saveConfigLocked() error {
	path, err := a.configFilePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(a.config, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	replaced := false
	defer func() {
		_ = tmp.Close()
		if !replaced {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := replaceFileAtomic(tmpPath, path); err != nil {
		return err
	}
	replaced = true
	return nil
}

func (a *App) configSnapshot() (AppConfig, error) {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	if err := a.loadConfigLocked(); err != nil {
		return AppConfig{}, err
	}
	return a.config, nil
}

func (a *App) updateConfig(update func(*AppConfig)) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	if err := a.loadConfigLocked(); err != nil {
		return err
	}
	previous := a.config
	update(&a.config)
	if err := a.saveConfigLocked(); err != nil {
		a.config = previous
		return err
	}
	return nil
}

func (a *App) GetLastSavePath() (string, error) {
	config, err := a.configSnapshot()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(config.LastSavePath), nil
}

func (a *App) SetLastSavePath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	return a.updateConfig(func(config *AppConfig) { config.LastSavePath = path })
}

func (a *App) GetAppVersion() string {
	return appVersion
}

func (a *App) CheckUpdate() (UpdateInfo, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/latest", repoOwner, repoName)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return UpdateInfo{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", repoName+"/"+appVersion)

	resp, err := client.Do(req)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("检查更新失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return UpdateInfo{}, fmt.Errorf("检查更新失败: GitHub 返回 %s", resp.Status)
	}

	var release struct {
		TagName string `json:"tag_name"`
		Body    string `json:"body"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		return UpdateInfo{}, fmt.Errorf("解析更新信息失败: %w", err)
	}

	info := UpdateInfo{
		CurrentVersion: appVersion,
		LatestVersion:  release.TagName,
		HasUpdate:      compareVersionTags(release.TagName, appVersion) > 0,
		Body:           release.Body,
	}
	for _, asset := range release.Assets {
		info.Assets = append(info.Assets, UpdateAsset{Name: asset.Name, URL: asset.URL})
	}
	return info, nil
}

func (a *App) OpenReleasePage() error {
	url := fmt.Sprintf("https://github.com/%s/%s/releases", repoOwner, repoName)
	runtime.BrowserOpenURL(a.ctx, url)
	return nil
}

func compareVersionTags(a, b string) int {
	ap := parseVersionTag(a)
	bp := parseVersionTag(b)
	for i := 0; i < len(ap); i++ {
		if ap[i] > bp[i] {
			return 1
		}
		if ap[i] < bp[i] {
			return -1
		}
	}
	return 0
}

func parseVersionTag(tag string) [3]int {
	var parts [3]int
	cleaned := strings.TrimPrefix(strings.TrimSpace(tag), "v")
	fields := strings.Split(cleaned, ".")
	for i := 0; i < len(parts) && i < len(fields); i++ {
		text := fields[i]
		if idx := strings.IndexAny(text, "-+"); idx >= 0 {
			text = text[:idx]
		}
		if n, err := strconv.Atoi(text); err == nil {
			parts[i] = n
		}
	}
	return parts
}

// AutoDetect 自动扫描 Steam 安装路径
func (a *App) AutoDetect() string {
	for _, dir := range findSteamLibraryFolders() {
		candidate := filepath.Join(dir, "steamapps", "common", gameFolder, gameExeName)
		if _, err := os.Stat(candidate); err == nil {
			a.exePath = candidate
			return candidate
		}
	}
	return ""
}

// SetExePath 手动设置 exe 路径
func (a *App) SetExePath(path string) (StatusInfo, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return StatusInfo{}, fmt.Errorf("文件不存在: %s", path)
	}
	a.exePath = path
	return a.GetStatus(""), nil
}

// GetStatus 获取游戏文件及备份状态
func (a *App) GetStatus(exePath string) StatusInfo {
	if exePath != "" {
		a.exePath = exePath
	}
	info := StatusInfo{ExePath: a.exePath}
	if a.exePath == "" {
		return info
	}

	bakPath := a.exePath + ".bak"
	if fi, err := os.Stat(a.exePath); err == nil {
		info.FileExists = true
		info.FileSize = fi.Size()
	}
	if fi, err := os.Stat(bakPath); err == nil {
		info.BackupExists = true
		info.BackupSize = fi.Size()
	}
	return info
}

// BackupFile 创建备份
func (a *App) BackupFile(force bool) error {
	if a.exePath == "" {
		return fmt.Errorf("未选择文件")
	}
	bakPath := a.exePath + ".bak"
	if _, err := os.Stat(a.exePath); os.IsNotExist(err) {
		return fmt.Errorf("目标文件不存在")
	}
	if !force {
		if _, err := os.Stat(bakPath); err == nil {
			return fmt.Errorf("备份已存在，使用强制覆盖选项")
		}
	}
	data, err := os.ReadFile(a.exePath)
	if err != nil {
		return fmt.Errorf("读取文件失败: %w", err)
	}
	if err := writeFileAtomicVerified(bakPath, data); err != nil {
		return fmt.Errorf("原子写入备份失败: %w", err)
	}
	return nil
}

// RestoreFile 从备份恢复
func (a *App) RestoreFile() error {
	if a.exePath == "" {
		return fmt.Errorf("未选择文件")
	}
	bakPath := a.exePath + ".bak"
	if _, err := os.Stat(bakPath); os.IsNotExist(err) {
		return fmt.Errorf("备份文件不存在")
	}
	data, err := os.ReadFile(bakPath)
	if err != nil {
		return fmt.Errorf("读取备份失败: %w", err)
	}
	if err := writeFileAtomicVerified(a.exePath, data); err != nil {
		return fmt.Errorf("原子恢复目标文件失败: %w", err)
	}
	return nil
}

// ── PE / 工具函数 ──

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func bytesToHex(b []byte) string {
	parts := make([]string, len(b))
	for i, v := range b {
		parts[i] = fmt.Sprintf("%02X", v)
	}
	return strings.Join(parts, " ")
}

// ── Steam 路径扫描 ──

func findSteamLibraryFolders() []string {
	var dirs []string
	steamPath := ""
	for _, keyPath := range []string{`SOFTWARE\Valve\Steam`, `SOFTWARE\WOW6432Node\Valve\Steam`} {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, keyPath, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		val, _, err := k.GetStringValue("InstallPath")
		k.Close()
		if err == nil && val != "" {
			steamPath = val
			dirs = append(dirs, val)
			break
		}
	}
	if steamPath == "" {
		k, err := registry.OpenKey(registry.CURRENT_USER, `SOFTWARE\Valve\Steam`, registry.QUERY_VALUE)
		if err == nil {
			val, _, err := k.GetStringValue("SteamPath")
			k.Close()
			if err == nil && val != "" {
				steamPath = filepath.FromSlash(val)
				dirs = append(dirs, steamPath)
			}
		}
	}
	if steamPath != "" {
		vdfPath := filepath.Join(steamPath, "steamapps", "libraryfolders.vdf")
		if data, err := os.ReadFile(vdfPath); err == nil {
			dirs = append(dirs, parseLibraryPaths(string(data))...)
		}
	}
	for _, fb := range []string{
		`C:\Program Files (x86)\Steam`, `C:\Program Files\Steam`,
		`D:\Steam`, `D:\SteamLibrary`, `E:\Steam`, `E:\SteamLibrary`,
	} {
		found := false
		for _, d := range dirs {
			if strings.EqualFold(d, fb) {
				found = true
				break
			}
		}
		if !found {
			dirs = append(dirs, fb)
		}
	}
	return dirs
}

func parseLibraryPaths(content string) []string {
	var paths []string
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, `"path"`) {
			parts := strings.SplitN(line, `"path"`, 2)
			if len(parts) < 2 {
				continue
			}
			val := strings.TrimSpace(parts[1])
			val = strings.Trim(val, `"`)
			val = strings.ReplaceAll(val, `\\`, `\`)
			if val != "" {
				paths = append(paths, val)
			}
		}
	}
	return paths
}

// ── 角色使用次数 (运行时内存读写) ──

const (
	charaProcessName = "granblue_fantasy_relink.exe"
	charaStride      = 0x5B70
	charaCountOffset = 0x68
	charaStateOffset = 0x6C
	maxCharacters    = 40
)

var charaNames = [maxCharacters]string{
	"古兰", "姬塔", "卡塔莉娜", "拉卡姆", "伊欧", "欧根",
	"", "萝赛塔", "冈达葛萨", "菲莉", "兰斯洛特", "巴恩", "珀西瓦尔",
	"", "齐格飞", "夏洛特", "索恩", "尤达拉哈", "娜露梅",
	"", "泽塔", "伊德", "巴萨拉卡",
	"", "卡莉奥丝特罗",
	"", "", "圣德芬", "希耶提",
	"", "", "", "", "", "", "", "", "", "", "",
}

type CharaProcessInfo struct {
	PID        uint32 `json:"pid"`
	ModuleBase uint64 `json:"moduleBase"`
	Manager    uint64 `json:"manager"`
	Connected  bool   `json:"connected"`
	OwnerToken string `json:"ownerToken,omitempty"`
}

type CharaInfo struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
	Count int32  `json:"count"`
}

type CurrencyInfo struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	RVA     uint64 `json:"rva"`
	Offset  uint64 `json:"offset"`
	Address uint64 `json:"address"`
	Value   int32  `json:"value"`
}

type PotionInfo struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	RVA     uint64   `json:"rva"`
	Offsets []uint64 `json:"offsets"`
	Address uint64   `json:"address"`
	Value   int32    `json:"value"`
}

type currencyDef struct {
	ID     string
	Name   string
	Offset uintptr
	AOB    bool
}

// 2.0.4: cmp ecx,0xCC633BF8; jne; mov rax,[rip+disp]; mov ecx,[rax+0x24].
// CP uses a separate object and must never be aliased to the RP field in the
// ordinary captured resource structure.
var cpStorePattern = []byte{
	0x81, 0xF9, 0xF8, 0x3B, 0x63, 0xCC, 0x75, 0x21,
	0x48, 0x8B, 0x05, 0, 0, 0, 0,
	0x8B, 0x48, 0x24,
}

var cpStoreMask = []bool{
	true, true, true, true, true, true, true, true,
	true, true, true, false, false, false, false,
	true, true, true,
}

var cpStorePattern211 = []byte{
	0x81, 0xF9, 0xF8, 0x3B, 0x63, 0xCC, 0x75, 0x27,
	0x48, 0x8B, 0x0D, 0, 0, 0, 0,
	0x8B, 0x51, 0x04, 0x8B, 0x41, 0x24,
}

var cpStoreMask211 = []bool{
	true, true, true, true, true, true, true, true,
	true, true, true, false, false, false, false,
	true, true, true, true, true, true,
}

var currencyDefs = []currencyDef{
	{ID: "rupies", Name: "金币", Offset: 0x30},
	{ID: "transmarvel", Name: "高级炼成点数", Offset: 0x34},
	{ID: "msp", Name: "MSP", Offset: 0x98},
	{ID: "rp", Name: "共鸣点数（RP）", Offset: 0x9C},
	{ID: "cp_extreme_void", Name: "CP（极沌空域）", Offset: 0x24, AOB: true},
}

func lookupCurrencyDef(id string) (currencyDef, bool) {
	id = strings.TrimSpace(id)
	if id == "cp" {
		id = "cp_extreme_void"
	}
	for _, def := range currencyDefs {
		if def.ID == id {
			return def, true
		}
	}
	return currencyDef{}, false
}

type potionDef struct {
	ID      string
	Name    string
	RVA     uintptr
	Offsets []uintptr
}

func potionDefsForRuntimeVersion(version string) ([]potionDef, error) {
	switch strings.TrimSpace(version) {
	case "2.0.2", "2.0.3":
		return []potionDef{
			{ID: "revive", Name: "复活药水", RVA: 0x071B69B8, Offsets: []uintptr{0x28, 0x8, 0x8, 0x18, 0x38}},
			{ID: "group_chat", Name: "群疗药水", RVA: 0x071B69B8, Offsets: []uintptr{0x28, 0x8, 0x8, 0x18, 0x18}},
		}, nil
	case "2.0.4":
		return []potionDef{
			{ID: "revive", Name: "复活药水", RVA: 0x07369E08, Offsets: []uintptr{0x9B0, 0x38, 0xD84}},
			{ID: "group_chat", Name: "群疗药水", RVA: 0x07369E08, Offsets: []uintptr{0x9B0, 0x38, 0xD64}},
		}, nil
	case "2.0.5", "2.0.6", "2.1.1":
		return nil, fmt.Errorf("游戏 %s 不再使用未经验证的副本药水直写链；需要持续使用药水时请开启“免费制作、交易与升级”", strings.TrimSpace(version))
	default:
		return nil, fmt.Errorf("当前游戏版本 %q 没有经过药水指针链验证", version)
	}
}

func (a *App) currentPotionDefsLocked() ([]potionDef, error) {
	layout, err := detectRuntimeGameLayout(remoteRuntimePatchPartyMemory{app: a}, a.moduleBase)
	if err != nil {
		return nil, fmt.Errorf("无法识别当前游戏版本，已拒绝猜测药水地址: %w", err)
	}
	return potionDefsForRuntimeVersion(layout.Version)
}

const maximumPlausiblePotionSnapshot = int32(999)

func validatePotionSnapshot(name string, value int32) error {
	if value < 0 || value > maximumPlausiblePotionSnapshot {
		return fmt.Errorf("%s数据未就绪，请进入副本后刷新", name)
	}
	return nil
}

// CharaAttach finds the game process, opens a handle, reads module base and manager pointer.
func (a *App) CharaAttach() (CharaProcessInfo, error) {
	a.disableRuntimeSpatialHotkeysOwned("", true)
	if err := a.restoreRuntimeSpatialFlightHookOwned("", true); err != nil {
		return CharaProcessInfo{}, fmt.Errorf("悬空飞行同帧 Hook 恢复失败: %w", err)
	}
	a.procMu.Lock()
	defer a.procMu.Unlock()
	if len(a.runtimePatchPatchLeases) != 0 || len(a.runtimePatchPatchOrder) != 0 {
		return CharaProcessInfo{}, fmt.Errorf("实时补丁仍由当前页面持有，请先安全释放")
	}
	if a.hasRuntimePatchSelectedCaptureLeaseLocked() {
		return CharaProcessInfo{}, fmt.Errorf("选中物品捕获仍由当前页面持有，请先安全释放")
	}
	if len(a.monsterEnhanceOwned) != 0 {
		return CharaProcessInfo{}, fmt.Errorf("怪物增强 Hook 仍由当前页面持有，请先关闭或断开该页面")
	}
	if a.confluxTimerLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("极沌空域快速等待仍由当前页面持有，请先安全释放")
	}
	if a.runtimeSpatialGravityLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("重力抑制仍由当前页面持有，请先恢复重力并安全释放")
	}
	if a.runtimeSpatialJumpLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("连续跳跃仍由当前页面持有，请先关闭并安全释放")
	}
	if a.runtimeSpatialFlightHookLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("悬空飞行同帧 Hook 仍由当前页面持有，请先关闭并安全释放")
	}
	if a.taskRewardMultiplierLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("任务奖励倍率仍由当前页面持有，请先恢复为 1× 并安全释放")
	}
	if a.freeConsumptionLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("免费制作、交易和升级仍由当前页面持有，请先关闭并安全释放")
	}
	if a.taskScoreMultiplierLease != nil || a.taskSideQuestAutoCompleteLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("任务规则增强仍由当前页面持有，请先关闭并安全释放")
	}
	if a.summonDurationLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("召唤持续时间仍由当前页面持有，请先关闭并安全释放")
	}
	info, err := a.charaAttachLocked()
	if err == nil {
		// Compatibility callers deliberately take an unowned connection. This
		// invalidates any earlier owned cleanup without requiring a token.
		a.charaOwnerToken = ""
	}
	return info, err
}

// CharaAcquire attaches to the game and rotates the frontend owner lease.
func (a *App) CharaAcquire(requestID uint64) (CharaProcessInfo, error) {
	a.runtimeSpatialHotkeyMu.Lock()
	hotkeysActive := a.runtimeSpatialHotkey.Enabled
	a.runtimeSpatialHotkeyMu.Unlock()
	if hotkeysActive {
		return CharaProcessInfo{}, fmt.Errorf("游戏内方向键仍由当前运行时连接持有，请先停用方向键再重新连接")
	}
	a.procMu.Lock()
	defer a.procMu.Unlock()
	if err := a.acceptRuntimeAcquireRequestLocked(requestID); err != nil {
		return CharaProcessInfo{}, err
	}
	if len(a.runtimePatchPatchLeases) != 0 || len(a.runtimePatchPatchOrder) != 0 {
		return CharaProcessInfo{}, fmt.Errorf("实时补丁由另一运行时页面持有，请先安全释放")
	}
	if a.hasRuntimePatchSelectedCaptureLeaseLocked() {
		return CharaProcessInfo{}, fmt.Errorf("选中物品捕获由另一运行时页面持有，请先安全释放")
	}
	if len(a.monsterEnhanceOwned) != 0 {
		return CharaProcessInfo{}, fmt.Errorf("怪物增强 Hook 仍由另一个页面持有，请等待该页面完成安全释放后重试")
	}
	if a.confluxTimerLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("极沌空域快速等待由另一个运行时页面持有，请先安全释放")
	}
	if a.runtimeSpatialGravityLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("重力抑制由另一个运行时页面持有，请先恢复重力并安全释放")
	}
	if a.runtimeSpatialJumpLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("连续跳跃由另一个运行时页面持有，请先关闭并安全释放")
	}
	if a.runtimeSpatialFlightHookLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("悬空飞行同帧 Hook 由另一个运行时页面持有，请先关闭并安全释放")
	}
	if a.taskRewardMultiplierLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("任务奖励倍率由另一个运行时页面持有，请先恢复为 1× 并安全释放")
	}
	if a.freeConsumptionLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("免费制作、交易和升级由另一个运行时页面持有，请先关闭并安全释放")
	}
	if a.taskScoreMultiplierLease != nil || a.taskSideQuestAutoCompleteLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("任务规则增强由另一个运行时页面持有，请先关闭并安全释放")
	}
	if a.summonDurationLease != nil {
		return CharaProcessInfo{}, fmt.Errorf("召唤持续时间由另一个运行时页面持有，请先关闭并安全释放")
	}
	info, err := a.charaAttachLocked()
	if err != nil {
		return CharaProcessInfo{}, err
	}
	return a.grantCharaOwner(info), nil
}

func (a *App) charaAttachLocked() (CharaProcessInfo, error) {
	pid, err := findProcessByName(charaProcessName)
	if err != nil {
		return CharaProcessInfo{}, fmt.Errorf("未找到游戏进程，请先启动游戏")
	}
	if canReuseGameProcess(a.charaPID, pid, a.hProcess != 0, a.moduleBase != 0, processHandleAlive(a.hProcess)) {
		return CharaProcessInfo{
			PID:        pid,
			ModuleBase: uint64(a.moduleBase),
			Connected:  true,
		}, nil
	}
	// A repeated connection to the same live PID is intentionally idempotent.
	// Only a dead/replaced process tears down hooks and address-derived state.
	if a.hProcess != 0 || a.moduleBase != 0 || a.charaPID != 0 {
		if err := a.charaDetachLocked(); err != nil {
			return CharaProcessInfo{}, fmt.Errorf("cannot safely replace the current game-process connection: %w", err)
		}
	}

	verified, err := openVerifiedLegacyRuntimeProcess(pid)
	if err != nil {
		return CharaProcessInfo{}, err
	}

	a.publishVerifiedGameProcess(verified)

	return CharaProcessInfo{
		PID:        pid,
		ModuleBase: uint64(verified.moduleBase),
		Connected:  true,
	}, nil
}

// charaManager locates current 40-entry runtime character-use list.
// Game 1.7.5 stores records 0x5B70 bytes apart; use count is at +0x68.
func (a *App) charaManager() (uintptr, error) {
	if a.hProcess == 0 {
		return 0, fmt.Errorf("未连接游戏进程")
	}
	if a.charaListBase != 0 {
		if a.isCharaListAddress(a.charaListBase) {
			return a.charaListBase, nil
		}
		a.charaListBase = 0
	}

	const (
		memCommit  = 0x1000
		memPrivate = 0x20000
	)
	const chunkSize = uintptr(0x100000)
	const listSize = uintptr((maxCharacters-1)*charaStride + charaStateOffset + 4)
	for addr := uintptr(0); ; {
		var mbi memoryBasicInformation
		ret, _, _ := procVirtualQueryEx.Call(uintptr(a.hProcess), addr, uintptr(unsafe.Pointer(&mbi)), unsafe.Sizeof(mbi))
		if ret == 0 {
			break
		}
		next := mbi.BaseAddress + mbi.RegionSize
		if mbi.State == memCommit && mbi.Type == memPrivate && mbi.RegionSize >= listSize {
			for off := uintptr(0); off+listSize <= mbi.RegionSize; off += chunkSize {
				size := chunkSize
				if off+size > mbi.RegionSize {
					size = mbi.RegionSize - off
				}
				if size < listSize {
					break
				}
				buf := make([]byte, size)
				chunkBase := mbi.BaseAddress + off
				if err := readProcessMemory(a.hProcess, chunkBase, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
					continue
				}
				for countIndex := int(charaCountOffset); countIndex+int(listSize)-int(charaCountOffset) <= len(buf); countIndex += 8 {
					if binary.LittleEndian.Uint32(buf[countIndex:]) == 0 || !isCharaListData(buf, countIndex) {
						continue
					}
					base := chunkBase + uintptr(countIndex) - charaCountOffset
					a.charaListBase = base
					a.managerPtr = base
					return base, nil
				}
			}
		}
		if next <= addr {
			break
		}
		addr = next
	}
	return 0, fmt.Errorf("未定位角色场次列表，请先进入游戏存档")
}

type CollectibleTaskStatus struct {
	Found     bool   `json:"found"`
	Address   uint64 `json:"address"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
}

const (
	collectibleTaskEntries = 45
	collectibleTaskStride  = uintptr(0xC)
	collectibleTaskFlag    = uintptr(0x8)
)

func (a *App) CollectibleTaskComplete() (CollectibleTaskStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return CollectibleTaskStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return CollectibleTaskStatus{}, err
	}
	return a.collectibleTaskCompleteLocked()
}

func (a *App) CollectibleTaskCompleteOwned(token string) (CollectibleTaskStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return CollectibleTaskStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return CollectibleTaskStatus{}, err
	}
	return a.collectibleTaskCompleteLocked()
}

func (a *App) collectibleTaskCompleteLocked() (CollectibleTaskStatus, error) {
	base, err := a.collectibleTaskAddress()
	if err != nil {
		return CollectibleTaskStatus{}, err
	}

	original := make([]byte, collectibleTaskEntries*int(collectibleTaskStride))
	if err := readProcessMemory(a.hProcess, base, unsafe.Pointer(&original[0]), uintptr(len(original))); err != nil {
		return CollectibleTaskStatus{}, fmt.Errorf("读取收集任务列表失败: %w", err)
	}
	desired := append([]byte(nil), original...)
	for i := 0; i < collectibleTaskEntries; i++ {
		desired[i*int(collectibleTaskStride)+int(collectibleTaskFlag)] = 1
	}
	if err := snapshotBeforeLiveSaveChange("小钳蟹收集任务写入前自动备份"); err != nil {
		return CollectibleTaskStatus{}, fmt.Errorf("自动备份失败，已取消写入: %w", err)
	}
	confirmedBase, err := a.collectibleTaskAddress()
	if err != nil {
		return CollectibleTaskStatus{}, fmt.Errorf("自动备份后复核收集任务列表失败: %w", err)
	}
	confirmed := make([]byte, len(original))
	if err := readProcessMemory(a.hProcess, confirmedBase, unsafe.Pointer(&confirmed[0]), uintptr(len(confirmed))); err != nil {
		return CollectibleTaskStatus{}, fmt.Errorf("自动备份后复核收集任务内容失败: %w", err)
	}
	if confirmedBase != base || !bytesEqual(confirmed, original) {
		return CollectibleTaskStatus{}, fmt.Errorf("自动备份期间收集任务列表已变化，请刷新后重试")
	}
	if err := a.writeBytesTransactionalLocked(base, original, desired, "小钳蟹收集任务"); err != nil {
		return CollectibleTaskStatus{}, err
	}
	return CollectibleTaskStatus{Found: true, Address: uint64(base), Completed: collectibleTaskEntries, Total: collectibleTaskEntries}, nil
}

func (a *App) writeBytesTransactionalLocked(addr uintptr, original, desired []byte, label string) error {
	if len(original) == 0 || len(original) != len(desired) {
		return fmt.Errorf("%s写入参数无效", label)
	}
	write := func(data []byte) error {
		return writeProcessMemory(a.hProcess, addr, unsafe.Pointer(&data[0]), uintptr(len(data)))
	}
	read := func() ([]byte, error) {
		data := make([]byte, len(original))
		err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&data[0]), uintptr(len(data)))
		return data, err
	}
	rollback := func(cause error) error {
		rollbackErr := write(original)
		rolledBack, verifyErr := read()
		if rollbackErr == nil && verifyErr == nil && bytesEqual(rolledBack, original) {
			return fmt.Errorf("%s写入未获确认，已恢复原记录: %w", label, cause)
		}
		a.poisonCurrentLiveMemoryWrites()
		if verifyErr == nil && !bytesEqual(rolledBack, original) {
			verifyErr = fmt.Errorf("回滚后的完整记录不一致")
		}
		return errors.Join(
			fmt.Errorf("%s写入状态无法确认，已隔离当前游戏进程的后续写入: %w", label, cause),
			rollbackErr,
			verifyErr,
		)
	}
	if err := write(desired); err != nil {
		return rollback(fmt.Errorf("写入失败: %w", err))
	}
	actual, err := read()
	if err != nil {
		return rollback(fmt.Errorf("写后回读失败: %w", err))
	}
	if !bytesEqual(actual, desired) {
		return rollback(fmt.Errorf("写后完整记录不一致"))
	}
	return nil
}

func (a *App) collectibleTaskAddress() (uintptr, error) {
	if a.collectibleTaskBase != 0 && a.isCollectibleTaskAddress(a.collectibleTaskBase) {
		return a.collectibleTaskBase, nil
	}
	a.collectibleTaskBase = 0

	const (
		memCommit  = 0x1000
		memPrivate = 0x20000
		chunkSize  = uintptr(0x100000)
	)
	var matches []uintptr
	for addr := uintptr(0); ; {
		var mbi memoryBasicInformation
		ret, _, _ := procVirtualQueryEx.Call(uintptr(a.hProcess), addr, uintptr(unsafe.Pointer(&mbi)), unsafe.Sizeof(mbi))
		if ret == 0 {
			break
		}
		next := mbi.BaseAddress + mbi.RegionSize
		if mbi.State == memCommit && mbi.Type == memPrivate && mbi.RegionSize >= 16 {
			for off := uintptr(0); off < mbi.RegionSize; off += chunkSize {
				size := chunkSize
				if off+size > mbi.RegionSize {
					size = mbi.RegionSize - off
				}
				if size < 16 {
					continue
				}
				buf := make([]byte, size)
				chunkBase := mbi.BaseAddress + off
				if err := readProcessMemory(a.hProcess, chunkBase, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
					continue
				}
				for i := 0; i+16 <= len(buf); i += 8 {
					base := uintptr(binary.LittleEndian.Uint64(buf[i:]))
					end := uintptr(binary.LittleEndian.Uint64(buf[i+8:]))
					if end-base != collectibleTaskEntries*collectibleTaskStride || !a.isCollectibleTaskAddress(base) {
						continue
					}
					matches = append(matches, base)
					if len(matches) > 1 {
						return 0, fmt.Errorf("收集任务列表命中多个位置，请重进存档后重试")
					}
				}
			}
		}
		if next <= addr {
			break
		}
		addr = next
	}
	if len(matches) == 0 {
		return 0, fmt.Errorf("未定位收集任务列表，请先进入包含该任务的存档")
	}
	a.collectibleTaskBase = matches[0]
	return matches[0], nil
}

func (a *App) isCollectibleTaskAddress(base uintptr) bool {
	if base == 0 {
		return false
	}
	data := make([]byte, collectibleTaskEntries*int(collectibleTaskStride))
	if err := readProcessMemory(a.hProcess, base, unsafe.Pointer(&data[0]), uintptr(len(data))); err != nil {
		return false
	}
	for i := 0; i < collectibleTaskEntries; i++ {
		entry := i * int(collectibleTaskStride)
		if binary.LittleEndian.Uint32(data[entry:]) == 0 || data[entry+int(collectibleTaskFlag)] > 1 {
			return false
		}
	}
	return true
}

func (a *App) isCharaListAddress(base uintptr) bool {
	var data [maxCharacters * 8]byte
	for i := 0; i < maxCharacters; i++ {
		addr := base + uintptr(i)*charaStride + charaCountOffset
		if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&data[i*8]), 8); err != nil {
			return false
		}
	}
	return isCharaListData(data[:], 0)
}

func isCharaListData(data []byte, countIndex int) bool {
	active := 0
	positive := 0
	for i := 0; i < maxCharacters; i++ {
		offset := countIndex + i*charaStride
		count := int32(binary.LittleEndian.Uint32(data[offset:]))
		state := int32(binary.LittleEndian.Uint32(data[offset+charaStateOffset-charaCountOffset:]))
		if count < 0 || count > 10_000_000 || (state != 0 && state != -1) {
			return false
		}
		if state == 0 {
			active++
			if count > 0 {
				positive++
			}
		}
	}
	return active >= 20 && positive >= 3
}

// CharaDetach restores owned runtime hooks before closing the process handle.
func (a *App) CharaDetach() error {
	a.disableRuntimeSpatialHotkeysOwned("", true)
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	a.procMu.Lock()
	defer a.procMu.Unlock()
	err := a.charaDetachLocked()
	if err == nil {
		a.charaOwnerToken = ""
	}
	return err
}

// CharaRelease detaches only when token still owns the logical connection.
// A stale cleanup is an idempotent no-op and cannot close a newer page's lease.
func (a *App) CharaRelease(token string) error {
	a.disableRuntimeSpatialHotkeysOwned(token, false)
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	a.procMu.Lock()
	defer a.procMu.Unlock()
	if !runtimeOwnerTokenMatches(a.charaOwnerToken, token) {
		return nil
	}
	processLive := a.hProcess != 0 && processHandleAlive(a.hProcess)
	if processLive {
		a.runtimePatchMu.Lock()
		tuningErr := a.restoreCombatTuningOwnedLocked(token, false)
		materialErr := a.restoreMaterialConsumeOwnedLocked(token, false)
		freeConsumptionErr := a.restoreFreeConsumptionOwnedLocked(token, false)
		taskRulesErr := a.restoreTaskRulesOwnedLocked(token, false)
		summonDurationErr := a.restoreSummonDurationOwnedLocked(token, false)
		selectedErr := a.releaseRuntimePatchSelectedCaptureHooksLocked(token, false)
		ctErr := a.restoreAllRuntimePatchPatchesLocked(token)
		confluxErr := a.restoreConfluxTimerOwnedLocked(token, false)
		gravityErr := a.restoreRuntimeSpatialGravityOwnedLocked(token, false)
		jumpErr := a.restoreRuntimeSpatialJumpOwnedLocked(token, false)
		flightErr := a.restoreRuntimeSpatialFlightHookOwnedLocked(token, false)
		rewardErr := a.restoreTaskRewardMultiplierOwnedLocked(token, false)
		challengeErr := a.restoreInfiniteChallengeOwnedLocked(token, false)
		a.runtimePatchMu.Unlock()
		if combined := errors.Join(tuningErr, materialErr, freeConsumptionErr, taskRulesErr, summonDurationErr, selectedErr, ctErr, confluxErr, gravityErr, jumpErr, flightErr, rewardErr, challengeErr); combined != nil {
			return fmt.Errorf("runtime restoration failed; connection remains owned: %w", combined)
		}
		if err := a.restoreMonsterEnhanceOwned(token, "all", false); err != nil {
			return fmt.Errorf("monster-enhance hook restoration failed; connection remains owned: %w", err)
		}
	} else {
		a.dropCombatTuningOwnerLocked(token, false)
		a.dropMaterialConsumeOwnerLocked(token, false)
		a.dropFreeConsumptionOwnerLocked(token, false)
		a.dropTaskRuleOwnersLocked(token, false)
		a.dropSummonDurationOwnerLocked(token, false)
		a.dropRuntimePatchSelectedCaptureHooksLocked(token, false)
		a.dropRuntimePatchPatchesForOwnerLocked(token)
		a.dropConfluxTimerOwnerLocked(token)
		a.dropRuntimeSpatialGravityOwnerLocked(token)
		a.dropRuntimeSpatialJumpOwnerLocked(token)
		a.dropRuntimeSpatialFlightHookOwnerLocked(token)
		a.dropTaskRewardMultiplierOwnerLocked(token)
		if runtimeOwnerTokenMatches(a.infiniteChallengeOwnerToken, token) {
			a.infiniteChallengeOwnerToken = ""
			a.infiniteChallengeAddr = 0
		}
		// Once the game process is gone there is no executable jump left to
		// restore. Consume only this page's monster recovery records; unrelated
		// runtime owners keep their existing detach semantics below.
		for id, record := range a.monsterEnhanceOwned {
			if record.OwnerToken == token {
				delete(a.monsterEnhanceOwned, id)
			}
		}
		if len(a.monsterEnhanceOwned) == 0 {
			a.monsterEnhanceOwned = nil
		}
	}
	// Currency capture is installed by the misc-tools page under this exact
	// Chara owner. Restore it before consuming the token; on any proof failure
	// retain both token and process handle so the lease manager can retry.
	if processLive &&
		(a.currencyHookAddr != 0 || a.currencyCaveAddr != 0 || len(a.currencyOriginal) != 0) {
		if err := a.releaseCurrencyHook(); err != nil {
			return fmt.Errorf("currency hook restoration failed; connection remains owned: %w", err)
		}
	}
	// A character page owns only the shared process connection. Once another
	// runtime page has installed a hook (or retained recovery state for one), a
	// delayed character cleanup must not use that broader connection lease to
	// tear the newer hook down. Consume this token so it cannot be replayed after
	// the hook is later released.
	if a.hasActiveRuntimeHookLeaseLocked() {
		a.charaOwnerToken = ""
		return nil
	}
	err := a.charaDetachLocked()
	if err == nil {
		a.charaOwnerToken = ""
	}
	return err
}

// charaDetachLocked runs the detach body assuming the caller already holds
// procMu (ensureGameProcess/CharaAttach call it during a handle swap).
func (a *App) charaDetachLocked() error {
	// Restore hooks while the target process is still available. Leaving the
	// jump installed makes a later tool instance mistake it for an unsupported
	// game build and can also leave the game executing tool-owned code.
	if a.hProcess != 0 && processHandleAlive(a.hProcess) {
		var releaseErr error
		a.runtimePatchMu.Lock()
		if err := a.restoreCombatTuningOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("combat tuning: %w", err))
		}
		if err := a.restoreMaterialConsumeOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("material consumption: %w", err))
		}
		if err := a.restoreFreeConsumptionOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("free consumption: %w", err))
		}
		if err := a.restoreTaskRulesOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("task rules: %w", err))
		}
		if err := a.restoreSummonDurationOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("summon duration: %w", err))
		}
		if err := a.restoreInfiniteChallengeOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("continuous challenge: %w", err))
		}
		if err := a.releaseRuntimePatchSelectedCaptureHooksLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("selected-item capture: %w", err))
		}
		if err := a.restoreAllRuntimePatchPatchesLocked(""); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("live patches: %w", err))
		}
		if err := a.restoreConfluxTimerOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("Conflux timer: %w", err))
		}
		if err := a.restoreRuntimeSpatialGravityOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("spatial gravity: %w", err))
		}
		if err := a.restoreRuntimeSpatialJumpOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("continuous jump: %w", err))
		}
		if err := a.restoreRuntimeSpatialFlightHookOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("spatial flight same-frame hook: %w", err))
		}
		if err := a.restoreTaskRewardMultiplierOwnedLocked("", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("task reward multiplier: %w", err))
		}
		a.runtimePatchMu.Unlock()
		if err := a.releaseOverLimitHook(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("OverLimit hook: %w", err))
		}
		if err := a.releaseSigilMemoryHook(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("sigil-memory hook: %w", err))
		}
		if err := a.releaseWrightstoneMemoryHook(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("wrightstone-memory hook: %w", err))
		}
		if err := a.releaseWeaponMemoryHook(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("weapon-memory hook: %w", err))
		}
		if err := a.releaseCurrencyHook(); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("currency hook: %w", err))
		}
		if err := a.restoreMonsterEnhanceOwned("", "all", true); err != nil {
			releaseErr = errors.Join(releaseErr, fmt.Errorf("monster-enhance hook: %w", err))
		}
		if releaseErr != nil {
			// Keep the live handle and every unresolved address so a later detach
			// can retry. Closing now would discard our only recovery lease while
			// the game may still jump into tool-owned memory.
			return fmt.Errorf("runtime hook restoration failed; process remains attached: %w", releaseErr)
		}
	}
	if a.hProcess != 0 {
		windows.CloseHandle(a.hProcess)
		a.hProcess = 0
	}
	a.moduleBase = 0
	a.managerPtr = 0
	a.charaListBase = 0
	a.charaPID = 0
	a.charaCreated = 0
	a.confluxTimerLease = nil
	a.runtimePatchVerifiedProcess = processInstanceID{}
	a.runtimePatchVerifiedDigest = ""
	a.countdownAddr = 0
	a.faceAccessoryAddr = 0
	a.overLimitHookAddr = 0
	a.overLimitCaveAddr = 0
	a.unlockAllTrophyAddr = 0
	a.terminusDropAddr = 0
	a.terminusDropOrig = nil
	a.collectibleTaskBase = 0
	a.sigilMemoryHookAddr = 0
	a.sigilMemoryCaveAddr = 0
	a.sigilMemoryOriginal = nil
	a.wrightstoneMemoryHookAddr = 0
	a.wrightstoneMemoryCaveAddr = 0
	a.wrightstoneMemoryOriginal = nil
	a.weaponMemoryHookAddr = 0
	a.weaponMemoryCaveAddr = 0
	a.weaponMemoryOriginal = nil
	a.itemSaveFunctionAddr = 0
	a.currencyHookAddr = 0
	a.currencyCaveAddr = 0
	a.currencyOriginal = nil
	a.monsterEnhanceOwned = nil
	a.monsterEnhanceResolved = nil
	a.runtimePatchPatchLeases = nil
	a.runtimePatchPatchOrder = nil
	a.runtimeSpatialGravityLease = nil
	a.runtimeSpatialJumpLease = nil
	a.runtimeSpatialFlightHookLease = nil
	a.taskRewardMultiplierLease = nil
	a.runtimePatchSelectedMaterialHook = runtimePatchSelectedCaptureLease{}
	a.runtimePatchSelectedKeyItemHook = runtimePatchSelectedCaptureLease{}
	a.retiredRuntimeCaves = nil
	a.materialConsumeAddr = 0
	a.materialConsumeLease = nil
	a.combatTuningCooldownAddrs = nil
	a.combatTuningChargeAddr = 0
	a.combatTuningActionSpeedAddr = 0
	a.combatTuningCooldownLease = nil
	a.combatTuningChargeLease = nil
	a.combatTuningActionSpeedLease = nil
	a.freeConsumptionSiteAddrs = nil
	a.freeConsumptionLease = nil
	a.taskScoreMultiplierAddr = 0
	a.taskScoreMultiplierLease = nil
	a.taskSideQuestAutoCompleteAddrs = nil
	a.taskSideQuestAutoCompleteLease = nil
	a.summonDurationAddr = 0
	a.summonDurationLease = nil
	a.infiniteChallengeAddr = 0
	a.infiniteChallengeOwnerToken = ""
	a.charaOwnerToken = ""
	a.sigilMemoryOwnerToken = ""
	a.wrightstoneMemoryOwnerToken = ""
	a.weaponMemoryOwnerToken = ""
	a.overLimitOwnerToken = ""
	return nil
}

// CharaGetAll reads all character counts, returns valid characters (skipping empty slots).
func (a *App) CharaGetAll() ([]CharaInfo, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return nil, err
	}
	defer a.procMu.Unlock()

	if a.hProcess == 0 {
		return nil, fmt.Errorf("未连接游戏进程")
	}

	manager, err := a.charaManager()
	if err != nil {
		return nil, err
	}

	var result []CharaInfo
	for i := 0; i < maxCharacters; i++ {
		countAddr := manager + uintptr(i)*charaStride + charaCountOffset
		var val, state int32
		err := readProcessMemory(a.hProcess, countAddr, unsafe.Pointer(&val), unsafe.Sizeof(val))
		if err != nil {
			continue
		}
		if err := readProcessMemory(a.hProcess, countAddr+(charaStateOffset-charaCountOffset), unsafe.Pointer(&state), unsafe.Sizeof(state)); err != nil || state != 0 {
			continue
		}
		if charaNames[i] == "" && val == 0 {
			continue // skip empty slots
		}
		if val == -1 {
			continue // skip uninitialized slots
		}
		name := charaNames[i]
		if name == "" {
			name = fmt.Sprintf("槽位 %d", i)
		}
		result = append(result, CharaInfo{Index: i, Name: name, Count: val})
	}
	return result, nil
}

// CharaSetOne sets a single character's count by slot index.
func (a *App) CharaSetOne(index int, value int) error {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return err
	}
	defer a.procMu.Unlock()

	if a.hProcess == 0 {
		return fmt.Errorf("未连接游戏进程")
	}
	if index < 0 || index >= maxCharacters {
		return fmt.Errorf("无效的角色索引: %d", index)
	}

	manager, err := a.charaManager()
	if err != nil {
		return err
	}

	countAddr := manager + uintptr(index)*charaStride + charaCountOffset
	var state int32
	if err := readProcessMemory(a.hProcess, countAddr+(charaStateOffset-charaCountOffset), unsafe.Pointer(&state), unsafe.Sizeof(state)); err != nil || state != 0 {
		return fmt.Errorf("角色槽位未初始化: %d", index)
	}
	if err := snapshotBeforeLiveSaveChange(fmt.Sprintf("角色次数槽位%d写入前自动备份", index+1)); err != nil {
		return fmt.Errorf("自动备份失败，已取消写入: %w", err)
	}
	val := int32(value)
	return writeProcessMemory(a.hProcess, countAddr, unsafe.Pointer(&val), unsafe.Sizeof(val))
}

// CharaSetAll sets all valid character counts to the given value, returns number modified.
func (a *App) CharaSetAll(value int) (int, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return 0, err
	}
	defer a.procMu.Unlock()

	if a.hProcess == 0 {
		return 0, fmt.Errorf("未连接游戏进程")
	}

	manager, err := a.charaManager()
	if err != nil {
		return 0, err
	}
	if err := snapshotBeforeLiveSaveChange("全部角色次数写入前自动备份"); err != nil {
		return 0, fmt.Errorf("自动备份失败，已取消写入: %w", err)
	}

	modified := 0
	newVal := int32(value)
	for i := 0; i < maxCharacters; i++ {
		countAddr := manager + uintptr(i)*charaStride + charaCountOffset
		var cur, state int32
		err := readProcessMemory(a.hProcess, countAddr, unsafe.Pointer(&cur), unsafe.Sizeof(cur))
		if err != nil {
			continue
		}
		if err := readProcessMemory(a.hProcess, countAddr+(charaStateOffset-charaCountOffset), unsafe.Pointer(&state), unsafe.Sizeof(state)); err != nil || state != 0 {
			continue
		}
		if charaNames[i] == "" {
			continue // skip unused and uninitialized slots
		}
		err = writeProcessMemory(a.hProcess, countAddr, unsafe.Pointer(&newVal), unsafe.Sizeof(newVal))
		if err == nil {
			modified++
		}
	}
	return modified, nil
}

func (a *App) currencyAddress(def currencyDef) (uintptr, error) {
	if a.hProcess == 0 || a.moduleBase == 0 {
		return 0, fmt.Errorf("未连接游戏进程")
	}
	if def.AOB {
		return a.cpAddress()
	}
	base, err := a.currencyRoot()
	if err != nil {
		return 0, err
	}
	return base + def.Offset, nil
}

func (a *App) cpAddress() (uintptr, error) {
	pattern, mask := cpStorePattern, cpStoreMask
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game211ExecutableSHA256) {
		pattern, mask = cpStorePattern211, cpStoreMask211
	}
	sigAddr, err := a.scanPatternUnique(pattern, mask, "极沌空域 CP 存储引用")
	if err != nil && !strings.EqualFold(a.runtimePatchVerifiedDigest, game211ExecutableSHA256) {
		if altAddr, altErr := a.scanPatternUnique(cpStorePattern211, cpStoreMask211, "极沌空域 CP 存储引用"); altErr == nil {
			sigAddr, err = altAddr, nil
		}
	}
	if err != nil {
		return 0, err
	}
	var displacement int32
	if err := readProcessMemory(a.hProcess, sigAddr+11, unsafe.Pointer(&displacement), unsafe.Sizeof(displacement)); err != nil {
		return 0, fmt.Errorf("读取极沌空域 CP 存储引用失败: %w", err)
	}
	store64 := int64(sigAddr) + 15 + int64(displacement)
	if store64 <= 0 {
		return 0, fmt.Errorf("极沌空域 CP 存储引用地址无效")
	}
	store := uintptr(store64)
	var object uintptr
	if err := readProcessMemory(a.hProcess, store, unsafe.Pointer(&object), unsafe.Sizeof(object)); err != nil {
		return 0, fmt.Errorf("读取极沌空域 CP 指针失败: %w", err)
	}
	if object == 0 {
		return 0, fmt.Errorf("极沌空域 CP 尚未初始化，请进入对应模式后刷新")
	}
	if object > ^uintptr(0)-0x24 {
		return 0, fmt.Errorf("极沌空域 CP 地址溢出")
	}
	return object + 0x24, nil
}

// Only a value read after address validation can be treated as a missing
// individual field. Address/capture failures must keep their fail-closed path.
var errCurrencyValueUnavailable = errors.New("currency value unavailable")
var errCurrencyRootNotReady = errors.New("实时资源尚未加载；请打开游戏内主菜单后刷新")

func validateCurrencyBalance(name string, value int32) error {
	if value < 0 {
		return fmt.Errorf("%s读到异常负值，请刷新后再试: %w", name, errCurrencyValueUnavailable)
	}
	return nil
}

func (a *App) readCurrency(def currencyDef) (CurrencyInfo, error) {
	addr, err := a.currencyAddress(def)
	if err != nil {
		return CurrencyInfo{}, err
	}
	var value int32
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&value), unsafe.Sizeof(value)); err != nil {
		return CurrencyInfo{}, fmt.Errorf("读取%s失败: %w", def.Name, errors.Join(err, errCurrencyValueUnavailable))
	}
	rva := uint64(0)
	if a.currencyHookAddr >= a.moduleBase {
		rva = uint64(a.currencyHookAddr - a.moduleBase)
	}
	return CurrencyInfo{ID: def.ID, Name: def.Name, RVA: rva, Offset: uint64(def.Offset), Address: uint64(addr), Value: value}, nil
}

// CurrencyGetAll returns the currency values that were successfully read.
// Unavailable resources are omitted; if none can be read, it returns an error.
func (a *App) CurrencyGetAll() ([]CurrencyInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return nil, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return nil, err
	}
	return a.currencyGetAllLocked()
}

// CurrencyGetAllOwned pins the current character-page lease before installing
// or reading the currency capture hook. A stale page cannot reopen the process
// or leave a hook behind after a newer runtime page has taken ownership.
// It uses the same partial-read contract as CurrencyGetAll.
func (a *App) CurrencyGetAllOwned(token string) ([]CurrencyInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return nil, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return nil, err
	}
	return a.currencyGetAllLocked()
}

func (a *App) currencyGetAllLocked() ([]CurrencyInfo, error) {
	return readAvailableCurrencies(a.readCurrency)
}

func readAvailableCurrencies(read func(currencyDef) (CurrencyInfo, error)) ([]CurrencyInfo, error) {
	result := make([]CurrencyInfo, 0, len(currencyDefs))
	var failures []error
	ordinaryPending := false
	for _, def := range currencyDefs {
		if ordinaryPending && !def.AOB {
			continue
		}
		info, err := read(def)
		if err == nil {
			err = validateCurrencyBalance(def.Name, info.Value)
		}
		if err != nil {
			if !def.AOB && errors.Is(err, errCurrencyRootNotReady) {
				// All ordinary values share one root. A null root before
				// any successful ordinary read says nothing about CP. If it
				// disappears mid-read, do not return a mixed snapshot.
				if len(result) != 0 {
					return nil, err
				}
				ordinaryPending = true
			} else if !def.AOB && !errors.Is(err, errCurrencyValueUnavailable) {
				return nil, err
			}
			failures = append(failures, err)
			continue
		}
		result = append(result, info)
	}
	if len(result) == 0 {
		return nil, errors.Join(failures...)
	}
	return result, nil
}

// CurrencySetOne writes one supported currency value by id.
func (a *App) CurrencySetOne(id string, value int) (CurrencyInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return CurrencyInfo{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return CurrencyInfo{}, err
	}
	return a.currencySetOneLocked(id, value)
}

// CurrencySetOneOwned performs the complete backup/revalidate/write/readback
// transaction under the current character-page ownership lease.
func (a *App) CurrencySetOneOwned(token, id string, value int) (CurrencyInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return CurrencyInfo{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return CurrencyInfo{}, err
	}
	return a.currencySetOneLocked(id, value)
}

func (a *App) currencySetOneLocked(id string, value int) (CurrencyInfo, error) {
	if value < 0 || value > math.MaxInt32 {
		return CurrencyInfo{}, fmt.Errorf("请输入 0 到 %d 之间的整数", math.MaxInt32)
	}
	requestedID := id
	def, ok := lookupCurrencyDef(id)
	if !ok {
		return CurrencyInfo{}, fmt.Errorf("未知货币: %s", strings.TrimSpace(requestedID))
	}
	addr, err := a.currencyAddress(def)
	if err != nil {
		return CurrencyInfo{}, err
	}
	var originalValue int32
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&originalValue), unsafe.Sizeof(originalValue)); err != nil {
		return CurrencyInfo{}, fmt.Errorf("读取%s写入前原值失败: %w", def.Name, err)
	}
	if err := validateCurrencyBalance(def.Name, originalValue); err != nil {
		return CurrencyInfo{}, err
	}
	if err := snapshotBeforeLiveSaveChange(def.Name + "写入前自动备份"); err != nil {
		return CurrencyInfo{}, fmt.Errorf("自动备份失败，已取消写入: %w", err)
	}
	confirmedAddr, err := a.currencyAddress(def)
	if err != nil {
		return CurrencyInfo{}, fmt.Errorf("自动备份后复核%s地址失败: %w", def.Name, err)
	}
	if confirmedAddr != addr {
		return CurrencyInfo{}, fmt.Errorf("自动备份期间%s资源结构已重建，请刷新后重试", def.Name)
	}
	var confirmedValue int32
	if err := readProcessMemory(a.hProcess, confirmedAddr, unsafe.Pointer(&confirmedValue), unsafe.Sizeof(confirmedValue)); err != nil {
		return CurrencyInfo{}, fmt.Errorf("自动备份后复核%s原值失败: %w", def.Name, err)
	}
	if confirmedValue != originalValue {
		return CurrencyInfo{}, fmt.Errorf("自动备份期间%s已从 %d 变化为 %d，请刷新后重试", def.Name, originalValue, confirmedValue)
	}
	newVal := int32(value)
	if err := a.writeInt32TransactionalLocked(confirmedAddr, confirmedValue, newVal, def.Name); err != nil {
		return CurrencyInfo{}, err
	}
	rva := uint64(0)
	if a.currencyHookAddr >= a.moduleBase {
		rva = uint64(a.currencyHookAddr - a.moduleBase)
	}
	return CurrencyInfo{ID: def.ID, Name: def.Name, RVA: rva, Offset: uint64(def.Offset), Address: uint64(confirmedAddr), Value: newVal}, nil
}

// writeInt32TransactionalLocked proves either the requested value or the exact
// original value. An unprovable rollback quarantines the current process from
// further live writes. The caller holds liveMemoryWriteMu and procMu.
func (a *App) writeInt32TransactionalLocked(addr uintptr, original, next int32, label string) error {
	writeValue := func(value int32) error {
		return writeProcessMemory(a.hProcess, addr, unsafe.Pointer(&value), unsafe.Sizeof(value))
	}
	readValue := func() (int32, error) {
		var value int32
		err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&value), unsafe.Sizeof(value))
		return value, err
	}
	rollback := func(cause error) error {
		rollbackErr := writeValue(original)
		rolledBack, verifyErr := readValue()
		if rollbackErr == nil && verifyErr == nil && rolledBack == original {
			return fmt.Errorf("%s写入未获确认，已恢复原值: %w", label, cause)
		}
		a.poisonCurrentLiveMemoryWrites()
		proofErr := verifyErr
		if proofErr == nil && rolledBack != original {
			proofErr = fmt.Errorf("回滚回读为 %d，期望 %d", rolledBack, original)
		}
		return errors.Join(
			fmt.Errorf("%s写入状态无法确认，已隔离当前游戏进程的后续写入: %w", label, cause),
			rollbackErr,
			proofErr,
		)
	}
	if err := writeValue(next); err != nil {
		return rollback(fmt.Errorf("写入失败: %w", err))
	}
	actual, err := readValue()
	if err != nil {
		return rollback(fmt.Errorf("写后回读失败: %w", err))
	}
	if actual != next {
		return rollback(fmt.Errorf("写后回读为 %d，期望 %d", actual, next))
	}
	return nil
}

func (a *App) potionAddress(def potionDef) (uintptr, error) {
	if a.hProcess == 0 || a.moduleBase == 0 {
		return 0, fmt.Errorf("未连接游戏进程")
	}
	if len(def.Offsets) == 0 {
		return 0, fmt.Errorf("%s指针路径为空", def.Name)
	}
	var addr uintptr
	ptrAddr := a.moduleBase + def.RVA
	if err := readProcessMemory(a.hProcess, ptrAddr, unsafe.Pointer(&addr), unsafe.Sizeof(addr)); err != nil {
		return 0, fmt.Errorf("读取%s指针失败: %w", def.Name, err)
	}
	if addr == 0 {
		return 0, fmt.Errorf("%s指针为空，请确保已进入游戏存档", def.Name)
	}
	for i, offset := range def.Offsets {
		addr += offset
		if i == len(def.Offsets)-1 {
			return addr, nil
		}
		if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&addr), unsafe.Sizeof(addr)); err != nil {
			return 0, fmt.Errorf("读取%s指针链失败: %w", def.Name, err)
		}
		if addr == 0 {
			return 0, fmt.Errorf("%s指针链为空，请确保已进入游戏存档", def.Name)
		}
	}
	return addr, nil
}

func potionOffsetsJSON(offsets []uintptr) []uint64 {
	result := make([]uint64, 0, len(offsets))
	for _, offset := range offsets {
		result = append(result, uint64(offset))
	}
	return result
}

func (a *App) readPotion(def potionDef) (PotionInfo, error) {
	addr, err := a.potionAddress(def)
	if err != nil {
		return PotionInfo{}, err
	}
	var value int32
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&value), unsafe.Sizeof(value)); err != nil {
		return PotionInfo{}, fmt.Errorf("读取%s失败: %w", def.Name, err)
	}
	if err := validatePotionSnapshot(def.Name, value); err != nil {
		return PotionInfo{}, err
	}
	return PotionInfo{ID: def.ID, Name: def.Name, RVA: uint64(def.RVA), Offsets: potionOffsetsJSON(def.Offsets), Address: uint64(addr), Value: value}, nil
}

// PotionGetAll reads all supported potion values from stable pointer chains.
func (a *App) PotionGetAll() ([]PotionInfo, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return nil, err
	}
	defer a.procMu.Unlock()
	return a.potionGetAllLocked()
}

// PotionGetAllOwned pins reads to the page that acquired the shared character
// connection, preventing a stale async refresh from reopening a released one.
func (a *App) PotionGetAllOwned(token string) ([]PotionInfo, error) {
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return nil, err
	}
	defer a.procMu.Unlock()
	return a.potionGetAllLocked()
}

func (a *App) potionGetAllLocked() ([]PotionInfo, error) {
	defs, err := a.currentPotionDefsLocked()
	if err != nil {
		return nil, err
	}
	result := make([]PotionInfo, 0, len(defs))
	for _, def := range defs {
		info, err := a.readPotion(def)
		if err != nil {
			return nil, err
		}
		result = append(result, info)
	}
	return result, nil
}

// PotionSetOne writes one supported potion value by id.
func (a *App) PotionSetOne(id string, value int) (PotionInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return PotionInfo{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return PotionInfo{}, err
	}
	return a.potionSetOneLocked(id, value)
}

// PotionSetOneOwned applies the potion transaction only for the current page.
func (a *App) PotionSetOneOwned(token, id string, value int) (PotionInfo, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return PotionInfo{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return PotionInfo{}, err
	}
	return a.potionSetOneLocked(id, value)
}

func (a *App) potionSetOneLocked(id string, value int) (PotionInfo, error) {
	id = strings.TrimSpace(id)
	if value < 0 || value > int(maximumPlausiblePotionSnapshot) {
		return PotionInfo{}, fmt.Errorf("请输入 0 到 %d 之间的整数", maximumPlausiblePotionSnapshot)
	}
	defs, err := a.currentPotionDefsLocked()
	if err != nil {
		return PotionInfo{}, err
	}
	for _, def := range defs {
		if def.ID != id {
			continue
		}
		addr, err := a.potionAddress(def)
		if err != nil {
			return PotionInfo{}, err
		}
		var originalValue int32
		if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&originalValue), unsafe.Sizeof(originalValue)); err != nil {
			return PotionInfo{}, fmt.Errorf("读取%s写入前原值失败: %w", def.Name, err)
		}
		if err := validatePotionSnapshot(def.Name, originalValue); err != nil {
			return PotionInfo{}, err
		}
		if err := snapshotBeforeLiveSaveChange(def.Name + "写入前自动备份"); err != nil {
			return PotionInfo{}, fmt.Errorf("自动备份失败，已取消写入: %w", err)
		}
		confirmedAddr, err := a.potionAddress(def)
		if err != nil {
			return PotionInfo{}, fmt.Errorf("自动备份后复核%s指针失败: %w", def.Name, err)
		}
		if confirmedAddr != addr {
			return PotionInfo{}, fmt.Errorf("自动备份期间%s指针链已变化，请刷新后重试", def.Name)
		}
		var confirmedValue int32
		if err := readProcessMemory(a.hProcess, confirmedAddr, unsafe.Pointer(&confirmedValue), unsafe.Sizeof(confirmedValue)); err != nil {
			return PotionInfo{}, fmt.Errorf("自动备份后复核%s原值失败: %w", def.Name, err)
		}
		if err := validatePotionSnapshot(def.Name, confirmedValue); err != nil {
			return PotionInfo{}, err
		}
		if confirmedValue != originalValue {
			return PotionInfo{}, fmt.Errorf("自动备份期间%s已从 %d 变化为 %d，请刷新后重试", def.Name, originalValue, confirmedValue)
		}
		newVal := int32(value)
		if err := a.writeInt32TransactionalLocked(confirmedAddr, confirmedValue, newVal, def.Name); err != nil {
			return PotionInfo{}, err
		}
		return PotionInfo{ID: def.ID, Name: def.Name, RVA: uint64(def.RVA), Offsets: potionOffsetsJSON(def.Offsets), Address: uint64(confirmedAddr), Value: newVal}, nil
	}
	return PotionInfo{}, fmt.Errorf("未知药水: %s", id)
}

// ── 角色脸部符文显示 (运行时 JE/JNE 切换) ──

var faceAccessoryPattern = []byte{
	0x49, 0x8B, 0x45, 0,
	0x4C, 0x39, 0xF0,
	0x0F, 0, 0, 0, 0, 0,
	0x4C, 0x89, 0xE9,
}

var faceAccessoryMask = []bool{
	true, true, true, false,
	true, true, true,
	true, false, false, false, false, false,
	true, true, true,
}

type FaceAccessoryStatus struct {
	Found        bool   `json:"found"`
	Address      uint64 `json:"address"`
	RVA          uint64 `json:"rva"`
	Hidden       bool   `json:"hidden"`
	JumpOpcode   string `json:"jumpOpcode"`
	CurrentBytes string `json:"currentBytes"`
}

func (a *App) FaceAccessoryScan() (FaceAccessoryStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return FaceAccessoryStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.faceAccessoryScanLocked()
}

func (a *App) faceAccessoryScanLocked() (FaceAccessoryStatus, error) {
	addr, err := a.scanPatternUnique(faceAccessoryPattern, faceAccessoryMask, "脸部符文特征")
	if err != nil {
		a.faceAccessoryAddr = 0
		return FaceAccessoryStatus{}, err
	}
	a.faceAccessoryAddr = addr
	return a.readFaceAccessoryStatus(addr)
}

func (a *App) FaceAccessoryGetStatus() (FaceAccessoryStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return FaceAccessoryStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.faceAccessoryGetStatusLocked()
}

func (a *App) faceAccessoryGetStatusLocked() (FaceAccessoryStatus, error) {
	if a.faceAccessoryAddr == 0 {
		return a.faceAccessoryScanLocked()
	}
	status, err := a.readFaceAccessoryStatus(a.faceAccessoryAddr)
	if err != nil {
		a.faceAccessoryAddr = 0
		return a.faceAccessoryScanLocked()
	}
	return status, nil
}

func (a *App) FaceAccessorySetHidden(hidden bool) (FaceAccessoryStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return FaceAccessoryStatus{}, err
	}
	defer a.procMu.Unlock()

	status, err := a.faceAccessoryGetStatusLocked()
	if err != nil {
		return FaceAccessoryStatus{}, err
	}
	if !status.Found || a.faceAccessoryAddr == 0 {
		return FaceAccessoryStatus{}, fmt.Errorf("未定位脸部符文指令")
	}
	opcode := byte(0x84)
	if hidden {
		opcode = 0x85
	}
	if err := writeCodeMemory(a.hProcess, a.faceAccessoryAddr+8, []byte{opcode}); err != nil {
		return FaceAccessoryStatus{}, fmt.Errorf("写入脸部符文显示开关失败: %w", err)
	}
	return a.readFaceAccessoryStatus(a.faceAccessoryAddr)
}

func (a *App) readFaceAccessoryStatus(addr uintptr) (FaceAccessoryStatus, error) {
	buf := make([]byte, len(faceAccessoryPattern))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return FaceAccessoryStatus{}, fmt.Errorf("读取脸部符文指令失败: %w", err)
	}
	if !matchPattern(buf, faceAccessoryPattern, faceAccessoryMask) {
		return FaceAccessoryStatus{}, fmt.Errorf("脸部符文指令字节已变化，请重新扫描")
	}
	if buf[8] != 0x84 && buf[8] != 0x85 {
		return FaceAccessoryStatus{}, fmt.Errorf("脸部符文跳转 opcode 异常: 0x%02X", buf[8])
	}
	jumpOpcode := "JE"
	if buf[8] == 0x85 {
		jumpOpcode = "JNE"
	}
	return FaceAccessoryStatus{
		Found:        true,
		Address:      uint64(addr),
		RVA:          uint64(addr - a.moduleBase),
		Hidden:       buf[8] == 0x85,
		JumpOpcode:   jumpOpcode,
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 无限挑战 (运行时 NOP 挑战次数递增) ──

type InfiniteChallengeStatus struct {
	RVA          uint64 `json:"rva"`
	Enabled      bool   `json:"enabled"`
	Owned        bool   `json:"owned"`
	CurrentBytes string `json:"currentBytes"`
}

var (
	infiniteChallengePattern = []byte{0x41, 0xFF, 0x00, 0xB2, 0x00, 0xE9}
	infiniteChallengeMask    = []bool{true, true, false, true, false, true}
	infiniteChallengeOrig    = []byte{0x41, 0xFF, 0xC0}
	infiniteChallengePatch   = []byte{0x90, 0x90, 0x90}

	infiniteChallenge211Pattern = []byte{
		0xFF, 0xC2, 0x31, 0xC9, 0x84, 0xC0, 0x0F, 0x44, 0xD1,
		0x88, 0x87, 0x00, 0x00, 0x00, 0x00,
		0x89, 0x97, 0x00, 0x00, 0x00, 0x00,
	}
	infiniteChallenge211Mask = []bool{
		true, true, true, true, true, true, true, true, true,
		true, true, false, false, false, false,
		true, true, false, false, false, false,
	}
	infiniteChallenge211Orig  = []byte{0xFF, 0xC2}
	infiniteChallenge211Patch = []byte{0x90, 0x90}
)

func infiniteChallengeSpecForDigest(digest string) (pattern []byte, mask []bool, orig []byte, patch []byte) {
	if strings.EqualFold(digest, game211ExecutableSHA256) {
		return infiniteChallenge211Pattern, infiniteChallenge211Mask, infiniteChallenge211Orig, infiniteChallenge211Patch
	}
	return infiniteChallengePattern, infiniteChallengeMask, infiniteChallengeOrig, infiniteChallengePatch
}

func (a *App) InfiniteChallengeGetStatus() (InfiniteChallengeStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	defer a.procMu.Unlock()
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	return a.readInfiniteChallengeStatus()
}

func (a *App) InfiniteChallengeGetStatusOwned(token string) (InfiniteChallengeStatus, error) {
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	defer a.procMu.Unlock()
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	return a.readInfiniteChallengeStatus()
}

func (a *App) InfiniteChallengeSetEnabled(enabled bool) (InfiniteChallengeStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	return a.infiniteChallengeSetEnabledLocked(a.charaOwnerToken, enabled)
}

func (a *App) InfiniteChallengeSetEnabledOwned(token string, enabled bool) (InfiniteChallengeStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return InfiniteChallengeStatus{}, err
	}
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	return a.infiniteChallengeSetEnabledLocked(token, enabled)
}

func (a *App) infiniteChallengeSetEnabledLocked(ownerToken string, enabled bool) (InfiniteChallengeStatus, error) {
	status, err := a.readInfiniteChallengeStatus()
	if err != nil {
		return InfiniteChallengeStatus{}, err
	}
	if status.Enabled == enabled {
		return status, nil
	}
	if !enabled && !runtimeOwnerTokenMatches(a.infiniteChallengeOwnerToken, ownerToken) {
		return InfiniteChallengeStatus{}, fmt.Errorf("连续挑战补丁不属于当前页面，拒绝恢复未知写入")
	}
	_, _, origBytes, patchBytes := infiniteChallengeSpecForDigest(a.runtimePatchVerifiedDigest)
	patch := origBytes
	if enabled {
		patch = patchBytes
	}
	addr := a.infiniteChallengeAddr
	if err := writeCodeMemory(a.hProcess, addr, patch); err != nil {
		return InfiniteChallengeStatus{}, fmt.Errorf("写入无限挑战失败: %w", err)
	}
	verified, err := a.readInfiniteChallengeStatusAt(addr)
	if err != nil {
		return InfiniteChallengeStatus{}, err
	}
	if verified.Enabled != enabled {
		return InfiniteChallengeStatus{}, fmt.Errorf("无限挑战写后回读状态不匹配")
	}
	if enabled {
		if ownerToken == "" {
			ownerToken = "compatibility-call"
		}
		a.infiniteChallengeOwnerToken = ownerToken
	} else {
		a.infiniteChallengeOwnerToken = ""
	}
	return verified, nil
}

// restoreInfiniteChallengeOwnedLocked runs while procMu and runtimePatchMu are
// held. The recovery lease is consumed only after the original instruction is
// written and read back, so detach can safely retry after a transient failure.
func (a *App) restoreInfiniteChallengeOwnedLocked(ownerToken string, force bool) error {
	if a.infiniteChallengeOwnerToken == "" || (!force && !runtimeOwnerTokenMatches(a.infiniteChallengeOwnerToken, ownerToken)) {
		return nil
	}
	status, err := a.readInfiniteChallengeStatus()
	if err != nil {
		return err
	}
	if status.Enabled {
		_, _, origBytes, _ := infiniteChallengeSpecForDigest(a.runtimePatchVerifiedDigest)
		if err := writeCodeMemory(a.hProcess, a.infiniteChallengeAddr, origBytes); err != nil {
			return err
		}
		status, err = a.readInfiniteChallengeStatusAt(a.infiniteChallengeAddr)
		if err != nil || status.Enabled {
			return errors.Join(err, fmt.Errorf("连续挑战原始指令回读失败"))
		}
	}
	a.infiniteChallengeOwnerToken = ""
	return nil
}

func (a *App) readInfiniteChallengeStatus() (InfiniteChallengeStatus, error) {
	addr, err := a.locateInfiniteChallenge()
	if err != nil {
		return InfiniteChallengeStatus{}, err
	}
	return a.readInfiniteChallengeStatusAt(addr)
}

func (a *App) locateInfiniteChallenge() (uintptr, error) {
	if a.infiniteChallengeAddr != 0 {
		if _, err := a.readInfiniteChallengeStatusAt(a.infiniteChallengeAddr); err == nil {
			return a.infiniteChallengeAddr, nil
		}
		a.infiniteChallengeAddr = 0
	}
	pattern, mask, _, patchBytes := infiniteChallengeSpecForDigest(a.runtimePatchVerifiedDigest)
	addr, err := a.scanPatternUnique(pattern, mask, "连续挑战特征")
	if err != nil {
		patchedPattern := append([]byte(nil), pattern...)
		copy(patchedPattern, patchBytes)
		addr, err = a.scanPatternUnique(patchedPattern, mask, "已启用连续挑战特征")
	}
	if err != nil {
		return 0, err
	}
	a.infiniteChallengeAddr = addr
	return addr, nil
}

func (a *App) readInfiniteChallengeStatusAt(addr uintptr) (InfiniteChallengeStatus, error) {
	pattern, mask, origBytes, patchBytes := infiniteChallengeSpecForDigest(a.runtimePatchVerifiedDigest)
	buf := make([]byte, len(pattern))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return InfiniteChallengeStatus{}, fmt.Errorf("读取无限挑战指令失败: %w", err)
	}
	knownInstruction := bytesEqual(buf[:len(origBytes)], origBytes) || bytesEqual(buf[:len(patchBytes)], patchBytes)
	for index := len(origBytes); index < len(pattern); index++ {
		if mask[index] && buf[index] != pattern[index] {
			knownInstruction = false
		}
	}
	if !knownInstruction {
		return InfiniteChallengeStatus{}, fmt.Errorf("无限挑战指令字节异常: %s", bytesToHex(buf))
	}
	return InfiniteChallengeStatus{
		RVA:          uint64(addr - a.moduleBase),
		Enabled:      bytesEqual(buf[:len(patchBytes)], patchBytes),
		Owned:        a.infiniteChallengeOwnerToken != "",
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 其他皮肤紫色符文显示 (运行时 JNE/JE 切换) ──

type OtherSkinPurpleRuneStatus struct {
	RVA          uint64 `json:"rva"`
	Enabled      bool   `json:"enabled"`
	JumpOpcode   string `json:"jumpOpcode"`
	CurrentBytes string `json:"currentBytes"`
}

const otherSkinPurpleRuneRVA = uintptr(0x9175B6)

func (a *App) OtherSkinPurpleRuneGetStatus() (OtherSkinPurpleRuneStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return OtherSkinPurpleRuneStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.readOtherSkinPurpleRuneStatus()
}

func (a *App) OtherSkinPurpleRuneSetEnabled(enabled bool) (OtherSkinPurpleRuneStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return OtherSkinPurpleRuneStatus{}, err
	}
	defer a.procMu.Unlock()
	opcode := byte(0x75)
	if enabled {
		opcode = 0x74
	}
	addr := a.moduleBase + otherSkinPurpleRuneRVA
	if err := writeCodeMemory(a.hProcess, addr, []byte{opcode, 0x16}); err != nil {
		return OtherSkinPurpleRuneStatus{}, fmt.Errorf("写入其他皮肤紫色符文显示失败: %w", err)
	}
	return a.readOtherSkinPurpleRuneStatus()
}

func (a *App) readOtherSkinPurpleRuneStatus() (OtherSkinPurpleRuneStatus, error) {
	addr := a.moduleBase + otherSkinPurpleRuneRVA
	buf := make([]byte, 2)
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return OtherSkinPurpleRuneStatus{}, fmt.Errorf("读取其他皮肤紫色符文显示失败: %w", err)
	}
	if buf[1] != 0x16 || (buf[0] != 0x74 && buf[0] != 0x75) {
		return OtherSkinPurpleRuneStatus{}, fmt.Errorf("其他皮肤紫色符文跳转字节异常: %s", bytesToHex(buf))
	}
	jumpOpcode := "JNE"
	if buf[0] == 0x74 {
		jumpOpcode = "JE"
	}
	return OtherSkinPurpleRuneStatus{
		RVA:          uint64(otherSkinPurpleRuneRVA),
		Enabled:      buf[0] == 0x74,
		JumpOpcode:   jumpOpcode,
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 游戏内全称号解锁 (运行时 SETNE/SETNO 切换) ──

type UnlockAllTrophyStatus struct {
	Found        bool   `json:"found"`
	Address      uint64 `json:"address"`
	RVA          uint64 `json:"rva"`
	Enabled      bool   `json:"enabled"`
	CurrentBytes string `json:"currentBytes"`
}

var unlockAllTrophyPattern = []byte{
	0x80, 0xBC, 0x1F, 0x89, 0x00, 0x00, 0x00, 0x00,
	0x0F, 0x00, 0xC0, 0x40, 0x30, 0xE8, 0x75, 0xE0,
}

var unlockAllTrophyMask = []bool{
	true, true, true, true, true, true, true, true,
	true, false, true, true, true, true, true, true,
}

func (a *App) UnlockAllTrophyScan() (UnlockAllTrophyStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return UnlockAllTrophyStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.unlockAllTrophyScanLocked()
}

func (a *App) unlockAllTrophyScanLocked() (UnlockAllTrophyStatus, error) {
	addr, err := a.scanPatternUnique(unlockAllTrophyPattern, unlockAllTrophyMask, "全称号解锁特征")
	if err != nil {
		a.unlockAllTrophyAddr = 0
		return UnlockAllTrophyStatus{}, err
	}
	a.unlockAllTrophyAddr = addr
	return a.readUnlockAllTrophyStatus(addr)
}

func (a *App) UnlockAllTrophyGetStatus() (UnlockAllTrophyStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return UnlockAllTrophyStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.unlockAllTrophyGetStatusLocked()
}

func (a *App) unlockAllTrophyGetStatusLocked() (UnlockAllTrophyStatus, error) {
	if a.unlockAllTrophyAddr == 0 {
		return a.unlockAllTrophyScanLocked()
	}
	status, err := a.readUnlockAllTrophyStatus(a.unlockAllTrophyAddr)
	if err != nil {
		a.unlockAllTrophyAddr = 0
		return a.unlockAllTrophyScanLocked()
	}
	return status, nil
}

func (a *App) UnlockAllTrophySetEnabled(enabled bool) (UnlockAllTrophyStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return UnlockAllTrophyStatus{}, err
	}
	defer a.procMu.Unlock()

	status, err := a.unlockAllTrophyGetStatusLocked()
	if err != nil {
		return UnlockAllTrophyStatus{}, err
	}
	if !status.Found || a.unlockAllTrophyAddr == 0 {
		return UnlockAllTrophyStatus{}, fmt.Errorf("未定位全称号解锁指令")
	}
	if enabled {
		if err := snapshotBeforeLiveSaveChange("全称号解锁前自动备份"); err != nil {
			return UnlockAllTrophyStatus{}, fmt.Errorf("自动备份失败，已取消写入: %w", err)
		}
	}
	opcode := byte(0x95)
	if enabled {
		opcode = 0x91
	}
	if err := writeCodeMemory(a.hProcess, a.unlockAllTrophyAddr+9, []byte{opcode}); err != nil {
		return UnlockAllTrophyStatus{}, fmt.Errorf("写入全称号解锁失败: %w", err)
	}
	return a.readUnlockAllTrophyStatus(a.unlockAllTrophyAddr)
}

func (a *App) readUnlockAllTrophyStatus(addr uintptr) (UnlockAllTrophyStatus, error) {
	buf := make([]byte, len(unlockAllTrophyPattern))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return UnlockAllTrophyStatus{}, fmt.Errorf("读取全称号解锁指令失败: %w", err)
	}
	if !matchPattern(buf, unlockAllTrophyPattern, unlockAllTrophyMask) {
		return UnlockAllTrophyStatus{}, fmt.Errorf("全称号解锁指令字节已变化，请重新扫描")
	}
	if buf[9] != 0x91 && buf[9] != 0x95 {
		return UnlockAllTrophyStatus{}, fmt.Errorf("全称号解锁 opcode 异常: 0x%02X", buf[9])
	}
	return UnlockAllTrophyStatus{
		Found:        true,
		Address:      uint64(addr),
		RVA:          uint64(addr - a.moduleBase),
		Enabled:      buf[9] == 0x91,
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 巴武掉落 100% (运行时 NOP 原巴巴武 lot 80% 排除检查) ──

type TerminusDropStatus struct {
	Found        bool   `json:"found"`
	Address      uint64 `json:"address"`
	RVA          uint64 `json:"rva"`
	Enabled      bool   `json:"enabled"`
	CurrentBytes string `json:"currentBytes"`
}

// GFR Public v0.4.5: 77?? 458B???? 4181?????????? 74?? 4488.
// Jump displacement changes with each game build, so retain bytes read at runtime.
var terminusDropPattern = []byte{
	0x77, 0,
	0x45, 0x8B, 0, 0,
	0x41, 0x81, 0, 0, 0, 0, 0,
	0x74, 0,
	0x44, 0x88,
}

var terminusDropMask = []bool{
	true, false,
	true, true, false, false,
	true, true, false, false, false, false, false,
	true, false,
	true, true,
}

var terminusDropPatch = []byte{0x90, 0x90}

func (a *App) TerminusDropScan() (TerminusDropStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.terminusDropScanLocked()
}

func (a *App) TerminusDropScanOwned(token string) (TerminusDropStatus, error) {
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.terminusDropScanLocked()
}

func (a *App) terminusDropScanLocked() (TerminusDropStatus, error) {
	addr, err := a.scanPatternUnique(terminusDropPattern, terminusDropMask, "巴武掉落特征")
	if err != nil {
		a.terminusDropAddr = 0
		return TerminusDropStatus{}, err
	}
	a.terminusDropAddr = addr
	return a.readTerminusDropStatus(addr)
}

func (a *App) TerminusDropGetStatus() (TerminusDropStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.terminusDropGetStatusLocked()
}

func (a *App) TerminusDropGetStatusOwned(token string) (TerminusDropStatus, error) {
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.terminusDropGetStatusLocked()
}

func (a *App) terminusDropGetStatusLocked() (TerminusDropStatus, error) {
	if a.terminusDropAddr == 0 {
		return a.terminusDropScanLocked()
	}
	status, err := a.readTerminusDropStatus(a.terminusDropAddr)
	if err != nil {
		a.terminusDropAddr = 0
		return a.terminusDropScanLocked()
	}
	return status, nil
}

func (a *App) TerminusDropSetEnabled(enabled bool) (TerminusDropStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return TerminusDropStatus{}, err
	}
	return a.terminusDropSetEnabledLocked(enabled)
}

func (a *App) TerminusDropSetEnabledOwned(token string, enabled bool) (TerminusDropStatus, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return TerminusDropStatus{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return TerminusDropStatus{}, err
	}
	return a.terminusDropSetEnabledLocked(enabled)
}

func (a *App) terminusDropSetEnabledLocked(enabled bool) (TerminusDropStatus, error) {
	status, err := a.terminusDropGetStatusLocked()
	if err != nil {
		return TerminusDropStatus{}, err
	}
	if !status.Found || a.terminusDropAddr == 0 {
		return TerminusDropStatus{}, fmt.Errorf("未定位巴武掉落指令")
	}
	patch := a.terminusDropOrig
	if enabled {
		patch = terminusDropPatch
	}
	if len(patch) != len(terminusDropPatch) {
		return TerminusDropStatus{}, fmt.Errorf("未保存巴武掉落原始跳转，请重启游戏后重新扫描")
	}
	current := make([]byte, len(terminusDropPatch))
	if err := readProcessMemory(a.hProcess, a.terminusDropAddr, unsafe.Pointer(&current[0]), uintptr(len(current))); err != nil {
		return TerminusDropStatus{}, fmt.Errorf("写入前读取巴武掉落指令失败: %w", err)
	}
	writer := func(data []byte) error { return writeCodeMemory(a.hProcess, a.terminusDropAddr, data) }
	reader := func() ([]byte, error) {
		data := make([]byte, len(current))
		err := readProcessMemory(a.hProcess, a.terminusDropAddr, unsafe.Pointer(&data[0]), uintptr(len(data)))
		return data, err
	}
	installResult, err := installCodeHookAtomic(current, patch, writer, reader)
	if err != nil {
		if installResult.RequiresRecoveryLease() {
			a.poisonCurrentLiveMemoryWrites()
		}
		return TerminusDropStatus{}, fmt.Errorf("写入巴武掉落失败: %w", err)
	}
	return a.readTerminusDropStatus(a.terminusDropAddr)
}

func (a *App) readTerminusDropStatus(addr uintptr) (TerminusDropStatus, error) {
	buf := make([]byte, len(terminusDropPattern))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return TerminusDropStatus{}, fmt.Errorf("读取巴武掉落指令失败: %w", err)
	}
	if buf[0] == 0x77 {
		a.terminusDropOrig = append(a.terminusDropOrig[:0], buf[:2]...)
	} else if !bytesEqual(buf[:2], terminusDropPatch) {
		return TerminusDropStatus{}, fmt.Errorf("巴武掉落跳转字节异常: %s", bytesToHex(buf))
	}
	check := append([]byte(nil), buf...)
	copy(check[:2], []byte{0x77, 0})
	if !matchPattern(check, terminusDropPattern, terminusDropMask) {
		return TerminusDropStatus{}, fmt.Errorf("巴武掉落指令字节已变化，请重新扫描")
	}
	return TerminusDropStatus{
		Found:        true,
		Address:      uint64(addr),
		RVA:          uint64(addr - a.moduleBase),
		Enabled:      bytesEqual(buf[:2], terminusDropPatch),
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 固定倒计时 (运行时指令立即数修改) ──

var countdownPattern = []byte{
	0x48, 0xB8, 0, 0, 0, 0, 0, 0, 0, 0,
	0x48, 0x89, 0x87, 0, 0, 0, 0,
	0xC5, 0xFA, 0x10, 0x05,
}

var countdownMask = []bool{
	true, true, false, false, false, false, false, false, false, false,
	true, true, true, false, false, false, false,
	true, true, true, true,
}

type CountdownStatus struct {
	Found        bool    `json:"found"`
	Address      uint64  `json:"address"`
	RVA          uint64  `json:"rva"`
	Value1       float32 `json:"value1"`
	Value2       float32 `json:"value2"`
	CurrentBytes string  `json:"currentBytes"`
}

func (a *App) CountdownScan() (CountdownStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return CountdownStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.countdownScanLocked()
}

func (a *App) countdownScanLocked() (CountdownStatus, error) {
	addr, err := a.scanCountdownPattern()
	if err != nil {
		a.countdownAddr = 0
		return CountdownStatus{}, err
	}
	a.countdownAddr = addr
	return a.readCountdownStatus(addr)
}

func (a *App) CountdownGetStatus() (CountdownStatus, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return CountdownStatus{}, err
	}
	defer a.procMu.Unlock()
	return a.countdownGetStatusLocked()
}

func (a *App) countdownGetStatusLocked() (CountdownStatus, error) {
	if a.countdownAddr == 0 {
		return a.countdownScanLocked()
	}
	status, err := a.readCountdownStatus(a.countdownAddr)
	if err != nil {
		a.countdownAddr = 0
		return a.countdownScanLocked()
	}
	return status, nil
}

func (a *App) CountdownSet(value float64) (CountdownStatus, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 9999 {
		return CountdownStatus{}, fmt.Errorf("请输入 0 到 9999 之间的有效倒计时数值")
	}
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return CountdownStatus{}, err
	}
	defer a.procMu.Unlock()

	status, err := a.countdownGetStatusLocked()
	if err != nil {
		return CountdownStatus{}, err
	}
	if !status.Found || a.countdownAddr == 0 {
		return CountdownStatus{}, fmt.Errorf("未定位倒计时指令")
	}

	val := float32(value)
	bits := math.Float32bits(val)
	patch := make([]byte, 8)
	binary.LittleEndian.PutUint32(patch[0:4], bits)
	binary.LittleEndian.PutUint32(patch[4:8], bits)

	if err := writeCodeMemory(a.hProcess, a.countdownAddr+2, patch); err != nil {
		return CountdownStatus{}, fmt.Errorf("写入倒计时失败: %w", err)
	}
	return a.readCountdownStatus(a.countdownAddr)
}

func (a *App) ensureGameProcess() error {
	a.procMu.Lock()
	defer a.procMu.Unlock()
	return a.ensureGameProcessLocked()
}

// ensureGameProcessLocked opens or replaces the shared game connection while
// the caller holds procMu.
func (a *App) ensureGameProcessLocked() error {
	pid, err := findProcessByName(charaProcessName)
	if err != nil {
		return fmt.Errorf("未找到游戏进程，请先启动游戏")
	}
	if canReuseGameProcess(a.charaPID, pid, a.hProcess != 0, a.moduleBase != 0, processHandleAlive(a.hProcess)) {
		return nil
	}
	// The game was restarted while the tool stayed open. Drop every address
	// derived from the old process before attaching to the new PID.
	if a.hProcess != 0 || a.moduleBase != 0 || a.charaPID != 0 {
		if err := a.charaDetachLocked(); err != nil {
			return fmt.Errorf("cannot safely replace the current game-process connection: %w", err)
		}
	}
	verified, err := openVerifiedLegacyRuntimeProcess(pid)
	if err != nil {
		return err
	}
	a.publishVerifiedGameProcess(verified)
	return nil
}

// acquireGameProcessLease pins hProcess/moduleBase/{PID, Created} until the caller
// unlocks procMu. It closes the gap between an idempotent ensure and the first
// Read/WriteProcessMemory call, where a concurrent detach used to close the
// handle underneath a live editor.
func (a *App) acquireGameProcessLease() error {
	a.procMu.Lock()
	if err := a.ensureGameProcessLocked(); err != nil {
		a.procMu.Unlock()
		return err
	}
	if a.hProcess == 0 || a.moduleBase == 0 || a.charaPID == 0 || a.charaCreated == 0 || !processHandleAlive(a.hProcess) {
		a.procMu.Unlock()
		return fmt.Errorf("游戏进程连接已失效，请重新连接")
	}
	return nil
}

// acquireOwnedGameProcessLease validates the global frontend request generation
// before opening, replacing or mutating any process resource. It returns with
// procMu held on success, matching acquireGameProcessLease.
func (a *App) acquireOwnedGameProcessLease(requestID uint64) error {
	a.procMu.Lock()
	if err := a.acceptRuntimeAcquireRequestLocked(requestID); err != nil {
		a.procMu.Unlock()
		return err
	}
	if err := a.ensureGameProcessLocked(); err != nil {
		a.procMu.Unlock()
		return err
	}
	if a.hProcess == 0 || a.moduleBase == 0 || a.charaPID == 0 || a.charaCreated == 0 || !processHandleAlive(a.hProcess) {
		a.procMu.Unlock()
		return fmt.Errorf("游戏进程连接已失效，请重新连接")
	}
	return nil
}

type runtimeOwnerScope uint8

const (
	runtimeOwnerChara runtimeOwnerScope = iota + 1
	runtimeOwnerSigil
	runtimeOwnerWrightstone
	runtimeOwnerWeapon
	runtimeOwnerOverLimit
)

func (a *App) runtimeOwnerTokenLocked(scope runtimeOwnerScope) string {
	switch scope {
	case runtimeOwnerChara:
		return a.charaOwnerToken
	case runtimeOwnerSigil:
		return a.sigilMemoryOwnerToken
	case runtimeOwnerWrightstone:
		return a.wrightstoneMemoryOwnerToken
	case runtimeOwnerWeapon:
		return a.weaponMemoryOwnerToken
	case runtimeOwnerOverLimit:
		return a.overLimitOwnerToken
	default:
		return ""
	}
}

// acquireLegacyRuntimeMutationLease preserves compatibility for callers that
// predate owner tokens, but never lets them mutate a resource currently leased
// by an owned page. The owner check happens before process discovery and stays
// protected by procMu through the caller's full lifecycle or write operation.
func (a *App) acquireLegacyRuntimeMutationLease(scope runtimeOwnerScope) error {
	a.procMu.Lock()
	if a.runtimeOwnerTokenLocked(scope) != "" {
		a.procMu.Unlock()
		return errRuntimeOwnerLeaseStale
	}
	if err := a.ensureGameProcessLocked(); err != nil {
		a.procMu.Unlock()
		return err
	}
	if a.runtimeOwnerTokenLocked(scope) != "" {
		a.procMu.Unlock()
		return errRuntimeOwnerLeaseStale
	}
	if a.hProcess == 0 || a.moduleBase == 0 || a.charaPID == 0 || a.charaCreated == 0 || !processHandleAlive(a.hProcess) {
		a.procMu.Unlock()
		return fmt.Errorf("游戏进程连接已失效，请重新连接")
	}
	return nil
}

// acquireOwnedRuntimeWriteLease validates the page token before any process IO
// and returns with procMu held. Keeping the lock through the caller's complete
// read/validate/write transaction prevents a concurrent Acquire from rotating
// the owner between validation and the final write.
func (a *App) acquireOwnedRuntimeWriteLease(scope runtimeOwnerScope, token string) error {
	a.procMu.Lock()
	if !runtimeOwnerTokenMatches(a.runtimeOwnerTokenLocked(scope), token) {
		a.procMu.Unlock()
		return errRuntimeOwnerLeaseStale
	}
	if err := a.ensureGameProcessLocked(); err != nil {
		a.procMu.Unlock()
		return err
	}
	// A process replacement clears every resource owner. Recheck after ensuring
	// the connection so a lease from the old game instance cannot write the new.
	if !runtimeOwnerTokenMatches(a.runtimeOwnerTokenLocked(scope), token) {
		a.procMu.Unlock()
		return errRuntimeOwnerLeaseStale
	}
	if a.hProcess == 0 || a.moduleBase == 0 || a.charaPID == 0 || a.charaCreated == 0 || !processHandleAlive(a.hProcess) {
		a.procMu.Unlock()
		return fmt.Errorf("游戏进程连接已失效，请重新连接")
	}
	return nil
}

func canReuseGameProcess(cachedPID, discoveredPID uint32, hasHandle, hasModule, live bool) bool {
	return cachedPID != 0 && cachedPID == discoveredPID && hasHandle && hasModule && live
}

func runtimeOwnerTokenMatches(current, presented string) bool {
	return current != "" && presented != "" && current == presented
}

// acceptRuntimeAcquireRequestLocked enforces one strictly increasing request
// generation across every owned runtime feature. The caller holds procMu.
func (a *App) acceptRuntimeAcquireRequestLocked(requestID uint64) error {
	if requestID == 0 || requestID <= a.latestRuntimeAcquireRequestID {
		return fmt.Errorf("%w: requestID=%d, latest=%d", errRuntimeAcquireRequestStale, requestID, a.latestRuntimeAcquireRequestID)
	}
	a.latestRuntimeAcquireRequestID = requestID
	return nil
}

// hasActiveRuntimeHookLeaseLocked reports every hook or unresolved recovery
// lease that CharaDetach would otherwise restore. The caller holds procMu.
func (a *App) hasActiveRuntimeHookLeaseLocked() bool {
	return a.sigilMemoryHookAddr != 0 ||
		a.sigilMemoryCaveAddr != 0 ||
		len(a.sigilMemoryOriginal) != 0 ||
		a.wrightstoneMemoryHookAddr != 0 ||
		a.wrightstoneMemoryCaveAddr != 0 ||
		len(a.wrightstoneMemoryOriginal) != 0 ||
		a.weaponMemoryHookAddr != 0 ||
		a.weaponMemoryCaveAddr != 0 ||
		len(a.weaponMemoryOriginal) != 0 ||
		a.overLimitHookAddr != 0 ||
		a.overLimitCaveAddr != 0 ||
		a.currencyHookAddr != 0 ||
		a.currencyCaveAddr != 0 ||
		len(a.currencyOriginal) != 0 ||
		len(a.monsterEnhanceOwned) != 0 ||
		len(a.runtimePatchPatchLeases) != 0 ||
		len(a.runtimePatchPatchOrder) != 0 ||
		a.confluxTimerLease != nil ||
		a.runtimeSpatialGravityLease != nil ||
		a.runtimeSpatialJumpLease != nil ||
		a.runtimeSpatialFlightHookLease != nil ||
		a.taskRewardMultiplierLease != nil ||
		a.materialConsumeLease != nil ||
		a.combatTuningCooldownLease != nil ||
		a.combatTuningChargeLease != nil ||
		a.combatTuningActionSpeedLease != nil ||
		a.freeConsumptionLease != nil ||
		a.taskScoreMultiplierLease != nil ||
		a.taskSideQuestAutoCompleteLease != nil ||
		a.summonDurationLease != nil ||
		a.infiniteChallengeOwnerToken != "" ||
		a.hasRuntimePatchSelectedCaptureLeaseLocked()
}

// nextRuntimeOwnerToken is called only while procMu is held.
func (a *App) nextRuntimeOwnerToken(scope string) string {
	a.runtimeOwnerSequence++
	return fmt.Sprintf("%s-%016X", scope, a.runtimeOwnerSequence)
}

func (a *App) grantCharaOwner(info CharaProcessInfo) CharaProcessInfo {
	token := a.nextRuntimeOwnerToken("chara")
	a.charaOwnerToken = token
	info.OwnerToken = token
	return info
}

type processInstanceID struct {
	PID     uint32
	Created uint64
}

type verifiedGameProcess struct {
	handle     windows.Handle
	moduleBase uintptr
	instance   processInstanceID
	digest     string
}

func openVerifiedLegacyRuntimeProcess(pid uint32) (verified verifiedGameProcess, err error) {
	handle, err := windows.OpenProcess(windows.PROCESS_ALL_ACCESS, false, pid)
	if err != nil {
		return verifiedGameProcess{}, fmt.Errorf("无法打开进程 (错误 %v)，请以管理员身份运行", err)
	}
	defer func() {
		if err != nil {
			windows.CloseHandle(handle)
		}
	}()

	digest, err := runtimeExecutableDigestForHandle(handle)
	if err != nil {
		return verifiedGameProcess{}, err
	}
	if !isSupportedRuntimeExecutableDigest(digest) {
		return verifiedGameProcess{}, legacyRuntimeExecutableError("实时功能", digest)
	}
	moduleBase, err := getModuleBase(handle)
	if err != nil {
		return verifiedGameProcess{}, fmt.Errorf("无法获取模块基址 (ptrSize=%d): %v", unsafe.Sizeof(uintptr(0)), err)
	}
	created, err := processCreationTime(handle)
	if err != nil {
		return verifiedGameProcess{}, fmt.Errorf("无法读取游戏进程创建时间: %v", err)
	}
	return verifiedGameProcess{
		handle:     handle,
		moduleBase: moduleBase,
		instance:   processInstanceID{PID: pid, Created: created},
		digest:     digest,
	}, nil
}

// publishVerifiedGameProcess is called while procMu is held. The handle and
// identity become visible together only after the executable gate succeeds.
func (a *App) publishVerifiedGameProcess(verified verifiedGameProcess) {
	a.hProcess = verified.handle
	a.moduleBase = verified.moduleBase
	a.charaPID = verified.instance.PID
	a.charaCreated = verified.instance.Created
	if isSupportedRuntimeExecutableDigest(verified.digest) {
		a.runtimePatchVerifiedProcess = verified.instance
		a.runtimePatchVerifiedDigest = verified.digest
	}
	a.clearLiveMemoryPoisonForNewProcess(verified.instance)
}

func sameProcessInstance(left, right processInstanceID) bool {
	return left.PID != 0 && left.Created != 0 && left == right
}

func liveMemoryWritePoisoned(poison, current processInstanceID) bool {
	if poison.PID == 0 || current.PID == 0 {
		return false
	}
	if poison.Created == 0 || current.Created == 0 {
		// Missing creation metadata is an invariant failure. Fall back to the
		// safer PID-only quarantine instead of accidentally permitting a retry.
		return poison.PID == current.PID
	}
	return sameProcessInstance(poison, current)
}

func (a *App) currentProcessInstance() processInstanceID {
	return processInstanceID{PID: a.charaPID, Created: a.charaCreated}
}

// clearLiveMemoryPoisonForNewProcess must be called while procMu is held and
// only after the replacement handle, module base and creation time are known.
func (a *App) clearLiveMemoryPoisonForNewProcess(current processInstanceID) {
	if current.PID == 0 || current.Created == 0 {
		return
	}
	if a.liveMemoryIndeterminateProcess.PID != 0 && !sameProcessInstance(a.liveMemoryIndeterminateProcess, current) {
		a.liveMemoryIndeterminateProcess = processInstanceID{}
	}
}

// poisonCurrentLiveMemoryWrites is called while a game-process lease holds
// procMu, making the whole {PID, Created} assignment atomic to lifecycle swaps.
func (a *App) poisonCurrentLiveMemoryWrites() {
	a.liveMemoryIndeterminateProcess = a.currentProcessInstance()
}

func (a *App) ensureLiveMemoryWritesSafe() error {
	if liveMemoryWritePoisoned(a.liveMemoryIndeterminateProcess, a.currentProcessInstance()) {
		return fmt.Errorf("此前远程线程状态不确定，已锁定当前游戏进程的实时内存写入；请完全退出并重新启动游戏后再试")
	}
	return nil
}

func processCreationTime(handle windows.Handle) (uint64, error) {
	if handle == 0 {
		return 0, fmt.Errorf("process handle is empty")
	}
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return 0, err
	}
	created := uint64(creation.HighDateTime)<<32 | uint64(creation.LowDateTime)
	if created == 0 {
		return 0, fmt.Errorf("process creation time is empty")
	}
	return created, nil
}

func processHandleAlive(handle windows.Handle) bool {
	if handle == 0 {
		return false
	}
	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		return false
	}
	const stillActive = 259
	return exitCode == stillActive
}

func (a *App) scanCountdownPattern() (uintptr, error) {
	return a.scanPatternUnique(countdownPattern, countdownMask, "倒计时特征")
}

func (a *App) scanPatternUnique(pattern []byte, mask []bool, label string) (uintptr, error) {
	moduleSize, err := getRemoteModuleSize(a.hProcess, a.moduleBase)
	if err != nil {
		return 0, err
	}
	const chunkSize uintptr = 0x10000
	patternLen := len(pattern)
	var matches []uintptr
	var carry []byte
	var carryBase uintptr

	for off := uintptr(0); off < moduleSize; off += chunkSize {
		size := chunkSize
		if off+size > moduleSize {
			size = moduleSize - off
		}
		buf := make([]byte, int(size))
		addr := a.moduleBase + off
		if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
			carry = nil
			continue
		}

		scanBuf := buf
		scanBase := addr
		if len(carry) > 0 {
			scanBuf = append(append([]byte{}, carry...), buf...)
			scanBase = carryBase
		}
		matches = append(matches, findPatternMatches(scanBuf, scanBase, pattern, mask)...)
		if len(matches) > 1 {
			return 0, fmt.Errorf("%s命中多个位置: %d", label, len(matches))
		}

		if len(buf) >= patternLen-1 {
			carry = append([]byte{}, buf[len(buf)-patternLen+1:]...)
			carryBase = addr + uintptr(len(buf)-patternLen+1)
		} else {
			carry = append(append([]byte{}, carry...), buf...)
			if len(carry) > patternLen-1 {
				carry = carry[len(carry)-patternLen+1:]
				carryBase = addr + uintptr(len(buf)-len(carry))
			}
		}
	}

	if len(matches) == 0 {
		return 0, fmt.Errorf("未找到%s码", label)
	}
	return matches[0], nil
}

func (a *App) readCountdownStatus(addr uintptr) (CountdownStatus, error) {
	buf := make([]byte, len(countdownPattern))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&buf[0]), uintptr(len(buf))); err != nil {
		return CountdownStatus{}, fmt.Errorf("读取倒计时指令失败: %w", err)
	}
	if !matchPattern(buf, countdownPattern, countdownMask) {
		return CountdownStatus{}, fmt.Errorf("倒计时指令字节已变化，请重新扫描")
	}
	v1 := math.Float32frombits(binary.LittleEndian.Uint32(buf[2:6]))
	v2 := math.Float32frombits(binary.LittleEndian.Uint32(buf[6:10]))
	return CountdownStatus{
		Found:        true,
		Address:      uint64(addr),
		RVA:          uint64(addr - a.moduleBase),
		Value1:       v1,
		Value2:       v2,
		CurrentBytes: bytesToHex(buf),
	}, nil
}

// ── 怪物增强 (注入 patch_core.dll) ──

type MonsterEnhanceResult struct {
	PID          uint32               `json:"pid"`
	DLLPath      string               `json:"dllPath"`
	Injected     bool                 `json:"injected"`
	Enabled      bool                 `json:"enabled"`
	CurrentBytes string               `json:"currentBytes"`
	Items        []MonsterEnhanceItem `json:"items"`
}

type MonsterEnhanceItem struct {
	ID                string `json:"id"`
	Name              string `json:"name"`
	RVA               uint64 `json:"rva"`
	Available         bool   `json:"available"`
	Candidate         bool   `json:"candidate,omitempty"`
	EvidenceNote      string `json:"evidenceNote,omitempty"`
	UnavailableReason string `json:"unavailableReason,omitempty"`
	Enabled           bool   `json:"enabled"`
	CurrentBytes      string `json:"currentBytes"`
}

type monsterPatchPoint struct {
	ID                string
	Name              string
	RVA               uintptr
	Original          []byte
	Patch             []byte
	Hook              bool
	Available         bool
	Candidate         bool
	EvidenceNote      string
	UnavailableReason string
	AOB               string
	AOBOffset         uintptr
	RVA203            uintptr
	RVA204            uintptr
	RVA205            uintptr
	RVA206            uintptr
	RVA211            uintptr
	Only203           bool
}

var monsterPatchPoints = []monsterPatchPoint{
	{
		ID:                "link_time_no_drain",
		Name:              "无限 link time",
		RVA:               0x187228,
		Original:          []byte{0xC4, 0xC1, 0x7A, 0x11, 0x9C, 0x24, 0xB4, 0x01, 0x00, 0x00},
		Patch:             []byte{0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:                "link_time_disable",
		Name:              "无法进入 link time",
		RVA:               0x187228,
		Original:          []byte{0xC4, 0xC1, 0x7A, 0x11, 0x9C, 0x24, 0xB4, 0x01, 0x00, 0x00},
		Patch:             []byte{0xC4, 0xC1, 0x7A, 0x11, 0x84, 0x24, 0xB4, 0x01, 0x00, 0x00},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:        "monster_hp",
		Name:      "怪物多倍血",
		RVA:       0x1F7A820,
		Original:  []byte{0x48, 0x8B, 0x41, 0x10, 0x45, 0x31, 0xC9},
		Hook:      true,
		Available: true,
		AOB:       "48 8B 41 10 45 31 C9 48 29 D0 4C 0F 43 C8 B8 01 00 00 00 49 0F 47 C1 45 85 C0 49 0F 44 C1 48 89 41 10 C3",
		RVA203:    0x1F74710,
		RVA204:    0x1F756B0,
		RVA205:    0x1F758A0,
		RVA206:    0x1F75EC0,
		RVA211:    0x1FBD2F0,
	},
	{
		ID:           "monster_damage_new",
		Name:         "怪物伤害（全队）",
		RVA:          0x1F7A810,
		Original:     []byte{0x48, 0x89, 0x51, 0x10, 0xC3, 0xCC, 0xCC, 0xCC, 0xCC, 0xCC, 0xCC, 0xCC, 0xCC, 0xCC},
		Hook:         true,
		Available:    true,
		Candidate:    true,
		EvidenceNote: "2.0.2 EXE 入口、安装回读和恢复已验证；全队受击范围与倍率效果仍待多人实机样本。",
		AOB:          "48 89 51 18 48 89 51 10 C3 CC CC CC CC CC CC CC 48 89 51 18 C3 CC CC CC CC CC CC CC CC CC CC CC 48 89 51 10 C3",
		AOBOffset:    0x20,
		RVA203:       0x1F74700,
		RVA204:       0x1F756A0,
		RVA205:       0x1F75890,
		RVA206:       0x1F75EB0,
		RVA211:       0x1FBD2E0,
	},
	{
		ID:                "monster_damage",
		Name:              "怪物伤害（旧入口）",
		RVA:               0x1FBDEB4,
		Original:          []byte{0x81, 0xBE, 0xD4, 0x00, 0x00, 0x00, 0x00, 0xE1, 0xF5, 0x05},
		Hook:              true,
		UnavailableReason: "旧入口只覆盖部分伤害路径，已由全队生效入口替代",
	},
	{
		ID:                "crocodile_damage",
		Name:              "鳄鱼多倍血(鳄鱼需单独设置)",
		RVA:               0x23FD449,
		Original:          []byte{0x01, 0xBE, 0xB8, 0x15, 0x00, 0x00, 0x48, 0x8D, 0x8E, 0xB0, 0xFE, 0xFF, 0xFF, 0x8B, 0x46, 0x10},
		Hook:              true,
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:        "monster_stun",
		Name:      "怪物多倍昏厥条",
		RVA:       0xB29128,
		Original:  []byte{0xC5, 0xFA, 0x58, 0x86, 0x60, 0x08, 0x00, 0x00},
		Hook:      true,
		Available: true,
		AOB:       "C5 FA 58 86 60 ?? ?? ?? C5 FA 5D 86 64 ?? ?? ?? C5 FA 11 86 60 ?? ?? ??",
		RVA203:    0xB228A8,
		RVA204:    0xB23848,
		RVA205:    0xB231D8,
		RVA206:    0xB235E8,
		RVA211:    0xB44F48,
	},
	{
		ID:        "overdrive_state",
		Name:      "怪物 Overdrive 状态",
		RVA:       0x22CB316,
		Original:  []byte{0x8B, 0x46, 0x10, 0x83, 0xF8, 0x03},
		Hook:      true,
		Available: true,
		AOB:       "8B 46 10 83 F8 03 0F 84 ?? ?? ?? ?? 83 F8 01 0F 84 ?? ?? ?? ??",
		RVA203:    0x22C5986,
		RVA204:    0x22C6926,
		RVA205:    0x22C6B06,
		RVA206:    0x22C7126,
		RVA211:    0x23159B6,
	},
	{
		ID:           "od_rate",
		Name:         "Overdrive 槽变化倍率",
		RVA:          0x22C5E50,
		Original:     []byte{0x80, 0x79, 0x50, 0x00, 0x74, 0x13, 0x48, 0x03, 0x51, 0x18, 0x48, 0xC7, 0xC0, 0xFF, 0xFF, 0xFF, 0xFF, 0x48, 0x0F, 0x43, 0xC2, 0x48, 0x89, 0x41, 0x18, 0xC3},
		Hook:         true,
		Available:    true,
		Candidate:    true,
		EvidenceNote: "2.0.3 / 2.0.4 / 2.0.5 / 2.0.6 / 2.1.1 唯一入口与原字节已核对；倍率写入、回读和恢复链路已覆盖，具体战斗节奏请按需调节。",
		AOB:          "80 79 50 00 74 13 48 03 51 18 48 C7 C0 FF FF FF FF 48 0F 43 C2 48 89 41 18 C3",
		RVA203:       0x22C5E50,
		RVA204:       0x22C6DF0,
		RVA205:       0x22C6FD0,
		RVA206:       0x22C75F0,
		RVA211:       0x2315E80,
		Only203:      true,
	},
	{
		ID:        "inventory_set_45",
		Name:      "设置背包物品数量为 45",
		RVA:       0x356621,
		Original:  []byte{0x41, 0x01, 0x76, 0x04, 0x4C, 0x89, 0xE1},
		Hook:      true,
		Available: true,
	},
	{
		ID:                "sba_chain_timer",
		Name:              "奥义接续计时",
		RVA:               0x677B45,
		Original:          []byte{0x48, 0xB8, 0x00, 0x00, 0x40, 0x40, 0x00, 0x00, 0x40, 0x40},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:                "purple_drain",
		Name:              "紫条不自然扣减",
		RVA:               0xA0379A,
		Original:          []byte{0xC4, 0xC1, 0x7A, 0x11, 0x85, 0x10, 0x0A, 0x00, 0x00},
		Patch:             []byte{0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:                "blue_grow",
		Name:              "昏厥蓝条不增长",
		RVA:               0xA09AF1,
		Original:          []byte{0xC4, 0xC1, 0x7A, 0x11, 0x85, 0x20, 0x07, 0x00, 0x00},
		Patch:             []byte{0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
	{
		ID:                "blue_drain",
		Name:              "昏厥蓝条不自然扣减",
		RVA:               0xA03F38,
		Original:          []byte{0xC4, 0xC1, 0x7A, 0x11, 0x85, 0x70, 0x0A, 0x00, 0x00},
		Patch:             []byte{0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90, 0x90},
		UnavailableReason: "当前游戏版本定位未闭环",
	},
}

func (a *App) resolveMonsterPatchPoint(point *monsterPatchPoint) error {
	if point == nil || !point.Available || point.ID == "inventory_set_45" {
		return nil
	}
	if target := a.monsterEnhanceResolved[point.ID]; target != 0 {
		point.RVA = target - a.moduleBase
		return nil
	}
	remember := func(target uintptr) error {
		current, err := a.readMonsterEnhanceEntry(target, len(point.Original))
		if err != nil {
			return err
		}
		point.RVA = target - a.moduleBase
		if !bytesEqual(current, point.Original) && !a.monsterEnhanceHookMarked(point, current) {
			return fmt.Errorf("%s定位命中但原字节不符: %s", point.Name, bytesToHex(current))
		}
		if a.monsterEnhanceResolved == nil {
			a.monsterEnhanceResolved = make(map[string]uintptr)
		}
		a.monsterEnhanceResolved[point.ID] = target
		point.RVA = target - a.moduleBase
		return nil
	}
	if point.Only203 && !isGame203PlusExecutableDigest(a.runtimePatchVerifiedDigest) {
		return fmt.Errorf("%s仅支持已验证的游戏 2.0.3 / 2.0.4 / 2.0.5 / 2.0.6 / 2.1.1 可执行文件", point.Name)
	}
	knownRVA := point.RVA
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game203ExecutableSHA256) && point.RVA203 != 0 {
		knownRVA = point.RVA203
	}
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game204ExecutableSHA256) && point.RVA204 != 0 {
		knownRVA = point.RVA204
	}
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game205ExecutableSHA256) && point.RVA205 != 0 {
		knownRVA = point.RVA205
	}
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) && point.RVA206 != 0 {
		knownRVA = point.RVA206
	}
	if strings.EqualFold(a.runtimePatchVerifiedDigest, game211ExecutableSHA256) && point.RVA211 != 0 {
		knownRVA = point.RVA211
	}
	// Resolve the audited per-version address first. Unlike an entry AOB, this
	// remains usable after our rel32 jump has replaced the original bytes and
	// therefore lets a restarted UI recognize and safely restore its own cave.
	if knownRVA != 0 {
		if err := remember(a.moduleBase + knownRVA); err == nil {
			return nil
		}
	}
	if point.AOB != "" {
		pattern, err := parseRuntimePatchPattern(point.AOB)
		if err != nil {
			return fmt.Errorf("解析%s定位特征失败: %w", point.Name, err)
		}
		mask := make([]bool, len(pattern.Mask))
		for index, value := range pattern.Mask {
			mask[index] = value == 0xFF
		}
		match, err := a.scanPatternUnique(pattern.Values, mask, point.Name)
		if err == nil {
			return remember(match + point.AOBOffset)
		}
		// Keep the audited 2.0.2 RVA as a compatibility fallback, but only
		// when every original byte still matches.
		if fallbackErr := remember(a.moduleBase + knownRVA); fallbackErr == nil {
			return nil
		}
		return err
	}
	return remember(a.moduleBase + point.RVA)
}

func (a *App) MonsterEnhanceGetStatus() (MonsterEnhanceResult, error) {
	if err := a.acquireGameProcessLease(); err != nil {
		return MonsterEnhanceResult{}, err
	}
	defer a.procMu.Unlock()
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	if err := a.verifyRuntimePatchExecutableLocked(a.currentProcessInstance(), runtimePatchMonitorText("怪物增强", "Monster enhancement")); err != nil {
		return MonsterEnhanceResult{}, err
	}
	return a.readMonsterEnhanceStatus("")
}

func (a *App) MonsterEnhanceGetStatusOwned(token string) (MonsterEnhanceResult, error) {
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return MonsterEnhanceResult{}, err
	}
	defer a.procMu.Unlock()
	a.runtimePatchMu.Lock()
	defer a.runtimePatchMu.Unlock()
	if err := a.verifyRuntimePatchExecutableLocked(a.currentProcessInstance(), runtimePatchMonitorText("怪物增强", "Monster enhancement")); err != nil {
		return MonsterEnhanceResult{}, err
	}
	return a.readMonsterEnhanceStatus("")
}

func (a *App) MonsterEnhanceSetEnabled(enabled bool) (MonsterEnhanceResult, error) {
	return a.MonsterEnhanceSetPatchEnabled("all", enabled)
}

func (a *App) MonsterEnhanceSetPatchEnabled(id string, enabled bool) (MonsterEnhanceResult, error) {
	return a.MonsterEnhanceSetPatchValueEnabled(id, enabled, 0)
}

func (a *App) MonsterEnhanceSetPatchValueEnabled(id string, enabled bool, hpMultiplier float64) (MonsterEnhanceResult, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireGameProcessLease(); err != nil {
		return MonsterEnhanceResult{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return MonsterEnhanceResult{}, err
	}
	return a.monsterEnhanceSetPatchValueEnabledLocked(a.monsterEnhanceOwnerForCompatibilityCall(), id, enabled, hpMultiplier)
}

func (a *App) MonsterEnhanceSetPatchValueEnabledOwned(token, id string, enabled bool, hpMultiplier float64) (MonsterEnhanceResult, error) {
	liveMemoryWriteMu.Lock()
	defer liveMemoryWriteMu.Unlock()
	if err := a.acquireOwnedRuntimeWriteLease(runtimeOwnerChara, token); err != nil {
		return MonsterEnhanceResult{}, err
	}
	defer a.procMu.Unlock()
	if err := a.ensureLiveMemoryWritesSafe(); err != nil {
		return MonsterEnhanceResult{}, err
	}
	return a.monsterEnhanceSetPatchValueEnabledLocked(token, id, enabled, hpMultiplier)
}

func (a *App) monsterEnhanceSetPatchValueEnabledLocked(ownerToken, id string, enabled bool, hpMultiplier float64) (MonsterEnhanceResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return MonsterEnhanceResult{}, fmt.Errorf("怪物增强项目为空")
	}
	pointID := id
	applyOnce := false
	if id == "overdrive_state_apply" {
		pointID = "overdrive_state"
		applyOnce = true
	}
	point := findMonsterPatchPoint(pointID)
	if point != nil {
		resolved := *point
		point = &resolved
	}
	if pointID != "all" && point == nil {
		return MonsterEnhanceResult{}, fmt.Errorf("未知怪物增强项目: %s", id)
	}
	if err := a.verifyRuntimePatchExecutableLocked(
		a.currentProcessInstance(),
		runtimePatchMonitorText("怪物增强", "Monster enhancement"),
	); err != nil {
		return MonsterEnhanceResult{}, err
	}
	if point != nil && point.Only203 && !isGame203PlusExecutableDigest(a.runtimePatchVerifiedDigest) {
		return MonsterEnhanceResult{}, fmt.Errorf("%s仅支持已验证的游戏 2.0.3 / 2.0.4 / 2.0.5 / 2.0.6 / 2.1.1 可执行文件", point.Name)
	}
	if point != nil && !point.Available {
		reason := point.UnavailableReason
		if reason == "" {
			reason = "当前游戏版本不可用"
		}
		return MonsterEnhanceResult{}, fmt.Errorf("%s不可用：%s", point.Name, reason)
	}
	if enabled && point != nil && point.Candidate && !stableReleaseCandidateWriteEnabled {
		return MonsterEnhanceResult{}, fmt.Errorf("%s在稳定版中保持禁用：仍缺少可见游戏效果验收", point.Name)
	}
	if pointID == "all" || (point != nil && point.ID == "inventory_set_45") {
		a.runtimePatchMu.Lock()
		defer a.runtimePatchMu.Unlock()
		addr, err := a.locateMaterialConsumeLocked()
		if err != nil {
			return MonsterEnhanceResult{}, err
		}
		if point != nil && point.ID == "inventory_set_45" {
			point.RVA = addr - a.moduleBase
		}
		current, err := a.readSharedRuntimePatch(addr)
		if err != nil {
			return MonsterEnhanceResult{}, err
		}
		if err := validateSharedRuntimePatchTransition(current, sharedRuntimePatchOwnerInventoryQuantity, enabled); err != nil {
			return MonsterEnhanceResult{}, err
		}
	}
	if point != nil && point.ID != "inventory_set_45" {
		if err := a.resolveMonsterPatchPoint(point); err != nil {
			return MonsterEnhanceResult{}, err
		}
	}
	if err := validateMonsterPatchValue(point, enabled, hpMultiplier); err != nil {
		return MonsterEnhanceResult{}, err
	}

	if enabled {
		if pointID == "all" {
			return MonsterEnhanceResult{}, fmt.Errorf("怪物增强批量 Hook 无法证明逐项所有权，请分别开启需要的功能")
		}
		original, err := a.prepareMonsterEnhanceEnable(ownerToken, point)
		if err != nil {
			return MonsterEnhanceResult{}, err
		}
		var auxiliary *monsterEnhanceAuxPreflight
		if point != nil && (point.ID == "monster_damage" || point.ID == "monster_damage_new") {
			auxiliary, err = a.prepareMonsterDamageAuxiliaryHook()
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
		} else if point != nil && point.ID == "od_rate" {
			auxiliary, err = a.prepareOdRateInlineAuxiliaryHook()
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
		} else if point != nil && point.ID == "monster_hp" && strings.EqualFold(a.runtimePatchVerifiedDigest, game206ExecutableSHA256) {
			auxiliary, err = a.prepareSharedMonster206(false)
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
		} else if point != nil && point.ID == "monster_hp" && strings.EqualFold(a.runtimePatchVerifiedDigest, game211ExecutableSHA256) {
			auxiliary, err = a.prepareSharedMonster211(false)
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
		}
		if point != nil && point.ID == "sba_chain_timer" {
			if err := a.setSBAChainTimer(point, hpMultiplier); err != nil {
				return MonsterEnhanceResult{}, err
			}
			if err := a.claimMonsterEnhancePatch(ownerToken, point, original); err != nil {
				rollbackErr := a.writeAndVerifyMonsterEnhanceEntry(a.moduleBase+point.RVA, original, point.Name+" rollback")
				return MonsterEnhanceResult{}, errors.Join(err, rollbackErr)
			}
			return a.readMonsterEnhanceStatus("")
		}
		command := pointID
		if point != nil && point.ID == "inventory_set_45" {
			command = fmt.Sprintf("%s %d", pointID, int(hpMultiplier))
		} else if point != nil && monsterPatchNeedsArgument(point.ID) {
			commandValue := hpMultiplier
			if point.ID == "monster_hp" || point.ID == "monster_stun" || point.ID == "crocodile_damage" {
				commandValue = 1 / hpMultiplier
			}
			command = fmt.Sprintf("%s %.8g", command, commandValue)
		}
		dllPath, err := extractAndInjectPatchCore(a.hProcess, command)
		if err != nil {
			if isRemoteCallIndeterminate(err) {
				a.poisonCurrentLiveMemoryWrites()
			}
			return MonsterEnhanceResult{}, fmt.Errorf("注入怪物增强 DLL 失败: %w", err)
		}
		status, err := a.waitMonsterEnhanceAppliedWithAux(pointID, dllPath, auxiliary)
		if err != nil {
			a.poisonCurrentLiveMemoryWrites()
			rollbackErr := a.rollbackMonsterEnhanceFailedEnableWithAux(ownerToken, point, original, auxiliary)
			return MonsterEnhanceResult{}, errors.Join(err, rollbackErr)
		}
		if err := a.claimMonsterEnhancePatchWithAux(ownerToken, point, original, auxiliary); err != nil {
			restoreErr := a.rollbackMonsterEnhanceFailedEnableWithAux(ownerToken, point, original, auxiliary)
			return MonsterEnhanceResult{}, errors.Join(err, restoreErr)
		}
		if applyOnce {
			time.Sleep(150 * time.Millisecond)
			if err := a.restoreMonsterEnhanceOwned(ownerToken, pointID, false); err != nil {
				return MonsterEnhanceResult{}, err
			}
			status, err = a.readMonsterEnhanceStatus(dllPath)
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
		}
		return status, nil
	}

	if pointID != "all" {
		record, owned := a.monsterEnhanceOwned[pointID]
		if !owned {
			current, err := a.readMonsterEnhanceEntry(a.moduleBase+point.RVA, len(point.Original))
			if err != nil {
				return MonsterEnhanceResult{}, fmt.Errorf("读取%s失败: %w", point.Name, err)
			}
			if point.Hook && a.monsterEnhanceHookMarked(point, current) {
				if err := a.adoptMonsterEnhanceMarkedHook(ownerToken, point, current); err != nil {
					return MonsterEnhanceResult{}, fmt.Errorf("恢复上次运行留下的%s失败: %w", point.Name, err)
				}
				record = a.monsterEnhanceOwned[pointID]
				owned = true
			} else if !bytesEqual(current, point.Original) {
				return MonsterEnhanceResult{}, fmt.Errorf("%s不是本页面拥有的 Patch，已拒绝覆盖: %s", point.Name, bytesToHex(current))
			}
			if !owned {
				return a.readMonsterEnhanceStatus("")
			}
		}
		if record.OwnerToken != ownerToken {
			return MonsterEnhanceResult{}, fmt.Errorf("%s由另一个运行时页面持有", point.Name)
		}
	}
	if err := a.restoreMonsterEnhanceOwned(ownerToken, pointID, false); err != nil {
		return MonsterEnhanceResult{}, err
	}
	return a.readMonsterEnhanceStatus("")
}

func (a *App) MonsterEnhanceInject() (MonsterEnhanceResult, error) {
	return a.MonsterEnhanceSetEnabled(true)
}

func (a *App) waitMonsterEnhanceAppliedWithAux(id string, dllPath string, auxiliary *monsterEnhanceAuxPreflight) (MonsterEnhanceResult, error) {
	var last MonsterEnhanceResult
	var err error
	deadline := time.Now().Add(5 * time.Second)
	for {
		last, err = a.readMonsterEnhanceStatus(dllPath)
		if err == nil && monsterStatusHasPatch(last, id) {
			// DllMain starts an asynchronous worker. The main entry may already
			// be patched while its auxiliary caves are still being allocated.
			// Do not claim/restore a half-installed multi-entry feature.
			if auxiliary != nil {
				for _, site := range append([]monsterEnhanceAuxPreflight{*auxiliary}, auxiliary.Additional...) {
					if _, err = a.captureMonsterAuxiliary(site, true); err != nil {
						break
					}
				}
			}
			if err == nil {
				return last, nil
			}
		}
		if time.Now().After(deadline) {
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
			return MonsterEnhanceResult{}, fmt.Errorf("怪物增强 Hook 未写入目标地址")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func monsterStatusHasPatch(status MonsterEnhanceResult, id string) bool {
	if id == "all" {
		return status.Enabled
	}
	for _, item := range status.Items {
		if item.ID == id {
			return item.Enabled
		}
	}
	return false
}

func (a *App) readMonsterEnhanceStatus(dllPath string) (MonsterEnhanceResult, error) {
	patched := 0
	available := 0
	var parts []string
	items := make([]MonsterEnhanceItem, 0, len(monsterPatchPoints))
	for _, catalogPoint := range monsterPatchPoints {
		point := catalogPoint
		if point.Only203 && !isGame203PlusExecutableDigest(a.runtimePatchVerifiedDigest) {
			items = append(items, MonsterEnhanceItem{
				ID:                point.ID,
				Name:              point.Name,
				RVA:               uint64(point.RVA),
				Available:         false,
				Candidate:         point.Candidate,
				EvidenceNote:      point.EvidenceNote,
				UnavailableReason: "仅支持已验证的游戏 2.0.3 / 2.0.4 / 2.0.5 / 2.0.6 / 2.1.1 可执行文件",
			})
			continue
		}
		if point.ID == "inventory_set_45" {
			addr, err := a.locateMaterialConsumeLocked()
			if err != nil {
				return MonsterEnhanceResult{}, err
			}
			point.RVA = addr - a.moduleBase
		} else if point.Available {
			if err := a.resolveMonsterPatchPoint(&point); err != nil {
				items = append(items, MonsterEnhanceItem{
					ID:                point.ID,
					Name:              point.Name,
					RVA:               uint64(point.RVA),
					Available:         false,
					Candidate:         point.Candidate,
					EvidenceNote:      point.EvidenceNote,
					UnavailableReason: err.Error(),
				})
				continue
			}
		}
		current := make([]byte, len(point.Original))
		addr := a.moduleBase + point.RVA
		if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&current[0]), uintptr(len(current))); err != nil {
			return MonsterEnhanceResult{}, fmt.Errorf("读取%s失败: %w", point.Name, err)
		}
		currentHex := bytesToHex(current)
		parts = append(parts, fmt.Sprintf("%s:%s", point.Name, currentHex))
		enabled := false
		if !point.Available {
			enabled = false
		} else if point.ID == "sba_chain_timer" {
			enabled = !bytesEqual(current, point.Original)
		} else if point.Hook {
			enabled = a.monsterEnhanceHookMarked(&point, current)
		} else {
			enabled = bytesEqual(current, point.Patch)
		}
		effectiveAvailable := point.Available && (!point.Candidate || enabled || stableReleaseCandidateWriteEnabled)
		if effectiveAvailable {
			available++
		}
		if enabled && effectiveAvailable {
			patched++
		}
		unavailableReason := point.UnavailableReason
		if point.Candidate && !enabled && !stableReleaseCandidateWriteEnabled {
			unavailableReason = "稳定版未开放：安装与恢复链路已验证，但可见游戏效果仍待实机验收"
		}
		items = append(items, MonsterEnhanceItem{
			ID:                point.ID,
			Name:              point.Name,
			RVA:               uint64(point.RVA),
			Available:         effectiveAvailable,
			Candidate:         point.Candidate,
			EvidenceNote:      point.EvidenceNote,
			UnavailableReason: unavailableReason,
			Enabled:           enabled,
			CurrentBytes:      currentHex,
		})
	}
	injected, allEnabled := monsterPatchActivity(available, patched)
	return MonsterEnhanceResult{
		PID:          a.charaPID,
		DLLPath:      dllPath,
		Injected:     injected,
		Enabled:      allEnabled,
		CurrentBytes: strings.Join(parts, " | "),
		Items:        items,
	}, nil
}

func (a *App) setSBAChainTimer(point *monsterPatchPoint, value float64) error {
	addr := a.moduleBase + point.RVA
	current := make([]byte, len(point.Original))
	if err := readProcessMemory(a.hProcess, addr, unsafe.Pointer(&current[0]), uintptr(len(current))); err != nil {
		return fmt.Errorf("读取%s失败: %w", point.Name, err)
	}
	if current[0] != 0x48 || current[1] != 0xB8 {
		return fmt.Errorf("%s指令字节未知: %s", point.Name, bytesToHex(current))
	}
	bits := math.Float32bits(float32(value))
	patch := append([]byte{}, point.Original...)
	binary.LittleEndian.PutUint32(patch[2:6], bits)
	binary.LittleEndian.PutUint32(patch[6:10], bits)
	if err := writeCodeMemory(a.hProcess, addr, patch); err != nil {
		return fmt.Errorf("写入%s失败: %w", point.Name, err)
	}
	return nil
}

func validateMonsterPatchValue(point *monsterPatchPoint, enabled bool, value float64) error {
	if !enabled || point == nil {
		return nil
	}
	invalidNumber := math.IsNaN(value) || math.IsInf(value, 0)
	switch point.ID {
	case "monster_hp", "monster_stun", "monster_damage", "monster_damage_new", "crocodile_damage", "od_rate":
		if invalidNumber || value <= 0 || value > 9999 {
			return fmt.Errorf("怪物倍率请输入 0 到 9999 之间的数值")
		}
	case "sba_chain_timer":
		if invalidNumber || value <= 0 || value > 9999 {
			return fmt.Errorf("奥义接续计时请输入 0 到 9999 之间的数值")
		}
	case "overdrive_state":
		if invalidNumber || (value != 0 && value != 3 && value != 9) {
			return fmt.Errorf("Overdrive 状态请选择空条、满黄条或自动OD")
		}
	case "inventory_set_45":
		if invalidNumber || value < 1 || value > 9999 || math.Trunc(value) != value {
			return fmt.Errorf("背包物品数量请输入 1 到 9999 之间的整数")
		}
	}
	return nil
}

func monsterPatchNeedsArgument(id string) bool {
	return id == "monster_hp" || id == "monster_stun" || id == "monster_damage" || id == "monster_damage_new" || id == "crocodile_damage" || id == "overdrive_state" || id == "od_rate"
}

func monsterPatchActivity(available, patched int) (injected, allEnabled bool) {
	return patched > 0, available > 0 && patched == available
}

func findMonsterPatchPoint(id string) *monsterPatchPoint {
	for i := range monsterPatchPoints {
		if monsterPatchPoints[i].ID == id {
			return &monsterPatchPoints[i]
		}
	}
	return nil
}

func extractPatchCoreDLL(patchID string) (string, error) {
	if len(patchCoreDLL) == 0 {
		return "", fmt.Errorf("内置 patch_core.dll 为空，请先编译 src_dll/patch_core Release x64")
	}
	dir := filepath.Join(os.TempDir(), "gbfr-player-info-edit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	pruneUnlockedPatchCoreDLLs(dir)
	path := filepath.Join(dir, fmt.Sprintf("patch_core_%d.dll", time.Now().UnixNano()))
	if err := os.WriteFile(path, patchCoreDLL, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(path+".command", []byte(patchID), 0o644); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return path, nil
}

func pruneUnlockedPatchCoreDLLs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, "patch_core_") || !strings.HasSuffix(strings.ToLower(name), ".dll") {
			continue
		}
		// Loaded DLLs are locked by Windows. Remove the sidecar only after its
		// module file can be removed, because its InitThread may still read it.
		dllPath := filepath.Join(dir, name)
		if os.Remove(dllPath) == nil {
			_ = os.Remove(dllPath + ".command")
		}
	}
}

func injectDLL(h windows.Handle, dllPath string) error {
	utf16Path, err := windows.UTF16FromString(dllPath)
	if err != nil {
		return err
	}
	size := uintptr(len(utf16Path) * 2)
	remotePath, err := virtualAllocRemote(h, size, windows.PAGE_READWRITE)
	if err != nil {
		return err
	}
	releaseRemotePath := true
	defer func() {
		if releaseRemotePath {
			_ = virtualFreeRemote(h, remotePath)
		}
	}()

	if err := writeProcessMemory(h, remotePath, unsafe.Pointer(&utf16Path[0]), size); err != nil {
		return err
	}

	thread, err := createRemoteThread(h, procLoadLibraryW.Addr(), remotePath)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(thread)

	wait, waitErr := windows.WaitForSingleObject(thread, 10000)
	if err := classifyRemoteCallWaitWithTimeout(wait, waitErr, "等待 10 秒后 DLL 注入线程仍未结束"); err != nil {
		// The remote thread may still read its argument. Keep that tiny allocation
		// alive until the game exits instead of introducing a use-after-free.
		releaseRemotePath = false
		return err
	}
	var exitCode uint32
	ret, _, callErr := procGetExitCodeThread.Call(uintptr(thread), uintptr(unsafe.Pointer(&exitCode)))
	if ret == 0 {
		return fmt.Errorf("读取 DLL 注入线程退出码失败: %w", callErr)
	}
	if exitCode == 0 {
		return fmt.Errorf("LoadLibraryW 返回空模块句柄")
	}
	return nil
}

func findPatternMatches(buf []byte, base uintptr, pattern []byte, mask []bool) []uintptr {
	if len(buf) < len(pattern) {
		return nil
	}
	var matches []uintptr
	for i := 0; i <= len(buf)-len(pattern); i++ {
		if matchPattern(buf[i:i+len(pattern)], pattern, mask) {
			matches = append(matches, base+uintptr(i))
		}
	}
	return matches
}

func matchPattern(buf []byte, pattern []byte, mask []bool) bool {
	if len(buf) < len(pattern) {
		return false
	}
	for i := range pattern {
		if mask[i] && buf[i] != pattern[i] {
			return false
		}
	}
	return true
}

func getRemoteModuleSize(h windows.Handle, moduleBase uintptr) (uintptr, error) {
	headers := make([]byte, 0x400)
	if err := readProcessMemory(h, moduleBase, unsafe.Pointer(&headers[0]), uintptr(len(headers))); err != nil {
		return 0, fmt.Errorf("读取模块头失败: %w", err)
	}
	if headers[0] != 'M' || headers[1] != 'Z' {
		return 0, fmt.Errorf("模块 DOS 头无效")
	}
	peOff := int(binary.LittleEndian.Uint32(headers[0x3C:0x40]))
	if peOff <= 0 || peOff+0x5C > len(headers) {
		return 0, fmt.Errorf("模块 PE 头偏移无效")
	}
	if headers[peOff] != 'P' || headers[peOff+1] != 'E' || headers[peOff+2] != 0 || headers[peOff+3] != 0 {
		return 0, fmt.Errorf("模块 PE 头无效")
	}
	sizeOfImage := binary.LittleEndian.Uint32(headers[peOff+0x18+0x38 : peOff+0x18+0x3C])
	if sizeOfImage == 0 {
		return 0, fmt.Errorf("模块 SizeOfImage 无效")
	}
	return uintptr(sizeOfImage), nil
}

// ── Windows 进程操作辅助函数 ──

func findProcessByName(name string) (uint32, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	err = windows.Process32First(snap, &pe)
	if err != nil {
		return 0, err
	}
	for {
		exeName := windows.UTF16ToString(pe.ExeFile[:])
		if strings.EqualFold(exeName, name) {
			return pe.ProcessID, nil
		}
		err = windows.Process32Next(snap, &pe)
		if err != nil {
			break
		}
	}
	return 0, fmt.Errorf("进程未找到: %s", name)
}

var (
	modNtdll                      = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryInformationProcess = modNtdll.NewProc("NtQueryInformationProcess")
)

// getModuleBase reads the image base address from the remote process's PEB.
// This avoids module enumeration APIs which can fail with ERROR_PARTIAL_COPY.
func getModuleBase(hProcess windows.Handle) (uintptr, error) {
	// PROCESS_BASIC_INFORMATION (64-bit layout):
	//   ExitStatus          uintptr  (offset 0)
	//   PebBaseAddress      uintptr  (offset 8)
	//   AffinityMask        uintptr  (offset 16)
	//   BasePriority        uintptr  (offset 24)
	//   UniqueProcessId     uintptr  (offset 32)
	//   InheritedFromUnique uintptr  (offset 40)
	type processBasicInformation struct {
		ExitStatus                   uintptr
		PebBaseAddress               uintptr
		AffinityMask                 uintptr
		BasePriority                 uintptr
		UniqueProcessId              uintptr
		InheritedFromUniqueProcessId uintptr
	}

	var pbi processBasicInformation
	var retLen uint32
	r1, _, _ := procNtQueryInformationProcess.Call(
		uintptr(hProcess),
		0, // ProcessBasicInformation
		uintptr(unsafe.Pointer(&pbi)),
		unsafe.Sizeof(pbi),
		uintptr(unsafe.Pointer(&retLen)),
	)
	if r1 != 0 {
		return 0, fmt.Errorf("NtQueryInformationProcess 失败: NTSTATUS 0x%X", r1)
	}
	if pbi.PebBaseAddress == 0 {
		return 0, fmt.Errorf("PEB 地址为空")
	}

	// Read ImageBaseAddress from PEB (offset 0x10 in 64-bit PEB)
	var imageBase uintptr
	err := readProcessMemory(hProcess, pbi.PebBaseAddress+0x10, unsafe.Pointer(&imageBase), unsafe.Sizeof(imageBase))
	if err != nil {
		return 0, fmt.Errorf("读取 PEB.ImageBaseAddress 失败: %v", err)
	}
	if imageBase == 0 {
		return 0, fmt.Errorf("ImageBaseAddress 为空")
	}
	return imageBase, nil
}

func readProcessMemory(h windows.Handle, addr uintptr, buf unsafe.Pointer, size uintptr) error {
	var read uintptr
	if err := windows.ReadProcessMemory(h, addr, (*byte)(buf), size, &read); err != nil {
		return err
	}
	return validateProcessTransfer("读取进程内存", size, read)
}

func writeProcessMemory(h windows.Handle, addr uintptr, buf unsafe.Pointer, size uintptr) error {
	var written uintptr
	if err := windows.WriteProcessMemory(h, addr, (*byte)(buf), size, &written); err != nil {
		return err
	}
	return validateProcessTransfer("写入进程内存", size, written)
}

func validateProcessTransfer(operation string, expected, actual uintptr) error {
	if actual != expected {
		return fmt.Errorf("%s不完整: %d/%d 字节", operation, actual, expected)
	}
	return nil
}

func writeCodeMemory(h windows.Handle, addr uintptr, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	resume, err := suspendRemoteProcessForCodeWrite(h)
	if err != nil {
		return err
	}
	if resume != nil {
		defer func() {
			if resume != nil {
				_ = resume()
			}
		}()
	}
	var oldProtect uint32
	if err := windows.VirtualProtectEx(h, addr, uintptr(len(data)), windows.PAGE_EXECUTE_READWRITE, &oldProtect); err != nil {
		return err
	}
	writeErr := writeProcessMemory(h, addr, unsafe.Pointer(&data[0]), uintptr(len(data)))
	if writeErr == nil {
		ret, _, callErr := procFlushInstructionCache.Call(uintptr(h), addr, uintptr(len(data)))
		if ret == 0 {
			if callErr == nil || callErr == windows.ERROR_SUCCESS {
				callErr = fmt.Errorf("FlushInstructionCache 失败")
			}
			writeErr = callErr
		}
	}
	var restoreProtect uint32
	restoreErr := windows.VirtualProtectEx(h, addr, uintptr(len(data)), oldProtect, &restoreProtect)
	if resume != nil {
		resumeErr := resume()
		if resumeErr == nil {
			resume = nil
		}
		return errors.Join(writeErr, restoreErr, resumeErr)
	}
	return errors.Join(writeErr, restoreErr)
}

func suspendRemoteProcessForCodeWrite(h windows.Handle) (func() error, error) {
	pid, err := windows.GetProcessId(h)
	if err != nil {
		return nil, fmt.Errorf("读取代码补丁目标进程失败: %w", err)
	}
	if pid == uint32(os.Getpid()) {
		return nil, nil
	}
	status, _, callErr := procNtSuspendProcess.Call(uintptr(h))
	if status != 0 {
		return nil, fmt.Errorf("暂停代码补丁目标进程失败: NTSTATUS 0x%X: %w", status, callErr)
	}
	resumed := false
	return func() error {
		if resumed {
			return nil
		}
		status, _, callErr := procNtResumeProcess.Call(uintptr(h))
		if status != 0 {
			return fmt.Errorf("恢复代码补丁目标进程失败: NTSTATUS 0x%X: %w", status, callErr)
		}
		resumed = true
		return nil
	}, nil
}

var (
	modKernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procVirtualAllocEx        = modKernel32.NewProc("VirtualAllocEx")
	procVirtualFreeEx         = modKernel32.NewProc("VirtualFreeEx")
	procVirtualQueryEx        = modKernel32.NewProc("VirtualQueryEx")
	procFlushInstructionCache = modKernel32.NewProc("FlushInstructionCache")
	procLoadLibraryW          = modKernel32.NewProc("LoadLibraryW")
	procGetExitCodeThread     = modKernel32.NewProc("GetExitCodeThread")
	procCreateRemoteThread    = modKernel32.NewProc("CreateRemoteThread")
	procNtSuspendProcess      = modNtdll.NewProc("NtSuspendProcess")
	procNtResumeProcess       = modNtdll.NewProc("NtResumeProcess")
)

type memoryBasicInformation struct {
	BaseAddress       uintptr
	AllocationBase    uintptr
	AllocationProtect uint32
	PartitionId       uint16
	RegionSize        uintptr
	State             uint32
	Protect           uint32
	Type              uint32
}

func virtualAllocRemote(h windows.Handle, size uintptr, protect uint32) (uintptr, error) {
	const (
		memCommit  = 0x1000
		memReserve = 0x2000
	)
	ret, _, callErr := procVirtualAllocEx.Call(
		uintptr(h),
		0,
		size,
		uintptr(memCommit|memReserve),
		uintptr(protect),
	)
	if ret == 0 {
		return 0, callErr
	}
	return ret, nil
}

func createRemoteThread(h windows.Handle, startAddr uintptr, param uintptr) (windows.Handle, error) {
	ret, _, callErr := procCreateRemoteThread.Call(
		uintptr(h),
		0,
		0,
		startAddr,
		param,
		0,
		0,
	)
	if ret == 0 {
		return 0, callErr
	}
	return windows.Handle(ret), nil
}

func virtualAllocRemoteNear(h windows.Handle, nearAddr uintptr, size uintptr) (uintptr, error) {
	const (
		memCommit                  = 0x1000
		memReserve                 = 0x2000
		memFree                    = 0x10000
		pageExecuteReadWrite       = 0x40
		allocGranularity           = uintptr(0x10000)
		maxRel32Distance     int64 = 0x7FFFFFFF
	)

	alignDown := func(v uintptr) uintptr { return v &^ (allocGranularity - 1) }
	tryAlloc := func(addr uintptr) uintptr {
		ret, _, _ := procVirtualAllocEx.Call(
			uintptr(h),
			addr,
			size,
			uintptr(memCommit|memReserve),
			uintptr(pageExecuteReadWrite),
		)
		return ret
	}
	isReachable := func(addr uintptr) bool {
		delta := int64(addr) - int64(nearAddr)
		if delta < 0 {
			delta = -delta
		}
		return delta <= maxRel32Distance
	}

	if addr := tryAlloc(nearAddr); addr != 0 && isReachable(addr) {
		return addr, nil
	}

	base := alignDown(nearAddr)
	for step := uintptr(0); step <= uintptr(maxRel32Distance); step += allocGranularity {
		candidates := [2]uintptr{}
		count := 0
		if step == 0 {
			candidates[count] = base
			count++
		} else {
			if base >= step {
				candidates[count] = base - step
				count++
			}
			if base <= ^uintptr(0)-step {
				candidates[count] = base + step
				count++
			}
		}

		for i := 0; i < count; i++ {
			candidate := candidates[i]
			if !isReachable(candidate) {
				continue
			}

			var mbi memoryBasicInformation
			ret, _, _ := procVirtualQueryEx.Call(
				uintptr(h),
				candidate,
				uintptr(unsafe.Pointer(&mbi)),
				unsafe.Sizeof(mbi),
			)
			if ret == 0 {
				continue
			}
			if mbi.State != memFree || mbi.RegionSize < size {
				continue
			}
			allocBase := alignDown(mbi.BaseAddress)
			if !isReachable(allocBase) {
				continue
			}
			if addr := tryAlloc(allocBase); addr != 0 && isReachable(addr) {
				return addr, nil
			}
		}
	}

	return 0, fmt.Errorf("VirtualAllocEx 附近分配失败")
}

func virtualFreeRemote(h windows.Handle, addr uintptr) error {
	ret, _, _ := procVirtualFreeEx.Call(
		uintptr(h),
		addr,
		0,
		uintptr(0x8000), // MEM_RELEASE
	)
	if ret == 0 {
		return fmt.Errorf("VirtualFreeEx 失败")
	}
	return nil
}
