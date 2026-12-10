//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	wininstaller "showcard-desktop/tools/win-installer"
	"showcard-desktop/tools/win-installer/sfxfmt"
	"showcard-desktop/tools/win-installer/trailer"
)

const (
	defaultAppName    = "Showcard"
	defaultIdentifier = "org.showcard.desktop"
	defaultDirName    = "Showcard"
	defaultExeName    = "Showcard.exe"
	publisherName     = "Showcard"

	uninstallRegBase = `Software\Microsoft\Windows\CurrentVersion\Uninstall\`
	runRegPath       = `Software\Microsoft\Windows\CurrentVersion\Run`
	startupApproved  = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	procMessageBoxW = user32.NewProc("MessageBoxW")
)

const (
	mbOK              = 0x00000000
	mbYesNo           = 0x00000004
	mbIconQuestion    = 0x00000020
	mbIconInformation = 0x00000040
	idNo              = 7
)

type InfoView struct {
	InstallDir string `json:"installDir"`
	Version    string `json:"version"`
}

type InstallResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Warning string `json:"warning,omitempty"`
}

type ProgressEvent struct {
	Percent int `json:"percent"`
}

var progressEvt = mygo.NewEvent[ProgressEvent]("install-progress")

func main() {
	exePath, _ := os.Executable()
	sourcePath, handled, code := handleCLI(exePath, os.Args[1:])
	if handled {
		os.Exit(code)
	}
	if sourcePath == "" {
		sourcePath = exePath
	}

	assetsSub, err := fs.Sub(wininstaller.Assets, "assets")
	if err != nil {
		fmt.Fprintf(os.Stderr, "embed assets: %v\n", err)
		os.Exit(1)
	}

	svc := &InstallerService{selfPath: exePath, sourcePath: sourcePath}
	if f, tr, err := openTrailer(sourcePath); err == nil {
		svc.trailer = tr
		svc.hasTrailer = true
		_ = f.Close()
	}

	mygo.SetFrontend(assetsSub)
	mygo.BindAs("Installer", svc)

	mygo.App.OnReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "Showcard 安装程序",
			URL:             "/",
			Width:           600,
			Height:          480,
			UseContentSize:  true,
			Hidden:          true,
			Frameless:       true,
			Transparent:     true,
			DisableResize:   true,
			DisableMaximize: true,
			DisableShadow:   true,
		})
		svc.setWindow(win)
		win.OnReadyToShow(func() {
			win.Center()
			win.Show()
		})
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "installer run: %v\n", err)
		os.Exit(1)
	}
}

func handleCLI(exePath string, args []string) (sourcePath string, handled bool, code int) {
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--source" && i+1 < len(args) {
			sourcePath = args[i+1]
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	if len(rest) == 0 {
		return sourcePath, false, 0
	}

	switch rest[0] {
	case "--uninstall":
		quiet := false
		for _, a := range rest[1:] {
			if a == "--quiet" || a == "/S" {
				quiet = true
			}
		}
		if err := runUninstall(exePath, quiet); err != nil {
			fmt.Fprintf(os.Stderr, "uninstall failed: %v\n", err)
			return sourcePath, true, 1
		}
		return sourcePath, true, 0

	case "--smoke-verify":
		src := fallback(sourcePath, exePath)
		f, tr, err := openTrailer(src)
		if err != nil {
			fmt.Fprintf(os.Stderr, "smoke-verify failed: %v\n", err)
			return sourcePath, true, 1
		}
		defer f.Close()
		if err := sfxfmt.VerifyAll(f, tr.Footer); err != nil {
			fmt.Fprintf(os.Stderr, "smoke-verify extract failed: %v\n", err)
			return sourcePath, true, 1
		}
		fmt.Printf("OK version=%s app=%d\n", tr.Manifest.Version, tr.Footer.AppSize)
		return sourcePath, true, 0

	case "--extract-only":
		if len(rest) < 2 || strings.TrimSpace(rest[1]) == "" {
			fmt.Fprintln(os.Stderr, "usage: --extract-only <dir>")
			return sourcePath, true, 2
		}
		src := fallback(sourcePath, exePath)
		f, tr, err := openTrailer(src)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract-only open failed: %v\n", err)
			return sourcePath, true, 1
		}
		defer f.Close()
		outDir := filepath.Clean(rest[1])
		if err := os.MkdirAll(outDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "extract-only mkdir failed: %v\n", err)
			return sourcePath, true, 1
		}
		dstPath := filepath.Join(outDir, fallback(tr.Manifest.ExeName, defaultExeName))
		dst, err := os.Create(dstPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "extract-only create failed: %v\n", err)
			return sourcePath, true, 1
		}
		if err := sfxfmt.ExtractApp(f, tr.Footer, dst, nil); err != nil {
			_ = dst.Close()
			_ = os.Remove(dstPath)
			fmt.Fprintf(os.Stderr, "extract-only verify failed: %v\n", err)
			return sourcePath, true, 1
		}
		if err := dst.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "extract-only close failed: %v\n", err)
			return sourcePath, true, 1
		}
		fmt.Printf("OK extracted=%s\n", dstPath)
		return sourcePath, true, 0
	}
	return sourcePath, false, 0
}

func openTrailer(path string) (*os.File, trailer.Trailer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, trailer.Trailer{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, trailer.Trailer{}, err
	}
	tr, err := trailer.ReadTrailer(f, fi.Size())
	if err != nil {
		_ = f.Close()
		return nil, trailer.Trailer{}, err
	}
	return f, tr, nil
}

type InstallerService struct {
	mu           sync.Mutex
	selfPath     string
	sourcePath   string
	hasTrailer   bool
	trailer      trailer.Trailer
	win          *mygo.Window
	currentDir   string
	installedExe string
}

func (s *InstallerService) setWindow(w *mygo.Window) {
	s.mu.Lock()
	s.win = w
	s.mu.Unlock()
}

func (s *InstallerService) manifest() trailer.Manifest {
	if s.hasTrailer {
		return s.trailer.Manifest
	}
	return trailer.Manifest{
		Version:        "0.1.0-beta",
		AppName:        defaultAppName,
		Identifier:     defaultIdentifier,
		InstallDirName: defaultDirName,
		ExeName:        defaultExeName,
	}
}

func (s *InstallerService) defaultInstallDir() string {
	m := s.manifest()
	id := fallback(m.Identifier, defaultIdentifier)
	if k, err := registry.OpenKey(registry.CURRENT_USER, uninstallRegBase+id, registry.QUERY_VALUE); err == nil {
		loc, _, err := k.GetStringValue("InstallLocation")
		_ = k.Close()
		loc = strings.TrimSpace(loc)
		if err == nil && loc != "" && filepath.IsAbs(loc) {
			return filepath.Clean(loc)
		}
	}
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		home, _ := os.UserHomeDir()
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(localAppData, "Programs", fallback(m.InstallDirName, defaultDirName))
}

func (s *InstallerService) Init() InfoView {
	dir := s.defaultInstallDir()
	s.mu.Lock()
	s.currentDir = dir
	s.mu.Unlock()
	return InfoView{
		InstallDir: dir,
		Version:    s.manifest().Version,
	}
}

func (s *InstallerService) Browse() string {
	s.mu.Lock()
	win := s.win
	cur := s.currentDir
	s.mu.Unlock()

	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:      win,
		Title:       "选择安装位置",
		DefaultPath: cur,
		Directory:   true,
	})
	if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return ""
	}
	picked := filepath.Clean(paths[0])
	dirName := fallback(s.manifest().InstallDirName, defaultDirName)
	exeName := fallback(s.manifest().ExeName, defaultExeName)
	if !strings.EqualFold(filepath.Base(picked), dirName) {
		if _, err := os.Stat(filepath.Join(picked, exeName)); err != nil {
			picked = filepath.Join(picked, dirName)
		}
	}
	s.mu.Lock()
	s.currentDir = picked
	s.mu.Unlock()
	return picked
}

func installerStateDir() string {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		home, _ := os.UserHomeDir()
		if home != "" {
			localAppData = filepath.Join(home, "AppData", "Local")
		}
	}
	if localAppData == "" {
		localAppData = os.TempDir()
	}
	return filepath.Join(localAppData, defaultDirName)
}

func installerLogDir() string {
	return filepath.Join(installerStateDir(), "Logs")
}

func (s *InstallerService) failInstall(code, msg string, err error) InstallResult {
	detail := code
	if err != nil {
		detail = err.Error()
	}
	appendInstallerLog(installerLogDir(), code, detail)
	return InstallResult{OK: false, Code: code, Message: msg}
}

func (s *InstallerService) Install(dir string, desktopShortcut, closeRunning bool) InstallResult {
	m := s.manifest()
	if !s.hasTrailer {
		return s.failInstall("no_payload", "安装包内容不完整，请重新下载。", nil)
	}

	cleanDir, err := validateInstallDir(dir)
	if err != nil {
		return InstallResult{OK: false, Code: "invalid_path", Message: err.Error()}
	}

	exeName := fallback(m.ExeName, defaultExeName)
	appName := fallback(m.AppName, defaultAppName)
	id := fallback(m.Identifier, defaultIdentifier)

	if err := os.MkdirAll(cleanDir, 0o755); err != nil {
		return s.failInstall("mkdir", "无法创建目标文件夹，请检查写入权限。", err)
	}

	if closeRunning {
		stopRunningApp(exeName)
	}

	f, tr, err := openTrailer(s.sourcePath)
	if err != nil {
		return s.failInstall("corrupt", "无法读取安装包内容，请重新下载。", err)
	}
	defer f.Close()

	dstExe := filepath.Join(cleanDir, exeName)
	tmpExe := dstExe + ".tmp"
	tmpFile, err := os.Create(tmpExe)
	if err != nil {
		return s.failInstall("write", "无法写入目标文件夹，请检查权限或更换路径。", err)
	}

	lastPct := 2
	_ = progressEvt.Broadcast(ProgressEvent{Percent: lastPct})
	err = sfxfmt.ExtractApp(f, tr.Footer, tmpFile, func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := 2 + int(done*90/total)
		if pct > 92 {
			pct = 92
		}
		if pct > lastPct {
			lastPct = pct
			_ = progressEvt.Broadcast(ProgressEvent{Percent: pct})
		}
	})
	closeErr := tmpFile.Close()
	if err != nil || closeErr != nil {
		_ = os.Remove(tmpExe)
		if err == nil {
			err = closeErr
		}
		return s.failInstall("extract", "安装包校验失败，请重新下载。", err)
	}

	if err := replaceFile(tmpExe, dstExe); err != nil {
		_ = os.Remove(tmpExe)
		if isFileLockedError(err) {
			return s.failInstall("running", "Showcard 正在运行，请先关闭后再安装。", err)
		}
		return s.failInstall("replace", "无法写入程序文件，请检查目录权限。", err)
	}

	_ = progressEvt.Broadcast(ProgressEvent{Percent: 95})

	// Copy self (the standalone payload-free setup.exe) as Uninstall.exe.
	uninstPath := filepath.Join(cleanDir, "Uninstall.exe")
	if err := copyFileAtomic(s.selfPath, uninstPath); err != nil {
		return s.failInstall("uninstaller", "无法写入卸载程序，请检查目录权限。", err)
	}

	if err := writeUninstallRegistry(id, appName, m.Version, cleanDir, dstExe, uninstPath, tr.Footer.AppSize); err != nil {
		return s.failInstall("registry", "写入系统安装信息失败。", err)
	}

	_ = progressEvt.Broadcast(ProgressEvent{Percent: 98})

	var warning string
	if _, serr := createShortcutsNative(appName, dstExe, cleanDir, desktopShortcut); serr != nil {
		appendInstallerLog(installerLogDir(), "shortcut", serr.Error())
		warning = "主程序已安装，但创建快捷方式未成功，可在安装目录直接启动。"
	}

	s.mu.Lock()
	s.currentDir = cleanDir
	s.installedExe = dstExe
	s.mu.Unlock()

	appendInstallerLog(installerLogDir(), "install_ok", fmt.Sprintf("version=%s warning=%q", m.Version, warning))
	_ = progressEvt.Broadcast(ProgressEvent{Percent: 100})
	return InstallResult{OK: true, Warning: warning}
}

func (s *InstallerService) Launch(autostart bool) {
	s.mu.Lock()
	exe := s.installedExe
	s.mu.Unlock()

	id := fallback(s.manifest().Identifier, defaultIdentifier)
	if exe != "" {
		applyAutostart(id, exe, autostart)
		cmd := exec.Command(exe)
		cmd.Dir = filepath.Dir(exe)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		cmd.SysProcAttr = &syscall.SysProcAttr{
			CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
		}
		_ = cmd.Start()
	}
	mygo.App.Quit()
}

func (s *InstallerService) Close(autostart, installed bool) {
	if installed {
		s.mu.Lock()
		exe := s.installedExe
		s.mu.Unlock()
		if exe != "" {
			id := fallback(s.manifest().Identifier, defaultIdentifier)
			applyAutostart(id, exe, autostart)
		}
	}
	mygo.App.Quit()
}

func (s *InstallerService) Minimize() {
	s.mu.Lock()
	win := s.win
	s.mu.Unlock()
	if win != nil {
		win.Minimize()
	}
}

func validateInstallDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("请先选择一个安装文件夹。")
	}
	clean := filepath.Clean(dir)
	if !filepath.IsAbs(clean) {
		return "", errors.New("安装路径必须是完整的绝对路径。")
	}
	vol := filepath.VolumeName(clean)
	if vol == "" || strings.EqualFold(clean, vol+string(os.PathSeparator)) || strings.EqualFold(clean, vol) {
		return "", errors.New("不能直接安装到磁盘根目录，请选择子文件夹。")
	}
	return clean, nil
}

func stopRunningApp(exeName string) {
	runHidden("taskkill", "/IM", exeName)
	for i := 0; i < 6; i++ {
		time.Sleep(250 * time.Millisecond)
		if !isProcessRunning(exeName) {
			return
		}
	}
	runHidden("taskkill", "/F", "/IM", exeName)
	time.Sleep(400 * time.Millisecond)
}

func isProcessRunning(exeName string) bool {
	cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("IMAGENAME eq %s", exeName), "/NH")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), strings.ToLower(exeName))
}

func runHidden(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

func replaceFile(src, dst string) error {
	srcPtr, err := windows.UTF16PtrFromString(src)
	if err != nil {
		return err
	}
	dstPtr, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(srcPtr, dstPtr, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func isFileLockedError(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		switch errno {
		case windows.ERROR_SHARING_VIOLATION, windows.ERROR_LOCK_VIOLATION, windows.ERROR_ACCESS_DENIED:
			return true
		}
	}
	return false
}

func copyFileAtomic(srcPath, dstPath string) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dstPath + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	cerr := out.Close()
	if err != nil || cerr != nil {
		_ = os.Remove(tmp)
		if err != nil {
			return err
		}
		return cerr
	}
	if err := replaceFile(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func writeUninstallRegistry(id, appName, version, installDir, exePath, uninstPath string, rawSize int64) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallRegBase+id, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	_ = k.SetStringValue("DisplayName", appName)
	_ = k.SetStringValue("DisplayVersion", version)
	_ = k.SetStringValue("Publisher", publisherName)
	_ = k.SetStringValue("InstallLocation", installDir)
	_ = k.SetStringValue("DisplayIcon", exePath+",0")
	_ = k.SetStringValue("UninstallString", fmt.Sprintf(`"%s" --uninstall`, uninstPath))
	_ = k.SetStringValue("QuietUninstallString", fmt.Sprintf(`"%s" --uninstall --quiet`, uninstPath))
	_ = k.SetDWordValue("EstimatedSize", uint32((rawSize+1023)/1024))
	_ = k.SetDWordValue("NoModify", 1)
	_ = k.SetDWordValue("NoRepair", 1)
	return nil
}

func applyAutostart(id, exePath string, enable bool) {
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE); err == nil {
		if enable {
			_ = k.SetStringValue(id, fmt.Sprintf(`"%s" --background`, exePath))
		} else {
			_ = k.DeleteValue(id)
		}
		_ = k.Close()
	}
	if enable {
		if k, err := registry.OpenKey(registry.CURRENT_USER, startupApproved, registry.SET_VALUE); err == nil {
			_ = k.DeleteValue(id)
			_ = k.Close()
		}
	}
}

func runUninstall(selfPath string, quiet bool) error {
	if !quiet {
		resp := messageBox("确定要卸载 Showcard 吗？\n\n已保存的黑板卡片、配方和个人设置会被保留。", "卸载 Showcard", mbYesNo|mbIconQuestion)
		if resp == idNo {
			return nil
		}
	}

	installDir := filepath.Dir(selfPath)
	stopRunningApp(defaultExeName)
	_ = os.Remove(filepath.Join(installDir, defaultExeName))

	removeShortcutsNative(defaultAppName)

	_ = registry.DeleteKey(registry.CURRENT_USER, uninstallRegBase+defaultIdentifier)
	if k, err := registry.OpenKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(defaultIdentifier)
		_ = k.Close()
	}
	if k, err := registry.OpenKey(registry.CURRENT_USER, startupApproved, registry.SET_VALUE); err == nil {
		_ = k.DeleteValue(defaultIdentifier)
		_ = k.Close()
	}

	delCmd := exec.Command("cmd.exe", "/c", fmt.Sprintf(`ping -n 3 127.0.0.1 >nul & del /f /q "%s" & rmdir "%s"`, selfPath, installDir))
	delCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = delCmd.Start()

	if !quiet {
		messageBox("Showcard 已卸载。你的卡片和设置已保留。", "Showcard", mbOK|mbIconInformation)
	}
	return nil
}

func messageBox(text, title string, flags uint32) int {
	t, _ := windows.UTF16PtrFromString(text)
	c, _ := windows.UTF16PtrFromString(title)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), uintptr(flags))
	return int(r)
}

func fallback(s, def string) string {
	if strings.TrimSpace(s) != "" {
		return s
	}
	return def
}
