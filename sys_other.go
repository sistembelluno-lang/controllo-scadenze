//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
)

const isWindows = false

func openUI(url string) {
	fmt.Println("Apri nel browser:", url)
	if runtime.GOOS == "darwin" {
		exec.Command("open", url).Start()
	} else {
		exec.Command("xdg-open", url).Start()
	}
}

func openFolder(dir string) {
	if runtime.GOOS == "darwin" {
		exec.Command("open", dir).Start()
	} else {
		exec.Command("xdg-open", dir).Start()
	}
}

func autostartEnabled() bool { return false }

func setAutostart(on bool) error {
	return errors.New("avvio automatico disponibile solo su Windows")
}
