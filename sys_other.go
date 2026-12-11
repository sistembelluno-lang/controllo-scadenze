//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
)

const isWindows = false

func opener() string {
	if runtime.GOOS == "darwin" {
		return "open"
	}
	return "xdg-open"
}

func msgBox(title, text string, warning bool) { fmt.Println(title+":", text) }

func openAppWindow(url string) error {
	return errors.New("finestra dedicata disponibile solo su Windows")
}

func openDefaultBrowser(url string) error {
	fmt.Println("Apri nel browser:", url)
	return exec.Command(opener(), url).Start()
}

func openUI(url string) { _ = openDefaultBrowser(url) }

func openFolder(dir string) { exec.Command(opener(), dir).Start() }

func createDesktopShortcut() (string, error) {
	return "", errors.New("disponibile solo su Windows")
}

func autostartEnabled() bool { return false }

func setAutostart(on bool) error {
	return errors.New("avvio automatico disponibile solo su Windows")
}
