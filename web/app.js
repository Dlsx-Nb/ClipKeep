/* =========================================================
   拾笺（ClipKeep）前端交互逻辑
   实时 SSE 监听 · 键盘流导航 · 搜索高亮 · 全文编辑 · 备份恢复
   ========================================================= */

(() => {
  const TYPE_LABELS = {
    text: '文本',
    image: '图片',
    link: '链接',
    code: '代码',
    color: '色值',
    files: '文件',
  };

  const state = {
    items: [],
    total: 0,
    limit: 80,
    offset: 0,
    filterType: 'all',
    query: '',
    datePreset: 'all',       // all | today | yesterday | 7d | 30d | custom
    dateFrom: '',            // YYYY-MM-DD
    dateTo: '',              // YYYY-MM-DD
    calOpen: false,
    calMode: 'single',       // single | range
    calViewYear: new Date().getFullYear(),
    calViewMonth: new Date().getMonth(), // 0-11
    calPendingStart: '',
    activeDates: {},         // { 'YYYY-MM-DD': count }
    selectedIndex: -1,
    activeDrawerId: null,
    activeLightboxItem: null,
    settings: {},
    stats: null,
    searchTimer: null,
    eventSource: null,
  };

  // DOM 引用
  const $ = (id) => document.getElementById(id);
  const clipList = $('clipList');
  const emptyState = $('emptyState');
  const emptyTitle = $('emptyTitle');
  const emptyDesc = $('emptyDesc');
  const emptyResetDateBtn = $('emptyResetDateBtn');
  const loadMoreWrap = $('loadMoreWrap');
  const loadMoreBtn = $('loadMoreBtn');
  const searchInput = $('searchInput');
  const searchClearBtn = $('searchClearBtn');
  const navList = $('navList');
  const datePills = $('datePills');
  const calendarTriggerBtn = $('calendarTriggerBtn');
  const calendarTriggerLabel = $('calendarTriggerLabel');
  const dateResetBtn = $('dateResetBtn');
  const calendarPopover = $('calendarPopover');
  const calModeTabs = $('calModeTabs');
  const calTodayBtn = $('calTodayBtn');
  const calPrevMonth = $('calPrevMonth');
  const calNextMonth = $('calNextMonth');
  const calMonthTitle = $('calMonthTitle');
  const calGrid = $('calGrid');
  const calHint = $('calHint');
  const calClearBtn = $('calClearBtn');
  const filterSummary = $('filterSummary');
  const pauseToggleBtn = $('pauseToggleBtn');
  const pauseBtnText = $('pauseBtnText');
  const pauseBanner = $('pauseBanner');
  const resumeBannerBtn = $('resumeBannerBtn');
  const guardStatusDot = $('guardStatusDot');
  const guardStatusLabel = $('guardStatusLabel');
  const storageSize = $('storageSize');
  const storageDesc = $('storageDesc');
  const themeToggleBtn = $('themeToggleBtn');
  const themeLabel = $('themeLabel');
  const hotkeyHint = $('hotkeyHint');

  // 抽屉 DOM
  const drawerBackdrop = $('drawerBackdrop');
  const detailDrawer = $('detailDrawer');
  const drawerBadges = $('drawerBadges');
  const drawerContentSection = $('drawerContentSection');
  const drawerNoteInput = $('drawerNoteInput');
  const saveNoteBtn = $('saveNoteBtn');
  const drawerMetaGrid = $('drawerMetaGrid');
  const drawerCopyBtn = $('drawerCopyBtn');
  const drawerPlainCopyBtn = $('drawerPlainCopyBtn');
  const drawerPinBtn = $('drawerPinBtn');
  const drawerDeleteBtn = $('drawerDeleteBtn');
  const drawerCloseBtn = $('drawerCloseBtn');

  // 灯箱 DOM
  const lightbox = $('lightbox');
  const lightboxImg = $('lightboxImg');
  const lightboxInfo = $('lightboxInfo');
  const lightboxCopyBtn = $('lightboxCopyBtn');
  const lightboxCloseBtn = $('lightboxCloseBtn');

  // 弹窗 DOM
  const newClipModal = $('newClipModal');
  const newClipContent = $('newClipContent');
  const newClipNote = $('newClipNote');
  const submitNewClipBtn = $('submitNewClipBtn');
  const settingsModal = $('settingsModal');
  const confirmModal = $('confirmModal');
  const confirmTitle = $('confirmTitle');
  const confirmText = $('confirmText');
  const confirmOkBtn = $('confirmOkBtn');
  const confirmCancelBtn = $('confirmCancelBtn');

  let confirmCallback = null;

  /* ==================== 工具函数 ==================== */
  async function api(url, options = {}) {
    const res = await fetch(url, {
      headers: { 'Content-Type': 'application/json', ...(options.headers || {}) },
      ...options,
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      throw new Error(data.error || `请求失败 (${res.status})`);
    }
    return data;
  }

  function showToast(message) {
    const container = $('toastContainer');
    const el = document.createElement('div');
    el.className = 'toast';
    el.textContent = message;
    container.appendChild(el);
    setTimeout(() => {
      el.style.opacity = '0';
      el.style.transform = 'translateY(6px)';
      el.style.transition = 'all 0.2s ease';
      setTimeout(() => el.remove(), 220);
    }, 1850);
  }

  function escapeHtml(str) {
    return String(str ?? '')
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function highlightText(text, query) {
    const safe = escapeHtml(text);
    const q = (query || '').trim();
    if (!q) return safe;
    const escapedQ = q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
    const re = new RegExp(`(${escapedQ})`, 'gi');
    return safe.replace(re, '<mark class="hl">$1</mark>');
  }

  function formatBytes(bytes) {
    if (!bytes || bytes < 1024) return `${bytes || 0} B`;
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  }

  function formatRelativeTime(ts) {
    const now = Date.now() / 1000;
    const diff = Math.max(0, now - ts);
    if (diff < 12) return '刚刚';
    if (diff < 60) return `${Math.floor(diff)} 秒前`;
    if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
    const d = new Date(ts * 1000);
    const today = new Date();
    const hm = `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
    if (d.toDateString() === today.toDateString()) return `今天 ${hm}`;
    const yesterday = new Date(today);
    yesterday.setDate(today.getDate() - 1);
    if (d.toDateString() === yesterday.toDateString()) return `昨天 ${hm}`;
    return `${d.getMonth() + 1}月${d.getDate()}日 ${hm}`;
  }

  function formatFullTime(ts) {
    const d = new Date(ts * 1000);
    const pad = (n) => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  }

  function getDateGroupLabel(item) {
    if (item.pinned && state.filterType === 'all' && !state.query) {
      return '星标置顶';
    }
    const d = new Date(item.updated_at * 1000);
    const today = new Date();
    if (d.toDateString() === today.toDateString()) return '今天';
    const yesterday = new Date(today);
    yesterday.setDate(today.getDate() - 1);
    if (d.toDateString() === yesterday.toDateString()) return '昨天';
    const diffDays = Math.floor((today - d) / (1000 * 3600 * 24));
    if (diffDays <= 7) return '最近 7 天';
    return `${d.getFullYear()} 年 ${d.getMonth() + 1} 月`;
  }

  function parseFiles(content) {
    try {
      const arr = JSON.parse(content);
      return Array.isArray(arr) ? arr : [content];
    } catch {
      return [content];
    }
  }

  function formatHotkeyDisplay(hk) {
    if (hk === 'ctrl+shift+v') return 'Ctrl + Shift + V';
    if (hk === 'alt+v') return 'Alt + V';
    return '已关闭';
  }

  /* ==================== 数据加载与状态同步 ==================== */
  async function loadStats() {
    try {
      const stats = await api('/api/stats');
      state.stats = stats;
      const counts = stats.counts || {};
      document.querySelectorAll('[data-count]').forEach((el) => {
        const key = el.getAttribute('data-count');
        el.textContent = counts[key] ?? 0;
      });
      storageSize.textContent = formatBytes(stats.storage_bytes);
      storageDesc.textContent = `已持久守护 ${stats.total} 条 · ${stats.pinned} 条星标`;
    } catch (err) {
      console.error(err);
    }
  }

  async function loadSettings() {
    try {
      const settings = await api('/api/settings');
      applySettings(settings);
    } catch (err) {
      console.error(err);
    }
  }

  function applySettings(settings) {
    state.settings = settings;
    const theme = settings.theme === 'dark' ? 'dark' : 'light';
    document.documentElement.setAttribute('data-theme', theme);
    themeLabel.textContent = theme === 'dark' ? '浅色' : '深色';

    const paused = Boolean(settings.paused);
    pauseToggleBtn.classList.toggle('paused', paused);
    pauseBtnText.textContent = paused ? '隐私暂停' : '监听中';
    pauseBanner.classList.toggle('hidden', !paused);
    guardStatusDot.classList.toggle('paused', paused);
    guardStatusLabel.textContent = paused ? '已暂停隐私记录' : '正在守护剪贴板';

    const activeHk = settings.active_hotkey || settings.hotkey || 'alt+v';
    hotkeyHint.innerHTML = activeHk === 'none'
      ? '全局呼出已关闭'
      : `全局呼出 <kbd>${formatHotkeyDisplay(activeHk)}</kbd>`;

    // 同步设置弹窗控件
    document.querySelectorAll('#themeSegmented button').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.themeVal === theme);
    });
    $('settingHotkey').value = settings.hotkey || 'alt+v';
    $('settingAutoStart').checked = Boolean(settings.auto_start);
    $('settingCloseToTray').checked = Boolean(settings.close_to_tray);
    $('settingHideOnCopy').checked = Boolean(settings.hide_on_copy);
    $('settingAlwaysOnTop').checked = Boolean(settings.always_on_top);
    $('settingDeduplicate').checked = Boolean(settings.deduplicate);
    $('settingMaxHistory').value = String(settings.max_history ?? 0);
  }

  async function updateSettings(patch, toastMsg = '') {
    try {
      const res = await api('/api/settings', {
        method: 'PATCH',
        body: JSON.stringify(patch),
      });
      if (res.settings) applySettings(res.settings);
      if (toastMsg) showToast(toastMsg);
    } catch (err) {
      showToast(err.message);
    }
  }

  /* ==================== 日期筛选与迷你月历 ==================== */
  function toDateStr(d) {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, '0');
    const day = String(d.getDate()).padStart(2, '0');
    return `${y}-${m}-${day}`;
  }

  function shiftDateStr(days) {
    const d = new Date();
    d.setDate(d.getDate() + days);
    return toDateStr(d);
  }

  function formatShortDate(ymd) {
    if (!ymd) return '';
    const parts = ymd.split('-');
    if (parts.length !== 3) return ymd;
    return `${Number(parts[1])}/${Number(parts[2])}`;
  }

  function describeActiveDate() {
    if (state.datePreset === 'today') return '今天';
    if (state.datePreset === 'yesterday') return '昨天';
    if (state.datePreset === '7d') return '近 7 天';
    if (state.datePreset === '30d') return '近 30 天';
    if (state.dateFrom && state.dateTo) {
      return state.dateFrom === state.dateTo
        ? state.dateFrom
        : `${state.dateFrom} ~ ${state.dateTo}`;
    }
    return '';
  }

  function updateDateFilterUI() {
    datePills.querySelectorAll('.date-pill').forEach((btn) => {
      btn.classList.toggle('active', btn.dataset.preset === state.datePreset);
    });

    const isCustom = state.datePreset === 'custom' && Boolean(state.dateFrom);
    calendarTriggerBtn.classList.toggle('active', isCustom);
    dateResetBtn.classList.toggle('hidden', state.datePreset === 'all');

    if (isCustom) {
      if (!state.dateTo || state.dateFrom === state.dateTo) {
        calendarTriggerLabel.textContent = state.dateFrom;
      } else {
        calendarTriggerLabel.textContent = `${formatShortDate(state.dateFrom)} ~ ${formatShortDate(state.dateTo)}`;
      }
    } else {
      calendarTriggerLabel.textContent = '按日历筛选';
    }
  }

  function applyDatePreset(preset) {
    state.datePreset = preset;
    state.calPendingStart = '';
    const today = toDateStr(new Date());

    if (preset === 'all') {
      state.dateFrom = '';
      state.dateTo = '';
    } else if (preset === 'today') {
      state.dateFrom = today;
      state.dateTo = today;
    } else if (preset === 'yesterday') {
      const y = shiftDateStr(-1);
      state.dateFrom = y;
      state.dateTo = y;
    } else if (preset === '7d') {
      state.dateFrom = shiftDateStr(-6);
      state.dateTo = today;
    } else if (preset === '30d') {
      state.dateFrom = shiftDateStr(-29);
      state.dateTo = today;
    }

    closeCalendar();
    updateDateFilterUI();
    fetchItems(false);
  }

  function applyCustomDateRange(fromStr, toStr) {
    let a = fromStr;
    let b = toStr || fromStr;
    if (a && b && a > b) {
      [a, b] = [b, a];
    }
    state.datePreset = 'custom';
    state.dateFrom = a;
    state.dateTo = b;
    state.calPendingStart = '';
    updateDateFilterUI();
    fetchItems(false);
  }

  async function loadActiveDates() {
    try {
      const params = new URLSearchParams({ type: state.filterType });
      const data = await api(`/api/dates?${params.toString()}`);
      state.activeDates = data.dates || {};
      if (state.calOpen) renderCalendar();
    } catch (err) {
      console.error(err);
    }
  }

  function openCalendar() {
    state.calOpen = true;
    // 若已选自定义日期，默认定位到该月
    if (state.dateFrom) {
      const parts = state.dateFrom.split('-').map(Number);
      if (parts.length === 3) {
        state.calViewYear = parts[0];
        state.calViewMonth = parts[1] - 1;
      }
    } else {
      const now = new Date();
      state.calViewYear = now.getFullYear();
      state.calViewMonth = now.getMonth();
    }
    calendarPopover.classList.remove('hidden');
    loadActiveDates();
    renderCalendar();
  }

  function closeCalendar() {
    state.calOpen = false;
    state.calPendingStart = '';
    calendarPopover.classList.add('hidden');
  }

  function renderCalendar() {
    const year = state.calViewYear;
    const month = state.calViewMonth;
    calMonthTitle.textContent = `${year} 年 ${month + 1} 月`;

    calModeTabs.querySelectorAll('button').forEach((b) => {
      b.classList.toggle('active', b.dataset.calMode === state.calMode);
    });

    const todayStr = toDateStr(new Date());
    const firstDay = new Date(year, month, 1);
    // 周一为第一列（0..6）
    const startOffset = (firstDay.getDay() + 6) % 7;
    const daysInMonth = new Date(year, month + 1, 0).getDate();

    const selFrom = state.calPendingStart || (state.datePreset === 'custom' ? state.dateFrom : '');
    const selTo = state.calPendingStart ? '' : (state.datePreset === 'custom' ? state.dateTo : '');

    calGrid.innerHTML = '';

    for (let i = 0; i < startOffset; i++) {
      const empty = document.createElement('span');
      empty.className = 'cal-day empty';
      empty.setAttribute('aria-hidden', 'true');
      calGrid.appendChild(empty);
    }

    for (let day = 1; day <= daysInMonth; day++) {
      const d = new Date(year, month, day);
      const ymd = toDateStr(d);
      const count = state.activeDates[ymd] || 0;

      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'cal-day';
      btn.dataset.date = ymd;
      btn.textContent = String(day);

      if (ymd === todayStr) btn.classList.add('today');

      if (selFrom && selTo) {
        if (ymd === selFrom && ymd === selTo) {
          btn.classList.add('selected');
        } else if (ymd === selFrom) {
          btn.classList.add('range-start');
        } else if (ymd === selTo) {
          btn.classList.add('range-end');
        } else if (ymd > selFrom && ymd < selTo) {
          btn.classList.add('in-range');
        }
      } else if (selFrom && ymd === selFrom) {
        btn.classList.add('selected');
      }

      if (count > 0) {
        const dot = document.createElement('span');
        dot.className = 'cal-dot';
        btn.appendChild(dot);
        btn.title = `${ymd} · 共 ${count} 条记录`;
      } else {
        btn.title = `${ymd} · 暂无记录`;
      }

      calGrid.appendChild(btn);
    }

    if (state.calMode === 'range') {
      calHint.textContent = state.calPendingStart
        ? `起点 ${state.calPendingStart}，请再点选结束日期`
        : '依次点选起止两天筛选日期区间';
    } else {
      calHint.textContent = '蓝点表示当天有剪贴板记录';
    }
  }

  async function fetchItems(append = false) {
    if (!append) {
      state.offset = 0;
    }
    const params = new URLSearchParams({
      type: state.filterType,
      q: state.query,
      limit: String(state.limit),
      offset: String(state.offset),
    });
    if (state.dateFrom) params.set('date_from', state.dateFrom);
    if (state.dateTo) params.set('date_to', state.dateTo);
    try {
      const data = await api(`/api/items?${params.toString()}`);
      state.total = data.total;
      if (append) {
        state.items = state.items.concat(data.items);
      } else {
        state.items = data.items;
        state.selectedIndex = state.items.length > 0 ? 0 : -1;
      }
      renderList();
      updateFilterSummary();
    } catch (err) {
      console.error(err);
    }
  }

  function updateFilterSummary() {
    if (state.query.trim()) {
      filterSummary.textContent = `命中 ${state.total} 条`;
    } else {
      filterSummary.textContent = `共 ${state.total} 条`;
    }
  }

  /* ==================== 渲染卡片列表 ==================== */
  function renderCardBody(item) {
    const q = state.query;
    const meta = item.metadata || {};

    if (item.item_type === 'image' && item.image_url) {
      const dims = meta.width && meta.height ? `${meta.width} × ${meta.height} px` : '图片截图';
      const sizeText = meta.size_bytes ? formatBytes(meta.size_bytes) : '';
      return `
        <div class="card-image-wrap">
          <div class="card-image-thumb-box" data-action="lightbox">
            <img src="${item.image_url}" alt="剪贴板图片" loading="lazy" />
          </div>
          <div class="card-image-meta">
            <strong>${dims}</strong>
            <span>${sizeText ? `PNG 无损存档 · ${sizeText}` : '点击查看大图'}</span>
            <span>双击卡片可直接复制原图粘贴</span>
          </div>
        </div>
      `;
    }

    if (item.item_type === 'color') {
      const cssColor = meta.color_css || item.content.trim();
      return `
        <div class="card-color-wrap">
          <div class="color-swatch" style="background: ${escapeHtml(cssColor)}"></div>
          <div>
            <div class="color-code">${highlightText(item.content.trim(), q)}</div>
            <div class="color-sub">标准色值 · 点击复制即可使用</div>
          </div>
        </div>
      `;
    }

    if (item.item_type === 'link') {
      const domain = meta.domain || '网页链接';
      const url = item.content.trim();
      return `
        <div class="card-link-wrap">
          <div class="card-link-info">
            <div class="card-link-domain">${highlightText(domain, q)}</div>
            <div class="card-link-url">${highlightText(url, q)}</div>
          </div>
          <a class="card-link-open" href="${escapeHtml(url)}" target="_blank" rel="noopener noreferrer" data-stop-card="1">打开</a>
        </div>
      `;
    }

    if (item.item_type === 'code') {
      return `<pre class="card-code">${highlightText(item.content, q)}</pre>`;
    }

    if (item.item_type === 'files') {
      const files = parseFiles(item.content);
      const shown = files.slice(0, 4);
      const rest = files.length - shown.length;
      const chips = shown
        .map((p) => {
          const name = p.split(/[\\/]/).filter(Boolean).pop() || p;
          return `<span class="file-chip" title="${escapeHtml(p)}">📄 <span>${highlightText(name, q)}</span></span>`;
        })
        .join('');
      const moreChip = rest > 0 ? `<span class="file-chip">+${rest} 个文件</span>` : '';
      return `<div class="card-files-list">${chips}${moreChip}</div>`;
    }

    return `<div class="card-text">${highlightText(item.content, q)}</div>`;
  }

  function renderCardStats(item) {
    const meta = item.metadata || {};
    if (item.item_type === 'image') {
      return meta.width ? `${meta.width}×${meta.height}` : '图片';
    }
    if (item.item_type === 'files') {
      const cnt = meta.file_count || parseFiles(item.content).length;
      return `${cnt} 个文件`;
    }
    const chars = meta.char_count ?? item.content.length;
    const lines = meta.line_count ?? item.content.split('\n').length;
    return lines > 1 ? `${chars} 字 · ${lines} 行` : `${chars} 字`;
  }

  function renderList() {
    clipList.innerHTML = '';

    if (state.items.length === 0) {
      emptyState.classList.remove('hidden');
      loadMoreWrap.classList.add('hidden');
      const dateDesc = describeActiveDate();
      emptyResetDateBtn.classList.toggle('hidden', !dateDesc);
      if (state.query && dateDesc) {
        emptyTitle.textContent = `在「${dateDesc}」没有找到包含「${state.query}」的记录`;
        emptyDesc.textContent = '你可以放宽日期范围，或更换搜索关键词再试试。';
      } else if (state.query) {
        emptyTitle.textContent = `没有找到包含「${state.query}」的记录`;
        emptyDesc.textContent = '可以换个关键词试试，或切换到“全部记录”查看完整历史。';
      } else if (dateDesc) {
        emptyTitle.textContent = `在「${dateDesc}」暂无剪贴板记录`;
        emptyDesc.textContent = '可以打开迷你日历，点击下方带蓝点的日期直接查看有记录的那一天。';
      } else if (state.filterType === 'pinned') {
        emptyTitle.textContent = '还没有星标收藏';
        emptyDesc.textContent = '点击任意记录右上角的星标图标，可将重要内容置顶并永久防止误删。';
      } else {
        emptyTitle.textContent = '随时复制，拾笺为你妥善珍藏';
        emptyDesc.innerHTML = '在任意软件按下 <kbd>Ctrl</kbd> + <kbd>C</kbd> 复制文字、链接、代码或截图，都会自动永久保存在这里，再也不会丢失。';
      }
      return;
    }

    emptyResetDateBtn.classList.add('hidden');

    emptyState.classList.add('hidden');
    let lastGroup = '';

    state.items.forEach((item, index) => {
      const group = getDateGroupLabel(item);
      if (group !== lastGroup) {
        const header = document.createElement('div');
        header.className = 'date-section-header';
        header.textContent = group;
        clipList.appendChild(header);
        lastGroup = group;
      }

      const card = document.createElement('article');
      card.className = `clip-card${item.pinned ? ' pinned' : ''}${index === state.selectedIndex ? ' selected' : ''}`;
      card.dataset.id = String(item.id);
      card.dataset.index = String(index);
      card.setAttribute('role', 'listitem');

      const typeLabel = TYPE_LABELS[item.item_type] || '文本';
      const copyCountHtml = item.copy_count > 1 ? `<span class="copy-count-badge">×${item.copy_count}</span>` : '';
      const noteHtml = item.note
        ? `<span class="note-tag" title="${escapeHtml(item.note)}">✦ ${highlightText(item.note, state.query)}</span>`
        : '';

      card.innerHTML = `
        <div class="card-header">
          <div class="card-meta-left">
            <span class="type-badge ${item.item_type}">${typeLabel}</span>
            <span class="source-pill" title="${escapeHtml(item.window_title || item.source_app)}">${highlightText(item.source_app || '系统剪贴板', state.query)}</span>
            <span class="time-label" title="${formatFullTime(item.updated_at)}">${formatRelativeTime(item.updated_at)}</span>
            ${copyCountHtml}
          </div>
          <div class="card-actions">
            <button class="card-act act-copy" data-action="copy" title="复制到剪贴板 (Enter)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round"><rect x="5.5" y="5.5" width="7.5" height="8" rx="1.5"/><path d="M10.5 5.5V4a1.5 1.5 0 00-1.5-1.5H4A1.5 1.5 0 002.5 4v5A1.5 1.5 0 004 10.5h1.5"/></svg>
              <span>复制</span>
            </button>
            <button class="card-act act-pin${item.pinned ? ' pinned' : ''}" data-action="pin" title="${item.pinned ? '取消星标 (S)' : '星标收藏并防误删 (S)'}">
              <svg viewBox="0 0 16 16" fill="${item.pinned ? 'currentColor' : 'none'}" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M8 2l1.8 3.65 4.03.58-2.92 2.84.69 4.01L8 11.18l-3.6 1.9.69-4.01-2.92-2.84 4.03-.58L8 2z"/></svg>
            </button>
            <button class="card-act" data-action="detail" title="查看全文、备注与编辑 (Space)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M1.8 8s2.3-4.2 6.2-4.2S14.2 8 14.2 8s-2.3 4.2-6.2 4.2S1.8 8 1.8 8z"/><circle cx="8" cy="8" r="1.8"/></svg>
            </button>
            <button class="card-act act-delete" data-action="delete" title="删除记录 (Del)">
              <svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.55" stroke-linecap="round" stroke-linejoin="round"><path d="M3 4.5h10M6.2 4.5V3.3a.5.5 0 01.5-.5h2.6a.5.5 0 01.5.5v1.2M4.4 4.5l.5 8a1 1 0 001 .9h4.2a1 1 0 001-.9l.5-8"/></svg>
            </button>
          </div>
        </div>
        <div class="card-body">${renderCardBody(item)}</div>
        <div class="card-footer">
          ${noteHtml}
          <div class="card-stats-right">
            <span>${renderCardStats(item)}</span>
          </div>
        </div>
      `;

      clipList.appendChild(card);
    });

    const hasMore = state.items.length < state.total;
    loadMoreWrap.classList.toggle('hidden', !hasMore);
  }

  /* ==================== 核心动作 ==================== */
  async function copyItem(itemId, { plain = false, buttonEl = null } = {}) {
    try {
      const res = await api(`/api/items/${itemId}/copy`, {
        method: 'POST',
        body: JSON.stringify({ plain }),
      });

      const card = clipList.querySelector(`.clip-card[data-id="${itemId}"]`);
      if (card) {
        card.classList.add('copied-flash');
        setTimeout(() => card.classList.remove('copied-flash'), 650);
      }
      if (buttonEl) {
        const span = buttonEl.querySelector('span');
        buttonEl.classList.add('done');
        if (span) span.textContent = '已复制';
        setTimeout(() => {
          buttonEl.classList.remove('done');
          if (span) span.textContent = '复制';
        }, 1000);
      }

      if (res.mode === 'image') {
        showToast('原图已复制到剪贴板，可直接 Ctrl+V 粘贴');
      } else if (res.mode === 'path_fallback') {
        showToast('原文件已移动，已为你复制文件路径文本');
      } else if (plain) {
        showToast('已转为纯文本复制到剪贴板');
      } else {
        showToast('已复制到剪贴板');
      }
    } catch (err) {
      showToast(err.message);
    }
  }

  async function togglePin(itemId) {
    try {
      const res = await api(`/api/items/${itemId}/pin`, { method: 'POST' });
      if (res.item) {
        showToast(res.item.pinned ? '已加入星标收藏（受防误删保护）' : '已取消星标');
        await Promise.all([fetchItems(false), loadStats()]);
        if (state.activeDrawerId === itemId) openDrawer(itemId);
      }
    } catch (err) {
      showToast(err.message);
    }
  }

  async function deleteItem(itemId, force = false) {
    const item = state.items.find((i) => i.id === itemId);
    if (item && item.pinned && !force) {
      openConfirm(
        '删除已收藏的记录？',
        '这条内容已点亮星标保护。确认要彻底删除它吗？',
        '确认删除',
        () => deleteItem(itemId, true)
      );
      return;
    }
    try {
      await api(`/api/items/${itemId}`, { method: 'DELETE' });
      if (state.activeDrawerId === itemId) closeDrawer();
      showToast('已删除该条记录');
      await Promise.all([fetchItems(false), loadStats()]);
    } catch (err) {
      showToast(err.message);
    }
  }

  /* ==================== 右侧详情抽屉 ==================== */
  function openDrawer(itemId) {
    const item = state.items.find((i) => i.id === itemId);
    if (!item) return;
    state.activeDrawerId = item.id;

    const typeLabel = TYPE_LABELS[item.item_type] || '文本';
    drawerBadges.innerHTML = `
      <span class="type-badge ${item.item_type}">${typeLabel}</span>
      <span class="source-pill">${escapeHtml(item.source_app || '系统剪贴板')}</span>
      ${item.pinned ? '<span class="note-tag">★ 已星标</span>' : ''}
    `;

    // 内容预览/编辑区
    if (item.item_type === 'image' && item.image_url) {
      drawerContentSection.innerHTML = `
        <div class="drawer-image-preview" id="drawerImagePreview">
          <img src="${item.image_url}" alt="图片详情" />
        </div>
      `;
      $('drawerImagePreview').addEventListener('click', () => openLightbox(item));
      drawerPlainCopyBtn.classList.add('hidden');
    } else if (item.item_type === 'files') {
      const files = parseFiles(item.content);
      drawerContentSection.innerHTML = `
        <div class="drawer-field">
          <label>包含的文件路径（共 ${files.length} 项）</label>
          <pre class="card-code" style="max-height:240px; overflow:auto;">${escapeHtml(files.join('\n'))}</pre>
        </div>
      `;
      drawerPlainCopyBtn.classList.remove('hidden');
      drawerPlainCopyBtn.textContent = '仅复制路径';
    } else {
      const isMono = item.item_type === 'code' || item.item_type === 'color';
      const colorHeader = item.item_type === 'color'
        ? `<div class="card-color-wrap" style="margin-bottom:10px;">
             <div class="color-swatch" style="background:${escapeHtml(item.metadata?.color_css || item.content.trim())}"></div>
             <div><div class="color-code">${escapeHtml(item.content.trim())}</div><div class="color-sub">色值预览</div></div>
           </div>`
        : '';
      drawerContentSection.innerHTML = `
        ${colorHeader}
        <textarea class="drawer-editor${isMono ? ' mono' : ''}" id="drawerContentEditor">${escapeHtml(item.content)}</textarea>
        <div class="drawer-edit-bar">
          <span>可直接修改并保存为常用内容</span>
          <button class="btn btn-soft" id="saveContentBtn" style="height:30px;">保存内容修改</button>
        </div>
      `;
      $('saveContentBtn').addEventListener('click', async () => {
        const val = $('drawerContentEditor').value;
        if (!val.trim()) {
          showToast('内容不能为空');
          return;
        }
        try {
          const res = await api(`/api/items/${item.id}/content`, {
            method: 'POST',
            body: JSON.stringify({ content: val }),
          });
          showToast('内容修改已持久保存');
          await Promise.all([fetchItems(false), loadStats()]);
          if (res.item) openDrawer(res.item.id);
        } catch (err) {
          showToast(err.message);
        }
      });
      drawerPlainCopyBtn.classList.remove('hidden');
      drawerPlainCopyBtn.textContent = '复制纯文本';
    }

    drawerNoteInput.value = item.note || '';
    drawerPinBtn.textContent = item.pinned ? '取消星标' : '星标收藏';

    const meta = item.metadata || {};
    const sizeSummary = item.item_type === 'image'
      ? `${meta.width || 0} × ${meta.height || 0} (${formatBytes(meta.size_bytes || 0)})`
      : item.item_type === 'files'
        ? `${parseFiles(item.content).length} 个文件`
        : `${item.content.length} 字符 / ${item.content.split('\n').length} 行`;

    drawerMetaGrid.innerHTML = `
      <div>
        <div class="meta-cell-label">来源应用</div>
        <div class="meta-cell-val">${escapeHtml(item.source_app || '系统剪贴板')}</div>
      </div>
      <div>
        <div class="meta-cell-label">内容规格</div>
        <div class="meta-cell-val">${escapeHtml(sizeSummary)}</div>
      </div>
      <div>
        <div class="meta-cell-label">记录时间</div>
        <div class="meta-cell-val">${formatFullTime(item.updated_at)}</div>
      </div>
      <div>
        <div class="meta-cell-label">复用次数</div>
        <div class="meta-cell-val">共 ${item.copy_count} 次</div>
      </div>
    `;

    drawerBackdrop.classList.remove('hidden');
    detailDrawer.classList.remove('hidden');
  }

  function closeDrawer() {
    state.activeDrawerId = null;
    drawerBackdrop.classList.add('hidden');
    detailDrawer.classList.add('hidden');
  }

  /* ==================== 图片灯箱 ==================== */
  function openLightbox(item) {
    if (!item || !item.image_url) return;
    state.activeLightboxItem = item;
    lightboxImg.src = item.image_url;
    const meta = item.metadata || {};
    lightboxInfo.textContent = `${item.source_app} · ${meta.width || ''}×${meta.height || ''} · ${formatRelativeTime(item.updated_at)}`;
    lightbox.classList.remove('hidden');
  }

  function closeLightbox() {
    state.activeLightboxItem = null;
    lightbox.classList.add('hidden');
    lightboxImg.src = '';
  }

  /* ==================== 确认框与弹窗 ==================== */
  function openConfirm(title, text, okLabel, onOk) {
    confirmTitle.textContent = title;
    confirmText.textContent = text;
    confirmOkBtn.textContent = okLabel;
    confirmCallback = onOk;
    confirmModal.classList.remove('hidden');
  }

  function closeConfirm() {
    confirmCallback = null;
    confirmModal.classList.add('hidden');
  }

  function closeAllModals() {
    newClipModal.classList.add('hidden');
    settingsModal.classList.add('hidden');
    closeConfirm();
  }

  /* ==================== SSE 实时推送 ==================== */
  function connectEvents() {
    if (state.eventSource) {
      state.eventSource.close();
    }
    const es = new EventSource('/api/events');
    state.eventSource = es;

    const handleLiveChange = () => {
      fetchItems(false);
      loadStats();
      loadActiveDates();
    };

    es.addEventListener('clip', handleLiveChange);
    es.addEventListener('updated', handleLiveChange);
    es.addEventListener('deleted', handleLiveChange);
    es.addEventListener('refresh', handleLiveChange);
    es.addEventListener('settings', (ev) => {
      try {
        applySettings(JSON.parse(ev.data));
      } catch {}
    });
    es.onerror = () => {
      es.close();
      setTimeout(connectEvents, 2000);
    };
  }

  /* ==================== 事件绑定 ==================== */
  // 左侧导航切换
  navList.addEventListener('click', (e) => {
    const btn = e.target.closest('.nav-item');
    if (!btn) return;
    state.filterType = btn.dataset.type;
    navList.querySelectorAll('.nav-item').forEach((n) => n.classList.toggle('active', n === btn));
    fetchItems(false);
    loadActiveDates();
  });

  // 日期快捷胶囊与迷你月历事件
  datePills.addEventListener('click', (e) => {
    const btn = e.target.closest('.date-pill');
    if (!btn) return;
    applyDatePreset(btn.dataset.preset);
  });

  dateResetBtn.addEventListener('click', () => applyDatePreset('all'));
  emptyResetDateBtn.addEventListener('click', () => applyDatePreset('all'));

  calendarTriggerBtn.addEventListener('click', (e) => {
    e.stopPropagation();
    if (state.calOpen) closeCalendar();
    else openCalendar();
  });

  calendarPopover.addEventListener('click', (e) => e.stopPropagation());

  document.addEventListener('click', (e) => {
    if (state.calOpen && !e.target.closest('.date-picker-anchor')) {
      closeCalendar();
    }
  });

  calModeTabs.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-cal-mode]');
    if (!btn) return;
    state.calMode = btn.dataset.calMode;
    state.calPendingStart = '';
    renderCalendar();
  });

  calTodayBtn.addEventListener('click', () => {
    const now = new Date();
    state.calViewYear = now.getFullYear();
    state.calViewMonth = now.getMonth();
    applyDatePreset('today');
  });

  calPrevMonth.addEventListener('click', () => {
    state.calViewMonth -= 1;
    if (state.calViewMonth < 0) {
      state.calViewMonth = 11;
      state.calViewYear -= 1;
    }
    renderCalendar();
  });

  calNextMonth.addEventListener('click', () => {
    state.calViewMonth += 1;
    if (state.calViewMonth > 11) {
      state.calViewMonth = 0;
      state.calViewYear += 1;
    }
    renderCalendar();
  });

  calClearBtn.addEventListener('click', () => applyDatePreset('all'));

  calGrid.addEventListener('click', (e) => {
    const btn = e.target.closest('.cal-day[data-date]');
    if (!btn) return;
    const picked = btn.dataset.date;
    if (state.calMode === 'single') {
      applyCustomDateRange(picked, picked);
      closeCalendar();
    } else {
      if (!state.calPendingStart) {
        state.calPendingStart = picked;
        renderCalendar();
      } else {
        applyCustomDateRange(state.calPendingStart, picked);
        closeCalendar();
      }
    }
  });

  // 搜索输入防抖
  searchInput.addEventListener('input', () => {
    state.query = searchInput.value;
    searchClearBtn.classList.toggle('hidden', !state.query);
    clearTimeout(state.searchTimer);
    state.searchTimer = setTimeout(() => fetchItems(false), 140);
  });

  searchClearBtn.addEventListener('click', () => {
    searchInput.value = '';
    state.query = '';
    searchClearBtn.classList.add('hidden');
    fetchItems(false);
    searchInput.focus();
  });

  // 卡片列表点击委托
  clipList.addEventListener('click', (e) => {
    if (e.target.closest('[data-stop-card]')) return;
    const card = e.target.closest('.clip-card');
    if (!card) return;
    const itemId = Number(card.dataset.id);
    const idx = Number(card.dataset.index);

    // 选中高亮
    if (state.selectedIndex !== idx) {
      state.selectedIndex = idx;
      clipList.querySelectorAll('.clip-card.selected').forEach((c) => c.classList.remove('selected'));
      card.classList.add('selected');
    }

    const actionEl = e.target.closest('[data-action]');
    if (!actionEl) return;
    const action = actionEl.dataset.action;

    if (action === 'copy') {
      copyItem(itemId, { buttonEl: actionEl });
    } else if (action === 'pin') {
      togglePin(itemId);
    } else if (action === 'detail') {
      openDrawer(itemId);
    } else if (action === 'delete') {
      deleteItem(itemId);
    } else if (action === 'lightbox') {
      const item = state.items.find((i) => i.id === itemId);
      if (item) openLightbox(item);
    }
  });

  // 双击卡片直接复制
  clipList.addEventListener('dblclick', (e) => {
    if (e.target.closest('button, a')) return;
    const card = e.target.closest('.clip-card');
    if (!card) return;
    const itemId = Number(card.dataset.id);
    const copyBtn = card.querySelector('.act-copy');
    copyItem(itemId, { buttonEl: copyBtn });
  });

  // 加载更多
  loadMoreBtn.addEventListener('click', () => {
    state.offset = state.items.length;
    fetchItems(true);
  });

  // 主题快捷切换
  themeToggleBtn.addEventListener('click', () => {
    const next = state.settings.theme === 'dark' ? 'light' : 'dark';
    updateSettings({ theme: next }, next === 'dark' ? '已切换至曜石静夜模式' : '已切换至宣纸暖白模式');
  });

  // 隐私暂停切换
  pauseToggleBtn.addEventListener('click', () => {
    const next = !state.settings.paused;
    updateSettings({ paused: next }, next ? '隐私模式已开启，暂停记录剪贴板' : '已恢复剪贴板实时守护');
  });
  resumeBannerBtn.addEventListener('click', () => {
    updateSettings({ paused: false }, '已恢复剪贴板实时守护');
  });

  // 安全清空未收藏
  $('clearUnpinnedBtn').addEventListener('click', () => {
    const pinnedCount = state.stats?.pinned || 0;
    const unpinnedCount = Math.max(0, (state.stats?.total || 0) - pinnedCount);
    if (unpinnedCount === 0) {
      showToast('当前没有可清理的未收藏记录');
      return;
    }
    openConfirm(
      '清空未收藏的历史记录？',
      `即将清理 ${unpinnedCount} 条普通历史记录。你的 ${pinnedCount} 条星标收藏将会被完整保留，绝不丢失。`,
      '安全清空',
      async () => {
        try {
          const res = await api('/api/clear', { method: 'POST' });
          showToast(`已安全清理 ${res.deleted} 条记录，星标收藏完好无损`);
          await Promise.all([fetchItems(false), loadStats()]);
        } catch (err) {
          showToast(err.message);
        }
      }
    );
  });

  // 随手记
  $('newClipBtn').addEventListener('click', () => {
    newClipContent.value = '';
    newClipNote.value = '';
    newClipModal.classList.remove('hidden');
    setTimeout(() => newClipContent.focus(), 50);
  });

  submitNewClipBtn.addEventListener('click', async () => {
    const content = newClipContent.value;
    if (!content.trim()) {
      showToast('请先输入要保存的内容');
      return;
    }
    try {
      await api('/api/items', {
        method: 'POST',
        body: JSON.stringify({ content, note: newClipNote.value }),
      });
      newClipModal.classList.add('hidden');
      showToast('已永久保存到拾笺');
      await Promise.all([fetchItems(false), loadStats()]);
    } catch (err) {
      showToast(err.message);
    }
  });

  async function loadStorageInfo() {
    try {
      const info = await api('/api/storage');
      const pathInput = $('storagePathInput');
      const badge = $('storageModeBadge');
      const resetBtn = $('resetStorageBtn');
      if (pathInput) pathInput.value = info.data_dir || '';
      if (badge) {
        badge.textContent = info.is_custom ? '自定义路径' : '默认路径';
        badge.classList.toggle('custom', Boolean(info.is_custom));
      }
      if (resetBtn) {
        resetBtn.classList.toggle('hidden', !info.is_custom);
      }
      const storageCard = document.querySelector('.storage-card');
      if (storageCard && info.data_dir) {
        storageCard.title = `当前存储路径：${info.data_dir}\n点击打开设置可更改路径`;
      }
    } catch (err) {
      console.error(err);
    }
  }

  // 设置弹窗
  $('openSettingsBtn').addEventListener('click', () => {
    loadSettings();
    loadStorageInfo();
    settingsModal.classList.remove('hidden');
  });

  // 左侧存储状态卡支持点击直达设置
  const sidebarStorageCard = document.querySelector('.storage-card');
  if (sidebarStorageCard) {
    sidebarStorageCard.style.cursor = 'pointer';
    sidebarStorageCard.addEventListener('click', () => {
      loadSettings();
      loadStorageInfo();
      settingsModal.classList.remove('hidden');
    });
  }

  // 浏览选择自定义存储文件夹
  $('browseStorageBtn').addEventListener('click', async () => {
    const btn = $('browseStorageBtn');
    const orig = btn.textContent;
    btn.disabled = true;
    btn.textContent = '选择中…';
    try {
      const res = await api('/api/storage/browse', { method: 'POST' });
      if (!res.cancelled && res.path) {
        $('storagePathInput').value = res.path;
        $('storagePathInput').focus();
        showToast(
          res.auto_subdir
            ? '已自动追加「拾笺数据」专属子目录，避免污染原文件夹'
            : '已选定文件夹，点击「应用路径」即可生效'
        );
      }
    } catch (err) {
      showToast(err.message);
    } finally {
      btn.disabled = false;
      btn.textContent = orig;
    }
  });

  // 应用自定义存储路径
  $('applyStorageBtn').addEventListener('click', async () => {
    const path = $('storagePathInput').value.trim();
    if (!path) {
      showToast('请先输入或浏览选择有效的存储文件夹');
      return;
    }
    const migrate = $('migrateStorageCheckbox').checked;
    const btn = $('applyStorageBtn');
    const orig = btn.textContent;
    btn.disabled = true;
    btn.textContent = '切换中…';
    try {
      const res = await api('/api/storage/path', {
        method: 'POST',
        body: JSON.stringify({ path, migrate }),
      });
      await Promise.all([loadStorageInfo(), loadStats(), loadActiveDates(), fetchItems(false)]);
      const subdirTip = res.auto_subdir ? '（已自动创建「拾笺数据」子文件夹防污染）' : '';
      if (migrate) {
        showToast(`存储路径已切换，迁移 ${res.migrated ?? 0} 条记录${subdirTip}`);
      } else {
        showToast(`存储路径已切换${subdirTip}`);
      }
    } catch (err) {
      showToast(err.message);
    } finally {
      btn.disabled = false;
      btn.textContent = orig;
    }
  });

  // 恢复默认存储路径
  $('resetStorageBtn').addEventListener('click', async () => {
    const migrate = $('migrateStorageCheckbox').checked;
    try {
      const res = await api('/api/storage/path', {
        method: 'POST',
        body: JSON.stringify({ reset_default: true, migrate }),
      });
      await Promise.all([loadStorageInfo(), loadStats(), loadActiveDates(), fetchItems(false)]);
      showToast(migrate ? `已恢复默认存储路径（迁移 ${res.migrated ?? 0} 条）` : '已恢复默认存储路径');
    } catch (err) {
      showToast(err.message);
    }
  });

  $('themeSegmented').addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-theme-val]');
    if (!btn) return;
    updateSettings({ theme: btn.dataset.themeVal });
  });

  $('settingHotkey').addEventListener('change', (e) => {
    updateSettings({ hotkey: e.target.value }, '全局快捷键设置已更新');
  });
  $('settingAutoStart').addEventListener('change', (e) => {
    updateSettings({ auto_start: e.target.checked }, e.target.checked ? '已开启开机自动启动' : '已关闭开机自动启动');
  });
  $('settingCloseToTray').addEventListener('change', (e) => {
    updateSettings({ close_to_tray: e.target.checked });
  });
  $('settingHideOnCopy').addEventListener('change', (e) => {
    updateSettings({ hide_on_copy: e.target.checked });
  });
  $('settingAlwaysOnTop').addEventListener('change', (e) => {
    updateSettings({ always_on_top: e.target.checked }, e.target.checked ? '已置顶窗口' : '已取消置顶');
  });
  $('settingDeduplicate').addEventListener('change', (e) => {
    updateSettings({ deduplicate: e.target.checked });
  });
  $('settingMaxHistory').addEventListener('change', (e) => {
    updateSettings({ max_history: Number(e.target.value) }, '历史保留策略已更新');
  });

  // 备份导出 / 导入 / 打开目录
  $('exportBackupBtn').addEventListener('click', () => {
    window.location.href = '/api/backup/export';
    showToast('正在导出完整备份文件…');
  });

  $('importBackupBtn').addEventListener('click', () => {
    $('importFileInput').click();
  });

  $('importFileInput').addEventListener('change', async (e) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    try {
      const text = await file.text();
      const json = JSON.parse(text);
      const res = await api('/api/backup/import', {
        method: 'POST',
        body: JSON.stringify(json),
      });
      showToast(`恢复完成：导入 ${res.imported} 条，跳过重复 ${res.skipped} 条`);
      await Promise.all([fetchItems(false), loadStats()]);
    } catch (err) {
      showToast(`导入失败：${err.message}`);
    }
  });

  $('openDataDirBtn').addEventListener('click', () => {
    api('/api/open-data-dir', { method: 'POST' }).catch(() => {});
  });

  // 抽屉事件
  drawerBackdrop.addEventListener('click', closeDrawer);
  drawerCloseBtn.addEventListener('click', closeDrawer);

  saveNoteBtn.addEventListener('click', async () => {
    if (!state.activeDrawerId) return;
    try {
      await api(`/api/items/${state.activeDrawerId}/note`, {
        method: 'POST',
        body: JSON.stringify({ note: drawerNoteInput.value }),
      });
      showToast('备注已保存');
      await fetchItems(false);
    } catch (err) {
      showToast(err.message);
    }
  });

  drawerCopyBtn.addEventListener('click', () => {
    if (state.activeDrawerId) copyItem(state.activeDrawerId);
  });
  drawerPlainCopyBtn.addEventListener('click', () => {
    if (state.activeDrawerId) copyItem(state.activeDrawerId, { plain: true });
  });
  drawerPinBtn.addEventListener('click', () => {
    if (state.activeDrawerId) togglePin(state.activeDrawerId);
  });
  drawerDeleteBtn.addEventListener('click', () => {
    if (state.activeDrawerId) deleteItem(state.activeDrawerId);
  });

  // 灯箱事件
  lightboxCloseBtn.addEventListener('click', closeLightbox);
  lightbox.addEventListener('click', (e) => {
    if (e.target === lightbox || e.target.classList.contains('lightbox-stage')) closeLightbox();
  });
  lightboxCopyBtn.addEventListener('click', () => {
    if (state.activeLightboxItem) copyItem(state.activeLightboxItem.id);
  });

  // 通用弹窗关闭
  document.querySelectorAll('[data-close-modal]').forEach((btn) => {
    btn.addEventListener('click', () => {
      $(btn.dataset.closeModal).classList.add('hidden');
    });
  });
  [newClipModal, settingsModal, confirmModal].forEach((modal) => {
    modal.addEventListener('click', (e) => {
      if (e.target === modal) modal.classList.add('hidden');
    });
  });

  confirmCancelBtn.addEventListener('click', closeConfirm);
  confirmOkBtn.addEventListener('click', () => {
    const fn = confirmCallback;
    closeConfirm();
    if (fn) fn();
  });

  /* ==================== 全键盘流快捷键 ==================== */
  document.addEventListener('keydown', (e) => {
    const isTyping = ['INPUT', 'TEXTAREA', 'SELECT'].includes(document.activeElement?.tagName);

    // Ctrl+F 聚焦搜索
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') {
      e.preventDefault();
      searchInput.focus();
      searchInput.select();
      return;
    }

    if (e.key === 'Escape') {
      if (state.calOpen) {
        closeCalendar();
        return;
      }
      if (!lightbox.classList.contains('hidden')) {
        closeLightbox();
        return;
      }
      if (!confirmModal.classList.contains('hidden') || !settingsModal.classList.contains('hidden') || !newClipModal.classList.contains('hidden')) {
        closeAllModals();
        return;
      }
      if (!detailDrawer.classList.contains('hidden')) {
        closeDrawer();
        return;
      }
      if (state.query) {
        searchInput.value = '';
        state.query = '';
        searchClearBtn.classList.add('hidden');
        fetchItems(false);
        return;
      }
      if (state.datePreset !== 'all') {
        applyDatePreset('all');
        return;
      }
      api('/api/window/hide', { method: 'POST' }).catch(() => {});
      return;
    }

    if (isTyping) {
      if (e.key === 'ArrowDown' && document.activeElement === searchInput && state.items.length > 0) {
        e.preventDefault();
        searchInput.blur();
        selectIndex(0);
      }
      return;
    }

    if (e.key === '/') {
      e.preventDefault();
      searchInput.focus();
      return;
    }

    if (state.items.length === 0) return;

    if (e.key === 'ArrowDown') {
      e.preventDefault();
      selectIndex(Math.min(state.items.length - 1, state.selectedIndex + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      selectIndex(Math.max(0, state.selectedIndex - 1));
    } else if (e.key === 'Enter' && state.selectedIndex >= 0) {
      e.preventDefault();
      const item = state.items[state.selectedIndex];
      if (item) {
        const card = clipList.querySelector(`.clip-card[data-id="${item.id}"]`);
        copyItem(item.id, { buttonEl: card?.querySelector('.act-copy') });
      }
    } else if (e.key === ' ' && state.selectedIndex >= 0) {
      e.preventDefault();
      const item = state.items[state.selectedIndex];
      if (item) {
        if (state.activeDrawerId === item.id) closeDrawer();
        else openDrawer(item.id);
      }
    } else if (e.key.toLowerCase() === 's' && state.selectedIndex >= 0) {
      e.preventDefault();
      const item = state.items[state.selectedIndex];
      if (item) togglePin(item.id);
    } else if (e.key === 'Delete' && state.selectedIndex >= 0) {
      e.preventDefault();
      const item = state.items[state.selectedIndex];
      if (item) deleteItem(item.id);
    }
  });

  function selectIndex(idx) {
    state.selectedIndex = idx;
    clipList.querySelectorAll('.clip-card').forEach((card) => {
      const active = Number(card.dataset.index) === idx;
      card.classList.toggle('selected', active);
      if (active) {
        card.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
      }
    });
  }

  /* ==================== 定时刷新相对时间 ==================== */
  setInterval(() => {
    if (state.items.length > 0 && document.visibilityState === 'visible') {
      clipList.querySelectorAll('.clip-card').forEach((card) => {
        const id = Number(card.dataset.id);
        const item = state.items.find((i) => i.id === id);
        const timeEl = card.querySelector('.time-label');
        if (item && timeEl) {
          timeEl.textContent = formatRelativeTime(item.updated_at);
        }
      });
    }
  }, 30000);

  /* ==================== 初始化 ==================== */
  async function boot() {
    updateDateFilterUI();
    await Promise.all([loadSettings(), loadStorageInfo(), loadStats(), loadActiveDates(), fetchItems(false)]);
    connectEvents();
  }

  boot();
})();
