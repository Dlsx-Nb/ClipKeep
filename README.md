<div align="center">

# 拾笺 · ClipKeep

**一款极度轻量、高颜值、纯本地持久存储的 Windows 剪贴板管理工具**

*拾取每一次复制，永不遗失灵感片笺*

![Platform](https://img.shields.io/badge/Platform-Windows%2010%2F11-3B5BDB?style=flat-square)
![Size](https://img.shields.io/badge/Single%20EXE-~3.99%20MB-15803D?style=flat-square)
![Go](https://img.shields.io/badge/Go-1.26%20(Zero%20CGO)-00ADD8?style=flat-square)
![License](https://img.shields.io/badge/License-MIT-D97706?style=flat-square)

[快速上手](#快速上手) · [核心特性](#核心特性) · [详细使用说明书](docs/使用说明书.md) · [从源码构建](#从源码构建)

</div>

---

## 为什么做「拾笺」？

你是否也经常遇到这些苦恼：
- 刚刚复制了一段重要内容，还没粘贴，顺手又复制了别的东西，上一条直接没了；
- 昨天在聊天窗口或网页里复制的链接、截图、代码片段，今天死活翻不到了；
- 系统自带剪贴板重启电脑就清空，而第三方工具动辄几十上百 MB、功能臃肿甚至夹带广告或强制云同步。

**拾笺（ClipKeep）只专注做好一件事：永久、安全、优雅地保存你复制过的一切，并让你在需要时一秒找回。**

---

## 核心特性

### 1. 极致轻量化：单文件仅 ~3.99 MB，双击秒开
- **零外部依赖、零安装**：使用纯 Go（`CGO_ENABLED=0`）结合 Windows 原生 Win32 API 与系统内置 Edge WebView2 渲染引擎打造，前端资源与高清图标全量内嵌进单个 `拾笺.exe`。
- **深度瘦身且不加壳**：通过自研超轻量本地 HTTP/1.1 + SSE 服务引擎、零正则内容分类与纯 Go SHA-256 哈希，彻底剥离 `net/http`、`crypto/tls`、`regexp` 等庞大标准库，在**不使用 UPX 加壳（防杀毒误报）**的前提下将体积压至 **~3.99 MB**，启动几乎零延迟、后台内存极低。

### 2. 纯本地持久存储，关机重启永不丢失
- **断电安全落盘**：所有历史记录以原子写入方式（临时文件 + `fsync` + 原子替换）保存在本地，截图与复制的图片以无损 PNG 存档，100% 本地离线，隐私绝不上传云端。
- **自定义存储路径 & 防目录污染**：支持在设置中通过 Windows 原生文件夹选择器自由更换存储目录（可指向任意磁盘或网盘同步目录），切换时自动无损迁移合并历史数据，无需重启。若误选了 `G:\` 等盘符根目录或桌面等非空文件夹，会自动创建 `拾笺数据` 专属子目录，杜绝污染原目录。
- **绿色便携模式**：在 `拾笺.exe` 同级目录新建空文件 `portable.txt`，即可自动将数据保存在同级 `data/` 目录，放进 U 盘随身带走。

### 3. 六大内容自动识别 & 高颜值卡片呈现
- 自动识别 **纯文本、图片截图、网页链接、代码片段、颜色色值（HEX / RGB / HSL）** 与 **文件路径**。
- 自动记录**来源应用**（Chrome、Edge、微信、QQ、飞书、VS Code、Word、截图工具等）与复制时间。
- 图片支持高清缩略图 + 全屏灯箱预览 + **一键还原为标准剪贴板图片**（可直接 `Ctrl + V` 粘贴到微信、QQ、Word 等软件）。

### 4. 按日期与迷你月历极速回溯
- **快捷时间胶囊**：一键切换 `全部时间` / `今天` / `昨天` / `近 7 天` / `近 30 天`。
- **双主题迷你月历**：有剪贴板记录的日期下方自动标记蓝点（悬停显示当天条数），支持 **选单日** 与 **选起止区间**，并与左侧类型筛选、顶部关键词搜索三重叠加。

### 5. 温润审美 & 桌面级顺手交互
- **宣纸暖白 / 曜石静夜** 双主题，久看不累眼。
- **星标收藏 & 防误删保护**：重要内容星标置顶，支持添加备注标签、在线编辑文本；安全清空历史时自动保留所有星标项。
- **隐私暂停模式**：复制密码或敏感信息前一键开启隐私暂停，期间不捕获任何新复制内容。
- **后台守护 & 全键盘流**：关闭窗口自动收起到任务栏右下角托盘继续监听；任意界面按 `Alt + V` 随时呼出，支持一键开启开机自动启动，以及完整 `.json` 备份导出/导入。

---

## 轻量化对比

| 方案类型 | 典型安装包/单文件体积 | 后台内存占用 | 依赖环境 |
| :--- | :---: | :---: | :---: |
| Electron 桌面应用 | 80 ~ 150 MB | 120 ~ 250 MB | 内置整套 Chromium |
| PyInstaller (Python + WebView) | 40 ~ 65 MB | 80 ~ 130 MB | 启动需临时解压 |
| Go 标准 `net/http` + WebView2 | ~7.8 MB | ~25 MB | 含 TLS / HTTP2 符号 |
| **拾笺 ClipKeep（当前轻量化版）** | **~3.99 MB** | **~12 ~ 20 MB** | **零依赖，复用系统 WebView2** |

---

## 快速上手

1. 从 Release 下载或直接使用项目目录中的 **`拾笺.exe`**。
2. 双击 **`拾笺.exe`** 即可打开主界面，无需安装。
3. 像平时一样在任意软件中按 `Ctrl + C` 复制文字或截图，拾笺会自动为你永久保存。
4. 随时按下 **`Alt + V`** 呼出窗口，双击卡片或按 `Enter` 即可重新复制。

> 更详细的图文级操作说明、路径迁移、备份恢复与常见问题，请阅读 **[《拾笺使用说明书》](docs/使用说明书.md)**。

---

## 快捷键一览

| 快捷键 | 说明 |
| :--- | :--- |
| `Alt + V` | 全局呼出 / 隐藏拾笺窗口（可在设置中切换为 `Ctrl + Shift + V`） |
| `/` 或 `Ctrl + F` | 快速聚焦搜索框 |
| `↑` / `↓` | 上下切换选中卡片 |
| `Enter` | 将当前选中记录复制到剪贴板 |
| `Space` | 打开 / 关闭右侧全文预览与编辑抽屉 |
| `S` | 星标收藏 / 取消星标 |
| `Delete` | 删除当前选中记录（星标项会二次确认保护） |
| `Esc` | 依次关闭日历 / 预览 / 弹窗 → 清空搜索与日期筛选 → 隐藏窗口 |

---

## 目录结构

```text
ClipKeep/
├── main.go                       # 程序主入口、WebView2 窗口与单实例唤醒
├── 打包.bat                      # Windows 双击 / 命令行一键自动化打包脚本
├── build.ps1                     # PowerShell 自动化测试、瘦身编译与发行打包脚本
├── Makefile                      # 跨终端标准构建命令（build / release / test / clean）
├── .github/workflows/release.yml # GitHub Actions 云端自动打包与 Release 发布工作流
├── go.mod / go.sum               # 极简 Go 依赖（仅 go-webview2 与 x/sys）
├── rsrc_windows_amd64.syso       # 内嵌高清图标与 Per-Monitor V2 DPI 清单
├── assets/                       # 应用图标 (.ico) 与 Windows 清单源文件
├── internal/clipkeep/
│   ├── store.go                  # 原子持久化、日期索引、路径热迁移与防污染逻辑
│   ├── clipboard_win.go          # Win32 原生剪贴板读写 (文本/DIB图片/文件) 与来源识别
│   ├── native_win.go             # Win32 系统托盘、全局热键、目录选择框与开机自启
│   ├── server.go                 # 零 net/http 依赖的超轻量本地 HTTP/1.1 + SSE 服务
│   ├── classifier.go             # 零正则高性能内容类型识别器
│   ├── hash.go                   # 精简纯 Go SHA-256（剥离 fips140 体积）
│   └── store_test.go             # 核心单元测试套件
├── web/                          # 零构建依赖的原生 HTML / CSS / JS 双主题界面
├── docs/使用说明书.md             # 面向普通用户的详细使用说明书
├── .agents/skills/               # 拾笺专属 UI 视觉与交互设计规范 Skill
└── LICENSE                       # MIT 开源许可证
```

---

## 从源码自动化打包与发布

### 环境要求
- Windows 10 / 11（64 位，系统默认已内置 Edge WebView2 Runtime）
- [Go 1.22+](https://go.dev/dl/)（无需安装 GCC / MinGW / Node.js）

### 本地一键打包（任选一种方式）

**方式一：直接双击或运行 `打包.bat`（最简单）**
```powershell
.\打包.bat
# 或指定版本号：
.\打包.bat 1.1.0
```
会自动运行全部单元测试，编译出超轻量 **`拾笺.exe`**，并在 `dist/` 目录生成：
- `dist/拾笺.exe`（单文件绿色版，约 3.99 MB）
- `dist/ClipKeep-v1.0.0-windows-amd64.zip`（含 `拾笺.exe`、`使用说明书.md`、`LICENSE` 的发行压缩包）
- `dist/SHA256SUMS.txt`（文件校验码）

**方式二：使用 PowerShell 构建脚本**
```powershell
# 仅快速编译根目录 拾笺.exe
.\build.ps1

# 编译并生成完整 dist/ 发行包与校验清单
.\build.ps1 -Release -Version 1.0.0
```

**方式三：使用 Makefile**
```bash
make build          # 仅编译 拾笺.exe
make release        # 完整测试 + 生成 dist/ 发行包
make test           # 仅运行单元测试
make clean          # 清理构建产物
```

### GitHub Actions 云端自动打包与发版
仓库已内置 [`.github/workflows/release.yml`](.github/workflows/release.yml)：
- 推送 `v*` 标签（例如 `git tag v1.0.0 && git push origin v1.0.0`）时，GitHub 云主机将自动测试、打包并发布 GitHub Release（附带 `拾笺.exe`、`.zip` 与 `SHA256SUMS.txt`）。
- 也可在仓库 **Actions → 自动构建与发布 Windows EXE** 页面手动点击 **Run workflow** 随时触发云端打包下载。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源，欢迎 Star、Fork、提 Issue 与提交 Pull Request！
