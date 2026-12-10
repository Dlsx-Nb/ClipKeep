package clipkeep

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EventBroadcaster SSE 实时事件广播器。
type EventBroadcaster struct {
	mu      sync.Mutex
	clients map[chan string]struct{}
}

func NewEventBroadcaster() *EventBroadcaster {
	return &EventBroadcaster{clients: make(map[chan string]struct{})}
}

func (b *EventBroadcaster) Subscribe() chan string {
	ch := make(chan string, 32)
	b.mu.Lock()
	b.clients[ch] = struct{}{}
	b.mu.Unlock()
	return ch
}

func (b *EventBroadcaster) Unsubscribe(ch chan string) {
	b.mu.Lock()
	delete(b.clients, ch)
	b.mu.Unlock()
}

func (b *EventBroadcaster) Publish(event string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	msg := fmt.Sprintf("event: %s\ndata: %s\n\n", event, string(raw))
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.clients {
		select {
		case ch <- msg:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- msg:
			default:
			}
		}
	}
}

// AppCore 协调持久化、监听、事件推送与原生窗口动作。
type AppCore struct {
	Store       *Store
	Broadcaster *EventBroadcaster
	Monitor     *ClipboardMonitor

	mu           sync.RWMutex
	activeHotkey string

	OnSettingsChanged func(Settings)
	OnShowWindow      func()
	OnHideWindow      func()
	OnOpenDataDir     func()
	OnBrowseFolder    func() (string, bool)
}

func NewAppCore(store *Store) *AppCore {
	core := &AppCore{
		Store:        store,
		Broadcaster:  NewEventBroadcaster(),
		activeHotkey: store.GetSettings().Hotkey,
	}
	core.Monitor = NewClipboardMonitor(
		store.ImagesDir,
		core.handleCaptured,
		func() bool { return store.GetSettings().Paused },
	)
	return core
}

func (c *AppCore) SetActiveHotkey(hk string) {
	c.mu.Lock()
	c.activeHotkey = hk
	c.mu.Unlock()
}

func (c *AppCore) GetSettingsWithRuntime() Settings {
	s := c.Store.GetSettings()
	c.mu.RLock()
	s.ActiveHotkey = c.activeHotkey
	c.mu.RUnlock()
	return s
}

func (c *AppCore) UpdateSettings(patch map[string]any) (Settings, error) {
	updated, err := c.Store.UpdateSettings(patch)
	if err != nil {
		return updated, err
	}
	if c.OnSettingsChanged != nil {
		c.OnSettingsChanged(updated)
	}
	res := c.GetSettingsWithRuntime()
	c.Broadcaster.Publish("settings", res)
	return res, nil
}

func (c *AppCore) handleCaptured(snap *Snapshot) {
	item, isNew := c.Store.AddItem(
		snap.ItemType,
		snap.Content,
		snap.ContentHash,
		snap.SourceApp,
		snap.WindowTitle,
		snap.ImagePath,
		snap.Metadata,
	)
	c.Broadcaster.Publish("clip", map[string]any{"item": item, "is_new": isNew})
}

