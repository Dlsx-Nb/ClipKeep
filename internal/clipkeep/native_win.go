//go:build windows

package clipkeep

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	regRunPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	regAppKey  = "ClipKeepClipboard"

	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmGetMinMaxInfo = 0x0024
	wmSetIcon       = 0x0080
	wmHotkey        = 0x0312
	wmAppTray       = 0x8000 + 101

	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmContextMenu   = 0x007B
	wmNull          = 0x0000

	iconSmall = 0
	iconBig   = 1

	swHide    = 0
	swShow    = 5
	swRestore = 9

	gwlpWndProc = ^uintptr(3) // -4

	hwndTopmost   = ^uintptr(0) // -1
	hwndNoTopmost = ^uintptr(1) // -2

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010

	smCxScreen = 0
	smCyScreen = 1

	imageIcon       = 1
	lrLoadFromFile  = 0x0010
	lrDefaultSize   = 0x0040

	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modNoRepeat = 0x4000
	vkV         = 0x56

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800

	tpmRightButton  = 0x0002
	tpmReturnCmd    = 0x0100
	tpmBottomAlign  = 0x0020
	tpmLeftAlign    = 0x0000

	cmdOpen      = 1001
	cmdPause     = 1002
	cmdAutoStart = 1003
	cmdQuit      = 1004
)

var (
	procSetProcessDpiAwarenessCtx = modUser32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware        = modUser32.NewProc("SetProcessDPIAware")
	procShowWindow                = modUser32.NewProc("ShowWindow")
	procIsWindowVisible           = modUser32.NewProc("IsWindowVisible")
	procIsIconic                  = modUser32.NewProc("IsIconic")
	procSetForegroundWindow       = modUser32.NewProc("SetForegroundWindow")
	procSetWindowPos              = modUser32.NewProc("SetWindowPos")
	procGetSystemMetrics          = modUser32.NewProc("GetSystemMetrics")
	procGetWindowRect             = modUser32.NewProc("GetWindowRect")
	procSendMessageW              = modUser32.NewProc("SendMessageW")
	procPostMessageW              = modUser32.NewProc("PostMessageW")
	procSetWindowLongPtrW         = modUser32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW           = modUser32.NewProc("CallWindowProcW")
	procDestroyWindow             = modUser32.NewProc("DestroyWindow")
	procLoadImageW                = modUser32.NewProc("LoadImageW")
	procDestroyIcon               = modUser32.NewProc("DestroyIcon")
	procRegisterHotKey            = modUser32.NewProc("RegisterHotKey")
	procUnregisterHotKey          = modUser32.NewProc("UnregisterHotKey")
	procCreatePopupMenu           = modUser32.NewProc("CreatePopupMenu")
	procAppendMenuW               = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenu            = modUser32.NewProc("TrackPopupMenu")
	procDestroyMenu               = modUser32.NewProc("DestroyMenu")
	procGetCursorPos              = modUser32.NewProc("GetCursorPos")
	procShellNotifyIconW          = modShell32.NewProc("Shell_NotifyIconW")
	procSHBrowseForFolderW        = modShell32.NewProc("SHBrowseForFolderW")
	procSHGetPathFromIDListW      = modShell32.NewProc("SHGetPathFromIDListW")
	modOle32                      = syscall.NewLazyDLL("ole32.dll")
	procCoInitializeEx            = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize            = modOle32.NewProc("CoUninitialize")
	procCoTaskMemFree             = modOle32.NewProc("CoTaskMemFree")
)

type browseInfoW struct {
	HwndOwner      uintptr
	PidlRoot       uintptr
	PszDisplayName *uint16
	LpszTitle      *uint16
	UlFlags        uint32
	Lpfn           uintptr
	LParam         uintptr
	IImage         int32
}

