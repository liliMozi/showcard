//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32.NewProc("CoUninitialize")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")

	clsidShellLink = windows.GUID{
		Data1: 0x00021401,
		Data2: 0x0000,
		Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIShellLinkW = windows.GUID{
		Data1: 0x000214F9,
		Data2: 0x0000,
		Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIPersistFile = windows.GUID{
		Data1: 0x0000010b,
		Data2: 0x0000,
		Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
)

const (
	clsctxInprocServer    = 0x1
	coinitApartmentThread = 0x2
	hrOK                  = uint32(0x00000000)
	hrFalse               = uint32(0x00000001)
)

type comObject struct {
	vtbl *[32]uintptr
}

func knownStartMenuProgramsDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0); err == nil && p != "" {
		return p
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs")
	}
	return ""
}

func knownDesktopDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0); err == nil && p != "" {
		return p
	}
	return ""
}

func createShortcutsNative(appName, exePath, workDir string, makeDesktop bool) (diagCode string, err error) {
	programsDir := knownStartMenuProgramsDir()
	if programsDir == "" {
		return "installer.shortcut.start_menu.no_folder", fmt.Errorf("cannot locate Start Menu Programs folder")
	}
	if err := os.MkdirAll(programsDir, 0o755); err != nil {
		return "installer.shortcut.start_menu.mkdir", fmt.Errorf("mkdir Start Menu Programs: %w", err)
	}
	startLnk := filepath.Join(programsDir, appName+".lnk")
	if step, hr, err := createLnkFile(startLnk, exePath, workDir, appName); err != nil {
		return fmt.Sprintf("installer.shortcut.start_menu.%s_hr_%08x", step, hr), err
	}

	if makeDesktop {
		deskDir := knownDesktopDir()
		if deskDir == "" {
			return "installer.shortcut.desktop.no_folder", fmt.Errorf("cannot locate Desktop folder")
		}
		if err := os.MkdirAll(deskDir, 0o755); err != nil {
			return "installer.shortcut.desktop.mkdir", fmt.Errorf("mkdir Desktop: %w", err)
		}
		deskLnk := filepath.Join(deskDir, appName+".lnk")
		if step, hr, err := createLnkFile(deskLnk, exePath, workDir, appName); err != nil {
			return fmt.Sprintf("installer.shortcut.desktop.%s_hr_%08x", step, hr), err
		}
	}
	return "", nil
}

func removeShortcutsNative(appName string) {
	if programsDir := knownStartMenuProgramsDir(); programsDir != "" {
		_ = os.Remove(filepath.Join(programsDir, appName+".lnk"))
	}
	if appData := os.Getenv("APPDATA"); appData != "" {
		_ = os.Remove(filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs", appName+".lnk"))
	}
	if deskDir := knownDesktopDir(); deskDir != "" {
		_ = os.Remove(filepath.Join(deskDir, appName+".lnk"))
	}
}

func createLnkFile(lnkPath, targetPath, workDir, desc string) (step string, hr uint32, err error) {
	type result struct {
		step string
		hr   uint32
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		s, code, e := createLnkOnSTA(lnkPath, targetPath, workDir, desc)
		ch <- result{step: s, hr: code, err: e}
	}()
	res := <-ch
	return res.step, res.hr, res.err
}

func comRelease(obj *comObject) {
	if obj != nil {
		_, _, _ = syscall.SyscallN(obj.vtbl[2], uintptr(unsafe.Pointer(obj)))
	}
}

func failedHR(r1 uintptr) (uint32, bool) {
	hr := uint32(r1)
	return hr, hr >= 0x80000000
}

func createLnkOnSTA(lnkPath, targetPath, workDir, desc string) (string, uint32, error) {
	r1, _, _ := procCoInitializeEx.Call(0, uintptr(coinitApartmentThread))
	hrInit := uint32(r1)
	if hrInit == hrOK || hrInit == hrFalse {
		defer procCoUninitialize.Call()
	} else {
		return "coinit", hrInit, fmt.Errorf("CoInitializeEx failed: 0x%08x", hrInit)
	}

	var shellLink *comObject
	r1, _, _ = procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		uintptr(clsctxInprocServer),
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&shellLink)),
	)
	if hr, fail := failedHR(r1); fail || shellLink == nil {
		return "cocreate", hr, fmt.Errorf("CoCreateInstance(ShellLink) failed: 0x%08x", hr)
	}
	defer comRelease(shellLink)

	targetPtr, err := windows.UTF16PtrFromString(targetPath)
	if err != nil {
		return "utf16", 0, err
	}
	dirPtr, err := windows.UTF16PtrFromString(workDir)
	if err != nil {
		return "utf16", 0, err
	}
	descPtr, err := windows.UTF16PtrFromString(desc)
	if err != nil {
		return "utf16", 0, err
	}
	lnkPtr, err := windows.UTF16PtrFromString(lnkPath)
	if err != nil {
		return "utf16", 0, err
	}

	// IShellLinkW::SetPath (vtable index 20)
	r1, _, _ = syscall.SyscallN(shellLink.vtbl[20], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(targetPtr)))
	if hr, fail := failedHR(r1); fail {
		return "setpath", hr, fmt.Errorf("IShellLinkW.SetPath failed: 0x%08x", hr)
	}

	// IShellLinkW::SetWorkingDirectory (vtable index 9)
	r1, _, _ = syscall.SyscallN(shellLink.vtbl[9], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(dirPtr)))
	if hr, fail := failedHR(r1); fail {
		return "setworkdir", hr, fmt.Errorf("IShellLinkW.SetWorkingDirectory failed: 0x%08x", hr)
	}

	// IShellLinkW::SetIconLocation (vtable index 17)
	r1, _, _ = syscall.SyscallN(shellLink.vtbl[17], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(targetPtr)), 0)
	if hr, fail := failedHR(r1); fail {
		return "seticon", hr, fmt.Errorf("IShellLinkW.SetIconLocation failed: 0x%08x", hr)
	}

	// IShellLinkW::SetDescription (vtable index 7)
	r1, _, _ = syscall.SyscallN(shellLink.vtbl[7], uintptr(unsafe.Pointer(shellLink)), uintptr(unsafe.Pointer(descPtr)))
	if hr, fail := failedHR(r1); fail {
		return "setdesc", hr, fmt.Errorf("IShellLinkW.SetDescription failed: 0x%08x", hr)
	}

	// IUnknown::QueryInterface for IID_IPersistFile (vtable index 0)
	var persist *comObject
	r1, _, _ = syscall.SyscallN(
		shellLink.vtbl[0],
		uintptr(unsafe.Pointer(shellLink)),
		uintptr(unsafe.Pointer(&iidIPersistFile)),
		uintptr(unsafe.Pointer(&persist)),
	)
	if hr, fail := failedHR(r1); fail || persist == nil {
		return "qi", hr, fmt.Errorf("QueryInterface(IPersistFile) failed: 0x%08x", hr)
	}
	defer comRelease(persist)

	// IPersistFile::Save(pszFileName, fRemember=TRUE) (vtable index 6)
	r1, _, _ = syscall.SyscallN(persist.vtbl[6], uintptr(unsafe.Pointer(persist)), uintptr(unsafe.Pointer(lnkPtr)), 1)
	if hr, fail := failedHR(r1); fail {
		return "save", hr, fmt.Errorf("IPersistFile.Save failed: 0x%08x", hr)
	}

	return "", 0, nil
}
