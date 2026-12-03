//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

const isWindows = true

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

// openUI apre l'interfaccia in una finestra "app" di Edge/Chrome (senza barre
// del browser); in mancanza usa il browser predefinito.
func openUI(url string) {
	candidates := []string{}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		base := os.Getenv(env)
		if base == "" {
			continue
		}
		candidates = append(candidates,
			filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
			filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
		)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		cache = dataDir
	}
	profile := filepath.Join(cache, appName, "finestra")
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			cmd := exec.Command(c, "--app="+url, "--window-size=1400,900",
				"--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check")
			if err := cmd.Start(); err == nil {
				return
			}
		}
	}
	hidden(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
}

func openFolder(dir string) {
	exec.Command("explorer", dir).Start()
}

func autostartEnabled() bool {
	out, err := hidden(exec.Command("reg", "query", runKey, "/v", appName)).CombinedOutput()
	return err == nil && strings.Contains(string(out), appName)
}

func setAutostart(on bool) error {
	if !on {
		if !autostartEnabled() {
			return nil
		}
		return hidden(exec.Command("reg", "delete", runKey, "/v", appName, "/f")).Run()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	val := `"` + exe + `" --avvio`
	return hidden(exec.Command("reg", "add", runKey, "/v", appName, "/t", "REG_SZ", "/d", val, "/f")).Run()
}
