//go:build windows

package clipkeep

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const (
	cfDIB         = 8
	cfUnicodeText = 13
	cfHDrop       = 15

	gmemMoveable = 0x0002
	gmemZeroInit = 0x0040
	ghnd         = gmemMoveable | gmemZeroInit

	processQueryLimitedInfo = 0x1000
)

var (
	modUser32   = syscall.NewLazyDLL("user32.dll")
	modKernel32 = syscall.NewLazyDLL("kernel32.dll")
	modShell32  = syscall.NewLazyDLL("shell32.dll")

	procOpenClipboard             = modUser32.NewProc("OpenClipboard")
	procCloseClipboard            = modUser32.NewProc("CloseClipboard")
	procEmptyClipboard            = modUser32.NewProc("EmptyClipboard")
	procIsClipboardFormatAvail    = modUser32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardData          = modUser32.NewProc("GetClipboardData")
	procSetClipboardData          = modUser32.NewProc("SetClipboardData")
	procGetClipboardSequenceNum   = modUser32.NewProc("GetClipboardSequenceNumber")
	procGetForegroundWindow       = modUser32.NewProc("GetForegroundWindow")
	procGetWindowTextLengthW      = modUser32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW            = modUser32.NewProc("GetWindowTextW")
	procGetWindowThreadProcessId  = modUser32.NewProc("GetWindowThreadProcessId")
	procGlobalAlloc               = modKernel32.NewProc("GlobalAlloc")
	procGlobalLock                = modKernel32.NewProc("GlobalLock")
	procGlobalUnlock              = modKernel32.NewProc("GlobalUnlock")
	procGlobalSize                = modKernel32.NewProc("GlobalSize")
	procGlobalFree                = modKernel32.NewProc("GlobalFree")
	procOpenProcess               = modKernel32.NewProc("OpenProcess")
	procCloseHandle               = modKernel32.NewProc("CloseHandle")
	procQueryFullProcessImageName = modKernel32.NewProc("QueryFullProcessImageNameW")
	procDragQueryFileW            = modShell32.NewProc("DragQueryFileW")
)

// Snapshot 捕获到的剪贴板快照。
type Snapshot struct {
	ItemType    string
	Content     string
	ContentHash string
	ImagePath   string
	SourceApp   string
	WindowTitle string
	Metadata    map[string]any
}

// GetForegroundSource 获取当前前台应用友好名与窗口标题。
func GetForegroundSource() (string, string) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "系统剪贴板", ""
	}

	var title string
	tLen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if tLen > 0 && tLen < 2048 {
		buf := make([]uint16, tLen+1)
		procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), tLen+1)
		title = strings.TrimSpace(syscall.UTF16ToString(buf))
		runes := []rune(title)
		if len(runes) > 120 {
			title = string(runes[:120])
		}
	}

	var exeName string
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid != 0 {
		hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
		if hProc != 0 {
			defer procCloseHandle.Call(hProc)
			size := uint32(512)
			pBuf := make([]uint16, size)
			r, _, _ := procQueryFullProcessImageName.Call(hProc, 0, uintptr(unsafe.Pointer(&pBuf[0])), uintptr(unsafe.Pointer(&size)))
			if r != 0 {
				full := syscall.UTF16ToString(pBuf[:size])
				exeName = filepath.Base(full)
			}
		}
	}

	return FormatSourceApp(exeName), title
}

func openClipboardWithRetry() bool {
	for i := 0; i < 8; i++ {
		r, _, _ := procOpenClipboard.Call(0)
		if r != 0 {
			return true
		}
		time.Sleep(30 * time.Millisecond)
	}
	return false
}

