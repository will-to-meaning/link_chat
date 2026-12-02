//go:build !windows

package main

import "github.com/gdamore/tcell/v2"

func newClientScreen() (tcell.Screen, error) { return tcell.NewScreen() }
