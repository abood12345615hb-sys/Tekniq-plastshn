package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// openPanel shows the panel in its own window when Edge or Chrome is present,
// otherwise in the default browser.
func openPanel(address string) {
	for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LocalAppData")} {
		for _, exe := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`} {
			path := filepath.Join(base, exe)
			if _, err := os.Stat(path); base != "" && err == nil {
				if exec.Command(path, "--app="+address, "--window-size=1280,860").Start() == nil {
					return
				}
			}
		}
	}
	verb, _ := windows.UTF16PtrFromString("open")
	file, _ := windows.UTF16PtrFromString(address)
	windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

func alert(msg string) {
	text, _ := windows.UTF16PtrFromString(msg)
	title, _ := windows.UTF16PtrFromString("تكنيك برو")
	const iconError, rtl = 0x10, 0x180000
	windows.NewLazySystemDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), iconError|rtl)
}

const runKey, runName = `Software\Microsoft\Windows\CurrentVersion\Run`, "TekniqPro"

func autostart() (func() bool, func(bool) error) {
	command := func() string {
		exe, _ := os.Executable()
		return `"` + exe + `" --background`
	}
	get := func() bool {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
		if err != nil {
			return false
		}
		defer k.Close()
		v, _, err := k.GetStringValue(runName)
		return err == nil && v == command()
	}
	set := func(on bool) error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		if on {
			return k.SetStringValue(runName, command())
		}
		if err := k.DeleteValue(runName); err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	return get, set
}

func waitForSignal(ctx context.Context, _ func()) { <-ctx.Done() }
