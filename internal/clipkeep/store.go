package clipkeep

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ClipItem 单条持久剪贴板记录。
type ClipItem struct {
	ID          int64          `json:"id"`
	ItemType    string         `json:"item_type"`
	Content     string         `json:"content"`
	Preview     string         `json:"preview"`
	ImagePath   string         `json:"image_path,omitempty"`
	ImageURL    string         `json:"image_url,omitempty"`
	ContentHash string         `json:"content_hash"`
	SourceApp   string         `json:"source_app"`
	WindowTitle string         `json:"window_title"`
	Note        string         `json:"note"`
	Pinned      bool           `json:"pinned"`
	CopyCount   int            `json:"copy_count"`
	Metadata    map[string]any `json:"metadata"`
	CreatedAt   float64        `json:"created_at"`
	UpdatedAt   float64        `json:"updated_at"`
}

// Settings 应用持久化配置。
type Settings struct {
	Theme         string `json:"theme"`
	Paused        bool   `json:"paused"`
	HideOnCopy    bool   `json:"hide_on_copy"`
	CloseToTray   bool   `json:"close_to_tray"`
	AlwaysOnTop   bool   `json:"always_on_top"`
	Hotkey        string `json:"hotkey"`
	ActiveHotkey  string `json:"active_hotkey,omitempty"`
	MaxHistory    int    `json:"max_history"`
	AutoStart     bool   `json:"auto_start"`
	Deduplicate   bool   `json:"deduplicate"`
	PlainTextTrim bool   `json:"plain_text_trim"`
}

// DefaultSettings 返回默认配置。
func DefaultSettings() Settings {
	return Settings{
		Theme:         "light",
		Paused:        false,
		HideOnCopy:    false,
		CloseToTray:   true,
		AlwaysOnTop:   false,
		Hotkey:        "alt+v",
		MaxHistory:    0,
		AutoStart:     false,
		Deduplicate:   true,
		PlainTextTrim: false,
	}
}

type persistedDB struct {
	NextID int64      `json:"next_id"`
	Items  []ClipItem `json:"items"`
}

// Store 线程安全的原子持久化存储引擎。
type Store struct {
	mu           sync.RWMutex
	DataDir      string
	ImagesDir    string
	dbFile       string
	settingsFile string
	nextID       int64
	items        []ClipItem
	settings     Settings
}

type storagePointer struct {
	CustomDataDir string `json:"custom_data_dir"`
}

// DefaultDataDir 返回默认持久化数据目录（便携模式优先，否则 %LocalAppData%\ClipKeep）。
func DefaultDataDir() string {
	exe, err := os.Executable()
	if err == nil {
		exeDir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(exeDir, "portable.txt")); err == nil {
			return filepath.Join(exeDir, "data")
		}
		if fi, err := os.Stat(filepath.Join(exeDir, "data")); err == nil && fi.IsDir() {
			return filepath.Join(exeDir, "data")
		}
	}
	if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
		return filepath.Join(localAppData, "ClipKeep")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".clipkeep")
	}
	return "data"
}

// AppStateDir 返回固定的引导状态目录（存放 runtime.json、webview2 缓存和 storage.json 路径指针）。
func AppStateDir() string {
	return DefaultDataDir()
}

func storagePointerFile() string {
	return filepath.Join(AppStateDir(), "storage.json")
}

// LoadCustomDataDir 读取用户自定义的存储路径（若未配置返回空串）。
func LoadCustomDataDir() string {
	raw, err := os.ReadFile(storagePointerFile())
	if err != nil || len(raw) == 0 {
		return ""
	}
	var ptr storagePointer
	if err := json.Unmarshal(raw, &ptr); err != nil {
		return ""
	}
	return strings.TrimSpace(ptr.CustomDataDir)
}

// SaveCustomDataDir 保存（或清空恢复默认）自定义存储路径指针。
func SaveCustomDataDir(dir string) error {
	stateDir := AppStateDir()
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		return err
	}
	clean := strings.TrimSpace(dir)
	if clean != "" {
		clean = filepath.Clean(clean)
	}
	raw, err := json.MarshalIndent(storagePointer{CustomDataDir: clean}, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(storagePointerFile(), raw)
}

