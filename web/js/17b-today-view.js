  // ───────────────────────────── Today View (#today-pane · KISS 3-section daily paper)
  var todayViewActive = false;
  var todayViewDate = "";
  var pendingOpenToday = null;
  var _todayData = null;
  var _todayCache = new Map();
  var _todayReqSeq = 0;
  var _todaySavedMainPos = null;
  var _todayNeedScrollTop = false;
  var _todayRefreshTimer = 0;
  var _todayBoundaryTimer = 0;
  var _todayLastSig = "";
  var _todayMobFetchedAt = 0;
  var _todayCopyTimer = 0;
  var _todayLastCopyMsg = "";

  var todayPaneEl = $("#today-pane");
  var todayAtmoEl = $("#td-atmo");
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
  var todaySecDone = $("#td-sec-done");
  var todayCntDone = $("#td-cnt-done");
  var todayListDone = $("#td-list-done");
  var todaySecTimers = $("#td-sec-timers");
  var todayCntTimers = $("#td-cnt-timers");
  var todayListTimers = $("#td-list-timers");
  var todayEmptyEl = $("#td-empty");
  var todayPawFootEl = $("#td-paw-foot");
  var todayMobBarEl = $("#today-mob-bar");
  var todayMobTxtEl = $("#today-mob-txt");
  var todayMobDotEl = $("#today-mob-dot");

  var ICON_TD_CHECK = `<svg class="td-ico-done" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.2 8.4l3.1 3.1 6.5-6.8"/></svg>`;
  var ICON_TD_ARROW = `<span class="td-row-arrow" aria-hidden="true"><svg viewBox="0 0 16 16"><path d="M5 11l6-6M6.5 5H11v4.5"/></svg></span>`;
  var ICON_TD_FILE = `<svg class="td-art-ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M4.2 2.2h5l3.1 3.1v8.5a1 1 0 0 1-1 1H4.2a1 1 0 0 1-1-1V3.2a1 1 0 0 1 1-1z"/><path d="M9.2 2.2v3.1h3.1"/></svg>`;
  var ICON_TD_LINK = `<svg class="td-art-ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M6.8 9.2l2.4-2.4M5.4 6.4L4 7.8a2.3 2.3 0 0 0 3.2 3.2l1.4-1.4M10.6 9.6L12 8.2A2.3 2.3 0 0 0 8.8 5L7.4 6.4"/></svg>`;
  var ICON_TD_QUOTE = `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 3.5v4.8A2.2 2.2 0 0 0 5.7 10.5h6.8"/><path d="M9.6 7.8L12.5 10.5 9.6 13.2"/></svg>`;
  var ICON_TD_PAW = `<svg class="td-paw-ico" viewBox="0 0 24 24" aria-hidden="true"><circle cx="7.4" cy="9.2" r="2.1"/><circle cx="12" cy="7.2" r="2.1"/><circle cx="16.6" cy="9.2" r="2.1"/><circle cx="19.1" cy="13.2" r="1.9"/><path d="M12 11.4c-3.1 0-5.7 2.4-5.7 5.2 0 1.8 1.3 2.9 3 2.9 1.1 0 1.8-.4 2.7-.4s1.6.4 2.7.4c1.7 0 3-1.1 3-2.9 0-2.8-2.6-5.2-5.7-5.2z"/></svg>`;
  var ICON_TD_MORNING = `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M3.5 13.8h13M6.2 13.8a3.8 3.8 0 0 1 7.6 0M10 4.5v2M5.3 6.8l1.3 1.3M14.7 6.8l-1.3 1.3"/></svg>`;
  var ICON_TD_DAY = `<svg viewBox="0 0 20 20" aria-hidden="true"><circle cx="10" cy="10" r="3.4"/><path d="M10 3.2v1.8M10 15v1.8M3.2 10H5M15 10h1.8M5.2 5.2l1.3 1.3M13.5 13.5l1.3 1.3M14.8 5.2l-1.3 1.3M6.5 13.5l-1.3 1.3"/></svg>`;
  var ICON_TD_EVENING = `<svg viewBox="0 0 20 20" aria-hidden="true"><path d="M15.4 12.1A5.8 5.8 0 0 1 7.9 4.6a5.9 5.9 0 1 0 7.5 7.5z"/><path d="M14.2 4.8v2.2M13.1 5.9h2.2"/></svg>`;
  var ICON_TD_CAL = `<svg viewBox="0 0 20 20" aria-hidden="true"><rect x="3.5" y="4.5" width="13" height="12" rx="2.4"/><path d="M3.5 8.5h13M7 3v2.5M13 3v2.5"/></svg>`;

  function todayLocalYMD(d = new Date()) {
    const y = d.getFullYear();
    const m = String(d.getMonth() + 1).padStart(2, "0");
    const day = String(d.getDate()).padStart(2, "0");
    return `${y}-${m}-${day}`;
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
    if (!dt) return { main: String(ymd || ""), weekday: "" };
    if (curLang() === "zh") {
      const wd = ["日", "一", "二", "三", "四", "五", "六"][dt.getDay()];
      return {
        main: `${String(dt.getMonth() + 1).padStart(2, "0")}月${String(dt.getDate()).padStart(2, "0")}日`,
        weekday: `周${wd}`,
      };
    }
    try {
      return {
        main: new Intl.DateTimeFormat("en-US", { month: "short", day: "numeric" }).format(dt),
        weekday: new Intl.DateTimeFormat("en-US", { weekday: "short" }).format(dt),
      };
    } catch {
      return { main: String(ymd || ""), weekday: "" };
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

  function renderArtifactCapsule(art) {
    const label = String(art?.name || art?.title || "").trim();
    if (!label) return "";
    const isLink = art?.kind === "link" && /^https?:\/\//i.test(String(art?.url || ""));
    if (isLink) {
      const disp = String(art.title || art.name || "").trim();
      return `<a class="td-art-chip is-link" href="${esc(art.url)}" target="_blank" rel="noopener noreferrer" data-td-url="1" title="${esc(art.url)}">${ICON_TD_LINK}<span class="td-art-name"><span>${esc(disp)}</span></span></a>`;
    }
    const fp = String(art?.path || "").trim();
    if (!fp) return "";
    const { stem, ext } = splitFilenameParts(label);
    const nameHtml = ext ? `<span>${esc(stem)}</span>${esc(ext)}` : `<span>${esc(stem)}</span>`;
    return `<button type="button" class="td-art-chip" data-td-file="${esc(fp)}" data-td-file-name="${esc(label)}" title="${esc(fp)}">${ICON_TD_FILE}<span class="td-art-name">${nameHtml}</span></button>`;
  }

  function renderTodayTopicRow(item, kind) {
    const title = String(item?.title || item?.topic || item?.root_id || "").trim();
    const rawSummary = String(item?.summary || "").trim();
    const plainSummary = stripTodayRichSyntax(rawSummary);
    const timeStr = String(item?.time || "").trim();
    const rootId = String(item?.root_id || "").trim();
    const latestId = String(item?.latest_id || rootId).trim();
    const topic = String(item?.topic || "").trim();
    const status = String(item?.status || (kind === "done" ? "done" : "active"));
    const quoteAria = tx("today.quoteRowAria");
    const leadHtml = kind === "done"
      ? `<span class="td-lead td-lead-done" aria-hidden="true"><span class="td-done-badge">${ICON_TD_CHECK}</span></span>`
      : `<span class="td-lead" aria-hidden="true"><span class="td-dot is-${esc(status)}"></span></span>`;
    let stPillHtml = "";
    if (kind === "recent") {
      if (status === "unread") stPillHtml = `<span class="td-st-pill is-unread">${esc(tx("today.stUnread"))}</span>`;
      else if (status === "attn") stPillHtml = `<span class="td-st-pill is-attn">${esc(tx("today.stAttn"))}</span>`;
      else if (status === "running") stPillHtml = `<span class="td-st-pill is-running">${esc(tx("today.stRunning"))}</span>`;
    }
    const arts = kind === "done" && Array.isArray(item?.artifacts) && item.artifacts.length
      ? `<div class="td-artifacts">${item.artifacts.map(renderArtifactCapsule).filter(Boolean).join("")}</div>`
      : "";
    return `<li class="td-item">` +
      `<div class="td-row is-${kind}" role="button" tabindex="0" data-td-open="1" data-td-root="${esc(rootId)}" data-td-latest="${esc(latestId)}" data-td-topic="${esc(topic)}" data-td-title="${esc(title)}" data-td-summary="${esc(plainSummary)}">` +
        leadHtml +
        `<div class="td-main">` +
          `<div class="td-row-top">` +
            `<span class="td-title-wrap"><span class="td-title">${esc(title)}</span>${stPillHtml}</span>` +
            `<span class="td-row-meta">` +
              `<button type="button" class="td-quote-btn" data-td-quote="1" title="${esc(quoteAria)}" aria-label="${esc(quoteAria)}">${ICON_TD_QUOTE}</button>` +
              (timeStr ? `<time class="td-time">${esc(timeStr)}</time>` : "") +
              ICON_TD_ARROW +
            `</span>` +
          `</div>` +
          (rawSummary ? `<div class="td-summary">${renderTodayRichInline(rawSummary)}</div>` : "") +
          arts +
        `</div>` +
      `</div>` +
    `</li>`;
  }

  function renderTodayTimerRow(tm) {
    const id = String(tm?.id || "").trim();
    const timeStr = String(tm?.time || "").trim();
    const title = String(tm?.title || tm?.topic || "").trim();
    const topic = String(tm?.topic || "").trim();
    const rootId = String(tm?.root_id || "").trim();
    return `<li class="td-item">` +
      `<button type="button" class="td-timer-row" data-td-timer="${esc(id)}" data-td-root="${esc(rootId)}" data-td-topic="${esc(topic)}">` +
        `<span class="td-timer-time">${esc(timeStr)}</span>` +
        `<span class="td-timer-title">${esc(title)}</span>` +
        ICON_TD_ARROW +
      `</button>` +
    `</li>`;
  }

  function formatTodayStatusSub(data, recent, done, timers) {
    if (!data) return "";
    const parts = [];
    if (done.length) parts.push(tx("today.subDone", "", { n: done.length }));
    if (recent.length) parts.push(tx("today.subRecent", "", { n: recent.length }));
    if (timers.length) parts.push(tx("today.subTimers", "", { n: timers.length }));
    if (parts.length) return parts.join(" · ");
    return tx(data.is_today ? "today.subQuietToday" : "today.subQuietPast");
  }

  function syncTodayAtmoEmblem(isToday) {
    if (!todayAtmoEl) return;
    if (!isToday) {
      todayAtmoEl.className = "td-atmo is-past";
      todayAtmoEl.innerHTML = ICON_TD_CAL;
      return;
    }
    const hr = new Date().getHours();
    if (hr >= 5 && hr < 12) {
      todayAtmoEl.className = "td-atmo is-morning";
      todayAtmoEl.innerHTML = ICON_TD_MORNING;
    } else if (hr >= 12 && hr < 18) {
      todayAtmoEl.className = "td-atmo is-day";
      todayAtmoEl.innerHTML = ICON_TD_DAY;
    } else {
      todayAtmoEl.className = "td-atmo is-evening";
      todayAtmoEl.innerHTML = ICON_TD_EVENING;
    }
  }

  function formatTodayPlainBrief(data) {
    if (!data) return "";
    const zh = curLang() === "zh";
    const lines = [formatTodayDateHeading(data.date)];
    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];
    const colon = zh ? "：" : ": ";
    if (recent.length) {
      lines.push("", tx("today.secRecent"));
      for (const it of recent) {
        const title = String(it.title || it.topic || "").trim();
        const sum = stripTodayRichSyntax(it.summary);
        const tm = it.time ? (zh ? `（${it.time}）` : ` (${it.time})`) : "";
        lines.push(`- ${title}${sum && sum !== title ? colon + sum : ""}${tm}`);
      }
    }
    if (done.length) {
      lines.push("", tx("today.secDone"));
      for (const it of done) {
        const title = String(it.title || it.topic || "").trim();
        const sum = stripTodayRichSyntax(it.summary);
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
    if (!todayMobBarEl) return;
    const superInp = $("#super-input");
    const topbarGated = !!cachePreAuth || superInp?.dataset?.onbGated === "1";
    const hide = topbarGated || todayViewActive || !!activeThreadRoot;
    todayMobBarEl.hidden = hide;
    if (hide) return;
    const cachedToday = todayPayload || _todayCache.get(todayLocalYMD()) || (_todayData?.is_today ? _todayData : null);
    let doneN = cachedToday?.stats?.done_count || 0;
    let recentN = cachedToday?.stats?.recent_count || 0;
    let timerN = cachedToday?.stats?.remaining_timer_count || 0;
    if (!cachedToday && Array.isArray(sup?.topics)) {
      const todayKey = todayLocalYMD();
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
  }

  function syncTodayHeaderNav(dateStr, isToday, prevDate, nextDate) {
    const todayYMD = todayLocalYMD();
    syncTodayAtmoEmblem(isToday);
    if (todayDateTitleEl) {
      const { main, weekday } = splitTodayDateParts(dateStr);
      todayDateTitleEl.innerHTML = weekday
        ? `<span class="td-date-main">${esc(main)}</span><span class="td-date-wd">${esc(weekday)}</span>`
        : `<span class="td-date-main">${esc(main)}</span>`;
    }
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
    const todayYMD = todayLocalYMD();
    const isLiveToday = !todayViewDate || todayViewDate === todayYMD || !!data?.is_today;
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
      const curToday = todayLocalYMD();
      if (todayViewDate && todayViewDate === curToday) todayViewDate = "";
      loadTodayView(todayViewDate, { silent: true });
    }, waitMs);
  }

  function renderTodayView(data, errText = "") {
    if (!todayPaneEl) return;
    if (errText && !data) {
      _todayData = null;
      if (todayDateSubEl) todayDateSubEl.textContent = "";
      if (todayCopyBtn) todayCopyBtn.hidden = true;
      if (todayCopyTip) todayCopyTip.textContent = "";
      if (todaySecRecent) todaySecRecent.hidden = true;
      if (todaySecDone) todaySecDone.hidden = true;
      if (todaySecTimers) todaySecTimers.hidden = true;
      if (todayPawFootEl) todayPawFootEl.hidden = true;
      if (todayEmptyEl) {
        todayEmptyEl.hidden = false;
        todayEmptyEl.innerHTML = `<p class="td-empty-txt">${esc(errText)}</p><button type="button" class="td-empty-act" data-td-retry="1">${esc(tx("today.retry"))}</button>`;
      }
      return;
    }
    if (!data) return;
    _todayData = data;
    const isToday = !!data.is_today;
    syncTodayHeaderNav(data.date, isToday, data.prev_date, data.next_date);

    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];

    if (todayDateSubEl) todayDateSubEl.textContent = formatTodayStatusSub(data, recent, done, timers);

    if (todaySecRecent && todayListRecent) {
      todaySecRecent.hidden = recent.length === 0;
      if (todayCntRecent) todayCntRecent.textContent = recent.length ? String(recent.length) : "";
      todayListRecent.innerHTML = recent.length ? recent.map((it) => renderTodayTopicRow(it, "recent")).join("") : "";
    }
    if (todaySecDone && todayListDone) {
      todaySecDone.hidden = done.length === 0;
      if (todayCntDone) todayCntDone.textContent = done.length ? String(done.length) : "";
      todayListDone.innerHTML = done.length ? done.map((it) => renderTodayTopicRow(it, "done")).join("") : "";
    }
    if (todaySecTimers && todayListTimers) {
      todaySecTimers.hidden = timers.length === 0;
      if (todayCntTimers) todayCntTimers.textContent = timers.length ? String(timers.length) : "";
      todayListTimers.innerHTML = timers.length ? timers.map(renderTodayTimerRow).join("") : "";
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
            ? `<button type="button" class="td-empty-act" data-td-go-date="${esc(todayLocalYMD())}">${esc(tx("today.backToday"))} ›</button>`
            : "");
        todayEmptyEl.innerHTML = `<span class="td-empty-paw" aria-hidden="true">${ICON_TD_PAW}</span><p class="td-empty-txt">${esc(tx(isToday ? "today.emptyToday" : "today.emptyPast"))}</p>${subLine}${actBtn}`;
      } else {
        todayEmptyEl.innerHTML = "";
      }
    }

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
  }

  function syncTodayHash(dateStr = "") {
    if (view !== "collie" || typeof replaceHash !== "function") return;
    const d = String(dateStr || "").trim();
    const target = todayViewActive
      ? (d && d !== todayLocalYMD() ? `#/collie?view=today&date=${encodeURIComponent(d)}` : "#/collie?view=today")
      : "#/collie";
    if (location.hash !== target) replaceHash(target);
  }

  async function loadTodayView(dateStr = "", opts = {}) {
    const cleanDate = String(dateStr || "").trim();
    const todayYMD = todayLocalYMD();
    const cacheKey = cleanDate || todayYMD;
    const seq = ++_todayReqSeq;
    const cached = _todayCache.get(cacheKey);
    if (todayViewActive && !opts.silent) {
      if (cached) {
        renderTodayView(cached);
      } else {
        _todayData = null;
        const targetIsToday = cacheKey === todayYMD;
        const prevFallback = shiftYMDLocal(cacheKey, -1);
        const nextFallback = cacheKey < todayYMD ? shiftYMDLocal(cacheKey, 1) : "";
        syncTodayHeaderNav(cacheKey, targetIsToday, prevFallback, nextFallback);
        if (todayDateSubEl) todayDateSubEl.textContent = "";
        if (todayCopyBtn) todayCopyBtn.hidden = true;
        if (todayCopyTip) todayCopyTip.textContent = "";
        if (todaySecRecent) todaySecRecent.hidden = true;
        if (todaySecDone) todaySecDone.hidden = true;
        if (todaySecTimers) todaySecTimers.hidden = true;
        if (todayPawFootEl) todayPawFootEl.hidden = true;
        if (todayEmptyEl) todayEmptyEl.hidden = true;
      }
    }
    const url = cleanDate ? `/api/super/today?date=${encodeURIComponent(cleanDate)}` : "/api/super/today";
    try {
      const data = await api(url);
      if (!data || typeof data !== "object") return null;
      _todayCache.set(data.date || cacheKey, data);
      if (data.is_today) {
        _todayCache.set(todayLocalYMD(), data);
        _todayMobFetchedAt = Date.now();
        syncTodayMobBar(data);
      }
      if (todayViewActive && seq === _todayReqSeq) {
        renderTodayView(data);
      }
      return data;
    } catch {
      if (todayViewActive && seq === _todayReqSeq && !cached && !opts.silent) {
        renderTodayView(null, tx("today.loadFailed"));
      }
      return null;
    }
  }

  function enterTodayView(dateStr = "", opts = {}) {
    if (!todayPaneEl) return;
    if (typeof closeInlineRefSuggest === "function") closeInlineRefSuggest();
    const cleanDate = String(dateStr || "").trim();
    const wasActive = todayViewActive;
    if (activeThreadRoot) {
      exitTopicFilter({ rerender: false, skipHash: true, immediate: true });
    } else if (!wasActive && view === "collie") {
      const sc = viewScroller("collie");
      if (sc && sc.clientHeight > 0 && typeof captureColliePos === "function") {
        _todaySavedMainPos = captureColliePos(sc);
      }
    }
    todayViewActive = true;
    todayViewDate = cleanDate === todayLocalYMD() ? "" : cleanDate;
    const vCollieEl = $("#v-collie");
    vCollieEl?.classList?.add?.("is-today-view");
    todayPaneEl.hidden = false;
    if (!wasActive && !opts.immediate) {
      todayPaneEl.classList?.remove?.("is-today-in");
      void todayPaneEl.offsetWidth;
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
    if (!opts.skipHash) syncTodayHash(todayViewDate);
    if (typeof syncTopicStageUI === "function") {
      _tsbUiSig = "";
      syncTopicStageUI();
    }
    syncTodayMobBar();
    const key = todayViewDate || todayLocalYMD();
    if (_todayCache.has(key)) {
      renderTodayView(_todayCache.get(key));
    } else if (todayDateTitleEl) {
      syncTodayHeaderNav(key, !todayViewDate, shiftYMDLocal(key, -1), todayViewDate && todayViewDate < todayLocalYMD() ? shiftYMDLocal(key, 1) : "");
    }
    loadTodayView(todayViewDate);
  }

  function exitTodayView(opts = {}) {
    if (!todayViewActive) return;
    todayViewActive = false;
    todayViewDate = "";
    _todayNeedScrollTop = false;
    clearTodayBoundaryTimer();
    const vCollieEl = $("#v-collie");
    vCollieEl?.classList?.remove?.("is-today-view");
    if (todayPaneEl) {
      todayPaneEl.hidden = true;
      todayPaneEl.classList?.remove?.("is-today-in");
    }
    if (!opts.enteringTopic && !opts.skipHash) syncTodayHash("");
    if (typeof syncTopicStageUI === "function") {
      _tsbUiSig = "";
      syncTopicStageUI();
    }
    syncTodayMobBar();
    if (!opts.enteringTopic && opts.rerender !== false && view === "collie") {
      const saved = _todaySavedMainPos;
      _todaySavedMainPos = null;
      if (opts.skipRestoreMain) {
        renderSuper({ force: true, noEnterAnim: true });
      } else {
        renderSuper({
          force: true,
          noEnterAnim: true,
          ...(saved && !saved.atBottom ? { restore: saved } : { scrollBottom: true }),
        });
      }
      const box = $("#super-thread");
      if (!opts.immediate && typeof playTfAnim === "function") playTfAnim(box, "is-tf-exit", 140);
    } else {
      _todaySavedMainPos = null;
    }
  }

  function scheduleTodayRefresh(sig = "") {
    syncTodayMobBar();
    const sigChanged = !!sig && sig !== _todayLastSig;
    if (sig) _todayLastSig = sig;
    const isNarrow = typeof narrow === "function" ? narrow() : (typeof window !== "undefined" && window.innerWidth <= 760);
    const wantLiveToday = todayViewActive && (!todayViewDate || todayViewDate === todayLocalYMD());
    const wantMobWarm = !todayViewActive && isNarrow && (sigChanged || Date.now() - _todayMobFetchedAt > 30000);
    if (!wantLiveToday && !wantMobWarm) return;
    if (wantMobWarm && !_todayMobFetchedAt) {
      _todayMobFetchedAt = Date.now();
      loadTodayView("", { silent: true });
      return;
    }
    if (_todayRefreshTimer) return;
    _todayRefreshTimer = setTimeout(() => {
      _todayRefreshTimer = 0;
      if (view !== "collie" || cachePreAuth) return;
      if (todayViewActive && (!todayViewDate || todayViewDate === todayLocalYMD())) {
        loadTodayView("", { silent: true });
      } else if (!todayViewActive && (typeof narrow === "function" ? narrow() : false)) {
        loadTodayView("", { silent: true });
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
    }
  }

  todayMobBarEl?.addEventListener("click", (e) => {
    stopEv(e);
    enterTodayView();
  });
  todayPrevBtn?.addEventListener("click", (e) => {
    stopEv(e);
    const d = String(todayPrevBtn.dataset?.tdDate || "").trim();
    if (!d) return;
    todayViewDate = d === todayLocalYMD() ? "" : d;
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
    todayViewDate = d === todayLocalYMD() ? "" : d;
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
        todayViewDate = d === todayLocalYMD() ? "" : d;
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
  document.addEventListener("visibilitychange", () => {
    if (document.hidden || view !== "collie" || cachePreAuth || !todayViewActive) return;
    const curToday = todayLocalYMD();
    if (_todayData?.is_today && _todayData.date && _todayData.date !== curToday) {
      todayViewDate = "";
      syncTodayHash("");
    }
    if (!todayViewDate || todayViewDate === curToday) {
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
