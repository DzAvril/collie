  /* ──────────────────────────────────────────────────────────────────────────
     7. Dialog Controller & Safari/Mobile Export Orchestration
     ────────────────────────────────────────────────────────────────────────── */
  const bridge = {
    getContext: null,
    toast: null,
  };

  const state = {
    bundle: null,
    contextMode: "with-q", // with-q | reply-only | multi
    widthMode: "standard", // standard (760px) | wide (920px)
    themeOverride: "", // "" (follow Collie) | "light" | "dark"
    selectionText: "",
    selectionActive: false,
    multiSelectedIds: new Set(),
    showEyebrow: true,
    hideUser: false,
    sanitize: false,
    showStamp: true,
    redactedIds: new Set(),
    pngMode: true,
    pngNotice: "",
    pngNoticeKind: "", // "" | "http" | "copy" | "ios"
    pngRenderSeq: 0,
    copyFeedbackActive: false,
    lastUrl: "",
    lastCanvasMeta: null,
    wired: false,
  };

  let copyFeedbackTimer = 0;

  function notify(msg, tone = "") {
    if (typeof bridge.toast === "function") bridge.toast(msg, tone);
  }

  function releaseLastUrl() {
    if (state.lastUrl && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
      try { URL.revokeObjectURL(state.lastUrl); } catch {}
    }
    state.lastUrl = "";
  }

  function isNonSecureContext() {
    if (typeof window !== "undefined" && window.isSecureContext === false) return true;
    if (typeof window !== "undefined" && window.isSecureContext === true) return false;
    if (typeof location !== "undefined" && location.protocol === "http:") {
      const host = String(location.hostname || "").toLowerCase();
      if (host && host !== "localhost" && host !== "127.0.0.1" && host !== "[::1]") return true;
    }
    return false;
  }

  function resolvePngNotice(kind, explicitText = "") {
    if (kind === "http") {
      return tr("share.copyHttpFallback", "当前为 HTTP 链接，浏览器限制写入剪贴板，可右键预览图复制或点下载 PNG");
    }
    if (kind === "copy") {
      return tr("share.copyFallbackToast", "当前环境限制写入剪贴板，可右键预览图复制或点下载 PNG");
    }
    if (kind === "ios") {
      return tr("share.iosSaveHint", "已生成 3× 高清 PNG，可长按图片存储到相册或点击下载");
    }
    return explicitText || "";
  }

  function syncCopyBtnLabel(modal) {
    const btn = modal ? $("#sc-copy-btn", modal) : null;
    if (!btn) return;
    const lbl = $("#sc-copy-btn-label", btn) || btn.querySelector?.("span");
    const text = state.copyFeedbackActive
      ? tr("share.copiedBtn", "已复制")
      : tr("share.copyBtn", "复制图片");
    if (lbl) lbl.textContent = text;
  }

  function clearCopyFeedback(modal = getModal()) {
    if (copyFeedbackTimer) {
      clearTimeout(copyFeedbackTimer);
      copyFeedbackTimer = 0;
    }
    state.copyFeedbackActive = false;
    const btn = modal ? $("#sc-copy-btn", modal) : null;
    if (btn) btn.removeAttribute("data-copied");
    syncCopyBtnLabel(modal);
  }

  function flashCopySuccess(modal = getModal()) {
    clearCopyFeedback(modal);
    state.copyFeedbackActive = true;
    const btn = modal ? $("#sc-copy-btn", modal) : null;
    if (btn) btn.setAttribute("data-copied", "");
    syncCopyBtnLabel(modal);
    copyFeedbackTimer = setTimeout(() => {
      copyFeedbackTimer = 0;
      clearCopyFeedback();
    }, 1800);
  }

  function makeFilename() {
    const now = new Date();
    const pad = (n) => String(n).padStart(2, "0");
    const stamp = `${now.getFullYear()}${pad(now.getMonth() + 1)}${pad(now.getDate())}-${pad(now.getHours())}${pad(now.getMinutes())}`;
    const app = getActiveAppearance(state.themeOverride);
    return `collie-share-${stamp}-${app.coat}-${app.theme}.png`;
  }

  function isIOSStandalone() {
    if (typeof navigator === "undefined") return false;
    const ua = String(navigator.userAgent || "");
    const ios = /iPad|iPhone|iPod/.test(ua) || (navigator.platform === "MacIntel" && Number(navigator.maxTouchPoints || 0) > 1);
    const standalone = !!navigator.standalone || (typeof matchMedia === "function" && !!matchMedia("(display-mode: standalone)")?.matches);
    return ios && standalone;
  }

  const SHARE_CARD_MODAL_HTML = `<dialog id="share-card-modal" class="sc-sheet" closedby="any" aria-labelledby="sc-modal-title">
  <header class="sc-head">
    <div class="sc-head-left">
      <h2 id="sc-modal-title" data-i18n="share.modalTitle">生成对话分享图</h2>
      <span class="sc-theme-pill" id="sc-theme-pill"></span>
      <button type="button" class="sc-theme-toggle" id="sc-theme-toggle" data-i18n-title="share.toggleThemeTitle" title="临时切换本次分享图的浅/深外观（不影响 Collie 全局主题）"></button>
    </div>
    <button type="button" class="icon-btn" id="sc-modal-close" autofocus data-i18n-aria="share.modalCloseAria" data-i18n-title="common.closeEsc" aria-label="关闭分享图弹窗" title="关闭 (Esc)">
      <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6L6 18"/></svg>
    </button>
  </header>
  <div class="sc-body">
    <aside class="sc-controls" data-i18n-aria="share.modalTitle" aria-label="生成对话分享图">
      <div class="sc-group">
        <div class="sc-label"><span data-i18n="share.ctxLabel">上下文范围</span></div>
        <div class="sc-seg" role="group" data-i18n-aria="share.ctxLabel" aria-label="上下文范围">
          <button type="button" class="sc-seg-btn is-active" data-sc-ctx="with-q" aria-pressed="true" data-i18n="share.ctxWithQ">含提问</button>
          <button type="button" class="sc-seg-btn" data-sc-ctx="reply-only" aria-pressed="false" data-i18n="share.ctxReplyOnly">仅回复</button>
          <button type="button" class="sc-seg-btn" data-sc-ctx="multi" aria-pressed="false" data-i18n="share.ctxMulti">连选多条</button>
        </div>
        <div class="sc-sel-strip" id="sc-sel-strip" hidden>
          <span class="sc-sel-strip-txt" id="sc-sel-strip-txt"></span>
          <button type="button" class="sc-link-btn" id="sc-sel-scope-toggle"></button>
        </div>
        <div class="sc-multi-box" id="sc-multi-box" hidden>
          <p class="sc-multi-hint" id="sc-multi-hint"></p>
          <div class="sc-multi-list" id="sc-multi-list"></div>
        </div>
        <div class="sc-label"><span data-i18n="share.widthLabel">画布宽度</span></div>
        <div class="sc-seg" role="group" data-i18n-aria="share.widthLabel" aria-label="画布宽度">
          <button type="button" class="sc-seg-btn is-active" data-sc-width="standard" aria-pressed="true" data-i18n="share.widthStandard">标准 760px</button>
          <button type="button" class="sc-seg-btn" data-sc-width="wide" aria-pressed="false" data-i18n="share.widthWide">宽幅 920px</button>
        </div>
        <label class="sc-toggle">
          <span class="sc-toggle-txt">
            <span class="sc-toggle-title" data-i18n="share.optEyebrow">显示话题眉标</span>
            <span class="sc-toggle-sub" data-i18n="share.optEyebrowSub">便于阅读者快速了解上下文</span>
          </span>
          <span class="sc-switch">
            <input type="checkbox" id="sc-opt-eyebrow" checked>
            <span class="sc-switch-track"></span>
          </span>
        </label>
      </div>
      <div class="sc-group">
        <div class="sc-label"><span data-i18n="share.privacyLabel">隐私保护与打码</span></div>
        <label class="sc-toggle">
          <span class="sc-toggle-txt">
            <span class="sc-toggle-title" data-i18n="share.optHideUser">隐藏时间</span>
            <span class="sc-toggle-sub" data-i18n="share.optHideUserSub">隐去眉标中的日期与时间</span>
          </span>
          <span class="sc-switch">
            <input type="checkbox" id="sc-opt-hide-user">
            <span class="sc-switch-track"></span>
          </span>
        </label>
        <label class="sc-toggle">
          <span class="sc-toggle-txt">
            <span class="sc-toggle-title" data-i18n="share.optSanitize">自动脱敏路径与敏感词</span>
            <span class="sc-toggle-sub" data-i18n="share.optSanitizeSub">遮蔽本地路径、密钥、IP 与环境变量</span>
          </span>
          <span class="sc-switch">
            <input type="checkbox" id="sc-opt-sanitize">
            <span class="sc-switch-track"></span>
          </span>
        </label>
        <div class="sc-redact-bar">
          <span id="sc-redact-counter" data-i18n="share.redactIdle">点击卡片任意段落可局部打码</span>
          <button type="button" class="sc-link-btn" id="sc-redact-reset" hidden disabled data-i18n="share.redactReset">重置</button>
        </div>
      </div>
      <div class="sc-group">
        <div class="sc-label"><span data-i18n="share.stampLabel">品牌底栏</span></div>
        <label class="sc-toggle">
          <span class="sc-toggle-txt">
            <span class="sc-toggle-title" data-i18n="share.optStamp">展示来源印章与二维码</span>
            <span class="sc-toggle-sub" data-i18n="share.optStampSub">极细分割线 · 开源仓入口</span>
          </span>
          <span class="sc-switch">
            <input type="checkbox" id="sc-opt-stamp" checked>
            <span class="sc-switch-track"></span>
          </span>
        </label>
      </div>
    </aside>
    <div class="sc-stage" id="sc-stage">
      <div class="sc-stage-bar">
        <span class="sc-stage-tip"><span class="sc-stage-dot" aria-hidden="true"></span><span id="sc-stage-tip-text" data-i18n="share.pngPreviewHint">右键可拷贝图片、长按可保存 · 纯前端本地绘制 3× 高清 PNG</span></span>
      </div>
      <div class="sc-png-view" id="sc-png-view">
        <p class="sc-png-notice" id="sc-png-notice" role="status" aria-live="polite" hidden></p>
        <img class="sc-png-img" id="sc-png-img" alt="Collie 对话分享图预览">
      </div>
      <article class="sc-card" id="sc-live-card" data-i18n-aria="share.modalTitle" aria-label="生成对话分享图" hidden></article>
    </div>
  </div>
  <footer class="sc-foot">
    <div class="sc-foot-left">
      <button type="button" class="btn ghost small" id="sc-preview-toggle" data-i18n="share.redactModeBtn">局部打码</button>
      <span class="sc-png-meta" id="sc-png-meta">—</span>
    </div>
    <div class="sc-foot-acts">
      <button type="button" class="btn small" id="sc-download-btn">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="7 10 12 15 17 10"/><line x1="12" y1="15" x2="12" y2="3"/></svg>
        <span data-i18n="share.downloadBtn">下载 PNG</span>
      </button>
      <button type="button" class="btn primary small" id="sc-copy-btn">
        <svg class="ic-copy" viewBox="0 0 24 24" aria-hidden="true"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
        <svg class="ic-ok" viewBox="0 0 24 24" aria-hidden="true"><path d="M20 6 9 17l-5-5"/></svg>
        <span id="sc-copy-btn-label" data-i18n="share.copyBtn">复制图片</span>
      </button>
    </div>
  </footer>
</dialog>`;

  function applyShareModalI18n(modal) {
    if (!modal) return;
    registerShareI18n();
    const I = typeof window !== "undefined" ? window.CollieI18n : null;
    if (typeof I?.applyDOM === "function") {
      try { I.applyDOM(modal); return; } catch {}
    }
    $$("[data-i18n]", modal).forEach((el) => {
      const k = el.getAttribute?.("data-i18n");
      if (k) el.textContent = tr(k, el.textContent || "");
    });
    $$("[data-i18n-aria]", modal).forEach((el) => {
      const k = el.getAttribute?.("data-i18n-aria");
      if (k) el.setAttribute?.("aria-label", tr(k, el.getAttribute?.("aria-label") || ""));
    });
    $$("[data-i18n-title]", modal).forEach((el) => {
      const k = el.getAttribute?.("data-i18n-title");
      if (k) el.setAttribute?.("title", tr(k, el.getAttribute?.("title") || ""));
    });
  }

  function ensureModalMounted() {
    let modal = $("#share-card-modal");
    if (modal) return modal;
    if (typeof document === "undefined" || typeof document.createElement !== "function") return null;
    const host = document.body || document.documentElement;
    if (!host || typeof host.appendChild !== "function") return null;
    const wrap = document.createElement("div");
    wrap.innerHTML = SHARE_CARD_MODAL_HTML;
    modal = wrap.firstElementChild || (wrap.children && wrap.children[0]) || null;
    if (!modal) return null;
    host.appendChild(modal);
    applyShareModalI18n(modal);
    return modal;
  }

  function getModal() {
    return $("#share-card-modal");
  }

  function renderMultiChecklist(modal) {
    const box = $("#sc-multi-box", modal);
    const list = $("#sc-multi-list", modal);
    const hint = $("#sc-multi-hint", modal);
    if (!box || !list || !state.bundle) return;
    const show = state.contextMode === "multi";
    box.hidden = !show;
    if (!show) return;
    if (hint) hint.textContent = tr("share.multiHint", "勾选要收入分享图的相邻消息（最多 {max} 条）", { max: MAX_MULTI_SELECT });
    list.innerHTML = state.bundle.candidates.map((e) => {
      const id = entryIdOf(e);
      const checked = state.multiSelectedIds.has(id);
      const isUser = e.role === "user";
      const roleLbl = isUser ? tr("share.userSelf", "我") : state.bundle.assistantName;
      return `<label class="sc-multi-item${checked ? " is-selected" : ""}${isUser ? " is-user" : ""}">
        <input type="checkbox" data-sc-pick="${esc(id)}"${checked ? " checked" : ""}>
        <span class="sc-multi-role">${esc(roleLbl)}</span>
        <span class="sc-multi-snip">${esc(snippetOf(e))}</span>
      </label>`;
    }).join("");
  }

  function syncModalTexts(modal) {
    if (!modal) return;
    const app = getActiveAppearance(state.themeOverride);
    const themePill = $("#sc-theme-pill", modal);
    if (themePill) themePill.textContent = formatAppearanceBadge(app);

    const themeToggle = $("#sc-theme-toggle", modal);
    if (themeToggle) {
      const nextLabel = app.isDark
        ? tr("share.toggleToLight", "切浅色")
        : tr("share.toggleToDark", "切深色");
      const icon = app.isDark ? SUN_SVG : MOON_SVG;
      const tip = tr("share.toggleThemeTitle", "临时切换本次分享图的浅/深外观（不影响 Collie 全局主题）");
      themeToggle.innerHTML = `${icon}<span>${esc(nextLabel)}</span>`;
      themeToggle.setAttribute?.("title", tip);
      themeToggle.setAttribute?.("aria-label", `${nextLabel} · ${tip}`);
      themeToggle.setAttribute?.("aria-pressed", String(app.isThemeOverridden));
      themeToggle.classList?.toggle?.("is-override", app.isThemeOverridden);
    }

    const stage = $("#sc-stage", modal) || modal.querySelector?.(".sc-stage");
    if (stage) {
      stage.setAttribute?.("data-sc-theme", app.theme);
    }
    modal.setAttribute?.("data-card-width", state.widthMode === "wide" ? "wide" : "standard");

    const singleBtn = $('[data-sc-ctx="reply-only"]', modal);
    if (singleBtn && state.bundle) {
      if (state.selectionText && state.selectionActive) {
        singleBtn.textContent = tr("share.ctxExcerptOnly", "仅摘录");
      } else {
        singleBtn.textContent = state.bundle.target?.role === "user"
          ? tr("share.ctxMsgOnly", "仅此条")
          : tr("share.ctxReplyOnly", "仅回复");
      }
    }

    const selStrip = $("#sc-sel-strip", modal);
    if (selStrip) {
      const hasSel = !!state.selectionText;
      selStrip.hidden = !hasSel;
      if (hasSel) {
        const stripTxt = $("#sc-sel-strip-txt", selStrip);
        const stripBtn = $("#sc-sel-scope-toggle", selStrip);
        const inMulti = state.contextMode === "multi";
        if (stripTxt) {
          stripTxt.textContent = inMulti
            ? tr("share.selStripMulti", "多条模式展示完整消息")
            : (state.selectionActive
              ? tr("share.selStripActive", "当前仅分享所选摘录")
              : tr("share.selStripFull", "当前为完整消息"));
        }
        if (stripBtn) {
          stripBtn.textContent = (state.selectionActive && !inMulti)
            ? tr("share.selUseFull", "切回完整消息")
            : tr("share.selRestoreExcerpt", "恢复所选摘录");
        }
      }
    }

    const previewToggle = $("#sc-preview-toggle", modal);
    if (previewToggle) {
      previewToggle.textContent = state.pngMode
        ? tr("share.redactModeBtn", "局部打码")
        : tr("share.previewPng", "返回成图");
    }

    const n = state.redactedIds.size;
    const counter = $("#sc-redact-counter", modal);
    if (counter) {
      counter.textContent = n > 0
        ? tr("share.redactCount", "已手动局部打码 {n} 处（点击可恢复）", { n })
        : (state.pngMode
          ? tr("share.redactIdlePng", "点左下角「局部打码」可点选遮挡段落")
          : tr("share.redactIdle", "点击卡片任意段落可局部打码"));
    }
    const resetBtn = $("#sc-redact-reset", modal);
    if (resetBtn) {
      resetBtn.disabled = n === 0;
      resetBtn.hidden = n === 0;
    }

    syncCopyBtnLabel(modal);

    const notice = $("#sc-png-notice", modal);
    if (notice) {
      const txt = resolvePngNotice(state.pngNoticeKind, state.pngNotice);
      state.pngNotice = txt;
      notice.textContent = txt;
      notice.hidden = !txt;
    }
  }

  function refreshPngPreview(renderedOpt = null, blobPromiseOpt = null) {
    const modal = getModal();
    if (!modal || !state.bundle) return null;
    const out = (renderedOpt && blobPromiseOpt)
      ? { rendered: renderedOpt, blobPromise: blobPromiseOpt }
      : renderCurrentPng();
    if (!out) return null;
    const { rendered, blobPromise } = out;
    const seq = ++state.pngRenderSeq;
    state.lastCanvasMeta = { width: rendered.width, height: rendered.height, scale: rendered.scale };

    const img = $("#sc-png-img", modal);
    const meta = $("#sc-png-meta", modal);
    const notice = $("#sc-png-notice", modal);
    if (notice) {
      notice.textContent = state.pngNotice;
      notice.hidden = !state.pngNotice;
    }
    if (img) {
      img.alt = tr("share.pngAlt", "Collie 对话分享图预览");
    }

    blobPromise.then((blob) => {
      if (!blob || seq !== state.pngRenderSeq) return;
      let url = "";
      if (typeof URL !== "undefined" && typeof URL.createObjectURL === "function") {
        url = URL.createObjectURL(blob);
      } else if (typeof rendered.canvas?.toDataURL === "function") {
        try { url = rendered.canvas.toDataURL("image/png"); } catch {}
      }
      const prevUrl = state.lastUrl;
      state.lastUrl = url && url.startsWith("blob:") ? url : "";
      if (img && url) img.src = url;
      if (prevUrl && prevUrl !== url && typeof URL !== "undefined" && typeof URL.revokeObjectURL === "function") {
        try { URL.revokeObjectURL(prevUrl); } catch {}
      }
      if (meta) {
        const kb = Math.max(1, Math.round(blob.size / 1024));
        const scaleTag = rendered.scale === 3 ? "3× HD" : (rendered.scale === 2 ? "2× Retina" : `${rendered.scale}×`);
        meta.textContent = `${rendered.width} × ${rendered.height} px (${scaleTag}) · ${kb} KB · PNG`;
      }
    }).catch(() => {
      if (seq !== state.pngRenderSeq) return;
      notify(tr("share.renderFailed", "生成分享图失败，请重试"), "attn");
    });
    return out;
  }

  function renderPreview(opts = {}) {
    const modal = getModal();
    if (!modal || !state.bundle) return;

    const hasSelWithQ = state.selectionText && state.selectionActive
      ? (state.bundle.target?.role === "collie" && state.bundle.withQIds.length >= 2)
      : state.bundle.withQIds.length >= 2;
    if (state.contextMode === "with-q" && !hasSelWithQ) {
      state.contextMode = "reply-only";
    }

    $$("[data-sc-ctx]", modal).forEach((b) => {
      const mode = b.dataset.scCtx;
      const disabled = (mode === "with-q" && !hasSelWithQ)
        || (mode === "multi" && state.bundle.candidates.length < 2);
      b.disabled = disabled;
      if (mode === "with-q") {
        if (disabled) {
          const reason = (state.selectionText && state.selectionActive && state.bundle.target?.role === "user")
            ? tr("share.ctxWithQUserSelf", "自己的消息无关联提问")
            : tr("share.ctxWithQEmpty", "当前消息无关联提问");
          b.setAttribute("title", reason);
        } else {
          b.removeAttribute("title");
        }
      }
      const active = mode === state.contextMode;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-pressed", String(active));
    });

    $$("[data-sc-width]", modal).forEach((b) => {
      const wm = b.dataset.scWidth === "wide" ? "wide" : "standard";
      const active = wm === state.widthMode;
      b.classList.toggle("is-active", active);
      b.setAttribute("aria-pressed", String(active));
    });

    renderMultiChecklist(modal);
    syncModalTexts(modal);

    const liveCard = $("#sc-live-card", modal);
    const pngView = $("#sc-png-view", modal);
    const pngMeta = $("#sc-png-meta", modal);
    const stageTip = $("#sc-stage-tip-text", modal);
    if (stageTip) {
      stageTip.textContent = state.pngMode
        ? tr("share.pngPreviewHint", "右键可拷贝图片、长按可保存 · 纯前端本地绘制 3× 高清 PNG")
        : tr("share.stageHint", "点击卡片正文任意段可局部打码");
    }
    if (pngMeta) pngMeta.hidden = !state.pngMode;

    if (liveCard) {
      liveCard.hidden = state.pngMode;
      if (!state.pngMode) {
        const model = buildRenderModel(state.bundle, state);
        liveCard.innerHTML = model ? buildDomCardHtml(model, resolvePalette(state.themeOverride)) : "";
      }
    }
    if (pngView) pngView.hidden = !state.pngMode;
    if (state.pngMode && !opts.skipPngRefresh) {
      refreshPngPreview();
    }
  }

  function showPngPreviewView(rendered, blobPromise, noticeText = "", noticeKind = "") {
    const modal = getModal();
    if (!modal || !rendered) return;
    state.pngMode = true;
    state.pngNoticeKind = noticeKind || "";
    state.pngNotice = resolvePngNotice(state.pngNoticeKind, noticeText);
    renderPreview({ skipPngRefresh: true });
    refreshPngPreview(rendered, blobPromise);
  }

  function renderCurrentPng() {
    const model = buildRenderModel(state.bundle, state);
    if (!model) return null;
    try {
      const rendered = renderShareCanvas(model, resolvePalette(state.themeOverride));
      if (!rendered) return null;
      const blobPromise = rendered.ready
        ? rendered.ready.then(() => canvasToPngBlob(rendered.canvas))
        : canvasToPngBlob(rendered.canvas);
      return { rendered, blobPromise };
    } catch {
      notify(tr("share.renderFailed", "生成分享图失败，请重试"), "attn");
      return null;
    }
  }

  /* Safari-compatible clipboard copy: MUST invoke ClipboardItem SYNCHRONOUSLY
     in the click gesture call stack with an unresolved Promise<Blob>. */
  function copyShareImage() {
    const out = renderCurrentPng();
    if (!out) return false;
    const { rendered, blobPromise } = out;
    const insecure = isNonSecureContext();
    const canWrite = !insecure
      && typeof navigator !== "undefined"
      && !!navigator.clipboard
      && typeof navigator.clipboard.write === "function"
      && typeof ClipboardItem !== "undefined";

    const onSuccess = () => {
      state.pngNoticeKind = "";
      state.pngNotice = "";
      const modal = getModal();
      const notice = modal ? $("#sc-png-notice", modal) : null;
      if (notice) {
        notice.textContent = "";
        notice.hidden = true;
      }
      flashCopySuccess(modal);
      notify(tr("share.copiedToast", "已复制 3× 高清 PNG 到剪贴板"));
    };

    const onFallback = () => {
      const kind = isNonSecureContext() ? "http" : "copy";
      const fallbackMsg = resolvePngNotice(kind);
      showPngPreviewView(rendered, blobPromise, fallbackMsg, kind);
      notify(fallbackMsg, "attn");
    };

    if (canWrite) {
      try {
        const item = new ClipboardItem({ "image/png": blobPromise });
        const res = navigator.clipboard.write([item]);
        if (res && typeof res.then === "function") {
          res.then(onSuccess, onFallback);
        } else {
          onSuccess();
        }
        return true;
      } catch {
        // Fall through to PNG preview degradation below
      }
    }
    onFallback();
    return false;
  }

  function downloadShareImage() {
    const out = renderCurrentPng();
    if (!out) return false;
    const { rendered, blobPromise } = out;

    if (isIOSStandalone()) {
      const hint = resolvePngNotice("ios");
      showPngPreviewView(rendered, blobPromise, hint, "ios");
      notify(hint);
      return true;
    }

    blobPromise.then((blob) => {
      if (!blob) return;
      const url = typeof URL !== "undefined" && typeof URL.createObjectURL === "function"
        ? URL.createObjectURL(blob)
        : "";
      if (!url) {
        showPngPreviewView(rendered, Promise.resolve(blob), tr("share.pngPreviewHint", "右键可拷贝图片、长按可保存 · 纯前端本地绘制 3× 高清 PNG"));
        return;
      }
      const a = document.createElement("a");
      a.href = url;
      a.download = makeFilename();
      a.rel = "noopener";
      a.style.display = "none";
      document.body?.appendChild?.(a);
      a.click();
      a.remove?.();
      setTimeout(() => {
        try { URL.revokeObjectURL(url); } catch {}
      }, 15000);
      notify(tr("share.downloadedToast", "已开始下载 3× 高清 PNG"));
    }).catch(() => {
      notify(tr("share.renderFailed", "生成分享图失败，请重试"), "attn");
    });
    return true;
  }

  function closeModal() {
    const modal = getModal();
    if (!modal || !modal.open) return;
    modal.close();
  }

  function wireModalEvents(modal) {
    if (!modal || state.wired) return;
    state.wired = true;

    // Backdrop light-dismiss fallback when <dialog closedby="any"> is not supported
    if (typeof HTMLDialogElement === "undefined" || !("closedBy" in HTMLDialogElement.prototype)) {
      modal.addEventListener("click", (ev) => {
        if (ev.target !== modal) return;
        const r = modal.getBoundingClientRect();
        const inside = r.top <= ev.clientY && ev.clientY <= r.top + r.height
          && r.left <= ev.clientX && ev.clientX <= r.left + r.width;
        if (!inside) closeModal();
      });
    }

    modal.addEventListener("close", () => {
      state.pngRenderSeq++;
      state.pngMode = true;
      state.themeOverride = "";
      state.pngNotice = "";
      state.pngNoticeKind = "";
      clearCopyFeedback(modal);
      releaseLastUrl();
      const img = $("#sc-png-img", modal);
      if (img) img.removeAttribute("src");
    });

    $("#sc-modal-close", modal)?.addEventListener("click", () => closeModal());

    // Context mode, width mode, temporary light/dark export toggle & block redaction clicks
    modal.addEventListener("click", (ev) => {
      const ctxBtn = ev.target?.closest?.("[data-sc-ctx]");
      if (ctxBtn) {
        if (ctxBtn.disabled) return;
        state.contextMode = ctxBtn.dataset.scCtx || "with-q";
        renderPreview();
        return;
      }
      const widthBtn = ev.target?.closest?.("button[data-sc-width]");
      if (widthBtn) {
        const nextWidth = widthBtn.dataset.scWidth === "wide" ? "wide" : "standard";
        if (nextWidth !== state.widthMode) {
          state.widthMode = nextWidth;
          renderPreview();
        }
        return;
      }
      if (ev.target?.closest?.("#sc-theme-toggle")) {
        const cur = getActiveAppearance(state.themeOverride);
        const nextTheme = cur.isDark ? "light" : "dark";
        state.themeOverride = nextTheme === cur.globalTheme ? "" : nextTheme;
        renderPreview();
        return;
      }
      if (ev.target?.closest?.("#sc-sel-scope-toggle")) {
        if (!state.selectionText) return;
        if (state.contextMode === "multi") {
          state.selectionActive = true;
          state.contextMode = "reply-only";
        } else {
          state.selectionActive = !state.selectionActive;
        }
        state.redactedIds.clear();
        renderPreview();
        return;
      }
      const redactTarget = ev.target?.closest?.("#sc-live-card [data-rid]");
      if (redactTarget) {
        const rid = redactTarget.dataset.rid;
        if (!rid) return;
        if (state.redactedIds.has(rid)) state.redactedIds.delete(rid);
        else state.redactedIds.add(rid);
        renderPreview();
        return;
      }
    });

    // Multi-select checkboxes & option toggles
    modal.addEventListener("change", (ev) => {
      const pick = ev.target?.closest?.("[data-sc-pick]");
      if (pick) {
        const id = pick.dataset.scPick;
        if (pick.checked) {
          if (state.multiSelectedIds.size >= MAX_MULTI_SELECT) {
            pick.checked = false;
            return;
          }
          state.multiSelectedIds.add(id);
        } else {
          if (state.multiSelectedIds.size <= 1) {
            pick.checked = true;
            return;
          }
          state.multiSelectedIds.delete(id);
        }
        renderPreview();
        return;
      }
      const id = ev.target?.id || "";
      if (id === "sc-opt-eyebrow") { state.showEyebrow = !!ev.target.checked; renderPreview(); }
      else if (id === "sc-opt-hide-user") { state.hideUser = !!ev.target.checked; renderPreview(); }
      else if (id === "sc-opt-sanitize") { state.sanitize = !!ev.target.checked; renderPreview(); }
      else if (id === "sc-opt-stamp") { state.showStamp = !!ev.target.checked; renderPreview(); }
    });

    $("#sc-redact-reset", modal)?.addEventListener("click", () => {
      if (!state.redactedIds.size) return;
      state.redactedIds.clear();
      renderPreview();
      notify(tr("share.redactResetToast", "已恢复全部手动打码段落"));
    });

    $("#sc-preview-toggle", modal)?.addEventListener("click", () => {
      state.pngMode = !state.pngMode;
      if (!state.pngMode) {
        state.pngNotice = "";
        state.pngNoticeKind = "";
      }
      renderPreview();
    });

    $("#sc-copy-btn", modal)?.addEventListener("click", () => copyShareImage());
    $("#sc-download-btn", modal)?.addEventListener("click", () => downloadShareImage());

    if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
      window.addEventListener("collie:theme", () => {
        state.themeOverride = "";
        if (modal.open) renderPreview();
      });
    }
  }

  function openShareCard(entryId, opts = null) {
    if (!entryId || typeof bridge.getContext !== "function") return false;
    const rawCtx = bridge.getContext(entryId);
    const bundle = resolveContextBundle(rawCtx);
    if (!bundle) return false;

    const modal = ensureModalMounted();
    if (!modal) return false;
    wireModalEvents(modal);

    let selText = typeof opts?.selectionText === "string" ? opts.selectionText.trim() : "";
    if (!selText && opts?.selectionSnapshot) {
      selText = extractSelectionMarkdown(opts.selectionSnapshot, opts.selectionSnapshot.rawText || "").trim();
    }
    state.bundle = bundle;
    state.selectionText = selText;
    state.selectionActive = !!selText;
    state.contextMode = selText
      ? "reply-only"
      : (bundle.withQIds.length >= 2 ? "with-q" : "reply-only");
    state.widthMode = opts?.widthMode === "wide" ? "wide" : "standard";
    state.themeOverride = (opts?.themeOverride === "light" || opts?.themeOverride === "dark") ? opts.themeOverride : "";
    state.multiSelectedIds = new Set(bundle.defaultMultiIds);
    state.redactedIds = new Set();
    state.pngMode = true;
    state.pngNotice = "";
    state.pngNoticeKind = "";
    clearCopyFeedback(modal);

    const setChk = (sel, val) => { const el = $(sel, modal); if (el) el.checked = !!val; };
    setChk("#sc-opt-eyebrow", state.showEyebrow);
    setChk("#sc-opt-hide-user", state.hideUser);
    setChk("#sc-opt-sanitize", state.sanitize);
    setChk("#sc-opt-stamp", state.showStamp);

    renderPreview();
    if (!modal.open && typeof modal.showModal === "function") {
      modal.showModal();
    }
    return true;
  }

  function init(opts = {}) {
    registerShareI18n();
    if (typeof opts.getContext === "function") bridge.getContext = opts.getContext;
    if (typeof opts.toast === "function") bridge.toast = opts.toast;
    const modal = ensureModalMounted();
    if (modal) wireModalEvents(modal);
  }

  function onLangChange() {
    const modal = getModal();
    if (!modal) return;
    applyShareModalI18n(modal);
    if (!modal.open) return;
    renderPreview();
  }

  const api = {
    init,
    open: openShareCard,
    close: closeModal,
    onLangChange,
    copyImage: copyShareImage,
    downloadImage: downloadShareImage,
    _test: {
      REPO_URL,
      REPO_DISPLAY,
      SHARE_I18N,
      SHARE_CARD_MODAL_HTML,
      CARD_WIDTH_PRESETS,
      OUTER_PAD_X,
      OUTER_PAD_Y,
      BEZEL_LIGHT,
      BEZEL_DARK,
      CARD_R_LIGHT,
      CARD_R_DARK,
      INNER_R,
      CARD_R,
      getBezelMetrics,
      HL_PALETTES,
      COAT_ATMOSPHERE,
      buildGlassTheme,
      ensureModalMounted,
      registerShareI18n,
      buildQrMatrix,
      qrToSvg,
      COAT_CSS_TOKENS,
      HL_PALETTES,
      PALETTE_PRESETS,
      resolvePalette,
      getActiveAppearance,
      collieSvgThemeVars,
      sanitizeAndThemeSvg,
      svgToDataUrl,
      tokenizeInline,
      splitSensitiveSegments,
      detectShareCodeLang,
      tokenizeCodeBlock,
      wrapCodeTokenLine,
      parseMetricsBlock,
      pickSafeExportScale,
      extractSelectionMarkdown,
      parseMessageBlocks,
      resolveContextBundle,
      buildRenderModel,
      isShortExcerptModel,
      formatDateDot,
      buildDomCardHtml,
      layoutInlineTokens,
      layoutInlineLines,
      wrapMetricLines,
      computeTableColPads,
      computeTableColWidths,
      roundRectPath,
      appendRoundRectSubpath,
      drawExteriorShadows,
      drawV3GlassCard,
      drawMetaPill,
      drawLiquidGlassSurface,
      drawGlassBackdrop,
      drawGlassDivider,
      drawGlassBezelQr,
      drawColliePawCanvas,
      renderShareCanvas,
      layoutCardCanvas,
      canvasToPngBlob,
      svgImageCache,
      state,
    },
  };

  if (typeof window !== "undefined") window.__collieShareCard = api;
  if (typeof globalThis !== "undefined") globalThis.__collieShareCard = api;
