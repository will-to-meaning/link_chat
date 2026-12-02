//go:build windows

package main

import (
	"os"

	"github.com/gdamore/tcell/v2"
	_ "github.com/gdamore/tcell/v2/terminfo/x/xterm"
)

func newClientScreen() (tcell.Screen, error) {
	// Windows Terminal can bracket pasted paths. The legacy Windows console
	// screen does not enable or parse bracketed paste.
	if os.Getenv("WT_SESSION") != "" && os.Getenv("TERM") == "" {
		if info, err := tcell.LookupTerminfo("xterm-256color"); err == nil {
			if screen, err := tcell.NewTerminfoScreenFromTtyTerminfo(nil, info); err == nil {
				return screen, nil
			}
		}
	}
	return tcell.NewScreen()
}