func (c *AppCore) CopyItem(id int64, plain bool) map[string]any {
	item, ok := c.Store.GetItem(id)
	if !ok {
		return map[string]any{"ok": false, "error": "记录不存在"}
	}
	settings := c.Store.GetSettings()
	mode := "text"

	switch {
	case item.ItemType == "image" && item.ImagePath != "" && !plain:
		imgFile := filepath.Join(c.Store.ImagesDir, item.ImagePath)
		if !WriteImageToClipboard(imgFile) {
			return map[string]any{"ok": false, "error": "图片文件缺失或写入剪贴板失败"}
		}
		mode = "image"
	case item.ItemType == "files":
		var paths []string
		if err := json.Unmarshal([]byte(item.Content), &paths); err != nil {
			paths = []string{item.Content}
		}
		if plain {
			if !WriteTextToClipboard(strings.Join(paths, "\n")) {
				return map[string]any{"ok": false, "error": "写入剪贴板失败"}
			}
			mode = "plain_path"
		} else {
			wrote, m := WriteFilesToClipboard(paths)
			if !wrote {
				return map[string]any{"ok": false, "error": "文件写入剪贴板失败"}
			}
			mode = m
		}
	default:
		txt := item.Content
		if plain {
			txt = strings.TrimSpace(strings.ReplaceAll(txt, "\r\n", "\n"))
			mode = "plain"
		} else if settings.PlainTextTrim {
			txt = strings.TrimSpace(txt)
		}
		if !WriteTextToClipboard(txt) {
			return map[string]any{"ok": false, "error": "写入剪贴板失败"}
		}
	}

	c.Monitor.SuppressNext(item.ContentHash, 2500*time.Millisecond)
	updated, _ := c.Store.MarkCopied(id)
	c.Broadcaster.Publish("updated", map[string]any{"item": updated})

	if settings.HideOnCopy && c.OnHideWindow != nil {
		time.AfterFunc(160*time.Millisecond, c.OnHideWindow)
	}
	return map[string]any{"ok": true, "mode": mode, "item": updated}
}

/* ==================== 超轻量零依赖本地 HTTP/1.1 + SSE 服务 ==================== */
/* 剥离标准库 net/http（含 TLS / X.509 / HTTP2），为单文件 EXE 缩减约 4 MB 体积。 */

type LocalServer struct {
	ln     net.Listener
	core   *AppCore
	webFS  fs.FS
	closed chan struct{}
}

func (s *LocalServer) Close() error {
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	return s.ln.Close()
}

type miniReq struct {
	Method string
	Path   string
	Query  url.Values
	Body   []byte
}

func statusText(code int) string {
	switch code {
	case 200:
		return "OK"
	case 400:
		return "Bad Request"
	case 403:
		return "Forbidden"
	case 404:
		return "Not Found"
	case 405:
		return "Method Not Allowed"
	default:
		return "Internal Server Error"
	}
}

func writeResponse(w io.Writer, status int, contentType string, extraHeaders map[string]string, body []byte) {
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "HTTP/1.1 %d %s\r\n", status, statusText(status))
	if contentType != "" {
		fmt.Fprintf(&buf, "Content-Type: %s\r\n", contentType)
	}
	fmt.Fprintf(&buf, "Content-Length: %d\r\n", len(body))
	for k, v := range extraHeaders {
		fmt.Fprintf(&buf, "%s: %s\r\n", k, v)
	}
	buf.WriteString("Connection: close\r\n\r\n")
	_, _ = w.Write(buf.Bytes())
	if len(body) > 0 {
		_, _ = w.Write(body)
	}
}

func writeJSON(w io.Writer, status int, payload any) {
	raw, _ := json.Marshal(payload)
	writeResponse(w, status, "application/json; charset=utf-8", map[string]string{
		"Cache-Control": "no-store",
	}, raw)
}

func mimeForExt(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "application/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}

func parseMiniRequest(conn net.Conn) (*miniReq, error) {
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	br := bufio.NewReaderSize(conn, 8192)

	reqLine, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	reqLine = strings.TrimRight(reqLine, "\r\n")
	parts := strings.SplitN(reqLine, " ", 3)
	if len(parts) < 2 {
		return nil, io.ErrUnexpectedEOF
	}
	method := parts[0]
	target := parts[1]

	contentLen := 0
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if idx := strings.IndexByte(line, ':'); idx > 0 {
			k := strings.ToLower(strings.TrimSpace(line[:idx]))
			if k == "content-length" {
				if n, err := strconv.Atoi(strings.TrimSpace(line[idx+1:])); err == nil && n > 0 {
					contentLen = n
				}
			}
		}
	}

	if contentLen > 50*1024*1024 {
		return nil, fmt.Errorf("body too large")
	}
	var body []byte
	if contentLen > 0 {
		body = make([]byte, contentLen)
		if _, err := io.ReadFull(br, body); err != nil {
			return nil, err
		}
	}

	u, err := url.ParseRequestURI(target)
	if err != nil {
		return nil, err
	}
	return &miniReq{
		Method: method,
		Path:   u.Path,
		Query:  u.Query(),
		Body:   body,
	}, nil
}