func readClipboardFilesLocked() []string {
	avail, _, _ := procIsClipboardFormatAvail.Call(cfHDrop)
	if avail == 0 {
		return nil
	}
	handle, _, _ := procGetClipboardData.Call(cfHDrop)
	if handle == 0 {
		return nil
	}
	count, _, _ := procDragQueryFileW.Call(handle, 0xFFFFFFFF, 0, 0)
	if count == 0 {
		return nil
	}
	if count > 100 {
		count = 100
	}
	paths := make([]string, 0, count)
	for i := uintptr(0); i < count; i++ {
		n, _, _ := procDragQueryFileW.Call(handle, i, 0, 0)
		if n > 0 {
			buf := make([]uint16, n+1)
			procDragQueryFileW.Call(handle, i, uintptr(unsafe.Pointer(&buf[0])), n+1)
			paths = append(paths, syscall.UTF16ToString(buf))
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return paths
}

func readClipboardTextLocked() (string, bool) {
	avail, _, _ := procIsClipboardFormatAvail.Call(cfUnicodeText)
	if avail == 0 {
		return "", false
	}
	handle, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if handle == 0 {
		return "", false
	}
	size, _, _ := procGlobalSize.Call(handle)
	if size < 2 {
		return "", false
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return "", false
	}
	defer procGlobalUnlock.Call(handle)

	maxChars := int(size / 2)
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), maxChars)
	end := len(u16)
	for i, c := range u16 {
		if c == 0 {
			end = i
			break
		}
	}
	return string(utf16.Decode(u16[:end])), true
}

func readClipboardDIBLocked() []byte {
	avail, _, _ := procIsClipboardFormatAvail.Call(cfDIB)
	if avail == 0 {
		return nil
	}
	handle, _, _ := procGetClipboardData.Call(cfDIB)
	if handle == 0 {
		return nil
	}
	size, _, _ := procGlobalSize.Call(handle)
	if size < 40 {
		return nil
	}
	ptr, _, _ := procGlobalLock.Call(handle)
	if ptr == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(handle)

	src := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), int(size))
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