// ResolveDataDir 确定最终数据目录：优先采用用户自定义路径，其次便携/默认路径。
func ResolveDataDir() string {
	if custom := LoadCustomDataDir(); custom != "" {
		if err := os.MkdirAll(custom, 0o755); err == nil {
			return custom
		}
	}
	return DefaultDataDir()
}

// NewStore 初始化并加载本地持久化数据。
func NewStore(dataDir string) (*Store, error) {
	if dataDir == "" {
		dataDir = ResolveDataDir()
	}
	imagesDir := filepath.Join(dataDir, "images")
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		DataDir:      dataDir,
		ImagesDir:    imagesDir,
		dbFile:       filepath.Join(dataDir, "items.json"),
		settingsFile: filepath.Join(dataDir, "settings.json"),
		nextID:       1,
		items:        make([]ClipItem, 0, 64),
		settings:     DefaultSettings(),
	}
	s.loadDB()
	s.loadSettings()
	return s, nil
}

func atomicWriteFile(path string, data []byte) error {
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	_ = f.Sync()
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	// Windows 下 os.Rename 在目标存在时也能覆盖（Go 1.5+ MoveFileExW MOVEFILE_REPLACE_EXISTING）
	return os.Rename(tmp, path)
}

func (s *Store) loadDB() {
	raw, err := os.ReadFile(s.dbFile)
	if err != nil || len(raw) == 0 {
		return
	}
	var p persistedDB
	if err := json.Unmarshal(raw, &p); err != nil {
		return
	}
	s.nextID = p.NextID
	var maxID int64
	for i := range p.Items {
		if p.Items[i].ID > maxID {
			maxID = p.Items[i].ID
		}
		if p.Items[i].Metadata == nil {
			p.Items[i].Metadata = map[string]any{}
		}
		if p.Items[i].ImagePath != "" {
			p.Items[i].ImageURL = "/images/" + p.Items[i].ImagePath
		}
	}
	if s.nextID <= maxID {
		s.nextID = maxID + 1
	}
	s.items = p.Items
}

func (s *Store) saveDBLocked() error {
	p := persistedDB{
		NextID: s.nextID,
		Items:  s.items,
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return atomicWriteFile(s.dbFile, data)
}

func (s *Store) loadSettings() {
	cfg := DefaultSettings()
	if raw, err := os.ReadFile(s.settingsFile); err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &cfg)
	}
	cfg.AutoStart = GetAutoStartStatus()
	s.settings = cfg
}

func (s *Store) GetSettings() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *Store) UpdateSettings(patch map[string]any) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if v, ok := patch["theme"].(string); ok && (v == "light" || v == "dark") {
		s.settings.Theme = v
	}
	if v, ok := patch["paused"].(bool); ok {
		s.settings.Paused = v
	}
	if v, ok := patch["hide_on_copy"].(bool); ok {
		s.settings.HideOnCopy = v
	}
	if v, ok := patch["close_to_tray"].(bool); ok {
		s.settings.CloseToTray = v
	}
	if v, ok := patch["always_on_top"].(bool); ok {
		s.settings.AlwaysOnTop = v
	}
	if v, ok := patch["hotkey"].(string); ok {
		s.settings.Hotkey = v
	}
	if v, ok := patch["max_history"].(float64); ok {
		s.settings.MaxHistory = int(v)
	}
	if v, ok := patch["deduplicate"].(bool); ok {
		s.settings.Deduplicate = v
	}
	if v, ok := patch["plain_text_trim"].(bool); ok {
		s.settings.PlainTextTrim = v
	}
	if v, ok := patch["auto_start"].(bool); ok {
		if err := SetAutoStart(v); err == nil {
			s.settings.AutoStart = GetAutoStartStatus()
		}
	}

	raw, err := json.MarshalIndent(s.settings, "", "  ")
	if err == nil {
		_ = atomicWriteFile(s.settingsFile, raw)
	}
	return s.settings, nil
}

