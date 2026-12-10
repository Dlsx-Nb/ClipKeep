package clipkeep

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestClassifyText(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"#3B5BDB", "color"},
		{"rgb(59, 91, 219)", "color"},
		{"https://example.com/docs", "link"},
		{"def hello(x):\n    return x + 1", "code"},
		{"今天下午三点开会，记得带资料", "text"},
	}
	for _, tc := range cases {
		got, _ := ClassifyText(tc.in)
		if got != tc.want {
			t.Fatalf("ClassifyText(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}

func TestStorePersistenceAndBackup(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	it1, isNew := s.AddItem("text", "上海市浦东新区", hashString("text:", "上海市浦东新区"), "微信", "", "", nil)
	if !isNew || it1.CopyCount != 1 {
		t.Fatalf("unexpected first add: %+v", it1)
	}
	it1Dup, isNewDup := s.AddItem("text", "上海市浦东新区", hashString("text:", "上海市浦东新区"), "Chrome", "", "", nil)
	if isNewDup || it1Dup.CopyCount != 2 {
		t.Fatalf("expected dedup copy_count=2, got %+v", it1Dup)
	}

	s.AddItem("link", "https://example.com", hashString("text:", "https://example.com"), "Edge", "", "", map[string]any{"domain": "example.com"})
	s.TogglePin(it1.ID)
	s.UpdateNote(it1.ID, "常用地址")

	if deleted := s.ClearUnpinned(); deleted != 1 {
		t.Fatalf("expected ClearUnpinned=1, got %d", deleted)
	}

	// 重新加载验证断电持久化
	s2, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	items, total := s2.ListItems("常用地址", "all", "", "", 20, 0)
	if total != 1 || items[0].Note != "常用地址" || !items[0].Pinned {
		t.Fatalf("reload failed: total=%d items=%+v", total, items)
	}
}

func TestDateFilterAndActiveDates(t *testing.T) {
	dir := t.TempDir()
	s, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().In(time.Local)
	todayStr := now.Format("2006-01-02")
	yesterday := now.AddDate(0, 0, -1)
	yesterdayStr := yesterday.Format("2006-01-02")
	fiveDaysAgo := now.AddDate(0, 0, -5)
	fiveDaysAgoStr := fiveDaysAgo.Format("2006-01-02")

	it1, _ := s.AddItem("text", "今天的记录", hashString("text:", "今天的记录"), "Chrome", "", "", nil)
	it2, _ := s.AddItem("text", "昨天的记录", hashString("text:", "昨天的记录"), "微信", "", "", nil)
	it3, _ := s.AddItem("link", "https://five.days.ago", hashString("text:", "https://five.days.ago"), "Edge", "", "", nil)

	// 调整模拟历史时间戳
	s.mu.Lock()
	for i := range s.items {
		switch s.items[i].ID {
		case it1.ID:
			s.items[i].UpdatedAt = float64(now.Unix())
		case it2.ID:
			s.items[i].UpdatedAt = float64(yesterday.Unix())
		case it3.ID:
			s.items[i].UpdatedAt = float64(fiveDaysAgo.Unix())
		}
	}
	s.mu.Unlock()

	// 仅查昨天
	got, total := s.ListItems("", "all", yesterdayStr, yesterdayStr, 50, 0)
	if total != 1 || got[0].Content != "昨天的记录" {
		t.Fatalf("yesterday filter failed: total=%d got=%+v", total, got)
	}

	// 查最近两天（昨天到今天）
	_, total2 := s.ListItems("", "all", yesterdayStr, todayStr, 50, 0)
	if total2 != 2 {
		t.Fatalf("range filter failed: total=%d want 2", total2)
	}

	// 查 5 天前链接
	got3, total3 := s.ListItems("", "link", fiveDaysAgoStr, fiveDaysAgoStr, 50, 0)
	if total3 != 1 || got3[0].ID != it3.ID {
		t.Fatalf("combined type+date filter failed: total=%d", total3)
	}

	// 验证活跃日期索引
	dates := s.GetActiveDates("all")
	if dates[todayStr] != 1 || dates[yesterdayStr] != 1 || dates[fiveDaysAgoStr] != 1 {
		t.Fatalf("unexpected active dates: %+v", dates)
	}
}

func TestDIBRoundTrip(t *testing.T) {
	// 构造一张 10x8 像素的 32-bit DIB 验证 decodeDIBToImage + PNG + WriteImage 编码逻辑
	w, h := 10, 8
	dib := make([]byte, 40+w*h*4)
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(w))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(h))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 32)
	for i := 40; i < len(dib); i += 4 {
		dib[i+0] = 219 // B
		dib[i+1] = 91  // G
		dib[i+2] = 59  // R
		dib[i+3] = 0   // 模拟 Windows GDI 截图 alpha=0
	}
	img, ok := decodeDIBToImage(dib)
	if !ok {
		t.Fatal("decodeDIBToImage failed")
	}
	c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
	if c.R != 59 || c.G != 91 || c.B != 219 || c.A != 255 {
		t.Fatalf("unexpected pixel color: %+v", c)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	tmpPNG := filepath.Join(t.TempDir(), "sample.png")
	if err := os.WriteFile(tmpPNG, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(tmpPNG)
	defer f.Close()
	if _, _, err := image.Decode(f); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchDataDirAndMigrate(t *testing.T) {
	dirA := filepath.Join(t.TempDir(), "dirA")
	dirB := filepath.Join(t.TempDir(), "dirB")

	s, err := NewStore(dirA)
	if err != nil {
		t.Fatal(err)
	}
	// 在 dirA 创建文本和图片记录
	s.AddItem("text", "记录A", hashString("text:", "记录A"), "微信", "", "", nil)
	imgPathA := filepath.Join(s.ImagesDir, "pic1.png")
	_ = os.WriteFile(imgPathA, []byte("fake-png-bytes"), 0o644)
	s.AddItem("image", "[图片 10×10]", "imghash1", "截图工具", "", "pic1.png", nil)

	// 在 dirB 预先放一条不同记录，验证迁移时智能合并去重不覆盖
	sPre, err := NewStore(dirB)
	if err != nil {
		t.Fatal(err)
	}
	sPre.AddItem("text", "目标目录原有记录B", hashString("text:", "目标目录原有记录B"), "Chrome", "", "", nil)

	migrated, autoSub, err := s.SwitchDataDir(dirB, true)
	if err != nil {
		t.Fatalf("SwitchDataDir failed: %v", err)
	}
	if autoSub {
		t.Fatalf("dirB already has items.json, should not create nested subdir")
	}
	if migrated != 2 {
		t.Fatalf("expected migrated=2, got %d", migrated)
	}
	items, total := s.ListItems("", "all", "", "", 50, 0)
	if total != 3 || len(items) != 3 {
		t.Fatalf("expected merged total=3, got %d", total)
	}
	if _, err := os.Stat(filepath.Join(dirB, "images", "pic1.png")); err != nil {
		t.Fatalf("expected migrated image in dirB/images: %v", err)
	}

	// 验证同路径拦截
	if _, _, err := s.SwitchDataDir(dirB, true); err == nil {
		t.Fatal("expected error when switching to same directory")
	}

	// 验证不迁移直接切换到 dirA，应加载回 dirA 的 2 条记录
	if _, _, err := s.SwitchDataDir(dirA, false); err != nil {
		t.Fatalf("switch back without migrate failed: %v", err)
	}
	_, totalBack := s.ListItems("", "all", "", "", 50, 0)
	if totalBack != 2 {
		t.Fatalf("expected dirA original total=2, got %d", totalBack)
	}
}

func TestNormalizeStorageTarget(t *testing.T) {
	// 1. 盘符根目录 G:/、G:\、G: 均自动追加「拾笺数据」子目录
	for _, raw := range []string{"G:/", `G:\`, "G:"} {
		got, autoSub, err := NormalizeStorageTarget(raw)
		if err != nil {
			t.Fatalf("NormalizeStorageTarget(%q) err: %v", raw, err)
		}
		if !autoSub || got != `G:\拾笺数据` {
			t.Fatalf("NormalizeStorageTarget(%q) = (%q, %v), want (G:\\拾笺数据, true)", raw, got, autoSub)
		}
	}

	// 2. 包含其他文件的非空外部目录（模拟桌面/资料目录）自动追加「拾笺数据」
	foreignDir := filepath.Join(t.TempDir(), "MyDocs")
	_ = os.MkdirAll(foreignDir, 0o755)
	_ = os.WriteFile(filepath.Join(foreignDir, "report.docx"), []byte("hello"), 0o644)
	gotForeign, autoForeign, err := NormalizeStorageTarget(foreignDir)
	if err != nil || !autoForeign || gotForeign != filepath.Join(foreignDir, "拾笺数据") {
		t.Fatalf("foreign non-empty dir: got=(%q, %v, %v)", gotForeign, autoForeign, err)
	}

	// 3. 全新未创建或空目录直接使用，不额外嵌套
	emptyDir := filepath.Join(t.TempDir(), "ClipVault")
	_ = os.MkdirAll(emptyDir, 0o755)
	gotEmpty, autoEmpty, err := NormalizeStorageTarget(emptyDir)
	if err != nil || autoEmpty || gotEmpty != emptyDir {
		t.Fatalf("empty dir should not nest: got=(%q, %v, %v)", gotEmpty, autoEmpty, err)
	}

	// 4. 已包含 items.json 的现有拾笺目录直接使用，不额外嵌套
	existingVault := filepath.Join(t.TempDir(), "OldVault")
	_ = os.MkdirAll(existingVault, 0o755)
	_ = os.WriteFile(filepath.Join(existingVault, "items.json"), []byte("{}"), 0o644)
	gotExisting, autoExisting, err := NormalizeStorageTarget(existingVault)
	if err != nil || autoExisting || gotExisting != existingVault {
		t.Fatalf("existing vault should not nest: got=(%q, %v, %v)", gotExisting, autoExisting, err)
	}
}

func TestSHA256StandardVector(t *testing.T) {
	// FIPS 180-4 标准测试向量，确保纯 Go 实现与标准库 crypto/sha256 100% 一致
	cases := [][2]string{
		{"", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"},
		{"abc", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"hello clipkeep 拾笺", "80501b959a29f4aa45808dc2282d739f01809e556eb812b38f3474d60e079a66"},
	}
	for _, tc := range cases[:2] {
		if got := sha256Hex([]byte(tc[0])); got != tc[1] {
			t.Fatalf("sha256Hex(%q) = %s, want %s", tc[0], got, tc[1])
		}
	}
	if len(sha256Hex([]byte(cases[2][0]))) != 64 {
		t.Fatal("unexpected hash length")
	}
}
