//go:build windows

package app

import (
	"fmt"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const nativeAttachmentPicker = true

var (
	commonDialogs       = windows.NewLazySystemDLL("comdlg32.dll")
	getOpenFileName     = commonDialogs.NewProc("GetOpenFileNameW")
	getSaveFileName     = commonDialogs.NewProc("GetSaveFileNameW")
	extendedDialogError = commonDialogs.NewProc("CommDlgExtendedError")
	getForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("GetForegroundWindow")
)

// openFilename mirrors the Unicode OPENFILENAMEW structure on Win32 and Win64.
type openFilename struct {
	size                         uint32
	owner, instance              uintptr
	filter, customFilter         *uint16
	maxCustomFilter, filterIndex uint32
	file                         *uint16
	maxFile                      uint32
	fileTitle                    *uint16
	maxFileTitle                 uint32
	initialDir, title            *uint16
	flags                        uint32
	fileOffset, fileExtension    uint16
	defaultExtension             *uint16
	customData, hook             uintptr
	templateName                 *uint16
	reserved                     uintptr
	reservedSize, extendedFlags  uint32
}

func pickAttachmentPath(name string, save bool) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const (
		ofnOverwritePrompt = 0x00000002
		ofnNoChangeDir     = 0x00000008
		ofnPathMustExist   = 0x00000800
		ofnFileMustExist   = 0x00001000
		ofnExplorer        = 0x00080000
		ofnDontAddToRecent = 0x02000000
	)
	nameUTF16, err := windows.UTF16FromString(name)
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	copy(buf, nameUTF16)
	filter := []uint16{'A', 'l', 'l', ' ', 'f', 'i', 'l', 'e', 's', 0, '*', '.', '*', 0, 0}
	owner, _, _ := getForegroundWindow.Call()
	ofn := openFilename{
		owner: owner, filter: &filter[0], filterIndex: 1, file: &buf[0], maxFile: uint32(len(buf)),
		flags: ofnExplorer | ofnNoChangeDir | ofnDontAddToRecent | ofnPathMustExist,
	}
	ofn.size = uint32(unsafe.Sizeof(ofn))
	picker := getOpenFileName
	if save {
		picker = getSaveFileName
		ofn.flags |= ofnOverwritePrompt
	} else {
		ofn.flags |= ofnFileMustExist
	}
	ok, _, _ := picker.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		if code, _, _ := extendedDialogError.Call(); code != 0 {
			return "", fmt.Errorf("file picker failed: 0x%x", code)
		}
		return "", nil
	}
	return windows.UTF16ToString(buf), nil
}

func openAttachmentImage(path string) error {
	file, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, file, nil, nil, windows.SW_SHOWNORMAL)
}