func makePreview(itemType, content string, meta map[string]any) string {
	switch itemType {
	case "image":
		w, _ := meta["width"]
		h, _ := meta["height"]
		if w != nil && h != nil {
			return fmt.Sprintf("图片截图 (%v × %v)", w, h)
		}
		return "图片内容"
	case "files":
		var paths []string
		if err := json.Unmarshal([]byte(content), &paths); err == nil && len(paths) > 0 {
			limit := len(paths)
			if limit > 3 {
				limit = 3
			}
			names := make([]string, 0, limit)
			for _, p := range paths[:limit] {
				base := filepath.Base(p)
				if base == "" || base == "." {
					base = p
				}
				names = append(names, base)
			}
			res := strings.Join(names, "、")
			if len(paths) > 3 {
				res += fmt.Sprintf(" 等 %d 项", len(paths))
			}
			return res
		}
	}
	clean := strings.TrimSpace(strings.ReplaceAll(content, "\r\n", "\n"))
	runes := []rune(clean)
	if len(runes) > 400 {
		return string(runes[:400])
	}
	return clean
}

func hashString(prefix, content string) string {
	return sha256Hex([]byte(prefix + content))
}

func cloneItem(it ClipItem) ClipItem {
	cp := it
	if it.ImagePath != "" {
		cp.ImageURL = "/images/" + it.ImagePath
	}
	if it.Metadata != nil {
		m := make(map[string]any, len(it.Metadata))
		for k, v := range it.Metadata {
			m[k] = v
		}
		cp.Metadata = m
	} else {
		cp.Metadata = map[string]any{}
	}
	return cp
}

