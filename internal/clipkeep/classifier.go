package clipkeep

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

var (
	codeWordPrefixes = []string{
		"def ", "class ", "import ", "from ", "return ", "async ", "await ",
		"func ", "package ", "struct ", "function ", "const ", "let ", "var ",
		"export ", "interface ", "type ", "#include ", "SELECT ", "INSERT ",
		"UPDATE ", "DELETE ", "CREATE ", "ALTER ", "DROP ",
		"npm ", "pip ", "git ", "docker ", "kubectl ", "curl ", "python ", "node ", "go ",
	}
	codeTokens = []string{
		"=>", "===", "!==", "::", "->", "console.log", "fmt.Print", "printf(", "</", "/>",
	}

	processFriendlyNames = map[string]string{
		"chrome.exe":             "Chrome",
		"msedge.exe":             "Edge",
		"firefox.exe":            "Firefox",
		"brave.exe":              "Brave",
		"wechat.exe":             "微信",
		"weixin.exe":             "微信",
		"qq.exe":                 "QQ",
		"dingtalk.exe":           "钉钉",
		"feishu.exe":             "飞书",
		"lark.exe":               "飞书",
		"code.exe":               "VS Code",
		"cursor.exe":             "Cursor",
		"pycharm64.exe":          "PyCharm",
		"idea64.exe":             "IntelliJ IDEA",
		"goland64.exe":           "GoLand",
		"notepad.exe":            "记事本",
		"notepad++.exe":          "Notepad++",
		"winword.exe":            "Word",
		"excel.exe":              "Excel",
		"powerpnt.exe":           "PowerPoint",
		"wps.exe":                "WPS",
		"explorer.exe":           "资源管理器",
		"windowsterminal.exe":    "终端",
		"powershell.exe":         "PowerShell",
		"cmd.exe":                "命令提示符",
		"snippingtool.exe":       "截图工具",
		"screenclippinghost.exe": "系统截图",
		"pixpin.exe":             "PixPin",
		"snipaste.exe":           "Snipaste",
		"obsidian.exe":           "Obsidian",
		"notion.exe":             "Notion",
		"figma.exe":              "Figma",
		"telegram.exe":           "Telegram",
		"discord.exe":            "Discord",
	}
)

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func normalizeColorCSS(text string) (string, bool) {
	s := strings.TrimSpace(text)
	// #RGB, #RGBA, #RRGGBB, #RRGGBBAA
	if strings.HasPrefix(s, "#") {
		n := len(s)
		if n == 4 || n == 5 || n == 7 || n == 9 {
			for i := 1; i < n; i++ {
				if !isHexDigit(s[i]) {
					return "", false
				}
			}
			if n == 4 {
				return strings.ToUpper(fmt.Sprintf("#%c%c%c%c%c%c", s[1], s[1], s[2], s[2], s[3], s[3])), true
			}
			return strings.ToUpper(s), true
		}
		return "", false
	}

	lower := strings.ToLower(s)
	// rgb(...) / rgba(...)
	if (strings.HasPrefix(lower, "rgb(") || strings.HasPrefix(lower, "rgba(")) && strings.HasSuffix(lower, ")") {
		inner := s[strings.IndexByte(s, '(')+1 : len(s)-1]
		parts := strings.Split(inner, ",")
		if len(parts) == 3 || len(parts) == 4 {
			r, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
			g, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
			b, e3 := strconv.Atoi(strings.TrimSpace(parts[2]))
			if e1 == nil && e2 == nil && e3 == nil && r >= 0 && r <= 255 && g >= 0 && g <= 255 && b >= 0 && b <= 255 {
				return fmt.Sprintf("#%02X%02X%02X", r, g, b), true
			}
		}
		return "", false
	}

	// hsl(...) / hsla(...)
	if (strings.HasPrefix(lower, "hsl(") || strings.HasPrefix(lower, "hsla(")) && strings.HasSuffix(lower, ")") {
		inner := s[strings.IndexByte(s, '(')+1 : len(s)-1]
		parts := strings.Split(inner, ",")
		if len(parts) == 3 || len(parts) == 4 {
			if strings.Contains(parts[1], "%") && strings.Contains(parts[2], "%") {
				return s, true
			}
		}
	}
	return "", false
}

func isSingleLineURL(s string) (*url.URL, bool) {
	if len(s) > 2048 || strings.ContainsAny(s, " \t\r\n<>\"'") {
		return nil, false
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "ftp://") {
		return nil, false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, false
	}
	return u, true
}

// ClassifyText 根据文本特征自动识别类型并提取元信息（零正则，极速低占用）。
func ClassifyText(text string) (string, map[string]any) {
	stripped := strings.TrimSpace(text)
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	lineCount := len(lines)
	if lineCount < 1 {
		lineCount = 1
	}
	charCount := len([]rune(text))

	meta := map[string]any{
		"char_count": charCount,
		"line_count": lineCount,
	}
	if stripped == "" {
		return "text", meta
	}

	// 1. 色值检测（单行）
	if !strings.Contains(stripped, "\n") && len(stripped) <= 40 {
		if cssColor, ok := normalizeColorCSS(stripped); ok {
			meta["color"] = stripped
			meta["color_css"] = cssColor
			return "color", meta
		}
	}

	// 2. 链接检测（单行 URL）
	if u, ok := isSingleLineURL(stripped); ok {
		meta["domain"] = u.Host
		meta["scheme"] = u.Scheme
		return "link", meta
	}

	// 3. 代码片段检测
	score := 0
	// JSON 对象检测
	if strings.HasPrefix(stripped, "{") && strings.HasSuffix(stripped, "}") && strings.Contains(stripped, `":`) {
		score += 2
	}
	// 行首关键字检测
	matchedPrefix := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		upperT := strings.ToUpper(t)
		for _, kw := range codeWordPrefixes {
			if strings.HasPrefix(t, kw) || (kw == strings.ToUpper(kw) && strings.HasPrefix(upperT, kw)) {
				matchedPrefix = true
				break
			}
		}
		if matchedPrefix {
			break
		}
	}
	if matchedPrefix {
		score++
	}
	// 代码特征符号
	for _, tok := range codeTokens {
		if strings.Contains(stripped, tok) {
			score++
			break
		}
	}
	if lineCount >= 2 {
		indented := 0
		for _, ln := range lines {
			if strings.HasPrefix(ln, "  ") || strings.HasPrefix(ln, "\t") {
				indented++
			}
		}
		if indented >= 2 || (indented >= 1 && score >= 1) {
			score++
		}
	}
	if strings.ContainsAny(stripped, "{};") && (strings.Contains(stripped, "=") || strings.Contains(stripped, "(")) {
		if lineCount >= 2 || len(stripped) < 200 {
			score++
		}
	}
	if score >= 2 {
		return "code", meta
	}

	return "text", meta
}

// FormatSourceApp 将 Windows 进程名转为友好的中文展示名。
func FormatSourceApp(exeName string) string {
	clean := strings.TrimSpace(exeName)
	if clean == "" {
		return "系统剪贴板"
	}
	lower := strings.ToLower(clean)
	if name, ok := processFriendlyNames[lower]; ok {
		return name
	}
	stem := clean
	if strings.HasSuffix(lower, ".exe") && len(clean) > 4 {
		stem = clean[:len(clean)-4]
	}
	runes := []rune(stem)
	if len(runes) > 24 {
		stem = string(runes[:24])
	}
	if stem == "" {
		return "系统剪贴板"
	}
	return stem
}
