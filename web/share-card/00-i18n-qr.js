
  const REPO_URL = "https://github.com/lihuanyu0w0/collie";
  const REPO_DISPLAY = "github.com/lihuanyu0w0/collie";
  const MAX_MULTI_SELECT = 8;
  const MAX_MULTI_CANDIDATES = 12;
  const MAX_CODE_LINES = 44;
  const SAFARI_MAX_CANVAS_AREA = 16000000;

  const $ = (s, el = document) => (el && typeof el.querySelector === "function" ? el.querySelector(s) : null);
  const $$ = (s, el = document) => (el && typeof el.querySelectorAll === "function" ? Array.from(el.querySelectorAll(s)) : []);
  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
  const interp = (tpl, vars) => (!vars ? String(tpl ?? "") : String(tpl ?? "").replace(/\{([a-zA-Z0-9_]+)\}/g, (m, k) => (vars[k] !== undefined && vars[k] !== null ? String(vars[k]) : m)));
  const SHARE_I18N = {
    zh: {
      "share.modalTitle": "生成对话分享图",
      "share.modalCloseAria": "关闭分享图弹窗",
      "share.ctxLabel": "上下文范围",
      "share.ctxWithQ": "含提问",
      "share.ctxWithQEmpty": "当前消息无关联提问",
      "share.ctxWithQUserSelf": "自己的消息无关联提问",
      "share.ctxReplyOnly": "仅回复",
      "share.ctxMsgOnly": "仅此条",
      "share.ctxExcerptOnly": "仅摘录",
      "share.ctxMulti": "连选多条",
      "share.selStripActive": "当前仅分享所选摘录",
      "share.selStripFull": "当前为完整消息",
      "share.selStripMulti": "多条模式展示完整消息",
      "share.selUseFull": "切回完整消息",
      "share.selRestoreExcerpt": "恢复所选摘录",
      "share.selBadge": "精选摘录",
      "share.modeSelection": "精选摘录",
      "share.modeQASelection": "问答 · 精选摘录",
      "share.multiHint": "勾选要收入分享图的相邻消息（最多 {max} 条）",
      "share.multiCount": "已连选 {n} 条",
      "share.widthLabel": "画布宽度",
      "share.widthStandard": "标准 760px",
      "share.widthWide": "宽幅 920px",
      "share.toggleToLight": "切浅色",
      "share.toggleToDark": "切深色",
      "share.toggleThemeTitle": "临时切换本次分享图的浅/深外观（不影响 Collie 全局主题）",
      "share.optEyebrow": "显示话题眉标",
      "share.optEyebrowSub": "便于阅读者快速了解上下文",
      "share.privacyLabel": "隐私保护与打码",
      "share.optHideUser": "隐藏时间",
      "share.optHideUserSub": "隐去眉标中的日期与时间",
      "share.optSanitize": "自动脱敏路径与敏感词",
      "share.optSanitizeSub": "遮蔽本地路径、密钥、IP 与环境变量",
      "share.redactIdle": "点击卡片任意段落可局部打码",
      "share.redactIdlePng": "点左下角「局部打码」可点选遮挡段落",
      "share.redactCount": "已手动局部打码 {n} 处（点击可恢复）",
      "share.redactReset": "重置",
      "share.redactResetToast": "已恢复全部手动打码段落",
      "share.redactOverlay": "已打码 · 点击恢复",
      "share.redactCanvas": "REDACTED · 已隐私打码",
      "share.redactClickTitle": "点击切换此段打码",
      "share.stampLabel": "品牌底栏",
      "share.optStamp": "展示来源印章与二维码",
      "share.optStampSub": "极细分割线 · 开源仓入口",
      "share.brandTitle": "Collie · 你的个人 Super Agent",
      "share.brandSub": "开源 · 本地优先",
      "share.brandUrlHint": "扫码查看开源项目",
      "share.stageHint": "点击卡片正文任意段可局部打码",
      "share.pngPreviewHint": "右键可拷贝图片、长按可保存 · 纯前端本地绘制 3× 高清 PNG",
      "share.pngAlt": "Collie 对话分享图预览",
      "share.redactModeBtn": "局部打码",
      "share.previewPng": "返回成图",
      "share.backToEdit": "局部打码",
      "share.copyBtn": "复制图片",
      "share.copiedBtn": "已复制",
      "share.downloadBtn": "下载 PNG",
      "share.copiedToast": "已复制 3× 高清 PNG 到剪贴板",
      "share.copyHttpFallback": "当前为 HTTP 链接，浏览器限制写入剪贴板，可右键预览图复制或点下载 PNG",
      "share.copyFallbackToast": "当前环境限制写入剪贴板，可右键预览图复制或点下载 PNG",
      "share.downloadedToast": "已开始下载 3× 高清 PNG",
      "share.iosSaveHint": "已生成 3× 高清 PNG，可长按图片存储到相册或点击下载",
      "share.renderFailed": "生成分享图失败，请重试",
      "share.badgeSingle": "单条摘录",
      "share.badgeMulti": "对话摘录",
      "share.qSeal": "问",
      "share.aTag": "答",
      "share.modeQA": "问答",
      "share.modeExcerpt": "摘录",
      "share.defaultTopic": "对话摘录",
      "share.imageChip": "图片 · {name}",
      "share.imageLabel": "图片",
      "share.imageTagSingle": "[图片]",
      "share.imageTagMulti": "[图片 ×{n}]",
      "share.attachTagSingle": "[附件]",
      "share.attachTagMulti": "[附件 ×{n}]",
      "share.attachChip": "附件 · {n} 个文件",
      "share.moreLines": "… 其余 {n} 行已省略",
      "share.themeLight": "浅色",
      "share.themeDark": "深色",
      "share.coat.border-collie": "边牧",
      "share.coat.shiba": "柴犬",
      "share.coat.husky": "哈士奇",
      "share.coat.russian-blue": "俄蓝",
      "share.coat.ragdoll": "布偶",
      "share.coat.black-cat": "黑猫",
    },
    en: {
      "share.modalTitle": "Share conversation",
      "share.modalCloseAria": "Close share card dialog",
      "share.ctxLabel": "Context",
      "share.ctxWithQ": "With prompt",
      "share.ctxWithQEmpty": "No linked prompt for this message",
      "share.ctxWithQUserSelf": "No linked prompt for your own message",
      "share.ctxReplyOnly": "Reply only",
      "share.ctxMsgOnly": "This message",
      "share.ctxExcerptOnly": "Excerpt only",
      "share.ctxMulti": "Multi-select",
      "share.selStripActive": "Sharing selected excerpt",
      "share.selStripFull": "Showing full message",
      "share.selStripMulti": "Multi-select uses full messages",
      "share.selUseFull": "Use full message",
      "share.selRestoreExcerpt": "Restore excerpt",
      "share.selBadge": "Selection",
      "share.modeSelection": "Selection",
      "share.modeQASelection": "Q&A · Selection",
      "share.multiHint": "Pick nearby messages to include (up to {max})",
      "share.multiCount": "{n} messages",
      "share.widthLabel": "Card width",
      "share.widthStandard": "Standard 760px",
      "share.widthWide": "Wide 920px",
      "share.toggleToLight": "Light",
      "share.toggleToDark": "Dark",
      "share.toggleThemeTitle": "Temporarily switch light/dark for this share card only",
      "share.optEyebrow": "Show topic header",
      "share.optEyebrowSub": "Give readers quick context",
      "share.privacyLabel": "Privacy & redaction",
      "share.optHideUser": "Hide timestamp",
      "share.optHideUserSub": "Omit date and time from the header",
      "share.optSanitize": "Auto-mask paths & secrets",
      "share.optSanitizeSub": "Mask file paths, tokens, IPs & env vars",
      "share.redactIdle": "Click any block on the card to redact",
      "share.redactIdlePng": "Click Redact blocks below to mask specific paragraphs",
      "share.redactCount": "{n} redacted (click to restore)",
      "share.redactReset": "Reset",
      "share.redactResetToast": "Cleared manual redactions",
      "share.redactOverlay": "Redacted · Click to restore",
      "share.redactCanvas": "REDACTED",
      "share.redactClickTitle": "Click to toggle redaction",
      "share.stampLabel": "Footer stamp",
      "share.optStamp": "Show Collie stamp & QR",
      "share.optStampSub": "Hairline divider · Open-source repo link",
      "share.brandTitle": "Collie · Your Personal Super Agent",
      "share.brandSub": "Open-source · Local-first",
      "share.brandUrlHint": "Scan to explore on GitHub",
      "share.stageHint": "Click any block to redact",
      "share.pngPreviewHint": "Right-click to copy or long-press to save · 3× HD PNG rendered locally",
      "share.pngAlt": "Collie conversation share image preview",
      "share.redactModeBtn": "Redact blocks",
      "share.previewPng": "Back to PNG",
      "share.backToEdit": "Redact blocks",
      "share.copyBtn": "Copy image",
      "share.copiedBtn": "Copied",
      "share.downloadBtn": "Download PNG",
      "share.copiedToast": "Copied 3× HD PNG to clipboard",
      "share.copyHttpFallback": "HTTP connection blocks clipboard image write — right-click the preview image to copy or click Download PNG",
      "share.copyFallbackToast": "Clipboard image write is restricted here — right-click the preview image to copy or click Download PNG",
      "share.downloadedToast": "Downloading 3× HD PNG",
      "share.iosSaveHint": "3× HD PNG ready — long-press image to save or tap Download",
      "share.renderFailed": "Failed to render share image",
      "share.badgeSingle": "Excerpt",
      "share.badgeMulti": "Thread excerpt",
      "share.qSeal": "Q",
      "share.aTag": "A",
      "share.modeQA": "Q&A",
      "share.modeExcerpt": "Excerpt",
      "share.defaultTopic": "Conversation",
      "share.imageChip": "Image · {name}",
      "share.imageLabel": "Image",
      "share.imageTagSingle": "[Image]",
      "share.imageTagMulti": "[Images ×{n}]",
      "share.attachTagSingle": "[Attachment]",
      "share.attachTagMulti": "[Attachments ×{n}]",
      "share.attachChip": "{n} attachment(s)",
      "share.moreLines": "… {n} more lines omitted",
      "share.themeLight": "Light",
      "share.themeDark": "Dark",
      "share.coat.border-collie": "Border Collie",
      "share.coat.shiba": "Shiba",
      "share.coat.husky": "Husky",
      "share.coat.russian-blue": "Russian Blue",
      "share.coat.ragdoll": "Ragdoll",
      "share.coat.black-cat": "Black Cat",
    },
  };
  function registerShareI18n() {
    const I = typeof window !== "undefined" ? window.CollieI18n : null;
    if (!I?.D) return;
    for (const lang of ["zh", "en"]) {
      const dst = I.D[lang];
      const src = SHARE_I18N[lang];
      if (!dst || !src) continue;
      for (const k of Object.keys(src)) {
        if (!Object.prototype.hasOwnProperty.call(dst, k)) dst[k] = src[k];
      }
    }
  }
  registerShareI18n();
  const curLang = () => (typeof window !== "undefined" && window.CollieI18n ? window.CollieI18n.getLang() : "zh");
  const tr = (key, fallback, vars) => {
    const I = typeof window !== "undefined" ? window.CollieI18n : null;
    const lang = curLang() === "en" ? "en" : "zh";
    const localTpl = SHARE_I18N[lang]?.[key];
    if (I?.t) {
      const hasShared = !!(I.D?.[lang] && Object.prototype.hasOwnProperty.call(I.D[lang], key));
      if (hasShared || localTpl === undefined) return I.t(key, vars, localTpl ?? fallback);
    }
    return interp(localTpl ?? fallback, vars);
  };

  const COLLIE_MARK_PATHS = [
    "M9.5 31.5c6.5-1.4 12-3.2 17-6.2 2.6-3 5.2-5 8.4-5.9L38.4 10l6.4 10.4c4.6 3.2 7.2 8.4 7.4 14.6.2 3.6 1.4 6 2.8 8.2-1.6 1.4-2.4 3.4-2.4 5.8 0 2.2-.6 4-1.6 5.6",
    "M38.4 10l-3.6 3.2",
    "M9.5 31.5c1.2 2.6 4.6 4 10 4 3.4 0 6.4 1 8.8 3",
    "M28.3 38.5c-.4 2.8.6 4.6 2.6 5.8-.8 2.2-.2 4.2 1.8 5.6-.2 1.8.4 3.2 1.6 4.4",
    "M37 37c2 2.4 2.6 5.2 2 8.4M44 35c2.2 2.6 3 5.6 2.4 9",
  ];
  const COLLIE_SVG = `<svg viewBox="0 0 64 64" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" stroke-linejoin="round">${COLLIE_MARK_PATHS.map((d) => `<path d="${d}"/>`).join("")}</g><circle cx="30.6" cy="26.2" r="1.65" fill="currentColor"/><circle cx="10" cy="31.6" r="1.95" fill="currentColor"/></svg>`;
  const COLLIE_SVG_SM = `<svg viewBox="0 0 64 64" aria-hidden="true"><g fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round">${COLLIE_MARK_PATHS.map((d) => `<path d="${d}"/>`).join("")}</g><circle cx="30.6" cy="26.2" r="1.8" fill="currentColor"/><circle cx="10" cy="31.6" r="2.1" fill="currentColor"/></svg>`;
  const COLLIE_PAW_TOES = [
    [4.1, 11.5, 2.1, 2.55, -16],
    [8.7, 6.2, 2.1, 2.65, -6],
    [15.3, 6.2, 2.1, 2.65, 6],
    [19.9, 11.5, 2.1, 2.55, 16],
  ];
  const COLLIE_PAW_PAD_PATH = "M12 11.5c2.6 0 5.3 2.4 5.6 5.1.25 2.1-1.25 3.6-3.4 3.6h-4.4c-2.15 0-3.65-1.5-3.4-3.6.3-2.7 3-5.1 5.6-5.1Z";
  const COLLIE_PAW_SVG = `<svg viewBox="0 0 24 24" aria-hidden="true"><g transform="rotate(-16 12 12)"><ellipse cx="4.1" cy="11.5" rx="2.1" ry="2.55" transform="rotate(-16 4.1 11.5)"/><ellipse cx="8.7" cy="6.2" rx="2.1" ry="2.65" transform="rotate(-6 8.7 6.2)"/><ellipse cx="15.3" cy="6.2" rx="2.1" ry="2.65" transform="rotate(6 15.3 6.2)"/><ellipse cx="19.9" cy="11.5" rx="2.1" ry="2.55" transform="rotate(16 19.9 11.5)"/><path d="${COLLIE_PAW_PAD_PATH}"/></g></svg>`;
  const SUN_SVG = `<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="12" r="4"/><path d="M12 2v2.5M12 19.5V22M4.93 4.93l1.77 1.77M17.3 17.3l1.77 1.77M2 12h2.5M19.5 12H22M4.93 19.07l1.77-1.77M17.3 6.7l1.77-1.77"/></svg>`;
  const MOON_SVG = `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8Z"/></svg>`;
  const STEP_DONE_SVG = `<svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.4 6.2 5 8.8 9.7 3.6"/></svg>`;
  const STEP_ERR_SVG = `<svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M6 3.1v3.4"/><circle cx="6" cy="9" r=".8" fill="currentColor" stroke="none"/></svg>`;
  const DETAILS_CHEV_SVG = `<svg viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M2.8 4.4 6 7.6 9.2 4.4"/></svg>`;
  const SVG_NS = "http://www.w3.org/2000/svg";
  const XLINK_NS = "http://www.w3.org/1999/xlink";

  /* ──────────────────────────────────────────────────────────────────────────
     1. Real ISO/IEC 18004 QR Code Generator (Version 1–4, EC Level L, Byte)
        100% pure JS, zero dependencies, genuinely scannable by phone cameras.
     ────────────────────────────────────────────────────────────────────────── */
  const GF_EXP = new Uint8Array(512);
  const GF_LOG = new Uint8Array(256);
  (() => {
    let x = 1;
    for (let i = 0; i < 255; i++) {
      GF_EXP[i] = x;
      GF_LOG[x] = i;
      x <<= 1;
      if (x & 0x100) x ^= 0x11d;
    }
    for (let i = 255; i < 512; i++) GF_EXP[i] = GF_EXP[i - 255];
  })();

  function gfMul(a, b) {
    if (a === 0 || b === 0) return 0;
    return GF_EXP[GF_LOG[a] + GF_LOG[b]];
  }

  function rsGeneratorPoly(degree) {
    let poly = [1];
    for (let i = 0; i < degree; i++) {
      const next = new Array(poly.length + 1).fill(0);
      const factor = GF_EXP[i];
      for (let j = 0; j < poly.length; j++) {
        next[j] ^= poly[j];
        next[j + 1] ^= gfMul(poly[j], factor);
      }
      poly = next;
    }
    return poly;
  }

  function rsRemainder(data, ecLen) {
    const gen = rsGeneratorPoly(ecLen);
    const rem = new Uint8Array(ecLen);
    for (let i = 0; i < data.length; i++) {
      const factor = data[i] ^ rem[0];
      for (let j = 0; j < ecLen - 1; j++) rem[j] = rem[j + 1];
      rem[ecLen - 1] = 0;
      if (factor !== 0) {
        for (let j = 0; j < ecLen; j++) {
          rem[j] ^= gfMul(gen[j + 1], factor);
        }
      }
    }
    return rem;
  }

  const QR_VERSIONS_L = [
    { ver: 1, size: 21, dataCW: 19, ecCW: 7, maxBytes: 17, align: [] },
    { ver: 2, size: 25, dataCW: 34, ecCW: 10, maxBytes: 32, align: [18] },
    { ver: 3, size: 29, dataCW: 55, ecCW: 15, maxBytes: 53, align: [22] },
    { ver: 4, size: 33, dataCW: 80, ecCW: 20, maxBytes: 78, align: [26] },
  ];

  function encodeUtf8Bytes(str) {
    const s = String(str ?? "");
    if (typeof TextEncoder === "function") return Array.from(new TextEncoder().encode(s));
    const out = [];
    for (let i = 0; i < s.length; i++) {
      let c = s.charCodeAt(i);
      if (c < 0x80) out.push(c);
      else if (c < 0x800) out.push(0xc0 | (c >> 6), 0x80 | (c & 0x3f));
      else out.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 0x3f), 0x80 | (c & 0x3f));
    }
    return out;
  }

  function qrMaskBit(mask, r, c) {
    switch (mask) {
      case 0: return (r + c) % 2 === 0;
      case 1: return r % 2 === 0;
      case 2: return c % 3 === 0;
      case 3: return (r + c) % 3 === 0;
      case 4: return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
      case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
      case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
      case 7: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
      default: return false;
    }
  }

  function qrFormatBitsL(mask) {
    const data5 = (0b01 << 3) | (mask & 7);
    let rem = data5 << 10;
    for (let b = 14; b >= 10; b--) {
      if ((rem >> b) & 1) rem ^= (0x537 << (b - 10));
    }
    return ((data5 << 10) | rem) ^ 0x5412;
  }

  function qrWriteFormat(grid, N, fmt) {
    const bit = (i) => (fmt >> i) & 1;
    // Copy 1 (top-left finder perimeter)
    for (let i = 0; i <= 5; i++) grid[8][i] = bit(14 - i);
    grid[8][7] = bit(8);
    grid[8][8] = bit(7);
    grid[7][8] = bit(6);
    for (let i = 0; i <= 5; i++) grid[5 - i][8] = bit(5 - i);
    // Copy 2 (bottom-left & top-right)
    for (let i = 0; i < 7; i++) grid[N - 1 - i][8] = bit(14 - i);
    for (let i = 0; i < 8; i++) grid[8][N - 8 + i] = bit(7 - i);
  }

  function qrPenalty(grid, N) {
    let score = 0;
    // Rule 1: runs of 5+ same-color modules
    for (let r = 0; r < N; r++) {
      let run = 1;
      for (let c = 1; c < N; c++) {
        if (grid[r][c] === grid[r][c - 1]) {
          run++;
          if (run === 5) score += 3;
          else if (run > 5) score += 1;
        } else {
          run = 1;
        }
      }
    }
    for (let c = 0; c < N; c++) {
      let run = 1;
      for (let r = 1; r < N; r++) {
        if (grid[r][c] === grid[r - 1][c]) {
          run++;
          if (run === 5) score += 3;
          else if (run > 5) score += 1;
        } else {
          run = 1;
        }
      }
    }
    // Rule 2: 2x2 blocks
    for (let r = 0; r < N - 1; r++) {
      for (let c = 0; c < N - 1; c++) {
        const v = grid[r][c];
        if (v === grid[r][c + 1] && v === grid[r + 1][c] && v === grid[r + 1][c + 1]) score += 3;
      }
    }
    // Rule 3: finder-like 1:1:3:1:1 patterns
    const matchFinderRun = (arr, idx) => {
      const p1 = arr[idx] === 1 && arr[idx + 1] === 0 && arr[idx + 2] === 1 && arr[idx + 3] === 1 && arr[idx + 4] === 1 && arr[idx + 5] === 0 && arr[idx + 6] === 1;
      if (!p1) return false;
      const leftW = idx >= 4 && !arr[idx - 1] && !arr[idx - 2] && !arr[idx - 3] && !arr[idx - 4];
      const rightW = idx + 10 < N && !arr[idx + 7] && !arr[idx + 8] && !arr[idx + 9] && !arr[idx + 10];
      return leftW || rightW;
    };
    for (let r = 0; r < N; r++) {
      for (let c = 0; c <= N - 7; c++) if (matchFinderRun(grid[r], c)) score += 40;
    }
    const colArr = new Uint8Array(N);
    for (let c = 0; c < N; c++) {
      for (let r = 0; r < N; r++) colArr[r] = grid[r][c];
      for (let r = 0; r <= N - 7; r++) if (matchFinderRun(colArr, r)) score += 40;
    }
    // Rule 4: dark/light balance
    let dark = 0;
    for (let r = 0; r < N; r++) for (let c = 0; c < N; c++) dark += grid[r][c];
    const pct = (dark * 100) / (N * N);
    score += Math.floor(Math.abs(pct - 50) / 5) * 10;
    return score;
  }

  const qrMatrixCache = new Map();

  function buildQrMatrix(text) {
    const key = String(text ?? "");
    if (qrMatrixCache.has(key)) return qrMatrixCache.get(key);

    let bytes = encodeUtf8Bytes(key);
    let spec = QR_VERSIONS_L.find((v) => bytes.length <= v.maxBytes);
    if (!spec) {
      spec = QR_VERSIONS_L[QR_VERSIONS_L.length - 1];
      bytes = bytes.slice(0, spec.maxBytes);
    }

    const N = spec.size;
    const bits = [];
    const pushBits = (val, len) => {
      for (let i = len - 1; i >= 0; i--) bits.push((val >> i) & 1);
    };
    pushBits(0b0100, 4); // Byte mode
    pushBits(bytes.length, 8);
    for (let i = 0; i < bytes.length; i++) pushBits(bytes[i], 8);
    const maxDataBits = spec.dataCW * 8;
    const termLen = Math.min(4, maxDataBits - bits.length);
    for (let i = 0; i < termLen; i++) bits.push(0);
    while (bits.length % 8 !== 0) bits.push(0);

    const dataCW = new Uint8Array(spec.dataCW);
    let cwIdx = 0;
    for (let i = 0; i < bits.length; i += 8) {
      let b = 0;
      for (let k = 0; k < 8; k++) b = (b << 1) | bits[i + k];
      dataCW[cwIdx++] = b;
    }
    const padBytes = [0xec, 0x11];
    let padI = 0;
    while (cwIdx < spec.dataCW) {
      dataCW[cwIdx++] = padBytes[padI & 1];
      padI++;
    }

    const ecCW = rsRemainder(dataCW, spec.ecCW);
    const allCW = new Uint8Array(spec.dataCW + spec.ecCW);
    allCW.set(dataCW, 0);
    allCW.set(ecCW, spec.dataCW);

    const base = Array.from({ length: N }, () => new Uint8Array(N));
    const reserved = Array.from({ length: N }, () => new Uint8Array(N));

    const placeFinder = (r0, c0) => {
      for (let r = -1; r <= 7; r++) {
        for (let c = -1; c <= 7; c++) {
          const rr = r0 + r, cc = c0 + c;
          if (rr < 0 || rr >= N || cc < 0 || cc >= N) continue;
          reserved[rr][cc] = 1;
          const inBox = r >= 0 && r <= 6 && c >= 0 && c <= 6;
          if (!inBox) { base[rr][cc] = 0; continue; }
          const edge = r === 0 || r === 6 || c === 0 || c === 6;
          const core = r >= 2 && r <= 4 && c >= 2 && c <= 4;
          base[rr][cc] = (edge || core) ? 1 : 0;
        }
      }
    };
    placeFinder(0, 0);
    placeFinder(0, N - 7);
    placeFinder(N - 7, 0);

    for (const a of spec.align) {
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const rr = a + dr, cc = a + dc;
          reserved[rr][cc] = 1;
          base[rr][cc] = Math.max(Math.abs(dr), Math.abs(dc)) === 1 ? 0 : 1;
        }
      }
    }

    for (let i = 8; i < N - 8; i++) {
      reserved[6][i] = 1;
      reserved[i][6] = 1;
      base[6][i] = i % 2 === 0 ? 1 : 0;
      base[i][6] = i % 2 === 0 ? 1 : 0;
    }

    // Dark module & format info reservations
    reserved[4 * spec.ver + 9][8] = 1;
    base[4 * spec.ver + 9][8] = 1;
    for (let i = 0; i <= 8; i++) {
      reserved[8][i] = 1;
      reserved[i][8] = 1;
    }
    for (let i = N - 8; i < N; i++) reserved[8][i] = 1;
    for (let i = N - 7; i < N; i++) reserved[i][8] = 1;

    // Place data + EC bits in standard upward/downward 2-col zig-zag
    const totalBits = allCW.length * 8;
    let bitIdx = 0;
    let dir = -1;
    for (let col = N - 1; col > 0; col -= 2) {
      if (col === 6) col--;
      for (let step = 0; step < N; step++) {
        const r = dir === -1 ? (N - 1 - step) : step;
        for (let d = 0; d < 2; d++) {
          const c = col - d;
          if (reserved[r][c]) continue;
          const bit = bitIdx < totalBits ? ((allCW[bitIdx >> 3] >> (7 - (bitIdx & 7))) & 1) : 0;
          base[r][c] = bit;
          bitIdx++;
        }
      }
      dir = -dir;
    }

    let bestGrid = null;
    let bestScore = Infinity;
    for (let mask = 0; mask < 8; mask++) {
      const cand = base.map((row) => row.slice());
      for (let r = 0; r < N; r++) {
        for (let c = 0; c < N; c++) {
          if (!reserved[r][c] && qrMaskBit(mask, r, c)) cand[r][c] ^= 1;
        }
      }
      qrWriteFormat(cand, N, qrFormatBitsL(mask));
      const sc = qrPenalty(cand, N);
      if (sc < bestScore) {
        bestScore = sc;
        bestGrid = cand;
      }
    }

    const result = bestGrid.map((row) => Array.from(row));
    qrMatrixCache.set(key, result);
    return result;
  }

  function qrToSvg(text) {
    const m = buildQrMatrix(text);
    const N = m.length;
    const quiet = 2;
    const vb = N + quiet * 2;
    const px = vb * 2;
    let d = "";
    for (let r = 0; r < N; r++) {
      let c = 0;
      while (c < N) {
        if (!m[r][c]) { c++; continue; }
        let run = 1;
        while (c + run < N && m[r][c + run]) run++;
        d += `M${c + quiet},${r + quiet}h${run}v1h-${run}z`;
        c += run;
      }
    }
    return `<svg class="sc-qr-svg" viewBox="0 0 ${vb} ${vb}" width="${px}" height="${px}" fill="currentColor" stroke="none" stroke-width="0" shape-rendering="crispEdges" aria-hidden="true"><rect class="sc-qr-bg" x="0" y="0" width="${vb}" height="${vb}" fill="var(--sc-qr-bg, #ffffff)" stroke="none"/><path class="sc-qr-fg" d="${d}" fill="currentColor" stroke="none"/></svg>`;
  }

