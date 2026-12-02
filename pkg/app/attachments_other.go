//go:build !windows

package app

import (
	"os/exec"
	"runtime"
)

const nativeAttachmentPicker = false

func pickAttachmentPath(string, bool) (string, error) { return "", nil }

func openAttachmentImage(path string) error {
	program := "xdg-open"
	if runtime.GOOS == "darwin" {
		program = "open"
	}
	cmd := exec.Command(program, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