func (s *LocalServer) serveConn(conn net.Conn) {
	defer conn.Close()

	req, err := parseMiniRequest(conn)
	if err != nil {
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	// 1. SSE 长连接事件流
	if req.Path == "/api/events" {
		s.serveSSE(conn)
		return
	}

	s.route(conn, req)
}

func (s *LocalServer) serveSSE(conn net.Conn) {
	header := "HTTP/1.1 200 OK\r\n" +
		"Content-Type: text/event-stream; charset=utf-8\r\n" +
		"Cache-Control: no-cache\r\n" +
		"Connection: keep-alive\r\n\r\n" +
		"event: ready\ndata: {\"ok\": true}\n\n"
	if _, err := conn.Write([]byte(header)); err != nil {
		return
	}

	ch := s.core.Broadcaster.Subscribe()
	defer s.core.Broadcaster.Unsubscribe(ch)

	// 监听对端关闭
	disconnected := make(chan struct{})
	go func() {
		buf := make([]byte, 16)
		for {
			if _, err := conn.Read(buf); err != nil {
				close(disconnected)
				return
			}
		}
	}()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-s.closed:
			return
		case <-disconnected:
			return
		case msg := <-ch:
			if _, err := conn.Write([]byte(msg)); err != nil {
				return
			}
		case <-heartbeat.C:
			if _, err := conn.Write([]byte(": heartbeat\n\n")); err != nil {
				return
			}
		}
	}
}

func decodeJSON(body []byte, dst any) error {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return nil
	}
	return json.Unmarshal(trimmed, dst)
}

