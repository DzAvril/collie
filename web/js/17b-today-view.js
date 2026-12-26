  // ───────────────────────────── Today View (#today-pane · KISS 3-section daily paper)
  var todayViewActive = false;
  var todayViewDate = "";
  var pendingOpenToday = null;
  var TODAY_LIVE_KEY = "__today__";
  var _todayServerTodayYMD = "";
  var _todayData = null;
  var _todayCache = new Map();
  var _todayReqSeq = 0;
  var _todayFgPending = 0;
  var _todaySilentSeq = 0;
  var _todaySavedMainPos = null;
  var _todayNeedScrollTop = false;
  var _todayRefreshTimer = 0;
  var _todayBoundaryTimer = 0;
  var _todayIdleWarmTimer = 0;
  var _todayIdleWarmIdle = 0;
  var _todayTransTimer = 0;
  var _todayLastSig = "";
  var _todayRenderedSig = "";
  var _todayMobFetchedAt = 0;
  var _todayCopyTimer = 0;
  var _todayLastCopyMsg = "";
  var TODAY_SECTION_CAP = { recent: 3, done: 2, timers: 4 };
  var TODAY_STEP_SIZE = 10;
  var _todayExpanded = { recent: false, done: false, timers: false, quiet: false };
  var _todayExtraShown = { recent: 0, done: 0, timers: 0 };
  var _todayQuietShown = 0;
  var _todayManualLock = { recent: false, done: false, timers: false };
  var _todayManualCap = { recent: 0, done: 0, timers: 0 };
  var _todayExpandedDate = "";
  var _todayResizeTimer = 0;

  function getTodaySectionCaps() {
    const w = typeof window !== "undefined" ? (Number(window.innerWidth) || 0) : 0;
    const h = typeof window !== "undefined" ? (Number(window.innerHeight) || 0) : 0;
    if (w < 768) return { recent: 3, done: 2, timers: 4 };
    if (h >= 1300) return { recent: 8, done: 6, timers: 6 };
    if (h >= 900) return { recent: 5, done: 4, timers: 4 };
    return { recent: 3, done: 2, timers: 4 };
  }
  function syncTodaySectionCaps() {
    TODAY_SECTION_CAP = getTodaySectionCaps();
    return TODAY_SECTION_CAP;
  }

  var todayPaneEl = $("#today-pane");
  var todayBodyEl = $("#td-body");
  var todaySkelEl = null;
  var todayEyebrowEl = $("#td-eyebrow");
  var todayDateTitleEl = $("#td-date-title");
  var todayDateSubEl = $("#td-date-sub");
  var todayPrevBtn = $("#td-prev-btn");
  var todayNavSepEl = $("#td-nav-sep");
  var todayNextBtn = $("#td-next-btn");
  var todayCopyBtn = $("#td-copy-btn");
  var todayCopyLbl = $("#td-copy-lbl");
  var todayCopyTip = $("#td-copy-tip");
  var todaySecRecent = $("#td-sec-recent");
  var todayCntRecent = $("#td-cnt-recent");
  var todayListRecent = $("#td-list-recent");
  var todayMoreRecent = $("#td-more-recent");
  var todayCollapseRecent = $("#td-collapse-recent");
  var todaySecDone = $("#td-sec-done");
  var todayCntDone = $("#td-cnt-done");
  var todayListDone = $("#td-list-done");
  var todayMoreDone = $("#td-more-done");
  var todayCollapseDone = $("#td-collapse-done");
  var todaySecTimers = $("#td-sec-timers");
  var todayCntTimers = $("#td-cnt-timers");
  var todayListTimers = $("#td-list-timers");
  var todayMoreTimers = $("#td-more-timers");
  var todayCollapseTimers = $("#td-collapse-timers");
  var todayEmptyEl = $("#td-empty");
  var todayQuietEl = $("#td-quiet");
  var todayQuietBtn = $("#td-quiet-btn");
  var todayQuietList = $("#td-quiet-list");
  var todayQuietMoreRow = $("#td-quiet-more-row");
  var todayQuietMoreBtn = $("#td-quiet-more");
  var todayQuietCollapseBtn = $("#td-quiet-collapse");
  var todayPawFootEl = $("#td-paw-foot");
  var todayMobBarEl = $("#today-mob-bar");
  var todayMobTxtEl = $("#today-mob-txt");
  var todayMobDotEl = $("#today-mob-dot");
  var todayHeadBtnEl = $("#open-today-btn");
  var todayHeadDotEl = $("#open-today-dot");

  var ICON_TD_CHECK = `<svg class="td-ico-done" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.2 8.4l3.1 3.1 6.5-6.8"/></svg>`;
  var ICON_TD_LINK = `<svg class="td-art-ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M6.8 9.2l2.4-2.4M5.4 6.4L4 7.8a2.3 2.3 0 0 0 3.2 3.2l1.4-1.4M10.6 9.6L12 8.2A2.3 2.3 0 0 0 8.8 5L7.4 6.4"/></svg>`;
  var ICON_TD_QUOTE = `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 3.5v4.8A2.2 2.2 0 0 0 5.7 10.5h6.8"/><path d="M9.6 7.8L12.5 10.5 9.6 13.2"/></svg>`;
  var ICON_TD_CHEV = `<svg class="td-more-chev" viewBox="0 0 16 16" aria-hidden="true"><path d="M4.2 6.2L8 10l3.8-3.8"/></svg>`;
  var ICON_TD_PAW = `<svg class="td-paw-ico" viewBox="0 0 24 24" aria-hidden="true"><circle cx="7.4" cy="9.2" r="2.1"/><circle cx="12" cy="7.2" r="2.1"/><circle cx="16.6" cy="9.2" r="2.1"/><circle cx="19.1" cy="13.2" r="1.9"/><path d="M12 11.4c-3.1 0-5.7 2.4-5.7 5.2 0 1.8 1.3 2.9 3 2.9 1.1 0 1.8-.4 2.7-.4s1.6.4 2.7.4c1.7 0 3-1.1 3-2.9 0-2.8-2.6-5.2-5.7-5.2z"/></svg>`;

  function effectiveTodayCap(secKey) {
    const curCap = TODAY_SECTION_CAP[secKey] || 4;
    if (_todayManualLock[secKey] && !_todayExpanded[secKey] && _todayManualCap[secKey] > 0) {
      return Math.min(_todayManualCap[secKey], curCap);
    }
    return curCap;
  }
  function todayVisibleCount(secKey, total) {
    if (_todayExpanded[secKey]) return total;
    const baseCap = effectiveTodayCap(secKey);
    const extra = Math.max(0, Number(_todayExtraShown[secKey]) || 0);
    return Math.min(total, baseCap + extra);
  }
  function resetTodayExpanded(dateKey = "") {
    _todayExpanded = { recent: false, done: false, timers: false, quiet: false };
    _todayExtraShown = { recent: 0, done: 0, timers: 0 };
    _todayQuietShown = 0;
    _todayManualLock = { recent: false, done: false, timers: false };
    _todayManualCap = { recent: 0, done: 0, timers: 0 };
    _todayExpandedDate = String(dateKey || "");
  }

  var TODAY_BUILTIN_TITLE_KEYS = {
    morning_brief: "set.morningTitle",
    weekly_review: "set.weeklyTitle",
    stale_follow: "set.staleTitle",
    proactive_checkin: "set.proactiveTitle",
    dream: "set.dreamLabel",
  };

  function resolveTodaySummary(item) {
    const errKind = String(item?.error_kind || "").trim();
    if (errKind) {
      const key = `today.err.${errKind}`;
      const loc = tx(key, "");
      if (loc && loc !== key) return loc;
    }
    return String(item?.summary || "").trim();
  }

  function resolveTodayQuietTitle(item) {
    const kind = String(item?.kind || "").trim();
    const key = TODAY_BUILTIN_TITLE_KEYS[kind];
    if (key) {
      const loc = tx(key, "");
      if (loc && loc !== key) return loc;
    }
    return String(item?.title || item?.topic || item?.id || "").trim();
  }

  function resolveTodayQuietReason(item) {
    const rk = String(item?.reason_kind || "").trim();
    if (rk) {
      const key = `today.quietReason.${rk}`;
      const loc = tx(key, "");
      if (loc && loc !== key) return loc;
    }
    return String(item?.reason || "").trim();
  }

  function renderTodayQuietRow(item) {
    const timeStr = String(item?.time || "").trim();
    const name = resolveTodayQuietTitle(item);
    const reason = resolveTodayQuietReason(item);
    return `<li class="td-quiet-item">` +
      (timeStr ? `<time class="td-quiet-time">${esc(timeStr)}</time>` : "") +
      `<span class="td-quiet-name">${esc(name)}</span>` +
      (reason ? `<span class="td-quiet-reason">${esc(reason)}</span>` : "") +
    `</li>`;
  }

  function syncTodayQuiet(quiet) {
    if (!todayQuietEl || !todayQuietBtn || !todayQuietList) return;
    const items = Array.isArray(quiet) ? quiet : [];
    if (items.length === 0) {
      todayQuietEl.hidden = true;
      todayQuietBtn.setAttribute("aria-expanded", "false");
      todayQuietBtn.innerHTML = "";
      todayQuietList.hidden = true;
      todayQuietList.innerHTML = "";
      if (todayQuietMoreRow) todayQuietMoreRow.hidden = true;
      if (todayQuietMoreBtn) { todayQuietMoreBtn.hidden = true; todayQuietMoreBtn.innerHTML = ""; }
      if (todayQuietCollapseBtn) { todayQuietCollapseBtn.hidden = true; todayQuietCollapseBtn.textContent = ""; }
      return;
    }
    const expanded = !!_todayExpanded.quiet;
    todayQuietEl.hidden = false;
    todayQuietBtn.setAttribute("aria-expanded", expanded ? "true" : "false");
    const lbl = tx("today.quietToggle", "", { n: items.length });
    todayQuietBtn.innerHTML = `<span>${esc(lbl)}</span>${ICON_TD_CHEV}`;
    todayQuietList.hidden = !expanded;
    if (!expanded) {
      todayQuietList.innerHTML = "";
      if (todayQuietMoreRow) todayQuietMoreRow.hidden = true;
      if (todayQuietMoreBtn) { todayQuietMoreBtn.hidden = true; todayQuietMoreBtn.innerHTML = ""; }
      if (todayQuietCollapseBtn) { todayQuietCollapseBtn.hidden = true; todayQuietCollapseBtn.textContent = ""; }
      return;
    }
    const shown = _todayQuietShown > 0
      ? Math.min(items.length, _todayQuietShown)
      : Math.min(items.length, TODAY_STEP_SIZE);
    const visItems = items.slice(0, shown);
    todayQuietList.innerHTML = visItems.map(renderTodayQuietRow).join("");
    const needMoreRow = items.length > TODAY_STEP_SIZE;
    if (todayQuietMoreRow) todayQuietMoreRow.hidden = !needMoreRow;
    if (!needMoreRow) {
      if (todayQuietMoreBtn) { todayQuietMoreBtn.hidden = true; todayQuietMoreBtn.innerHTML = ""; }
      if (todayQuietCollapseBtn) { todayQuietCollapseBtn.hidden = true; todayQuietCollapseBtn.textContent = ""; }
      return;
    }
    const remaining = Math.max(0, items.length - shown);
    if (todayQuietMoreBtn) {
      if (remaining > 0) {
        todayQuietMoreBtn.hidden = false;
        const mLbl = remaining <= TODAY_STEP_SIZE
          ? tx("today.showMore", "", { n: remaining })
          : tx("today.showMoreStep", "", { n: remaining });
        todayQuietMoreBtn.innerHTML = `<span>${esc(mLbl)}</span>${ICON_TD_CHEV}`;
      } else {
        todayQuietMoreBtn.hidden = true;
        todayQuietMoreBtn.innerHTML = "";
      }
    }
    if (todayQuietCollapseBtn) {
      todayQuietCollapseBtn.hidden = false;
      todayQuietCollapseBtn.textContent = tx("today.showLess");
    }
  }

  function formatTodayCount2(n) {
    return n > 0 ? String(n).padStart(2, "0") : "";
  }

  function todayLocalYMD(d = new Date()) {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, "0");
    const day = String(d.getDate()).padStart(2, "0");
    return `${y}-${m}-${day}`;
  }

  function isServerTodayYMD(d) {
    const s = String(d || "").trim();
    return !s || s === TODAY_LIVE_KEY || (!!_todayServerTodayYMD && s === _todayServerTodayYMD);
  }

  function todayDisplayAnchorYMD() {
    return _todayServerTodayYMD || todayLocalYMD();
  }

  function parseYMDLocal(ymd) {
    const m = String(ymd || "").match(/^(\d{4})-(\d{2})-(\d{2})$/);
    if (!m) return null;
    return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  }

  function shiftYMDLocal(ymd, deltaDays) {
    const dt = parseYMDLocal(ymd);
    if (!dt) return "";
    dt.setDate(dt.getDate() + deltaDays);
    return todayLocalYMD(dt);
  }

  function splitTodayDateParts(ymd) {
    const dt = parseYMDLocal(ymd);
    if (!dt) return { eyebrow: "", main: String(ymd || ""), weekday: "" };
    if (curLang() === "zh") {
      const wd = ["日", "一", "二", "三", "四", "五", "六"][dt.getDay()];
      return {
        eyebrow: `${dt.getFullYear()}年${dt.getMonth() + 1}月 · 周${wd}`,
        main: `${String(dt.getMonth() + 1).padStart(2, "0")}月${String(dt.getDate()).padStart(2, "0")}日`,
        weekday: `周${wd}`,
      };
    }
    try {
      const mo = new Intl.DateTimeFormat("en-US", { month: "short" }).format(dt);
      const wd = new Intl.DateTimeFormat("en-US", { weekday: "short" }).format(dt);
      return {
        eyebrow: `${mo} ${dt.getFullYear()} · ${wd}`,
        main: new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" }).format(dt),
        weekday: wd,
      };
    } catch {
      return { eyebrow: "", main: String(ymd || ""), weekday: "" };
    }
  }

  function formatTodayDateHeading(ymd) {
    const { main, weekday } = splitTodayDateParts(ymd);
    return weekday ? `${main} · ${weekday}` : main;
  }

  function stripTodayRichSyntax(raw) {
    return String(raw || "")
      .replace(/\[!(?:ok|info|warn|danger):([^\]]+)\]/g, "$1")
      .replace(/\*\*([^*\n]+)\*\*/g, "$1")
      .replace(/`([^`\n]+)`/g, "$1")
      .trim();
  }

  function renderTodayRichInline(raw) {
    const src = String(raw || "").trim();
    if (!src) return "";
    // Escape first (100% XSS-safe), then upgrade inline code, bold, Collie [!tone:label]
    // badges, and restrained tabular-nums metric/version tokens.
    const slots = [];
    const stash = (html) => {
      const idx = slots.length;
      slots.push(html);
      return `\x00${idx}\x00`;
    };
    let s = esc(src);
    s = s.replace(/`([^`\n]{1,60})`/g, (_, code) => stash(`<code class="td-inl-code">${code}</code>`));
    s = s.replace(/\[!(ok|info|warn|danger):([^\]\n]{1,32})\]/g, (_, tone, label) => stash(`<span class="td-inl-badge is-${tone}">${label}</span>`));
    s = s.replace(/\*\*([^*\n]{1,80})\*\*/g, (_, b) => stash(`<strong class="td-inl-strong">${b}</strong>`));
    // Subtle ink-weight emphasis on version tags (v0.5.1) and clear numeric metrics (24ms, 960 KiB, 99.9%).
    s = s.replace(/\b(v\d+\.\d+(?:\.\d+)?|\d+(?:\.\d+)?(?:\s?(?:ms|KiB|MiB|GiB|KB|MB|QPS|RPS)|%))\b/g, (m) => `<span class="td-inl-num">${m}</span>`);
    return s.replace(/\x00(\d+)\x00/g, (_, idx) => slots[Number(idx)] || "");
  }

  function formatTodayShortDate(ymd) {
    const dt = parseYMDLocal(ymd);
    if (!dt) return String(ymd || "");
    if (curLang() === "zh") {
      return `${dt.getMonth() + 1}月${dt.getDate()}日`;
    }
    try {
      return new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" }).format(dt);
    } catch {
      return ymd;
    }
  }

  function splitFilenameParts(name) {
    const raw = String(name || "").trim();
    const dot = raw.lastIndexOf(".");
    if (dot > 0 && dot < raw.length - 1 && raw.length - dot <= 8) {
      return { stem: raw.slice(0, dot), ext: raw.slice(dot) };
    }
    return { stem: raw, ext: "" };
  }

  function artifactExtDotClass(ext) {
    const e = String(ext || "").replace(/^\./, "").toLowerCase();
    if (/^(?:md|markdown|txt|pdf|doc|docx|rtf)$/.test(e)) return "is-ok";
    if (/^(?:json|jsonl|yaml|yml|toml|csv|tsv|sql|xml)$/.test(e)) return "is-warn";
    if (/^(?:go|js|mjs|ts|tsx|py|rs|sh|css|html|vue|jsx)$/.test(e)) return "is-info";
    return "";
  }

  function renderArtifactCapsule(art) {
    const label = String(art?.name || art?.title || "").trim();
    if (!label) return "";
    const isLink = art?.kind === "link" && /^https?:\/\//i.test(String(art?.url || ""));
    if (isLink) {
      const disp = String(art.title || art.name || "").trim();
      return `<a class="td-art-chip is-link" href="${esc(art.url)}" target="_blank" rel="noopener noreferrer" data-td-url="1" title="${esc(art.url)}">${ICON_TD_LINK}<span class="td-art-name"><span>${esc(disp)}</span></span><span class="td-art-ext" aria-hidden="true">↗</span></a>`;
    }
    const fp = String(art?.path || "").trim();
    if (!fp) return "";
    const { stem, ext } = splitFilenameParts(label);
    const dotCls = artifactExtDotClass(art?.ext || ext);
    const nameHtml = ext ? `<span>${esc(stem)}</span>${esc(ext)}` : `<span>${esc(stem)}</span>`;
    return `<button type="button" class="td-art-chip is-file" data-td-file="${esc(fp)}" data-td-file-name="${esc(label)}" title="${esc(fp)}"><span class="td-art-dot${dotCls ? " " + dotCls : ""}" aria-hidden="true"></span><span class="td-art-name">${nameHtml}</span></button>`;
  }

  function renderTodayRecentRow(item) {
    const title = String(item?.title || item?.topic || item?.root_id || "").trim();
    const rawSummary = resolveTodaySummary(item);
    const plainSummary = stripTodayRichSyntax(rawSummary);
    const isErr = !!String(item?.error_kind || "").trim();
    const timeStr = String(item?.time || "").trim();
    const rootId = String(item?.root_id || "").trim();
    const latestId = String(item?.latest_id || rootId).trim();
    const topic = String(item?.topic || "").trim();
    const status = String(item?.status || "active");
    const quoteAria = tx("today.quoteRowAria");
    let stTagHtml = "";
    if (status === "unread") stTagHtml = `<span class="td-st-tag is-unread">${esc(tx("today.stUnread"))}</span>`;
    else if (status === "attn") stTagHtml = `<span class="td-st-tag is-attn">${esc(tx("today.stAttn"))}</span>`;
    else if (status === "running") stTagHtml = `<span class="td-st-tag is-running">${esc(tx("today.stRunning"))}</span>`;
    return `<li class="td-stream-item is-${esc(status)}">` +
      `<span class="td-stream-node" aria-hidden="true"></span>` +
      `<div class="td-row is-recent" role="button" tabindex="0" data-td-open="1" data-td-root="${esc(rootId)}" data-td-latest="${esc(latestId)}" data-td-topic="${esc(topic)}" data-td-title="${esc(title)}" data-td-summary="${esc(plainSummary)}">` +
        `<div class="td-row-top">` +
          `<span class="td-title-wrap"><span class="td-title">${esc(title)}</span>${stTagHtml}</span>` +
          `<span class="td-row-meta">` +
            `<button type="button" class="td-quote-btn" data-td-quote="1" title="${esc(quoteAria)}" aria-label="${esc(quoteAria)}">${ICON_TD_QUOTE}</button>` +
            (timeStr ? `<time class="td-time">${esc(timeStr)}</time>` : "") +
          `</span>` +
        `</div>` +
        (rawSummary ? `<p class="td-summary${isErr ? " is-err" : ""}">${renderTodayRichInline(rawSummary)}</p>` : "") +
      `</div>` +
    `</li>`;
  }

  function renderTodayDoneCard(item) {
    const title = String(item?.title || item?.topic || item?.root_id || "").trim();
    const rawSummary = resolveTodaySummary(item);
    const plainSummary = stripTodayRichSyntax(rawSummary);
    const timeStr = String(item?.time || "").trim();
    const rootId = String(item?.root_id || "").trim();
    const latestId = String(item?.latest_id || rootId).trim();
    const topic = String(item?.topic || "").trim();
    const artHtml = Array.isArray(item?.artifacts) && item.artifacts.length
      ? item.artifacts.map(renderArtifactCapsule).filter(Boolean).join("")
      : "";
    return `<article class="td-done-card td-row is-done" role="button" tabindex="0" data-td-open="1" data-td-root="${esc(rootId)}" data-td-latest="${esc(latestId)}" data-td-topic="${esc(topic)}" data-td-title="${esc(title)}" data-td-summary="${esc(plainSummary)}">` +
      `<header class="td-card-head">` +
        `<h4 class="td-card-title">${esc(title)}</h4>` +
        `<span class="td-card-meta">` +
          (timeStr ? `<time class="td-time">${esc(timeStr)}</time>` : "") +
          `<span class="td-card-check" aria-hidden="true">${ICON_TD_CHECK}</span>` +
        `</span>` +
      `</header>` +
      `<p class="td-summary td-card-summary">${rawSummary ? renderTodayRichInline(rawSummary) : ""}</p>` +
      (artHtml ? `<footer class="td-card-foot td-artifacts">${artHtml}</footer>` : "") +
    `</article>`;
  }

  function formatTimerCadence(spec) {
    const s = String(spec || "").trim();
    if (!s) return "";
    if (/^(?:at|in)\b/i.test(s) || /^\d{4}-\d{2}-\d{2}/.test(s)) return tx("today.cadenceOnce");
    return tx("today.cadenceRepeat");
  }

  function renderTodayTimerRow(tm) {
    const id = String(tm?.id || "").trim();
    const timeStr = String(tm?.time || "").trim();
    const title = String(tm?.title || tm?.topic || "").trim();
    const topic = String(tm?.topic || "").trim();
    const rootId = String(tm?.root_id || "").trim();
    const cadence = formatTimerCadence(tm?.spec);
    return `<li class="td-sched-item">` +
      `<button type="button" class="td-timer-row" data-td-timer="${esc(id)}" data-td-root="${esc(rootId)}" data-td-topic="${esc(topic)}">` +
        `<span class="td-sched-bar" aria-hidden="true"></span>` +
        `<time class="td-sched-time">${esc(timeStr)}</time>` +
        `<span class="td-timer-title">${esc(title)}</span>` +
        (cadence ? `<span class="td-sched-cadence">${esc(cadence)}</span>` : "") +
      `</button>` +
    `</li>`;
  }

  function formatTodayStatusSubHtml(data, recent, done, timers) {
    if (!data) return "";
    const zh = curLang() === "zh";
    const strongNum = (key, n) => esc(tx(key, "", { n })).replace(String(n), `<strong>${n}</strong>`);
    const parts = [];
    if (done.length) parts.push(strongNum("today.subDone", done.length));
    if (recent.length) parts.push(strongNum("today.subRecent", recent.length));
    if (timers.length) parts.push(strongNum("today.subTimers", timers.length));
    if (parts.length) return parts.join(zh ? "，" : " · ") + (zh ? "。" : ".");
    return esc(tx(data.is_today ? "today.subQuietToday" : "today.subQuietPast"));
  }

  function syncTodayMoreBtn(btn, secKey, total, collapseBtn = null) {
    if (!btn) return;
    const baseCap = effectiveTodayCap(secKey);
    if (total <= baseCap) {
      btn.hidden = true;
      btn.setAttribute("aria-expanded", "false");
      btn.innerHTML = "";
      if (collapseBtn) {
        collapseBtn.hidden = true;
        collapseBtn.textContent = "";
      }
      return;
    }
    const visCount = todayVisibleCount(secKey, total);
    const remaining = Math.max(0, total - visCount);
    const allShown = remaining === 0;
    btn.hidden = false;
    btn.setAttribute("aria-expanded", allShown ? "true" : "false");
    let lbl;
    if (allShown) {
      lbl = tx("today.showLess");
    } else if (remaining <= TODAY_STEP_SIZE) {
      lbl = tx("today.showMore", "", { n: remaining });
    } else {
      lbl = tx("today.showMoreStep", "", { n: remaining });
    }
    btn.innerHTML = `<span>${esc(lbl)}</span>${ICON_TD_CHEV}`;
    if (collapseBtn) {
      const showSideCollapse = !allShown && visCount > baseCap;
      collapseBtn.hidden = !showSideCollapse;
      collapseBtn.textContent = showSideCollapse ? tx("today.showLess") : "";
    }
  }

  function formatTodayPlainBrief(data) {
    if (!data) return "";
    const zh = curLang() === "zh";
    const lines = [formatTodayDateHeading(data.date)];
    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];
    const quiet = Array.isArray(data.quiet) ? data.quiet : [];
    const colon = zh ? "：" : ": ";
    if (recent.length) {
      lines.push("", tx("today.secRecent"));
      for (const it of recent) {
        const title = String(it.title || it.topic || "").trim();
        const sum = stripTodayRichSyntax(resolveTodaySummary(it));
        const tm = it.time ? (zh ? `（${it.time}）` : ` (${it.time})`) : "";
        lines.push(`- ${title}${sum && sum !== title ? colon + sum : ""}${tm}`);
      }
    }
    if (done.length) {
      lines.push("", tx("today.secDone"));
      for (const it of done) {
        const title = String(it.title || it.topic || "").trim();
        const sum = stripTodayRichSyntax(resolveTodaySummary(it));
        const arts = Array.isArray(it.artifacts) && it.artifacts.length
          ? " [" + it.artifacts.map((a) => a.name || a.title).filter(Boolean).join(", ") + "]"
          : "";
        lines.push(`- ✓ ${title}${sum && sum !== title ? colon + sum : ""}${arts}`);
      }
    }
    if (timers.length) {
      lines.push("", tx("today.secRemaining"));
      for (const tm of timers) {
        lines.push(`- ${tm.time} ${String(tm.title || tm.topic || "").trim()}`.trimEnd());
      }
    }
    if (!recent.length && !done.length && !timers.length) {
      lines.push("", tx(data.is_today ? "today.emptyToday" : "today.emptyPast"));
    }
    if (quiet.length) {
      lines.push("", tx("today.quietToggle", "", { n: quiet.length }));
    }
    return lines.join("\n");
  }

  function legacyCopyText(text) {
    if (typeof document === "undefined" || !document.body) return false;
    const prevFocus = document.activeElement;
    const field = document.createElement("textarea");
    field.value = text;
    field.setAttribute("readonly", "");
    field.style.cssText = "position:fixed;inset-block-start:0;opacity:0";
    document.body.append(field);
    field.select();
    try {
      return !!document.execCommand?.("copy");
    } catch {
      return false;
    } finally {
      field.remove();
      try { prevFocus?.focus?.({ preventScroll: true }); } catch {}
    }
  }

  function reportTodayCopy(ok) {
    if (!todayCopyBtn || !todayCopyTip) return;
    if (_todayCopyTimer) { clearTimeout(_todayCopyTimer); _todayCopyTimer = 0; }
    todayCopyBtn.removeAttribute("data-copied");
    todayCopyBtn.removeAttribute("data-failed");
    let msg = tx(ok ? "today.copied" : "today.copyFailed");
    if (msg === _todayLastCopyMsg) msg += "\u00A0";
    _todayLastCopyMsg = msg;
    todayCopyTip.textContent = "";
    void todayCopyBtn.offsetWidth;
    todayCopyBtn.setAttribute(ok ? "data-copied" : "data-failed", "");
    const setTip = () => { if (todayCopyTip) todayCopyTip.textContent = msg; };
    if (typeof requestAnimationFrame === "function") requestAnimationFrame(setTip);
    else setTip();
    _todayCopyTimer = setTimeout(() => {
      _todayCopyTimer = 0;
      todayCopyBtn?.removeAttribute?.("data-copied");
      todayCopyBtn?.removeAttribute?.("data-failed");
      if (todayCopyTip) todayCopyTip.textContent = "";
    }, 2000);
  }

  async function copyTodayBrief() {
    const text = formatTodayPlainBrief(_todayData);
    if (!text) return false;
    try {
      if (typeof navigator !== "undefined" && navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
        await navigator.clipboard.writeText(text);
        reportTodayCopy(true);
        return true;
      }
      if (!legacyCopyText(text)) throw new Error("copy failed");
      reportTodayCopy(true);
      return true;
    } catch {
      if (legacyCopyText(text)) {
        reportTodayCopy(true);
        return true;
      }
      reportTodayCopy(false);
      return false;
    }
  }

  function syncTodayMobBar(todayPayload = null) {
    if (!todayMobBarEl && !todayHeadBtnEl) return;
    const superInp = $("#super-input");
    const topbarGated = !!cachePreAuth || superInp?.dataset?.onbGated === "1";
    const hide = topbarGated || todayViewActive || !!activeThreadRoot;
    if (todayMobBarEl) todayMobBarEl.hidden = hide;
    if (todayHeadBtnEl) todayHeadBtnEl.hidden = hide;
    if (hide) return;
    const cachedToday = todayPayload
      || _todayCache.get(TODAY_LIVE_KEY)
      || (_todayServerTodayYMD ? _todayCache.get(_todayServerTodayYMD) : null)
      || (_todayData?.is_today ? _todayData : null);
    let doneN = cachedToday?.stats?.done_count || 0;
    let recentN = cachedToday?.stats?.recent_count || 0;
    let timerN = cachedToday?.stats?.remaining_timer_count || 0;
    if (!cachedToday && Array.isArray(sup?.topics)) {
      const todayKey = todayDisplayAnchorYMD();
      for (const tp of sup.topics) {
        if (!tp?.latest_at) continue;
        const dt = new Date(tp.latest_at);
        if (isNaN(dt.getTime()) || todayLocalYMD(dt) !== todayKey) continue;
        if (tp.closed) doneN++;
        else recentN++;
      }
    }
    let label = tx("today.mobEntryEmpty");
    if (doneN > 0) label = tx("today.mobEntryDone", "", { n: doneN });
    else if (recentN + timerN > 0) label = tx("today.mobEntryActive", "", { n: recentN + timerN });
    if (todayMobTxtEl && todayMobTxtEl.textContent !== label) todayMobTxtEl.textContent = label;
    if (todayMobDotEl) todayMobDotEl.className = `today-mob-dot${doneN > 0 ? " is-done" : (recentN > 0 ? " is-active" : "")}`;
    if (todayHeadBtnEl) {
      todayHeadBtnEl.setAttribute("aria-label", label);
      todayHeadBtnEl.setAttribute("title", label);
    }
    if (todayHeadDotEl) {
      const hasDot = doneN > 0 || recentN > 0;
      todayHeadDotEl.hidden = !hasDot;
      todayHeadDotEl.className = `th-head-dot today-head-dot${doneN > 0 ? " is-done" : (recentN > 0 ? " is-active" : "")}`;
    }
  }

  function syncTodayHeaderNav(dateStr, isToday, prevDate, nextDate) {
    const todayYMD = todayDisplayAnchorYMD();
    const { eyebrow, main } = splitTodayDateParts(dateStr);
    if (todayEyebrowEl) todayEyebrowEl.textContent = eyebrow;
    if (todayDateTitleEl) todayDateTitleEl.textContent = main;
    const prev = String(prevDate || "");
    const next = String(nextDate || "");
    if (todayPrevBtn) {
      todayPrevBtn.hidden = !prev;
      todayPrevBtn.dataset.tdDate = prev;
      todayPrevBtn.textContent = isToday ? `‹ ${tx("today.yesterday")}` : `‹ ${formatTodayShortDate(prev)}`;
    }
    if (todayNextBtn) {
      todayNextBtn.hidden = !next;
      todayNextBtn.dataset.tdDate = next;
      if (next) {
        todayNextBtn.textContent = next === todayYMD ? `${tx("today.today")} ›` : `${formatTodayShortDate(next)} ›`;
      }
    }
    if (todayNavSepEl) todayNavSepEl.hidden = !(prev && next);
    if (todayCopyLbl) todayCopyLbl.textContent = tx(isToday ? "today.copyBrief" : "today.copyDayBrief");
  }

  function clearTodayBoundaryTimer() {
    if (_todayBoundaryTimer) {
      clearTimeout(_todayBoundaryTimer);
      _todayBoundaryTimer = 0;
    }
  }

  function scheduleTodayBoundaryRefresh(data = null) {
    clearTodayBoundaryTimer();
    if (!todayViewActive || view !== "collie" || cachePreAuth) return;
    const isLiveToday = isServerTodayYMD(todayViewDate) || !!data?.is_today;
    if (!isLiveToday) return;
    const now = new Date();
    const nextMidnight = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1, 0, 0, 2, 0);
    let waitMs = nextMidnight.getTime() - now.getTime();
    const timers = Array.isArray(data?.remaining_timers) ? data.remaining_timers : [];
    for (const tm of timers) {
      if (!tm?.next_run) continue;
      const fireMs = new Date(tm.next_run).getTime() + 1500 - now.getTime();
      if (Number.isFinite(fireMs) && fireMs > 0 && fireMs < waitMs) waitMs = fireMs;
    }
    if (!Number.isFinite(waitMs) || waitMs <= 0) waitMs = 1500;
    waitMs = Math.max(1000, Math.min(waitMs, 24 * 60 * 60 * 1000 + 5000));
    _todayBoundaryTimer = setTimeout(() => {
      _todayBoundaryTimer = 0;
      if (!todayViewActive || view !== "collie" || cachePreAuth || document.hidden) return;
      if (isServerTodayYMD(todayViewDate)) todayViewDate = "";
      loadTodayView(todayViewDate, { silent: true });
    }, waitMs);
  }

  function clearTodayIdleWarm() {
    if (_todayIdleWarmTimer) { clearTimeout(_todayIdleWarmTimer); _todayIdleWarmTimer = 0; }
    if (_todayIdleWarmIdle && typeof cancelIdleCallback === "function") {
      try { cancelIdleCallback(_todayIdleWarmIdle); } catch {}
      _todayIdleWarmIdle = 0;
    }
  }

  function armTodayNotesTrans(colEl, immediate) {
    if (_todayTransTimer) { clearTimeout(_todayTransTimer); _todayTransTimer = 0; }
    if (!colEl?.classList) return;
    if (immediate) {
      colEl.classList.remove("is-today-trans");
      return;
    }
    colEl.classList.add("is-today-trans");
    _todayTransTimer = setTimeout(() => {
      _todayTransTimer = 0;
      colEl.classList?.remove?.("is-today-trans");
    }, 220);
  }

  function setTodayLoadingSkeleton(show) {
    if (!todayPaneEl) return;
    if (!show) {
      if (todaySkelEl) todaySkelEl.hidden = true;
      todayPaneEl.removeAttribute?.("aria-busy");
      return;
    }
    if (!todaySkelEl) {
      todaySkelEl = document.createElement("div");
      todaySkelEl.className = "td-skel";
      todaySkelEl.id = "td-skel";
      todaySkelEl.setAttribute("role", "status");
      todaySkelEl.innerHTML =
        `<div class="td-skel-row"><span class="td-skel-dot"></span><span class="td-skel-bar" style="--td-sk-w:36%"></span><span class="td-skel-bar is-sub" style="--td-sk-w:78%"></span></div>` +
        `<div class="td-skel-row"><span class="td-skel-dot"></span><span class="td-skel-bar" style="--td-sk-w:44%"></span><span class="td-skel-bar is-sub" style="--td-sk-w:66%"></span></div>` +
        `<div class="td-skel-row"><span class="td-skel-dot"></span><span class="td-skel-bar" style="--td-sk-w:30%"></span><span class="td-skel-bar is-sub" style="--td-sk-w:54%"></span></div>`;
      const host = todayBodyEl || todayPaneEl;
      if (host.firstChild && typeof host.insertBefore === "function") host.insertBefore(todaySkelEl, host.firstChild);
      else host.appendChild?.(todaySkelEl);
    }
    todaySkelEl.setAttribute("aria-label", tx("today.loading"));
    todaySkelEl.hidden = false;
    todayPaneEl.setAttribute?.("aria-busy", "true");
  }

  function todayRenderSig(data) {
    if (!data) return "";
    const caps = syncTodaySectionCaps();
    const eff = `${effectiveTodayCap("recent")}:${effectiveTodayCap("done")}:${effectiveTodayCap("timers")}`;
    const exp = `${_todayExpanded.recent ? 1 : 0}${_todayExpanded.done ? 1 : 0}${_todayExpanded.timers ? 1 : 0}${_todayExpanded.quiet ? 1 : 0}`;
    const extra = `${_todayExtraShown.recent}:${_todayExtraShown.done}:${_todayExtraShown.timers}:${_todayQuietShown}`;
    const lock = `${_todayManualLock.recent ? 1 : 0}${_todayManualLock.done ? 1 : 0}${_todayManualLock.timers ? 1 : 0}`;
    let payloadKey = "";
    try { payloadKey = JSON.stringify(data); } catch { payloadKey = String(data.date || ""); }
    return `${curLang()}|${_todayServerTodayYMD}|${caps.recent}:${caps.done}:${caps.timers}|${eff}|${exp}|${extra}|${lock}|${payloadKey}`;
  }

  function renderTodayView(data, errText = "") {
    if (!todayPaneEl) return false;
    if (errText && !data) {
      clearTodayBoundaryTimer();
      setTodayLoadingSkeleton(false);
      _todayData = null;
      _todayRenderedSig = "";
      if (todayDateSubEl) todayDateSubEl.innerHTML = "";
      if (todayCopyBtn) todayCopyBtn.hidden = true;
      if (todayCopyTip) todayCopyTip.textContent = "";
      if (todaySecRecent) todaySecRecent.hidden = true;
      if (todayMoreRecent) todayMoreRecent.hidden = true;
      if (todayCollapseRecent) todayCollapseRecent.hidden = true;
      if (todaySecDone) todaySecDone.hidden = true;
      if (todayMoreDone) todayMoreDone.hidden = true;
      if (todayCollapseDone) todayCollapseDone.hidden = true;
      if (todaySecTimers) todaySecTimers.hidden = true;
      if (todayMoreTimers) todayMoreTimers.hidden = true;
      if (todayCollapseTimers) todayCollapseTimers.hidden = true;
      syncTodayQuiet([]);
      if (todayPawFootEl) todayPawFootEl.hidden = true;
      if (todayEmptyEl) {
        todayEmptyEl.hidden = false;
        todayEmptyEl.innerHTML = `<p class="td-empty-txt">${esc(errText)}</p><button type="button" class="td-empty-act" data-td-retry="1">${esc(tx("today.retry"))}</button>`;
      }
      return true;
    }
    if (!data) return false;
    const dateKey = String(data.date || "");
    if (dateKey && dateKey !== _todayExpandedDate) resetTodayExpanded(dateKey);
    const isToday = !!data.is_today;
    if (isToday && dateKey) _todayServerTodayYMD = dateKey;
    const nextSig = todayRenderSig(data);
    setTodayLoadingSkeleton(false);
    if (_todayRenderedSig && nextSig === _todayRenderedSig && _todayData) {
      _todayData = data;
      if (isToday) syncTodayMobBar(data);
      if (todayViewActive) {
        if (_todayNeedScrollTop) {
          _todayNeedScrollTop = false;
          const sc = viewScroller("collie");
          if (sc) sc.scrollTop = 0;
        }
        scheduleTodayBoundaryRefresh(data);
      }
      return false;
    }
    _todayRenderedSig = nextSig;
    _todayData = data;
    syncTodayHeaderNav(data.date, isToday, data.prev_date, data.next_date);

    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];
    const quiet = Array.isArray(data.quiet) ? data.quiet : [];

    if (todayDateSubEl) todayDateSubEl.innerHTML = formatTodayStatusSubHtml(data, recent, done, timers);

    if (todaySecRecent && todayListRecent) {
      const visRecent = recent.slice(0, todayVisibleCount("recent", recent.length));
      todaySecRecent.hidden = recent.length === 0;
      if (todayCntRecent) todayCntRecent.textContent = formatTodayCount2(recent.length);
      todayListRecent.innerHTML = visRecent.length ? visRecent.map(renderTodayRecentRow).join("") : "";
      syncTodayMoreBtn(todayMoreRecent, "recent", recent.length, todayCollapseRecent);
    }
    if (todaySecDone && todayListDone) {
      const visDone = done.slice(0, todayVisibleCount("done", done.length));
      todaySecDone.hidden = done.length === 0;
      if (todayCntDone) todayCntDone.textContent = formatTodayCount2(done.length);
      todayListDone.innerHTML = visDone.length ? visDone.map(renderTodayDoneCard).join("") : "";
      syncTodayMoreBtn(todayMoreDone, "done", done.length, todayCollapseDone);
    }
    if (todaySecTimers && todayListTimers) {
      const visTimers = timers.slice(0, todayVisibleCount("timers", timers.length));
      todaySecTimers.hidden = timers.length === 0;
      if (todayCntTimers) todayCntTimers.textContent = formatTodayCount2(timers.length);
      todayListTimers.innerHTML = visTimers.length ? visTimers.map(renderTodayTimerRow).join("") : "";
      syncTodayMoreBtn(todayMoreTimers, "timers", timers.length, todayCollapseTimers);
    }

    const allEmpty = recent.length === 0 && done.length === 0 && timers.length === 0;
    if (todayCopyBtn) todayCopyBtn.hidden = allEmpty;
    if (allEmpty && todayCopyTip) todayCopyTip.textContent = "";
    if (todayEmptyEl) {
      todayEmptyEl.hidden = !allEmpty;
      if (allEmpty) {
        const subLine = `<p class="td-empty-sub">${esc(tx(isToday ? "today.emptySubToday" : "today.emptySubPast"))}</p>`;
        const actBtn = isToday && data.prev_date
          ? `<button type="button" class="td-empty-act" data-td-go-date="${esc(data.prev_date)}">${esc(tx("today.viewYesterday"))} ›</button>`
          : (!isToday
            ? `<button type="button" class="td-empty-act" data-td-go-date="${esc(_todayServerTodayYMD || TODAY_LIVE_KEY)}">${esc(tx("today.backToday"))} ›</button>`
            : "");
        todayEmptyEl.innerHTML = `<span class="td-empty-paw" aria-hidden="true">${ICON_TD_PAW}</span><p class="td-empty-txt">${esc(tx(isToday ? "today.emptyToday" : "today.emptyPast"))}</p>${subLine}${actBtn}`;
      } else {
        todayEmptyEl.innerHTML = "";
      }
    }

    syncTodayQuiet(quiet);

    const showPaw = !!data.stats?.wrapped_up && done.length > 0;
    if (todayPawFootEl) {
      todayPawFootEl.hidden = !showPaw;
      if (showPaw) {
        const msg = esc(tx(isToday ? "today.pawWrapped" : "today.pawWrappedPast", "", { n: done.length }))
          .replace(String(done.length), `<strong>${done.length}</strong>`);
        todayPawFootEl.innerHTML = `${ICON_TD_PAW}<span>${msg}</span>`;
      } else {
        todayPawFootEl.innerHTML = "";
      }
    }

    if (isToday) syncTodayMobBar(data);
    if (todayViewActive) {
      if (_todayNeedScrollTop) {
        _todayNeedScrollTop = false;
        const sc = viewScroller("collie");
        if (sc) sc.scrollTop = 0;
      }
      scheduleTodayBoundaryRefresh(data);
    }
    return true;
  }

  function syncTodayHash(dateStr = "") {
    if (view !== "collie" || typeof replaceHash !== "function") return;
    const d = String(dateStr || "").trim();
    const target = todayViewActive
      ? (d && !isServerTodayYMD(d) ? `#/collie?view=today&date=${encodeURIComponent(d)}` : "#/collie?view=today")
      : "#/collie";
    if (location.hash !== target) replaceHash(target);
  }

  async function loadTodayView(dateStr = "", opts = {}) {
    const cleanDate = String(dateStr || "").trim();
    const reqLiveToday = isServerTodayYMD(cleanDate);
    const reqDate = reqLiveToday ? "" : cleanDate;
    const cacheKey = reqDate || TODAY_LIVE_KEY;
    const etagKey = "today:" + cacheKey;
    const isSilent = !!opts.silent;
    const seq = isSilent ? _todayReqSeq : ++_todayReqSeq;
    const silentSeq = isSilent ? ++_todaySilentSeq : 0;
    if (!isSilent) {
      _todayFgPending = seq;
      if (!reqLiveToday) clearTodayBoundaryTimer();
    }
    const cached = _todayCache.get(cacheKey) || (reqDate ? null : (_todayServerTodayYMD ? _todayCache.get(_todayServerTodayYMD) : null));
    if (!cached && typeof apiEtags !== "undefined") apiEtags.delete(etagKey);
    if (todayViewActive && !isSilent) {
      if (cached) {
        renderTodayView(cached);
      } else {
        _todayData = null;
        _todayRenderedSig = "";
        const anchorYMD = todayDisplayAnchorYMD();
        const dispDate = reqDate || anchorYMD;
        const prevFallback = shiftYMDLocal(dispDate, -1);
        const nextFallback = !reqLiveToday && dispDate < anchorYMD ? shiftYMDLocal(dispDate, 1) : "";
        syncTodayHeaderNav(dispDate, reqLiveToday, prevFallback, nextFallback);
        if (todayDateSubEl) todayDateSubEl.innerHTML = "";
        if (todayCopyBtn) todayCopyBtn.hidden = true;
        if (todayCopyTip) todayCopyTip.textContent = "";
        if (todaySecRecent) todaySecRecent.hidden = true;
        if (todayMoreRecent) todayMoreRecent.hidden = true;
        if (todayCollapseRecent) todayCollapseRecent.hidden = true;
        if (todaySecDone) todaySecDone.hidden = true;
        if (todayMoreDone) todayMoreDone.hidden = true;
        if (todayCollapseDone) todayCollapseDone.hidden = true;
        if (todaySecTimers) todaySecTimers.hidden = true;
        if (todayMoreTimers) todayMoreTimers.hidden = true;
        if (todayCollapseTimers) todayCollapseTimers.hidden = true;
        syncTodayQuiet([]);
        if (todayPawFootEl) todayPawFootEl.hidden = true;
        if (todayEmptyEl) todayEmptyEl.hidden = true;
        setTodayLoadingSkeleton(true);
      }
    }
    const canRenderToPane = () => {
      if (!todayViewActive) return false;
      if (!isSilent) return seq === _todayReqSeq;
      if (_todayFgPending) return false;
      if (seq !== _todayReqSeq || silentSeq !== _todaySilentSeq) return false;
      const activeKey = isServerTodayYMD(todayViewDate) ? TODAY_LIVE_KEY : String(todayViewDate || "").trim();
      return cacheKey === activeKey;
    };
    const url = reqDate ? `/api/super/today?date=${encodeURIComponent(reqDate)}` : "/api/super/today";
    try {
      const data = await api(url, { etagKey });
      if (!data || typeof data !== "object") {
        if (!isSilent && canRenderToPane()) {
          if (!cached) renderTodayView(null, tx("today.loadFailed"));
          else setTodayLoadingSkeleton(false);
        }
        return null;
      }
      if (data._notModified) {
        const latestCached = _todayCache.get(cacheKey) || (reqDate ? null : (_todayServerTodayYMD ? _todayCache.get(_todayServerTodayYMD) : null));
        if (reqLiveToday && latestCached?.is_today) {
          _todayMobFetchedAt = Date.now();
          syncTodayMobBar(latestCached);
        }
        if (canRenderToPane()) {
          if (latestCached) renderTodayView(latestCached);
          else if (!isSilent) setTodayLoadingSkeleton(false);
        }
        return latestCached || null;
      }
      const respDate = String(data.date || "").trim();
      if (respDate) _todayCache.set(respDate, data);
      if (data.is_today) {
        if (respDate) _todayServerTodayYMD = respDate;
        _todayCache.set(TODAY_LIVE_KEY, data);
        _todayMobFetchedAt = Date.now();
        syncTodayMobBar(data);
      } else if (respDate && _todayServerTodayYMD === respDate) {
        _todayServerTodayYMD = "";
        _todayCache.delete(TODAY_LIVE_KEY);
      }
      if (canRenderToPane()) {
        if (data.is_today && respDate && todayViewDate === respDate) {
          todayViewDate = "";
          syncTodayHash("");
        }
        renderTodayView(data);
      }
      return data;
    } catch {
      if (!isSilent && canRenderToPane()) {
        if (!cached) renderTodayView(null, tx("today.loadFailed"));
        else setTodayLoadingSkeleton(false);
      }
      return null;
    } finally {
      if (!isSilent && _todayFgPending === seq) {
        _todayFgPending = 0;
        if (todayViewActive && seq === _todayReqSeq && todaySkelEl && !todaySkelEl.hidden) {
          setTodayLoadingSkeleton(false);
        }
      }
    }
  }

  function setTodayMainHidden(hidden) {
    for (const el of [$("#super-thread"), $("#super-working")]) {
      if (!el) continue;
      if (hidden) {
        el.setAttribute?.("aria-hidden", "true");
        if ("inert" in el) el.inert = true;
      } else {
        el.removeAttribute?.("aria-hidden");
        if ("inert" in el) el.inert = false;
      }
    }
  }

  function enterTodayView(dateStr = "", opts = {}) {
    if (!todayPaneEl) return;
    if (typeof closeInlineRefSuggest === "function") closeInlineRefSuggest();
    clearTodayIdleWarm();
    if (_todayRefreshTimer) { clearTimeout(_todayRefreshTimer); _todayRefreshTimer = 0; }
    const cleanDate = String(dateStr || "").trim();
    const wasActive = todayViewActive;
    if (activeThreadRoot) {
      if (typeof _topicFilterSavedMainPos !== "undefined" && _topicFilterSavedMainPos) {
        _todaySavedMainPos = _topicFilterSavedMainPos;
      }
      exitTopicFilter({ rerender: false, skipHash: true, immediate: true, keepSubOrigin: true, forToday: true });
    } else if (!wasActive && view === "collie") {
      const sc = viewScroller("collie");
      if (sc && sc.clientHeight > 0 && typeof captureColliePos === "function") {
        _todaySavedMainPos = captureColliePos(sc);
      }
    }
    todayViewActive = true;
    todayViewDate = isServerTodayYMD(cleanDate) ? "" : cleanDate;
    if (!opts.skipHash) syncTodayHash(todayViewDate);
    if (typeof syncTopicStageUI === "function") {
      _tsbUiSig = "";
      syncTopicStageUI();
    }
    syncTodayMobBar();
    const vCollieEl = $("#v-collie");
    if (!wasActive) armTodayNotesTrans(vCollieEl, !!opts.immediate);
    if (typeof syncNotebookVisibility === "function") syncNotebookVisibility({ immediate: !!opts.immediate });
    if (typeof syncNotebookRefSections === "function") syncNotebookRefSections();
    setTodayMainHidden(true);
    vCollieEl?.classList?.add?.("is-today-view");
    todayPaneEl.hidden = false;
    if (!wasActive && !opts.immediate) {
      if (todayPaneEl.classList?.contains?.("is-today-in")) {
        todayPaneEl.classList.remove("is-today-in");
        void todayPaneEl.offsetWidth;
      }
      todayPaneEl.classList?.add?.("is-today-in");
    }
    const jumpBtn = $("#super-jump");
    if (jumpBtn) jumpBtn.hidden = true;
    if (typeof ScrollController !== "undefined") {
      ScrollController.cancelAnchors?.();
      ScrollController.releaseBottomStick?.({ clearRestore: true, cancelRAF: true });
    }
    const sc = viewScroller("collie");
    if (!wasActive) {
      _todayNeedScrollTop = true;
      if (sc) sc.scrollTop = 0;
    }
    loadTodayView(todayViewDate);
  }

  function exitTodayView(opts = {}) {
    if (!todayViewActive) return;
    todayViewActive = false;
    todayViewDate = "";
    _todayNeedScrollTop = false;
    _todayFgPending = 0;
    clearTodayBoundaryTimer();
    if (_todayResizeTimer) { clearTimeout(_todayResizeTimer); _todayResizeTimer = 0; }
    setTodayLoadingSkeleton(false);
    if (!opts.enteringTopic && !opts.skipHash) syncTodayHash("");
    if (!opts.enteringTopic && typeof _collieSubEntryOrigin !== "undefined") _collieSubEntryOrigin = "";
    if (!opts.enteringTopic && typeof syncTopicStageUI === "function") {
      _tsbUiSig = "";
      syncTopicStageUI();
    }
    if (!opts.enteringTopic) syncTodayMobBar();
    const vCollieEl = $("#v-collie");
    armTodayNotesTrans(vCollieEl, !!opts.immediate);
    if (typeof syncNotebookVisibility === "function") syncNotebookVisibility({ immediate: !!opts.immediate });
    if (typeof syncNotebookRefSections === "function") syncNotebookRefSections();
    setTodayMainHidden(false);
    vCollieEl?.classList?.remove?.("is-today-view");
    if (todayPaneEl) {
      todayPaneEl.hidden = true;
      todayPaneEl.classList?.remove?.("is-today-in");
    }
    if (!cachePreAuth && view === "collie" && typeof loadNotebook === "function"
      && typeof notesOpen !== "undefined" && notesOpen
      && (typeof notebookData === "undefined" || !notebookData)) {
      loadNotebook(false);
    }
    if (!opts.enteringTopic && opts.rerender !== false && view === "collie") {
      const saved = _todaySavedMainPos;
      _todaySavedMainPos = null;
      const deferMenu = !opts.immediate;
      if (opts.skipRestoreMain) {
        renderSuper({ noEnterAnim: true, deferMenu });
      } else {
        renderSuper({
          noEnterAnim: true,
          deferMenu,
          ...(saved && !saved.atBottom ? { restore: saved } : { scrollBottom: true }),
        });
      }
      const box = $("#super-thread");
      if (!opts.immediate && typeof playTfAnim === "function") playTfAnim(box, "is-tf-exit", 140);
    } else {
      _todaySavedMainPos = null;
    }
  }

  function scheduleTodayIdleWarm() {
    if (!todayPaneEl || _todayIdleWarmIdle || _todayIdleWarmTimer) return;
    if (todayViewActive || view !== "collie" || cachePreAuth || document.hidden) return;
    const run = () => {
      clearTodayIdleWarm();
      if (todayViewActive || view !== "collie" || cachePreAuth || document.hidden) return;
      _todayMobFetchedAt = Date.now();
      loadTodayView("", { silent: true });
    };
    if (typeof requestIdleCallback === "function") {
      _todayIdleWarmIdle = requestIdleCallback(run, { timeout: 1500 });
    } else {
      _todayIdleWarmTimer = setTimeout(run, 300);
    }
  }

  function scheduleTodayRefresh(sig = "") {
    syncTodayMobBar();
    const sigChanged = !!sig && sig !== _todayLastSig;
    if (sig) _todayLastSig = sig;
    const isNarrow = typeof narrow === "function" ? narrow() : (typeof window !== "undefined" && window.innerWidth <= 760);
    const wantLiveToday = todayViewActive && isServerTodayYMD(todayViewDate);
    const staleWarm = !_todayMobFetchedAt || (Date.now() - _todayMobFetchedAt > 30000);
    const wantWarm = !todayViewActive && (sigChanged || staleWarm);
    if (!wantLiveToday && !wantWarm) return;
    if (wantWarm && !_todayMobFetchedAt) {
      if (isNarrow) {
        _todayMobFetchedAt = Date.now();
        loadTodayView("", { silent: true });
      } else {
        scheduleTodayIdleWarm();
      }
      return;
    }
    if (_todayRefreshTimer) return;
    _todayRefreshTimer = setTimeout(() => {
      _todayRefreshTimer = 0;
      if (view !== "collie" || cachePreAuth || document.hidden) return;
      if (todayViewActive && isServerTodayYMD(todayViewDate)) {
        loadTodayView("", { silent: true });
      } else if (!todayViewActive) {
        const curNarrow = typeof narrow === "function" ? narrow() : (typeof window !== "undefined" && window.innerWidth <= 760);
        if (curNarrow) {
          loadTodayView("", { silent: true });
        } else {
          scheduleTodayIdleWarm();
        }
      }
    }, 900);
  }

  function activateTodayRow(row) {
    if (!row) return;
    const rootId = String(row.dataset?.tdRoot || "").trim();
    const latestId = String(row.dataset?.tdLatest || rootId).trim();
    const topic = String(row.dataset?.tdTopic || "").trim();
    if (rootId) {
      enterTopicFilter(rootId, latestId, latestId, { fallbackTopic: topic });
    } else if (topic) {
      openTopicByTitle(topic, { fromSearch: false });
    } else if (latestId && typeof jumpToEntry === "function") {
      exitTodayView({ skipRestoreMain: true, immediate: true });
      jumpToEntry(latestId);
    }
  }

  todayMobBarEl?.addEventListener("click", (e) => {
    stopEv(e);
    enterTodayView();
  });
  todayHeadBtnEl?.addEventListener("click", (e) => {
    stopEv(e);
    enterTodayView();
  });
  todayPrevBtn?.addEventListener("click", (e) => {
    stopEv(e);
    const d = String(todayPrevBtn.dataset?.tdDate || "").trim();
    if (!d) return;
    todayViewDate = isServerTodayYMD(d) ? "" : d;
    if (todayViewDate) clearTodayBoundaryTimer();
    _todayNeedScrollTop = true;
    const sc = viewScroller("collie");
    if (sc) sc.scrollTop = 0;
    syncTodayHash(todayViewDate);
    loadTodayView(todayViewDate);
  });
  todayNextBtn?.addEventListener("click", (e) => {
    stopEv(e);
    const d = String(todayNextBtn.dataset?.tdDate || "").trim();
    if (!d) return;
    todayViewDate = isServerTodayYMD(d) ? "" : d;
    if (todayViewDate) clearTodayBoundaryTimer();
    _todayNeedScrollTop = true;
    const sc = viewScroller("collie");
    if (sc) sc.scrollTop = 0;
    syncTodayHash(todayViewDate);
    loadTodayView(todayViewDate);
  });
  todayCopyBtn?.addEventListener("click", (e) => {
    stopEv(e);
    copyTodayBrief();
  });
  todayPaneEl?.addEventListener("click", (e) => {
    const toggleQuietBtn = e.target?.closest?.("[data-td-toggle-quiet]");
    if (toggleQuietBtn) {
      stopEv(e);
      if (_todayData) {
        const quietArr = Array.isArray(_todayData.quiet) ? _todayData.quiet : [];
        if (_todayExpanded.quiet) {
          _todayExpanded.quiet = false;
          _todayQuietShown = 0;
        } else {
          _todayExpanded.quiet = true;
          _todayQuietShown = Math.min(quietArr.length, TODAY_STEP_SIZE);
        }
        syncTodayQuiet(quietArr);
        _todayRenderedSig = todayRenderSig(_todayData);
      }
      return;
    }
    const quietMoreBtn = e.target?.closest?.("[data-td-quiet-more]");
    if (quietMoreBtn) {
      stopEv(e);
      if (_todayData) {
        const quietArr = Array.isArray(_todayData.quiet) ? _todayData.quiet : [];
        const curShown = _todayQuietShown > 0
          ? Math.min(quietArr.length, _todayQuietShown)
          : Math.min(quietArr.length, TODAY_STEP_SIZE);
        const remaining = Math.max(0, quietArr.length - curShown);
        _todayExpanded.quiet = true;
        _todayQuietShown = remaining <= TODAY_STEP_SIZE ? quietArr.length : curShown + TODAY_STEP_SIZE;
        syncTodayQuiet(quietArr);
        _todayRenderedSig = todayRenderSig(_todayData);
      }
      return;
    }
    const quietCollapseBtn = e.target?.closest?.("[data-td-quiet-collapse]");
    if (quietCollapseBtn) {
      stopEv(e);
      if (_todayData) {
        _todayExpanded.quiet = false;
        _todayQuietShown = 0;
        syncTodayQuiet(_todayData.quiet);
        _todayRenderedSig = todayRenderSig(_todayData);
      }
      return;
    }
    const collapseBtn = e.target?.closest?.("[data-td-collapse-sec]");
    if (collapseBtn) {
      stopEv(e);
      const sec = String(collapseBtn.dataset?.tdCollapseSec || "").trim();
      if (sec && Object.prototype.hasOwnProperty.call(_todayExpanded, sec) && _todayData) {
        _todayExpanded[sec] = false;
        if (Object.prototype.hasOwnProperty.call(_todayExtraShown, sec)) _todayExtraShown[sec] = 0;
        if (Object.prototype.hasOwnProperty.call(_todayManualLock, sec)) {
          syncTodaySectionCaps();
          _todayManualLock[sec] = true;
          _todayManualCap[sec] = TODAY_SECTION_CAP[sec] || 4;
        }
        renderTodayView(_todayData);
      }
      return;
    }
    const toggleBtn = e.target?.closest?.("[data-td-toggle-sec]");
    if (toggleBtn) {
      stopEv(e);
      const sec = String(toggleBtn.dataset?.tdToggleSec || "").trim();
      if (sec && Object.prototype.hasOwnProperty.call(_todayExpanded, sec) && _todayData) {
        const list = sec === "recent"
          ? (Array.isArray(_todayData.recent) ? _todayData.recent : [])
          : (sec === "done"
            ? (Array.isArray(_todayData.done) ? _todayData.done : [])
            : (Array.isArray(_todayData.remaining_timers) ? _todayData.remaining_timers : []));
        const total = list.length;
        const baseCap = effectiveTodayCap(sec);
        const visCount = todayVisibleCount(sec, total);
        const remaining = Math.max(0, total - visCount);
        if (remaining <= 0) {
          _todayExpanded[sec] = false;
          if (Object.prototype.hasOwnProperty.call(_todayExtraShown, sec)) _todayExtraShown[sec] = 0;
          if (Object.prototype.hasOwnProperty.call(_todayManualLock, sec)) {
            syncTodaySectionCaps();
            _todayManualLock[sec] = true;
            _todayManualCap[sec] = TODAY_SECTION_CAP[sec] || 4;
          }
        } else if (remaining <= TODAY_STEP_SIZE) {
          _todayExpanded[sec] = true;
          if (Object.prototype.hasOwnProperty.call(_todayExtraShown, sec)) _todayExtraShown[sec] = 0;
          if (Object.prototype.hasOwnProperty.call(_todayManualLock, sec)) {
            _todayManualLock[sec] = true;
            _todayManualCap[sec] = 0;
          }
        } else {
          _todayExpanded[sec] = false;
          const nextExtra = Math.max(0, visCount - baseCap) + TODAY_STEP_SIZE;
          if (baseCap + nextExtra >= total) {
            _todayExpanded[sec] = true;
            if (Object.prototype.hasOwnProperty.call(_todayExtraShown, sec)) _todayExtraShown[sec] = 0;
          } else if (Object.prototype.hasOwnProperty.call(_todayExtraShown, sec)) {
            _todayExtraShown[sec] = nextExtra;
          }
          if (Object.prototype.hasOwnProperty.call(_todayManualLock, sec)) {
            _todayManualLock[sec] = true;
            _todayManualCap[sec] = 0;
          }
        }
        renderTodayView(_todayData);
      }
      return;
    }
    const retryBtn = e.target?.closest?.("[data-td-retry]");
    if (retryBtn) {
      stopEv(e);
      loadTodayView(todayViewDate);
      return;
    }
    const goDateBtn = e.target?.closest?.("[data-td-go-date]");
    if (goDateBtn) {
      stopEv(e);
      const d = String(goDateBtn.dataset?.tdGoDate || "").trim();
      if (d) {
        todayViewDate = isServerTodayYMD(d) ? "" : d;
        if (todayViewDate) clearTodayBoundaryTimer();
        syncTodayHash(todayViewDate);
        loadTodayView(todayViewDate);
      }
      return;
    }
    const urlEl = e.target?.closest?.("[data-td-url]");
    if (urlEl) {
      e.stopPropagation();
      return;
    }
    const fileBtn = e.target?.closest?.("[data-td-file]");
    if (fileBtn) {
      stopEv(e);
      const fp = String(fileBtn.dataset?.tdFile || "").trim();
      const fn = String(fileBtn.dataset?.tdFileName || "").trim();
      if (fp) {
        if (typeof IMG_EXT !== "undefined" && IMG_EXT.test(fp) && typeof openLightbox === "function") {
          openLightbox([{ path: fp, alt: fn || fp }], 0);
        } else if (typeof openFile === "function") {
          openFile(fp);
        }
      }
      return;
    }
    const quoteBtn = e.target?.closest?.("[data-td-quote]");
    if (quoteBtn) {
      stopEv(e);
      const row = quoteBtn.closest?.(".td-row");
      if (!row) return;
      const latestId = String(row.dataset?.tdLatest || row.dataset?.tdRoot || "").trim();
      const title = String(row.dataset?.tdTitle || "").trim();
      const topic = String(row.dataset?.tdTopic || "").trim();
      const summary = String(row.dataset?.tdSummary || title).trim();
      if (typeof setReply === "function" && latestId) {
        const entryObj = (typeof findChatEntryById === "function" && findChatEntryById(latestId))
          || { id: latestId, role: "collie", text: summary, ...(topic ? { topic } : {}) };
        setReply(entryObj, { mode: "quote", ...(topic ? { topic } : {}), ...(summary ? { excerptText: summary } : {}) });
        focusNS($("#super-input"));
      }
      return;
    }
    const timerBtn = e.target?.closest?.("[data-td-timer]");
    if (timerBtn) {
      stopEv(e);
      const tmId = String(timerBtn.dataset?.tdTimer || "").trim();
      const rootId = String(timerBtn.dataset?.tdRoot || "").trim();
      const topic = String(timerBtn.dataset?.tdTopic || "").trim();
      if (rootId) {
        enterTopicFilter(rootId, "", rootId, { defaultBottom: true, fallbackTopic: topic });
        return;
      }
      if (topic) {
        openTopicByTitle(topic, { fromSearch: false });
        return;
      }
      pendingFocusTimerId = tmId;
      autoTab = "timers";
      store.set("autoTab", autoTab);
      if (location.hash === "#/auto") openAuto();
      else {
        location.hash = "#/auto";
        if (view !== "auto") route();
      }
      return;
    }
    const row = e.target?.closest?.(".td-row[data-td-open]");
    if (row) {
      const sel = typeof window !== "undefined" ? window.getSelection?.() : null;
      if (sel && !sel.isCollapsed && row.contains?.(sel.anchorNode)) return;
      stopEv(e);
      activateTodayRow(row);
    }
  });
  todayPaneEl?.addEventListener("keydown", (e) => {
    if (e.key !== "Enter" && e.key !== " ") return;
    const row = e.target?.closest?.(".td-row[data-td-open]");
    if (!row || e.target !== row) return;
    stopEv(e);
    activateTodayRow(row);
  });
  window.addEventListener?.("collie:lang", () => {
    if (todayViewActive && _todayData) renderTodayView(_todayData);
    syncTodayMobBar();
  });
  window.addEventListener?.("resize", () => {
    if (_todayResizeTimer) clearTimeout(_todayResizeTimer);
    _todayResizeTimer = setTimeout(() => {
      _todayResizeTimer = 0;
      const prev = TODAY_SECTION_CAP;
      const next = getTodaySectionCaps();
      if (prev.recent === next.recent && prev.done === next.done && prev.timers === next.timers) return;
      TODAY_SECTION_CAP = next;
      if (todayViewActive && _todayData) renderTodayView(_todayData);
    }, 120);
  });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden || view !== "collie" || cachePreAuth || !todayViewActive) return;
    if (isServerTodayYMD(todayViewDate)) {
      loadTodayView("", { silent: true });
    } else {
      scheduleTodayBoundaryRefresh(_todayData);
    }
  });
  document.addEventListener("keydown", (ev) => {
    if (ev.isComposing || ev.keyCode === 229 || ev.key !== "Escape" || ev.defaultPrevented) return;
    if (view !== "collie" || !todayViewActive) return;
    const ae = document.activeElement;
    if (ae && (ae.tagName === "INPUT" || ae.tagName === "TEXTAREA" || ae.tagName === "SELECT" || ae.isContentEditable)) return;
    if (document.querySelector?.("dialog[open]") || superSearchOpen || pickOpen || dirCtx || chpOpen || sideOverlayOpen
      || activeWorkerKey || $("#app")?.classList?.contains("has-worker") || $("#app")?.classList?.contains("has-file")
      || ($("#file-view") && !$("#file-view").hidden)) return;
    ev.preventDefault();
    exitTodayView();
  });