// AddItem 写入一条新剪贴板记录，返回 (item, isNew)。
func (s *Store) AddItem(itemType, content, contentHash, sourceApp, windowTitle, imagePath string, metadata map[string]any) (ClipItem, bool) {
	now := float64(time.Now().UnixNano()) / 1e9
	if metadata == nil {
		metadata = map[string]any{}
	}
	if sourceApp == "" {
		sourceApp = "系统剪贴板"
	}
	preview := makePreview(itemType, content, metadata)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.settings.Deduplicate {
		for i := range s.items {
			if s.items[i].ContentHash == contentHash {
				s.items[i].UpdatedAt = now
				s.items[i].CopyCount++
				if sourceApp != "" {
					s.items[i].SourceApp = sourceApp
				}
				if windowTitle != "" {
					s.items[i].WindowTitle = windowTitle
				}
				_ = s.saveDBLocked()
				return cloneItem(s.items[i]), false
			}
		}
	}

	item := ClipItem{
		ID:          s.nextID,
		ItemType:    itemType,
		Content:     content,
		Preview:     preview,
		ImagePath:   imagePath,
		ContentHash: contentHash,
		SourceApp:   sourceApp,
		WindowTitle: windowTitle,
		Note:        "",
		Pinned:      false,
		CopyCount:   1,
		Metadata:    metadata,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	s.nextID++
	s.items = append(s.items, item)

	if s.settings.MaxHistory > 0 {
		s.trimUnpinnedLocked(s.settings.MaxHistory)
	}
	_ = s.saveDBLocked()
	return cloneItem(item), true
}

func (s *Store) trimUnpinnedLocked(maxHistory int) {
	unpinnedIdx := make([]int, 0)
	for i := range s.items {
		if !s.items[i].Pinned {
			unpinnedIdx = append(unpinnedIdx, i)
		}
	}
	if len(unpinnedIdx) <= maxHistory {
		return
	}
	sort.Slice(unpinnedIdx, func(a, b int) bool {
		return s.items[unpinnedIdx[a]].UpdatedAt > s.items[unpinnedIdx[b]].UpdatedAt
	})
	removeSet := make(map[int]struct{}, len(unpinnedIdx)-maxHistory)
	removedImages := make([]string, 0)
	for _, idx := range unpinnedIdx[maxHistory:] {
		removeSet[idx] = struct{}{}
		if s.items[idx].ImagePath != "" {
			removedImages = append(removedImages, s.items[idx].ImagePath)
		}
	}
	kept := make([]ClipItem, 0, len(s.items)-len(removeSet))
	for i, it := range s.items {
		if _, drop := removeSet[i]; !drop {
			kept = append(kept, it)
		}
	}
	s.items = kept
	for _, img := range removedImages {
		s.cleanupImageIfUnusedLocked(img)
	}
}

func (s *Store) cleanupImageIfUnusedLocked(imgName string) {
	if imgName == "" {
		return
	}
	for i := range s.items {
		if s.items[i].ImagePath == imgName {
			return
		}
	}
	_ = os.Remove(filepath.Join(s.ImagesDir, imgName))
}

func (s *Store) GetItem(id int64) (ClipItem, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := range s.items {
		if s.items[i].ID == id {
			return cloneItem(s.items[i]), true
		}
	}
	return ClipItem{}, false
}

// parseLocalDateBounds 将 YYYY-MM-DD 解析为本地时区起止时间戳（秒）。
func parseLocalDateBounds(dateFrom, dateTo string) (float64, float64, bool, bool) {
	loc := time.Local
	var startTS, endTS float64
	var hasStart, hasEnd bool
	if f := strings.TrimSpace(dateFrom); f != "" {
		if t, err := time.ParseInLocation("2006-01-02", f, loc); err == nil {
			startTS = float64(t.Unix())
			hasStart = true
		}
	}
	if to := strings.TrimSpace(dateTo); to != "" {
		if t, err := time.ParseInLocation("2006-01-02", to, loc); err == nil {
			// 包含结束当天整天（直到次日 00:00:00 之前）
			endTS = float64(t.AddDate(0, 0, 1).Unix())
			hasEnd = true
		}
	}
	return startTS, endTS, hasStart, hasEnd
}

// ListItems 过滤（关键词、类型、日期区间）、排序并分页返回历史记录。
func (s *Store) ListItems(q, itemType, dateFrom, dateTo string, limit, offset int) ([]ClipItem, int) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	query := strings.ToLower(strings.TrimSpace(q))
	startTS, endTS, hasStart, hasEnd := parseLocalDateBounds(dateFrom, dateTo)
	filtered := make([]ClipItem, 0, len(s.items))

	for i := range s.items {
		it := s.items[i]
		if itemType == "pinned" {
			if !it.Pinned {
				continue
			}
		} else if itemType != "" && itemType != "all" {
			if it.ItemType != itemType {
				continue
			}
		}

		if hasStart && it.UpdatedAt < startTS {
			continue
		}
		if hasEnd && it.UpdatedAt >= endTS {
			continue
		}

		if query != "" {
			matched := strings.Contains(strings.ToLower(it.Content), query) ||
				strings.Contains(strings.ToLower(it.Note), query) ||
				strings.Contains(strings.ToLower(it.SourceApp), query) ||
				strings.Contains(strings.ToLower(it.Preview), query) ||
				strings.Contains(strings.ToLower(it.WindowTitle), query)
			if !matched {
				continue
			}
		}
		filtered = append(filtered, cloneItem(it))
	}

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].Pinned != filtered[j].Pinned {
			return filtered[i].Pinned
		}
		return filtered[i].UpdatedAt > filtered[j].UpdatedAt
	})

	total := len(filtered)
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []ClipItem{}, total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return filtered[offset:end], total
}

// GetActiveDates 返回每个有记录日期（YYYY-MM-DD）的条数，供迷你日历标注圆点。
func (s *Store) GetActiveDates(itemType string) map[string]int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	dates := make(map[string]int)
	for i := range s.items {
		it := s.items[i]
		if itemType == "pinned" {
			if !it.Pinned {
				continue
			}
		} else if itemType != "" && itemType != "all" {
			if it.ItemType != itemType {
				continue
			}
		}
		day := time.Unix(int64(it.UpdatedAt), 0).In(time.Local).Format("2006-01-02")
		dates[day]++
	}
	return dates
}

func (s *Store) TogglePin(id int64) (ClipItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Pinned = !s.items[i].Pinned
			_ = s.saveDBLocked()
			return cloneItem(s.items[i]), true
		}
	}
	return ClipItem{}, false
}