// BrowseForFolder 弹出 Windows 原生文件夹选择对话框（支持新建文件夹），返回选中路径与是否确认。
func BrowseForFolder(ownerHwnd uintptr, title string) (string, bool) {
	type result struct {
		path string
		ok   bool
	}
	ch := make(chan result, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		// COINIT_APARTMENTTHREADED = 0x2（BIF_NEWDIALOGSTYLE 需要 STA COM）
		hr, _, _ := procCoInitializeEx.Call(0, 0x2)
		if hr == 0 || hr == 1 {
			defer procCoUninitialize.Call()
		}

		titlePtr, _ := syscall.UTF16PtrFromString(title)
		dispBuf := make([]uint16, 260)
		// BIF_RETURNONLYFSDIRS (0x0001) | BIF_NEWDIALOGSTYLE (0x0040)
		bi := browseInfoW{
			HwndOwner:      ownerHwnd,
			PszDisplayName: &dispBuf[0],
			LpszTitle:      titlePtr,
			UlFlags:        0x0001 | 0x0040,
		}
		pidl, _, _ := procSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
		if pidl == 0 {
			ch <- result{"", false}
			return
		}
		defer procCoTaskMemFree.Call(pidl)

		pathBuf := make([]uint16, 32768)
		r, _, _ := procSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&pathBuf[0])))
		if r == 0 {
			ch <- result{"", false}
			return
		}
		ch <- result{syscall.UTF16ToString(pathBuf), true}
	}()
	res := <-ch
	return res.path, res.ok
}

type point struct {
	X, Y int32
}

type rect struct {
	Left, Top, Right, Bottom int32
}

type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconData struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guid
	HBalloonIcon     uintptr
}

// EnableHighDPI 启用 Per-Monitor V2 高分屏清晰渲染。
func EnableHighDPI() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
	r, _, _ := procSetProcessDpiAwarenessCtx.Call(^uintptr(3))
	if r == 0 {
		procSetProcessDPIAware.Call()
	}
}

// OpenFolderInExplorer 在资源管理器中打开指定文件夹。
func OpenFolderInExplorer(dir string) {
	_ = os.MkdirAll(dir, 0o755)
	_ = exec.Command("explorer.exe", dir).Start()
}

// GetAutoStartStatus 检查当前用户是否已开启开机自启。
func GetAutoStartStatus() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, regRunPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(regAppKey)
	return err == nil && strings.TrimSpace(val) != ""
}

// SetAutoStart 写入或移除开机自启注册表项，直接指向当前 拾笺.exe。
func SetAutoStart(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, regRunPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if enabled {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := `"` + exe + `" --minimized`
		return k.SetStringValue(regAppKey, cmd)
	}
	err = k.DeleteValue(regAppKey)
	if err == registry.ErrNotExist {
		return nil
	}
	return err
}

// NativeWindowController 管理主窗口子类化、居中、图标、置顶、托盘与全局热键。
type NativeWindowController struct {
	hwnd           uintptr
	origWndProc    uintptr
	core           *AppCore
	iconNormal     uintptr
	iconPaused     uintptr
	iconBig        uintptr
	trayAdded      bool
	quitting       bool
	activeHotkey   string
	onQuitCallback func()
}

var activeController *NativeWindowController

func loadIconFile(path string, cx, cy int32) uintptr {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, uintptr(cx), uintptr(cy), lrLoadFromFile)
	return h
}

// AttachNativeWindow 为 WebView2 主窗口挂载图标、居中、最小尺寸限制、系统托盘与全局热键。
func AttachNativeWindow(
	hwnd uintptr,
	core *AppCore,
	iconNormalBytes, iconPausedBytes []byte,
	startMinimized bool,
	onQuit func(),
) *NativeWindowController {
	ctrl := &NativeWindowController{
		hwnd:           hwnd,
		core:           core,
		onQuitCallback: onQuit,
	}
	activeController = ctrl

	// 将嵌入的图标释放到固定应用状态目录，不污染用户自定义的数据文件夹
	stateDir := AppStateDir()
	_ = os.MkdirAll(stateDir, 0o755)
	normalPath := filepath.Join(stateDir, "icon.ico")
	pausedPath := filepath.Join(stateDir, "icon_paused.ico")
	_ = os.WriteFile(normalPath, iconNormalBytes, 0o644)
	_ = os.WriteFile(pausedPath, iconPausedBytes, 0o644)

	ctrl.iconNormal = loadIconFile(normalPath, 16, 16)
	ctrl.iconPaused = loadIconFile(pausedPath, 16, 16)
	ctrl.iconBig = loadIconFile(normalPath, 64, 64)

	if ctrl.iconNormal != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconSmall, ctrl.iconNormal)
	}
	if ctrl.iconBig != 0 {
		procSendMessageW.Call(hwnd, wmSetIcon, iconBig, ctrl.iconBig)
	}

	// 居中窗口
	ctrl.CenterWindow(980, 680)

	// 子类化窗口消息处理
	cb := syscall.NewCallback(wndProcBridge)
	ctrl.origWndProc, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, cb)

	// 应用置顶、热键与系统托盘
	settings := core.Store.GetSettings()
	ctrl.SetAlwaysOnTop(settings.AlwaysOnTop)
	ctrl.ApplyHotkey(settings.Hotkey)
	ctrl.AddTrayIcon()

	if startMinimized {
		ctrl.Hide()
	}
	return ctrl
}

