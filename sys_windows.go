//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const isWindows = true

const runKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`

var (
	user32           = syscall.NewLazyDLL("user32.dll")
	shell32          = syscall.NewLazyDLL("shell32.dll")
	procMessageBoxW  = user32.NewProc("MessageBoxW")
	procShellExecute = shell32.NewProc("ShellExecuteW")
)

func hidden(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

// msgBox mostra una finestra di messaggio di Windows (in primo piano).
func msgBox(title, text string, warning bool) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString(title)
	flags := uintptr(0x40 | 0x40000) // MB_ICONINFORMATION | MB_TOPMOST
	if warning {
		flags = 0x30 | 0x40000 // MB_ICONWARNING | MB_TOPMOST
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
}

func shellOpen(target string) error {
	verb, _ := syscall.UTF16PtrFromString("open")
	file, _ := syscall.UTF16PtrFromString(target)
	r, _, _ := procShellExecute.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(file)), 0, 0, 1)
	if r <= 32 {
		return errors.New("ShellExecute non riuscito")
	}
	return nil
}

// openAppWindow apre l'interfaccia in una finestra "app" di Edge o Chrome (senza barre del browser).
func openAppWindow(url string) error {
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
		cache = os.TempDir()
	}
	profile := filepath.Join(cache, appName, "finestra")
	var last error = errors.New("Edge e Chrome non trovati")
	for _, c := range candidates {
		if _, err := os.Stat(c); err != nil {
			continue
		}
		cmd := exec.Command(c, "--app="+url, "--window-size=1400,900", "--user-data-dir="+profile,
			"--no-first-run", "--no-default-browser-check", "--do-not-de-elevate")
		if last = cmd.Start(); last == nil {
			logf("avviato %s", c)
			return nil
		}
	}
	return last
}

func openDefaultBrowser(url string) error {
	if err := shellOpen(url); err == nil {
		return nil
	}
	return hidden(exec.Command("rundll32", "url.dll,FileProtocolHandler", url)).Start()
}

// compatibilità
func openUI(url string) { _ = openAppWindow(url) }

func openFolder(dir string) {
	if shellOpen(dir) != nil {
		exec.Command("explorer", dir).Start()
	}
}

// createDesktopShortcut crea "Controllo Scadenze.lnk" sul desktop dell'utente che usa il programma.
func createDesktopShortcut() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	esc := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
	ps := "$d=[Environment]::GetFolderPath('Desktop'); $p=Join-Path $d 'Controllo Scadenze.lnk'; " +
		"$s=(New-Object -ComObject WScript.Shell).CreateShortcut($p); " +
		"$s.TargetPath='" + esc(exe) + "'; $s.WorkingDirectory='" + esc(filepath.Dir(exe)) + "'; " +
		"$s.IconLocation='" + esc(exe) + ",0'; $s.Description='CONTROLLO_SISTEM - Gestione scadenze'; $s.Save(); Write-Output $p"
	out, err := hidden(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", ps)).CombinedOutput()
	if err != nil {
		return "", errors.New(strings.TrimSpace(string(out)) + " " + err.Error())
	}
	return strings.TrimSpace(string(out)), nil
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
