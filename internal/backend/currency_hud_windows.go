package backend

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

//go:embed resources/currency_menu_read.ps1
var currencyMenuReadScript string

type CurrencyGameMenuSnapshot struct {
	Rupees int32 `json:"rupees"`
	MSP    int32 `json:"msp"`
}

var currencyScreenBusy = make(chan struct{}, 1)

// CurrencyReadGameMenu is an explicit one-shot, window-only read. The API has
// no PID, path, command, output file or write target supplied by the caller.
func (a *App) CurrencyReadGameMenu() (*CurrencyGameMenuSnapshot, error) {
	select {
	case currencyScreenBusy <- struct{}{}:
		defer func() { <-currencyScreenBusy }()
	default:
		return nil, errors.New("HUD_BUSY")
	}
	systemDir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, errors.New("HUD_UNAVAILABLE")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// Windows PowerShell's Unicode command form preserves literal quotes in the
	// fixed P/Invoke declarations. No caller input is interpolated.
	units := utf16.Encode([]rune(strings.ReplaceAll(currencyMenuReadScript, "@GAME211_SHA@", naturalDropGame211ExecutableSHA)))
	raw := make([]byte, 2*len(units))
	for i, unit := range units {
		binary.LittleEndian.PutUint16(raw[2*i:], unit)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(systemDir, "WindowsPowerShell", "v1.0", "powershell.exe"),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-STA", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Dir = systemDir
	// Do not inherit a PowerShell 7-only or third-party module search path.
	cmd.Env = append(os.Environ(), "PSModulePath="+filepath.Join(filepath.Dir(cmd.Path), "Modules"))
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("HUD_TIMEOUT")
	}
	if err != nil {
		return nil, errors.New("HUD_UNAVAILABLE")
	}
	return parseCurrencyGameMenu(bytes.TrimSpace(data))
}

func parseCurrencyGameMenu(data []byte) (*CurrencyGameMenuSnapshot, error) {
	var wire struct {
		Error  string `json:"error"`
		Rupees *int32 `json:"rupees"`
		MSP    *int32 `json:"msp"`
	}
	if len(data) > 256 || json.Unmarshal(data, &wire) != nil {
		return nil, errors.New("HUD_UNAVAILABLE")
	}
	switch wire.Error {
	case "":
	case "HUD_NO_GAME", "HUD_MENU", "HUD_BUILD", "HUD_OCR":
		return nil, errors.New(wire.Error)
	default:
		return nil, errors.New("HUD_UNAVAILABLE")
	}
	if wire.Rupees == nil || wire.MSP == nil || *wire.Rupees < 0 || *wire.MSP < 0 {
		return nil, errors.New("HUD_MENU")
	}
	return &CurrencyGameMenuSnapshot{Rupees: *wire.Rupees, MSP: *wire.MSP}, nil
}