func decodeDIBToImage(dib []byte) (image.Image, bool) {
	if len(dib) < 40 {
		return nil, false
	}
	biSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	rawHeight := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bitCount := int(binary.LittleEndian.Uint16(dib[14:16]))
	compression := binary.LittleEndian.Uint32(dib[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(dib[32:36]))

	if biSize < 40 || width <= 0 || rawHeight == 0 || width > 16384 {
		return nil, false
	}
	topDown := rawHeight < 0
	height := rawHeight
	if topDown {
		height = -height
	}
	if height > 16384 {
		return nil, false
	}
	if bitCount != 24 && bitCount != 32 {
		return nil, false
	}
	if compression != 0 && compression != 3 {
		return nil, false
	}

	pixelOffset := biSize + clrUsed*4
	if biSize == 40 && compression == 3 {
		pixelOffset += 12
	}
	stride := ((width*bitCount + 31) / 32) * 4
	if pixelOffset < 0 || pixelOffset+stride*height > len(dib) {
		return nil, false
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	hasNonZeroAlpha := false

	if bitCount == 32 {
		for y := 0; y < height; y++ {
			srcY := height - 1 - y
			if topDown {
				srcY = y
			}
			row := dib[pixelOffset+srcY*stride:]
			dstOff := y * img.Stride
			for x := 0; x < width; x++ {
				b := row[x*4+0]
				g := row[x*4+1]
				r := row[x*4+2]
				a := row[x*4+3]
				if a != 0 {
					hasNonZeroAlpha = true
				}
				img.Pix[dstOff+x*4+0] = r
				img.Pix[dstOff+x*4+1] = g
				img.Pix[dstOff+x*4+2] = b
				img.Pix[dstOff+x*4+3] = a
			}
		}
		if !hasNonZeroAlpha {
			for i := 3; i < len(img.Pix); i += 4 {
				img.Pix[i] = 255
			}
		}
	} else {
		for y := 0; y < height; y++ {
			srcY := height - 1 - y
			if topDown {
				srcY = y
			}
			row := dib[pixelOffset+srcY*stride:]
			dstOff := y * img.Stride
			for x := 0; x < width; x++ {
				img.Pix[dstOff+x*4+0] = row[x*3+2]
				img.Pix[dstOff+x*4+1] = row[x*3+1]
				img.Pix[dstOff+x*4+2] = row[x*3+0]
				img.Pix[dstOff+x*4+3] = 255
			}
		}
	}
	return img, true
}

// CaptureClipboardSnapshot 读取当前系统剪贴板并持久化图片（如有）。
func CaptureClipboardSnapshot(imagesDir string) *Snapshot {
	if !openClipboardWithRetry() {
		return nil
	}
	files := readClipboardFilesLocked()
	var text string
	var hasText bool
	var dib []byte
	if len(files) == 0 {
		text, hasText = readClipboardTextLocked()
		if !hasText || strings.TrimSpace(text) == "" {
			dib = readClipboardDIBLocked()
		}
	}
	procCloseClipboard.Call()

	if len(files) > 0 {
		raw, _ := json.Marshal(files)
		content := string(raw)
		names := make([]string, 0, len(files))
		for i, p := range files {
			if i >= 8 {
				break
			}
			b := filepath.Base(p)
			if b == "" || b == "." {
				b = p
			}
			names = append(names, b)
		}
		return &Snapshot{
			ItemType:    "files",
			Content:     content,
			ContentHash: hashString("files:", content),
			Metadata: map[string]any{
				"file_count": len(files),
				"names":      names,
			},
		}
	}

	if hasText && strings.TrimSpace(text) != "" {
		itemType, meta := ClassifyText(text)
		return &Snapshot{
			ItemType:    itemType,
			Content:     text,
			ContentHash: hashString("text:", text),
			Metadata:    meta,
		}
	}

	if len(dib) > 0 {
		if img, ok := decodeDIBToImage(dib); ok {
			var buf bytes.Buffer
			if err := png.Encode(&buf, img); err == nil {
				pngBytes := buf.Bytes()
				h := sha256Hex(pngBytes)
				filename := h[:20] + ".png"
				target := filepath.Join(imagesDir, filename)
				if _, err := os.Stat(target); os.IsNotExist(err) {
					_ = os.WriteFile(target, pngBytes, 0o644)
				}
				bounds := img.Bounds()
				return &Snapshot{
					ItemType:    "image",
					Content:     fmt.Sprintf("[图片 %d×%d]", bounds.Dx(), bounds.Dy()),
					ContentHash: h,
					ImagePath:   filename,
					Metadata: map[string]any{
						"width":      bounds.Dx(),
						"height":     bounds.Dy(),
						"size_bytes": len(pngBytes),
					},
				}
			}
		}
	}

	return nil
}

func setClipboardBytes(format uintptr, data []byte) bool {
	if !openClipboardWithRetry() {
		return false
	}
	defer procCloseClipboard.Call()

	procEmptyClipboard.Call()
	hMem, _, _ := procGlobalAlloc.Call(ghnd, uintptr(len(data)))
	if hMem == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	dst := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data))
	copy(dst, data)
	procGlobalUnlock.Call(hMem)

	res, _, _ := procSetClipboardData.Call(format, hMem)
	if res == 0 {
		procGlobalFree.Call(hMem)
		return false
	}
	return true
}

// WriteTextToClipboard 将文本写入 Windows 系统剪贴板。
func WriteTextToClipboard(text string) bool {
	u16 := utf16.Encode([]rune(text))
	u16 = append(u16, 0)
	raw := make([]byte, len(u16)*2)
	for i, c := range u16 {
		binary.LittleEndian.PutUint16(raw[i*2:], c)
	}
	return setClipboardBytes(cfUnicodeText, raw)
}