func (c *NativeWindowController) CenterWindow(width, height int32) {
	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	x := (int32(sw) - width) / 2
	y := (int32(sh) - height) / 2
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	procSetWindowPos.Call(c.hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0)
}

func (c *NativeWindowController) SetAlwaysOnTop(onTop bool) {
	insertAfter := hwndNoTopmost
	if onTop {
		insertAfter = hwndTopmost
	}
	procSetWindowPos.Call(c.hwnd, insertAfter, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

func (c *NativeWindowController) Show() {
	iconic, _, _ := procIsIconic.Call(c.hwnd)
	if iconic != 0 {
		procShowWindow.Call(c.hwnd, swRestore)
	} else {
		procShowWindow.Call(c.hwnd, swShow)
	}
	// 短暂置顶以突破 Windows 前台聚焦限制，再还原用户设定的置顶状态
	onTop := c.core.Store.GetSettings().AlwaysOnTop
	procSetWindowPos.Call(c.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	if !onTop {
		procSetWindowPos.Call(c.hwnd, hwndNoTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize)
	}
	procSetForegroundWindow.Call(c.hwnd)
}

func (c *NativeWindowController) Hide() {
	procShowWindow.Call(c.hwnd, swHide)
}

func (c *NativeWindowController) ToggleVisible() {
	vis, _, _ := procIsWindowVisible.Call(c.hwnd)
	iconic, _, _ := procIsIconic.Call(c.hwnd)
	if vis != 0 && iconic == 0 {
		c.Hide()
	} else {
		c.Show()
	}
}

func (c *NativeWindowController) ApplyHotkey(hk string) string {
	procUnregisterHotKey.Call(c.hwnd, 1)
	key := strings.ToLower(strings.TrimSpace(hk))
	bound := "none"

	switch key {
	case "alt+v":
		r, _, _ := procRegisterHotKey.Call(c.hwnd, 1, modAlt|modNoRepeat, vkV)
		if r != 0 {
			bound = "alt+v"
		} else {
			// Alt+V 被占用时自动降级到 Ctrl+Shift+V
			r2, _, _ := procRegisterHotKey.Call(c.hwnd, 1, modControl|modShift|modNoRepeat, vkV)
			if r2 != 0 {
				bound = "ctrl+shift+v"
			}
		}
	case "ctrl+shift+v":
		r, _, _ := procRegisterHotKey.Call(c.hwnd, 1, modControl|modShift|modNoRepeat, vkV)
		if r != 0 {
			bound = "ctrl+shift+v"
		}
	}

	c.activeHotkey = bound
	c.core.SetActiveHotkey(bound)
	return bound
}

func (c *NativeWindowController) buildNID() notifyIconData {
	paused := c.core.Store.GetSettings().Paused
	hIcon := c.iconNormal
	tip := "拾笺 · 正在守护剪贴板 (Alt+V)"
	if paused {
		if c.iconPaused != 0 {
			hIcon = c.iconPaused
		}
		tip = "拾笺 · 已暂停隐私记录"
	}
	var nid notifyIconData
	nid.CbSize = uint32(unsafe.Sizeof(nid))
	nid.HWnd = c.hwnd
	nid.UID = 1
	nid.UFlags = nifMessage | nifIcon | nifTip
	nid.UCallbackMessage = wmAppTray
	nid.HIcon = hIcon
	tipU16, _ := syscall.UTF16FromString(tip)
	copy(nid.SzTip[:], tipU16)
	return nid
}

func (c *NativeWindowController) AddTrayIcon() {
	if c.trayAdded {
		return
	}
	nid := c.buildNID()
	r, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if r != 0 {
		c.trayAdded = true
	}
}

func (c *NativeWindowController) RefreshTray() {
	if !c.trayAdded {
		return
	}
	nid := c.buildNID()
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

func (c *NativeWindowController) Cleanup() {
	procUnregisterHotKey.Call(c.hwnd, 1)
	if c.trayAdded {
		var nid notifyIconData
		nid.CbSize = uint32(unsafe.Sizeof(nid))
		nid.HWnd = c.hwnd
		nid.UID = 1
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
		c.trayAdded = false
	}
	if c.iconNormal != 0 {
		procDestroyIcon.Call(c.iconNormal)
	}
	if c.iconPaused != 0 {
		procDestroyIcon.Call(c.iconPaused)
	}
	if c.iconBig != 0 {
		procDestroyIcon.Call(c.iconBig)
	}
}

func (c *NativeWindowController) Quit() {
	c.quitting = true
	c.Cleanup()
	if c.onQuitCallback != nil {
		c.onQuitCallback()
	}
	procDestroyWindow.Call(c.hwnd)
}

func appendMenuItem(menu uintptr, flags uint32, id uintptr, text string) {
	if text == "" {
		procAppendMenuW.Call(menu, uintptr(flags), id, 0)
		return
	}
	p, _ := syscall.UTF16PtrFromString(text)
	procAppendMenuW.Call(menu, uintptr(flags), id, uintptr(unsafe.Pointer(p)))
}

func (c *NativeWindowController) showTrayContextMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)

	settings := c.core.Store.GetSettings()
	openLabel := "打开拾笺"
	if c.activeHotkey == "alt+v" {
		openLabel = "打开拾笺 (Alt+V)"
	} else if c.activeHotkey == "ctrl+shift+v" {
		openLabel = "打开拾笺 (Ctrl+Shift+V)"
	}
	pauseLabel := "暂停隐私记录"
	if settings.Paused {
		pauseLabel = "恢复剪贴板记录"
	}
	autoFlags := uint32(mfString)
	if settings.AutoStart {
		autoFlags |= mfChecked
	}

	appendMenuItem(menu, mfString, cmdOpen, openLabel)
	appendMenuItem(menu, mfSeparator, 0, "")
	appendMenuItem(menu, mfString, cmdPause, pauseLabel)
	appendMenuItem(menu, autoFlags, cmdAutoStart, "开机自动启动")
	appendMenuItem(menu, mfSeparator, 0, "")
	appendMenuItem(menu, mfString, cmdQuit, "完全退出拾笺")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(c.hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		tpmRightButton|tpmReturnCmd|tpmBottomAlign|tpmLeftAlign,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		c.hwnd,
		0,
	)
	procPostMessageW.Call(c.hwnd, wmNull, 0, 0)

	switch cmd {
	case cmdOpen:
		c.Show()
	case cmdPause:
		_, _ = c.core.UpdateSettings(map[string]any{"paused": !settings.Paused})
	case cmdAutoStart:
		_, _ = c.core.UpdateSettings(map[string]any{"auto_start": !settings.AutoStart})
	case cmdQuit:
		c.Quit()
	}
}

func wndProcBridge(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	c := activeController
	if c == nil {
		return 0
	}

	switch msg {
	case wmClose:
		if !c.quitting && c.core.Store.GetSettings().CloseToTray {
			c.Hide()
			return 0
		}
		c.quitting = true
		c.Cleanup()
	case wmDestroy:
		c.Cleanup()
	case wmGetMinMaxInfo:
		mmi := (*minMaxInfo)(unsafe.Pointer(lParam))
		mmi.MinTrackSize.X = 680
		mmi.MinTrackSize.Y = 480
		return 0
	case wmHotkey:
		if wParam == 1 {
			c.ToggleVisible()
			return 0
		}
	case wmAppTray:
		event := uint32(lParam & 0xFFFF)
		switch event {
		case wmLButtonUp, wmLButtonDblClk:
			c.ToggleVisible()
			return 0
		case wmRButtonUp, wmContextMenu:
			c.showTrayContextMenu()
			return 0
		}
	}

	r, _, _ := procCallWindowProcW.Call(c.origWndProc, hwnd, uintptr(msg), wParam, lParam)
	return r
}
