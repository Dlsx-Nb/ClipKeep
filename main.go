//go:build windows

package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"clipkeep/internal/clipkeep"
	"github.com/jchv/go-webview2"
)

//go:embed web/*
var embeddedWeb embed.FS

//go:embed assets/clipkeep.ico
var iconNormalBytes []byte

//go:embed assets/clipkeep_paused.ico
var iconPausedBytes []byte

type runtimeInfo struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

func tryWakeExisting(runtimeFile string) bool {
	raw, err := os.ReadFile(runtimeFile)
	if err != nil {
		return false
	}
	var info runtimeInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.Port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", info.Port), 600*time.Millisecond)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(800 * time.Millisecond))
	req := "POST /api/window/show HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}"
	if _, err := conn.Write([]byte(req)); err != nil {
		return false
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	return err == nil && strings.Contains(line, " 200 ")
}

func writeRuntimeInfo(runtimeFile string, port int) {
	raw, _ := json.Marshal(runtimeInfo{Port: port, PID: os.Getpid()})
	_ = os.WriteFile(runtimeFile, raw, 0o644)
}

func main() {
	runtime.LockOSThread()

	startMinimized := flag.Bool("minimized", false, "启动时最小化到系统托盘")
	webOnly := flag.Bool("web", false, "仅启动本地 Web 调试模式")
	portFlag := flag.Int("port", 0, "指定本地监听端口")
	flag.Parse()

	clipkeep.EnableHighDPI()

	stateDir := clipkeep.AppStateDir()
	_ = os.MkdirAll(stateDir, 0o755)
	runtimeFile := filepath.Join(stateDir, "runtime.json")

	// 单实例保护：已有拾笺运行时直接唤醒已有窗口
	if !*webOnly && tryWakeExisting(runtimeFile) {
		return
	}

	dataDir := clipkeep.ResolveDataDir()
	_ = os.MkdirAll(dataDir, 0o755)

	store, err := clipkeep.NewStore(dataDir)
	if err != nil {
		return
	}
	core := clipkeep.NewAppCore(store)

	webSubFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return
	}

	preferredPort := *portFlag
	if preferredPort <= 0 {
		preferredPort = 18765
	}
	srv, port, err := clipkeep.StartHTTPServer(core, webSubFS, preferredPort)
	if err != nil {
		return
	}
	defer func() {
		_ = srv.Close()
		_ = os.Remove(runtimeFile)
	}()

	writeRuntimeInfo(runtimeFile, port)
	url := fmt.Sprintf("http://127.0.0.1:%d", port)

	core.OnOpenDataDir = func() {
		clipkeep.OpenFolderInExplorer(store.DataDir)
	}

	core.Monitor.Start()
	defer core.Monitor.Stop()

	if *webOnly {
		fmt.Printf("CLIPKEEP_READY %s\n", url)
		select {}
	}

	// 将 WebView2 运行缓存定向至固定应用状态目录，保持用户自定义数据文件夹纯净
	webviewDataPath := filepath.Join(stateDir, "webview2")
	_ = os.MkdirAll(webviewDataPath, 0o755)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  webviewDataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  "拾笺 · 持久剪贴板",
			Width:  980,
			Height: 680,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		return
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	ctrl := clipkeep.AttachNativeWindow(
		hwnd,
		core,
		iconNormalBytes,
		iconPausedBytes,
		*startMinimized,
		func() {
			core.Monitor.Stop()
		},
	)
	defer ctrl.Cleanup()

	core.OnShowWindow = func() {
		w.Dispatch(func() {
			ctrl.Show()
		})
	}
	core.OnHideWindow = func() {
		w.Dispatch(func() {
			ctrl.Hide()
		})
	}
	core.OnBrowseFolder = func() (string, bool) {
		return clipkeep.BrowseForFolder(hwnd, "请选择「拾笺」剪贴板数据存储文件夹")
	}
	core.OnSettingsChanged = func(s clipkeep.Settings) {
		w.Dispatch(func() {
			ctrl.SetAlwaysOnTop(s.AlwaysOnTop)
			ctrl.ApplyHotkey(s.Hotkey)
			ctrl.RefreshTray()
		})
	}

	w.Navigate(url)
	w.Run()
}