func (s *Store) UpdateNote(id int64, note string) (ClipItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := strings.TrimSpace(note)
	runes := []rune(clean)
	if len(runes) > 200 {
		clean = string(runes[:200])
	}
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].Note = clean
			_ = s.saveDBLocked()
			return cloneItem(s.items[i]), true
		}
	}
	return ClipItem{}, false
}

func (s *Store) UpdateContent(id int64, newContent string) (ClipItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			if s.items[i].ItemType == "image" || s.items[i].ItemType == "files" {
				return ClipItem{}, false
			}
			newType, meta := ClassifyText(newContent)
			s.items[i].ItemType = newType
			s.items[i].Content = newContent
			s.items[i].Preview = makePreview(newType, newContent, meta)
			s.items[i].ContentHash = hashString("text:", newContent)
			s.items[i].Metadata = meta
			s.items[i].UpdatedAt = float64(time.Now().UnixNano()) / 1e9
			_ = s.saveDBLocked()
			return cloneItem(s.items[i]), true
		}
	}
	return ClipItem{}, false
}

func (s *Store) MarkCopied(id int64) (ClipItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items[i].CopyCount++
			_ = s.saveDBLocked()
			return cloneItem(s.items[i]), true
		}
	}
	return ClipItem{}, false
}

func (s *Store) DeleteItem(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			img := s.items[i].ImagePath
			s.items = append(s.items[:i], s.items[i+1:]...)
			s.cleanupImageIfUnusedLocked(img)
			_ = s.saveDBLocked()
			return true
		}
	}
	return false
}

func (s *Store) ClearUnpinned() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]ClipItem, 0, len(s.items))
	removedImgs := make([]string, 0)
	deleted := 0
	for _, it := range s.items {
		if it.Pinned {
			kept = append(kept, it)
		} else {
			deleted++
			if it.ImagePath != "" {
				removedImgs = append(removedImgs, it.ImagePath)
			}
		}
	}
	s.items = kept
	for _, img := range removedImgs {
		s.cleanupImageIfUnusedLocked(img)
	}
	_ = s.saveDBLocked()
	return deleted
}

func (s *Store) GetStats() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	counts := map[string]int{
		"all":    len(s.items),
		"pinned": 0,
		"text":   0,
		"image":  0,
		"link":   0,
		"code":   0,
		"color":  0,
		"files":  0,
	}
	for i := range s.items {
		if s.items[i].Pinned {
			counts["pinned"]++
		}
		counts[s.items[i].ItemType]++
	}

	var storageBytes int64
	if fi, err := os.Stat(s.dbFile); err == nil {
		storageBytes += fi.Size()
	}
	if entries, err := os.ReadDir(s.ImagesDir); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil && !info.IsDir() {
				storageBytes += info.Size()
			}
		}
	}

	return map[string]any{
		"total":         counts["all"],
		"pinned":        counts["pinned"],
		"counts":        counts,
		"storage_bytes": storageBytes,
		"data_dir":      s.DataDir,
	}
}

// GetStorageInfo 返回当前与默认存储路径及占用状态。
func (s *Store) GetStorageInfo() map[string]any {
	s.mu.RLock()
	curDir := s.DataDir
	s.mu.RUnlock()

	defDir := DefaultDataDir()
	isCustom := !strings.EqualFold(filepath.Clean(curDir), filepath.Clean(defDir))
	return map[string]any{
		"data_dir":         curDir,
		"default_data_dir": defDir,
		"is_custom":        isCustom,
	}
}

func validateWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("无法创建目标目录：%v", err)
	}
	probe := filepath.Join(dir, ".clipkeep_write_test")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return fmt.Errorf("目标目录没有写入权限：%v", err)
	}
	_ = os.Remove(probe)
	return nil
}

func copyFileIfMissing(src, dst string) error {
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, raw, 0o644)
}

const dedicatedSubdirName = "拾笺数据"

// isDriveRoot 判断清理后的绝对路径是否为磁盘根目录（如 C:\、G:\）或 UNC 根目录。
func isDriveRoot(absClean string) bool {
	return filepath.Dir(absClean) == absClean
}