func (s *LocalServer) route(w io.Writer, req *miniReq) {
	core := s.core
	p := req.Path

	switch {
	case p == "/api/items":
		switch req.Method {
		case "GET":
			qs := req.Query
			q := qs.Get("q")
			t := qs.Get("type")
			if t == "" {
				t = "all"
			}
			dateFrom := qs.Get("date_from")
			dateTo := qs.Get("date_to")
			limit, _ := strconv.Atoi(qs.Get("limit"))
			if limit <= 0 {
				limit = 120
			}
			if limit > 500 {
				limit = 500
			}
			offset, _ := strconv.Atoi(qs.Get("offset"))
			if offset < 0 {
				offset = 0
			}
			items, total := core.Store.ListItems(q, t, dateFrom, dateTo, limit, offset)
			writeJSON(w, 200, map[string]any{
				"items":  items,
				"total":  total,
				"limit":  limit,
				"offset": offset,
			})
		case "POST":
			var body struct {
				Content string `json:"content"`
				Note    string `json:"note"`
			}
			if err := decodeJSON(req.Body, &body); err != nil || strings.TrimSpace(body.Content) == "" {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "内容不能为空"})
				return
			}
			itemType, meta := ClassifyText(body.Content)
			h := hashString("text:", body.Content)
			item, isNew := core.Store.AddItem(itemType, body.Content, h, "手动记录", "", "", meta)
			if strings.TrimSpace(body.Note) != "" {
				if updated, ok := core.Store.UpdateNote(item.ID, body.Note); ok {
					item = updated
				}
			}
			core.Broadcaster.Publish("clip", map[string]any{"item": item, "is_new": isNew})
			writeJSON(w, 200, map[string]any{"ok": true, "item": item})
		default:
			writeResponse(w, 405, "text/plain; charset=utf-8", nil, []byte("method not allowed"))
		}

	case strings.HasPrefix(p, "/api/items/"):
		rest := strings.TrimPrefix(p, "/api/items/")
		parts := strings.Split(strings.Trim(rest, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			writeResponse(w, 404, "text/plain", nil, []byte("not found"))
			return
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "无效 ID"})
			return
		}
		if len(parts) == 1 && req.Method == "DELETE" {
			if core.Store.DeleteItem(id) {
				core.Broadcaster.Publish("deleted", map[string]any{"id": id})
				writeJSON(w, 200, map[string]any{"ok": true})
			} else {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "记录不存在"})
			}
			return
		}
		if len(parts) == 2 && req.Method == "POST" {
			switch parts[1] {
			case "copy":
				var body struct {
					Plain bool `json:"plain"`
				}
				_ = decodeJSON(req.Body, &body)
				res := core.CopyItem(id, body.Plain)
				status := 200
				if ok, _ := res["ok"].(bool); !ok {
					status = 400
				}
				writeJSON(w, status, res)
				return
			case "pin":
				item, ok := core.Store.TogglePin(id)
				if !ok {
					writeJSON(w, 404, map[string]any{"ok": false, "error": "记录不存在"})
					return
				}
				core.Broadcaster.Publish("updated", map[string]any{"item": item})
				writeJSON(w, 200, map[string]any{"ok": true, "item": item})
				return
			case "note":
				var body struct {
					Note string `json:"note"`
				}
				_ = decodeJSON(req.Body, &body)
				item, ok := core.Store.UpdateNote(id, body.Note)
				if !ok {
					writeJSON(w, 404, map[string]any{"ok": false, "error": "记录不存在"})
					return
				}
				core.Broadcaster.Publish("updated", map[string]any{"item": item})
				writeJSON(w, 200, map[string]any{"ok": true, "item": item})
				return
			case "content":
				var body struct {
					Content string `json:"content"`
				}
				_ = decodeJSON(req.Body, &body)
				if strings.TrimSpace(body.Content) == "" {
					writeJSON(w, 400, map[string]any{"ok": false, "error": "内容不能为空"})
					return
				}
				item, ok := core.Store.UpdateContent(id, body.Content)
				if !ok {
					writeJSON(w, 400, map[string]any{"ok": false, "error": "该记录不支持编辑"})
					return
				}
				core.Broadcaster.Publish("updated", map[string]any{"item": item})
				writeJSON(w, 200, map[string]any{"ok": true, "item": item})
				return
			}
		}
		writeResponse(w, 404, "text/plain", nil, []byte("not found"))

	case p == "/api/stats":
		writeJSON(w, 200, core.Store.GetStats())

	case p == "/api/dates":
		t := req.Query.Get("type")
		if t == "" {
			t = "all"
		}
		writeJSON(w, 200, map[string]any{"dates": core.Store.GetActiveDates(t)})

	case p == "/api/settings":
		switch req.Method {
		case "GET":
			writeJSON(w, 200, core.GetSettingsWithRuntime())
		case "PATCH":
			var patch map[string]any
			if err := decodeJSON(req.Body, &patch); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "参数无效"})
				return
			}
			updated, err := core.UpdateSettings(patch)
			if err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			writeJSON(w, 200, map[string]any{"ok": true, "settings": updated})
		default:
			writeResponse(w, 405, "text/plain", nil, []byte("method not allowed"))
		}

	case p == "/api/clear":
		deleted := core.Store.ClearUnpinned()
		core.Broadcaster.Publish("refresh", map[string]any{"reason": "clear"})
		writeJSON(w, 200, map[string]any{"ok": true, "deleted": deleted})

	case p == "/api/backup/export":
		backup := core.Store.ExportBackup()
		raw, _ := json.MarshalIndent(backup, "", "  ")
		filename := fmt.Sprintf("clipkeep-backup-%s.json", time.Now().Format("20060102-150405"))
		writeResponse(w, 200, "application/json; charset=utf-8", map[string]string{
			"Content-Disposition": fmt.Sprintf(`attachment; filename="%s"`, filename),
		}, raw)

	case p == "/api/backup/import":
		imported, skipped, err := core.Store.ImportBackup(req.Body)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		core.Broadcaster.Publish("refresh", map[string]any{"reason": "import"})
		writeJSON(w, 200, map[string]any{"ok": true, "imported": imported, "skipped": skipped})

	case p == "/api/window/show":
		if core.OnShowWindow != nil {
			core.OnShowWindow()
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case p == "/api/window/hide":
		if core.OnHideWindow != nil {
			core.OnHideWindow()
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case p == "/api/open-data-dir":
		if core.OnOpenDataDir != nil {
			core.OnOpenDataDir()
		}
		writeJSON(w, 200, map[string]any{"ok": true})

	case p == "/api/storage":
		writeJSON(w, 200, core.Store.GetStorageInfo())

	case p == "/api/storage/browse":
		if req.Method != "POST" {
			writeResponse(w, 405, "text/plain", nil, []byte("method not allowed"))
			return
		}
		var chosen string
		var ok bool
		if core.OnBrowseFolder != nil {
			chosen, ok = core.OnBrowseFolder()
		} else {
			chosen, ok = BrowseForFolder(0, "请选择「拾笺」剪贴板数据存储文件夹")
		}
		if !ok || strings.TrimSpace(chosen) == "" {
			writeJSON(w, 200, map[string]any{"ok": true, "cancelled": true})
			return
		}
		normalized, autoSubdir, err := NormalizeStorageTarget(chosen)
		if err != nil {
			normalized = chosen
		}
		writeJSON(w, 200, map[string]any{
			"ok":          true,
			"cancelled":   false,
			"path":        normalized,
			"auto_subdir": autoSubdir,
		})

	case p == "/api/storage/path":
		if req.Method != "POST" {
			writeResponse(w, 405, "text/plain", nil, []byte("method not allowed"))
			return
		}
		var body struct {
			Path         string `json:"path"`
			Migrate      bool   `json:"migrate"`
			ResetDefault bool   `json:"reset_default"`
		}
		if err := decodeJSON(req.Body, &body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "参数格式错误"})
			return
		}
		target := strings.TrimSpace(body.Path)
		if body.ResetDefault {
			target = DefaultDataDir()
		}
		migrated, autoSubdir, err := core.Store.SwitchDataDir(target, body.Migrate)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		core.Monitor.SetImagesDir(core.Store.ImagesDir)
		if body.ResetDefault || strings.EqualFold(filepath.Clean(core.Store.DataDir), filepath.Clean(DefaultDataDir())) {
			_ = SaveCustomDataDir("")
		} else {
			_ = SaveCustomDataDir(core.Store.DataDir)
		}
		core.Broadcaster.Publish("refresh", map[string]any{"reason": "storage_changed"})
		info := core.Store.GetStorageInfo()
		info["ok"] = true
		info["migrated"] = migrated
		info["auto_subdir"] = autoSubdir
		writeJSON(w, 200, info)

	case strings.HasPrefix(p, "/images/"):
		name := filepath.Base(strings.TrimPrefix(p, "/images/"))
		data, err := os.ReadFile(filepath.Join(core.Store.ImagesDir, name))
		if err != nil {
			writeResponse(w, 404, "text/plain", nil, []byte("not found"))
			return
		}
		writeResponse(w, 200, mimeForExt(name), map[string]string{
			"Cache-Control": "public, max-age=86400",
		}, data)

	default:
		rel := strings.TrimPrefix(path.Clean("/"+p), "/")
		if rel == "" {
			rel = "index.html"
		}
		data, err := fs.ReadFile(s.webFS, rel)
		if err != nil {
			writeResponse(w, 404, "text/plain", nil, []byte("not found"))
			return
		}
		writeResponse(w, 200, mimeForExt(rel), map[string]string{
			"Cache-Control": "no-cache",
		}, data)
	}
}

// StartHTTPServer 启动绑定在 127.0.0.1 的超轻量本地 HTTP/1.1 + SSE 服务。
func StartHTTPServer(core *AppCore, webFS fs.FS, preferredPort int) (*LocalServer, int, error) {
	var ln net.Listener
	var err error
	if preferredPort > 0 {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", preferredPort))
	}
	if ln == nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, 0, err
		}
	}
	port := ln.Addr().(*net.TCPAddr).Port
	srv := &LocalServer{
		ln:     ln,
		core:   core,
		webFS:  webFS,
		closed: make(chan struct{}),
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go srv.serveConn(conn)
		}
	}()
	return srv, port, nil
}