// WriteImageToClipboard 将本地 PNG 图片转为 24-bit CF_DIB 写回剪贴板（白底兼容微信/Word）。
func WriteImageToClipboard(imagePath string) bool {
	f, err := os.Open(imagePath)
	if err != nil {
		return false
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return false
	}
	stride := ((w*24 + 31) / 32) * 4
	imageSize := stride * h
	dib := make([]byte, 40+imageSize)

	// BITMAPINFOHEADER
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(w))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(h))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 24)
	binary.LittleEndian.PutUint32(dib[16:20], 0)
	binary.LittleEndian.PutUint32(dib[20:24], uint32(imageSize))

	for y := 0; y < h; y++ {
		dstRow := dib[40+(h-1-y)*stride:]
		for x := 0; x < w; x++ {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			a := uint32(c.A)
			invA := 255 - a
			r := byte((uint32(c.R)*a + 255*invA) / 255)
			g := byte((uint32(c.G)*a + 255*invA) / 255)
			bl := byte((uint32(c.B)*a + 255*invA) / 255)
			dstRow[x*3+0] = bl
			dstRow[x*3+1] = g
			dstRow[x*3+2] = r
		}
	}
	return setClipboardBytes(cfDIB, dib)
}

// WriteFilesToClipboard 将文件列表写回剪贴板，若原文件缺失则回退复制路径文本。
func WriteFilesToClipboard(paths []string) (bool, string) {
	existing := make([]string, 0, len(paths))
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			existing = append(existing, p)
		}
	}
	if len(existing) == 0 {
		return WriteTextToClipboard(strings.Join(paths, "\n")), "path_fallback"
	}

	var u16 []uint16
	for _, p := range existing {
		u16 = append(u16, utf16.Encode([]rune(p))...)
		u16 = append(u16, 0)
	}
	u16 = append(u16, 0)

	raw := make([]byte, 20+len(u16)*2)
	binary.LittleEndian.PutUint32(raw[0:4], 20) // pFiles
	binary.LittleEndian.PutUint32(raw[16:20], 1) // fWide = 1
	for i, c := range u16 {
		binary.LittleEndian.PutUint16(raw[20+i*2:], c)
	}
	return setClipboardBytes(cfHDrop, raw), "files"
}

// ClipboardMonitor 极低占用的后台剪贴板监听器。
type ClipboardMonitor struct {
	imagesDir  string
	onCapture  func(*Snapshot)
	isPaused   func() bool
	stopCh     chan struct{}
	mu         sync.Mutex
	ignoreHash string
	ignoreTill time.Time
	lastSeq    uint32
}

func NewClipboardMonitor(imagesDir string, onCapture func(*Snapshot), isPaused func() bool) *ClipboardMonitor {
	return &ClipboardMonitor{
		imagesDir: imagesDir,
		onCapture: onCapture,
		isPaused:  isPaused,
		stopCh:    make(chan struct{}),
	}
}

func getClipSeq() uint32 {
	r, _, _ := procGetClipboardSequenceNum.Call()
	return uint32(r)
}

func (m *ClipboardMonitor) SetImagesDir(dir string) {
	m.mu.Lock()
	m.imagesDir = dir
	m.mu.Unlock()
}

func (m *ClipboardMonitor) getImagesDir() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.imagesDir
}

func (m *ClipboardMonitor) SuppressNext(hash string, d time.Duration) {
	m.mu.Lock()
	m.ignoreHash = hash
	m.ignoreTill = time.Now().Add(d)
	m.lastSeq = getClipSeq()
	m.mu.Unlock()
}

func (m *ClipboardMonitor) Start() {
	m.mu.Lock()
	m.lastSeq = getClipSeq()
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-m.stopCh:
				return
			case <-ticker.C:
				seq := getClipSeq()
				m.mu.Lock()
				changed := seq != m.lastSeq
				if changed {
					m.lastSeq = seq
				}
				m.mu.Unlock()

				if changed && !m.isPaused() {
					time.Sleep(60 * time.Millisecond)
					srcApp, winTitle := GetForegroundSource()
					snap := CaptureClipboardSnapshot(m.getImagesDir())
					if snap != nil {
						m.mu.Lock()
						skip := m.ignoreHash == snap.ContentHash && time.Now().Before(m.ignoreTill)
						m.mu.Unlock()
						if !skip {
							snap.SourceApp = srcApp
							snap.WindowTitle = winTitle
							m.onCapture(snap)
						}
					}
				}
			}
		}
	}()
}

func (m *ClipboardMonitor) Stop() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
}