// isNonEmptyForeignDir 判断目标目录是否已存在、包含其他文件且并非已有的拾笺数据目录。
func isNonEmptyForeignDir(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "items.json")); err == nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return false
	}
	// 如果目录里只有本软件可能生成的临时/隐藏探针则不算外部文件
	for _, e := range entries {
		name := e.Name()
		if name == ".clipkeep_write_test" || strings.EqualFold(name, dedicatedSubdirName) {
			continue
		}
		return true
	}
	return false
}

// NormalizeStorageTarget 规范化用户选择的存储路径：
// - 自动修复如 "G:" 缺少反斜杠的盘符写法；
// - 若选择的是盘符根目录（如 G:\）或包含其他文件的非空外部目录（如桌面、文档），
//   自动在其下追加专属文件夹「拾笺数据」，避免污染根目录或已有文件。
func NormalizeStorageTarget(rawPath string) (string, bool, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return "", false, errors.New("存储路径不能为空")
	}
	// 兼容用户手输 "G:" 写法，避免 filepath.Abs 按当前盘工作目录解析出错
	if len(p) == 2 && p[1] == ':' && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) {
		p += `\`
	}
	absPath, err := filepath.Abs(p)
	if err != nil {
		return "", false, fmt.Errorf("路径格式无效：%v", err)
	}
	absPath = filepath.Clean(absPath)

	if isDriveRoot(absPath) || isNonEmptyForeignDir(absPath) {
		return filepath.Join(absPath, dedicatedSubdirName), true, nil
	}
	return absPath, false, nil
}

// SwitchDataDir 热切换持久化存储路径，支持无损迁移合并当前数据与图片。
// 返回 (迁移条数, 是否自动追加了专属子文件夹, 错误)。
func (s *Store) SwitchDataDir(targetDir string, migrate bool) (int, bool, error) {
	absTarget, autoSubdir, err := NormalizeStorageTarget(targetDir)
	if err != nil {
		return 0, false, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	oldDir := filepath.Clean(s.DataDir)
	if strings.EqualFold(absTarget, oldDir) {
		return 0, autoSubdir, errors.New("新路径与当前存储路径相同")
	}

	if err := validateWritableDir(absTarget); err != nil {
		return 0, autoSubdir, err
	}
	newImagesDir := filepath.Join(absTarget, "images")
	if err := os.MkdirAll(newImagesDir, 0o755); err != nil {
		return 0, autoSubdir, fmt.Errorf("无法创建图片目录：%v", err)
	}

	newDBFile := filepath.Join(absTarget, "items.json")
	newSettingsFile := filepath.Join(absTarget, "settings.json")

	migratedCount := 0
	if migrate {
		// 1. 无损拷贝全部图片文件到新目录
		if entries, err := os.ReadDir(s.ImagesDir); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				_ = copyFileIfMissing(
					filepath.Join(s.ImagesDir, e.Name()),
					filepath.Join(newImagesDir, e.Name()),
				)
			}
		}

		// 2. 如果目标目录已有旧 items.json，自动按 ContentHash 合并去重，绝不覆盖丢失任何一方数据
		merged := make([]ClipItem, 0, len(s.items))
		seen := make(map[string]struct{}, len(s.items))
		var maxID int64

		if raw, err := os.ReadFile(newDBFile); err == nil && len(raw) > 0 {
			var existing persistedDB
			if err := json.Unmarshal(raw, &existing); err == nil {
				for _, it := range existing.Items {
					if it.Metadata == nil {
						it.Metadata = map[string]any{}
					}
					if it.ImagePath != "" {
						it.ImageURL = "/images/" + it.ImagePath
					}
					merged = append(merged, it)
					seen[it.ContentHash] = struct{}{}
					if it.ID > maxID {
						maxID = it.ID
					}
				}
			}
		}

		for _, it := range s.items {
			if _, exists := seen[it.ContentHash]; exists {
				continue
			}
			maxID++
			cp := cloneItem(it)
			cp.ID = maxID
			merged = append(merged, cp)
			seen[cp.ContentHash] = struct{}{}
			migratedCount++
		}

		s.DataDir = absTarget
		s.ImagesDir = newImagesDir
		s.dbFile = newDBFile
		s.settingsFile = newSettingsFile
		s.items = merged
		s.nextID = maxID + 1

		if err := s.saveDBLocked(); err != nil {
			return 0, autoSubdir, fmt.Errorf("写入新目录数据失败：%v", err)
		}
		if rawCfg, err := json.MarshalIndent(s.settings, "", "  "); err == nil {
			_ = atomicWriteFile(s.settingsFile, rawCfg)
		}
	} else {
		// 直接切换并加载目标目录已有数据
		s.DataDir = absTarget
		s.ImagesDir = newImagesDir
		s.dbFile = newDBFile
		s.settingsFile = newSettingsFile
		s.items = make([]ClipItem, 0, 64)
		s.nextID = 1
		s.loadDB()
		if _, err := os.Stat(s.settingsFile); os.IsNotExist(err) {
			if rawCfg, err := json.MarshalIndent(s.settings, "", "  "); err == nil {
				_ = atomicWriteFile(s.settingsFile, rawCfg)
			}
		}
	}

	return migratedCount, autoSubdir, nil
}

type backupItem struct {
	ClipItem
	ImageBase64 string `json:"image_base64,omitempty"`
}

type backupPayload struct {
	App        string       `json:"app"`
	Version    int          `json:"version"`
	ExportedAt float64      `json:"exported_at"`
	Count      int          `json:"count"`
	Items      []backupItem `json:"items"`
}

func (s *Store) ExportBackup() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()

	records := make([]backupItem, 0, len(s.items))
	for i := range s.items {
		cp := cloneItem(s.items[i])
		cp.ImageURL = ""
		cp.ID = 0
		bi := backupItem{ClipItem: cp}
		if cp.ImagePath != "" {
			if raw, err := os.ReadFile(filepath.Join(s.ImagesDir, cp.ImagePath)); err == nil {
				bi.ImageBase64 = base64.StdEncoding.EncodeToString(raw)
			}
		}
		records = append(records, bi)
	}

	return map[string]any{
		"app":         "ClipKeep",
		"version":     1,
		"exported_at": float64(time.Now().Unix()),
		"count":       len(records),
		"items":       records,
	}
}

func (s *Store) ImportBackup(raw []byte) (int, int, error) {
	var payload backupPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return 0, 0, errors.New("备份文件 JSON 解析失败")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existingHashes := make(map[string]struct{}, len(s.items))
	for i := range s.items {
		existingHashes[s.items[i].ContentHash] = struct{}{}
	}

	imported, skipped := 0, 0
	now := float64(time.Now().UnixNano()) / 1e9

	for _, bi := range payload.Items {
		it := bi.ClipItem
		if it.ItemType == "" {
			it.ItemType = "text"
		}
		if it.ContentHash == "" {
			it.ContentHash = hashString(it.ItemType+":", it.Content)
		}
		if _, exists := existingHashes[it.ContentHash]; exists {
			skipped++
			continue
		}
		if it.ItemType == "image" && bi.ImageBase64 != "" {
			imgBytes, err := base64.StdEncoding.DecodeString(bi.ImageBase64)
			if err == nil {
				namePrefix := it.ContentHash
				if len(namePrefix) > 20 {
					namePrefix = namePrefix[:20]
				}
				safeName := namePrefix + ".png"
				_ = os.WriteFile(filepath.Join(s.ImagesDir, safeName), imgBytes, 0o644)
				it.ImagePath = safeName
			}
		}
		if it.Metadata == nil {
			it.Metadata = map[string]any{}
		}
		if it.Preview == "" {
			it.Preview = makePreview(it.ItemType, it.Content, it.Metadata)
		}
		if it.SourceApp == "" {
			it.SourceApp = "备份导入"
		}
		if it.CopyCount < 1 {
			it.CopyCount = 1
		}
		if it.CreatedAt <= 0 {
			it.CreatedAt = now
		}
		if it.UpdatedAt <= 0 {
			it.UpdatedAt = now
		}
		it.ID = s.nextID
		s.nextID++
		s.items = append(s.items, it)
		existingHashes[it.ContentHash] = struct{}{}
		imported++
	}

	_ = s.saveDBLocked()
	return imported, skipped, nil
}
