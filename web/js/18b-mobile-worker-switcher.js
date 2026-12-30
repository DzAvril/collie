  // ───────────────────────────── Mobile Parallel Worker Switcher (<=760px)
  // Single source of truth shared by:
  //   (1) Main Chat / Today Topbar Left Island right half [ ● N ]
  //   (2) Worker Drawer Header inline borderless pill [ i/N ● ⌄ ]
  // Reuses existing worker/session status helpers & compareLiveSession sorting,
  // native Popover API + CSS Anchor Positioning with viewport-clamped JS fallback,
  // and preserves drawerReturnStack on in-place drawer switches.
  var _mobWkPopWired = false;
  var _mobWkPopMode = ""; // "main" | "drawer" | ""
  var _mobWkPopTrigger = null;
  var _mobWkPopSig = "";
  var _mobWkPopClosedAt = 0;
  var _mobWkPopDismissOnClick = null;
  var _mobWkPopItemsByKey = new Map();
  var _wdSwitchSig = "";
  var _MOB_WK_RECENT_DONE_MS = 10 * 60 * 1000;
  var _MOB_WK_RECENT_DONE_CAP = 3;

  function mobWkPopClosedAt() { return _mobWkPopClosedAt; }
  function getMobileWorkerSwitcherMode() { return _mobWkPopMode; }

  function isMobWkBusyStatus(st) {
    return st === "working" || st === "waiting" || st === "starting" || st === "retrying" || st === "queued";
  }

  function mobWkItemMatchesCurrent(item) {
    if (!item || !activeWorkerKey) return false;
    if (wdWorkerName && item.worker && item.worker === wdWorkerName) return true;
    if (wdPaneId && item.paneId && item.paneId === wdPaneId) return true;
    if (item.worker && item.worker === activeWorkerKey) return true;
    if (item.paneId && item.paneId === activeWorkerKey) return true;
    if (wdHistId && item.histId && item.histId === wdHistId) return true;
    return false;
  }

  function mobWkTimeMs(v) {
    if (typeof toValidTs === "function") return toValidTs(v) || 0;
    if (typeof v === "number") return Number.isFinite(v) ? v : 0;
    if (!v) return 0;
    const ms = Date.parse(v);
    return Number.isFinite(ms) ? ms : 0;
  }

  function mobWkFormatAge(ms, isDone = false) {
    if (!ms) return "";
    if (isDone && typeof when === "function") return when(ms);
    if (typeof formatCompactElapsed === "function") return formatCompactElapsed(ms);
    return "";
  }

  function mobWkResolveTitle(a, supW, extObj) {
    if (a) {
      const lbl = (typeof agentLabelOf === "function" ? agentLabelOf(a) : "")
        || (supW && typeof workerLabelOf === "function" ? workerLabelOf(supW) : "");
      if (lbl) return lbl;
      if (typeof title === "function") {
        const t = title(a);
        if (t) return t;
      }
      return String(a.topic || a.name || a.pane_id || tx("worker.defaultTitle", "进行中任务"));
    }
    if (supW) {
      const lbl = typeof workerLabelOf === "function" ? workerLabelOf(supW) : "";
      return lbl || String(supW.topic || supW.name || tx("worker.defaultTitle", "进行中任务"));
    }
    if (extObj) {
      if (typeof extName === "function") return extName(extObj);
      return String(extObj.label || extObj.title || extObj.id || tx("worker.defaultTitle", "进行中任务"));
    }
    return tx("worker.defaultTitle", "进行中任务");
  }

  function mobWkResolveSubtitle(bucket, st, a, supW, extObj, dispTitle) {
    if (bucket === "blocked") {
      if (extObj) return tx("ext.st.blocked", "等电脑那边确认");
      const cue = typeof blockedWorkerLabel === "function"
        ? blockedWorkerLabel(a || supW, tx("side.herdBlockedCue", "等你确认"), supW)
        : tx("side.herdBlockedCue", "等你确认");
      const sum = a && typeof agentTaskSummary === "function" ? agentTaskSummary(a, supW, null, null) : null;
      const sumTxt = sum?.short ? String(sum.short).replace(/^等待确认[：:]\s*/, "").trim() : "";
      if (sumTxt && sumTxt !== dispTitle && sumTxt !== cue) return `${cue} · ${sumTxt}`;
      return cue;
    }
    if (bucket === "error") {
      const isQuota = typeof isQuotaWorkerState === "function" && isQuotaWorkerState(a, supW);
      if (isQuota) return tx("side.errQuotaSub", "配额受限，点开查看");
      const lastErr = typeof effectiveAgentLastError === "function" ? effectiveAgentLastError(a, supW) : String(supW?.last_error || a?.last_error || "");
      return lastErr ? String(lastErr).trim().slice(0, 80) : tx("side.errInterruptedSub", "执行出错，点开查看");
    }
    if (bucket === "done") {
      const rep = String(supW?.last_report || "").replace(/\s+/g, " ").trim();
      const prefix = tx("worker.switchRecentDone", "刚完工");
      return rep ? `${prefix} · ${rep.slice(0, 72)}` : prefix;
    }
    if (extObj) {
      const where = typeof tilde === "function" && extObj.cwd ? tilde(extObj.cwd) : "";
      return where || tx("ext.st.running", "正在运行");
    }
    const todoRaw = a?.todo || a?.progress || supW?.todo || supW?.progress || null;
    const todoInfo = todoRaw && typeof formatSidebarTodo === "function" ? formatSidebarTodo(todoRaw) : null;
    if (todoInfo?.text) return todoInfo.text;
    const sum = a && typeof agentTaskSummary === "function" ? agentTaskSummary(a, supW, null, null) : null;
    if (sum?.short && sum.short !== dispTitle) return sum.short;
    const taskTxt = String(supW?.task || "").replace(/\s+/g, " ").trim();
    if (taskTxt && taskTxt !== dispTitle) return taskTxt.slice(0, 72);
    return (typeof STATUS_LABEL !== "undefined" && STATUS_LABEL[st]) || tx("st.working", "工作中");
  }

  function mobWkCompareItems(a, b) {
    if (typeof compareLiveSession === "function" && a._raw && b._raw) {
      const c = compareLiveSession(a._raw, b._raw);
      if (c !== 0) return c;
    }
    if (b.sortMs !== a.sortMs) return b.sortMs - a.sortMs;
    return a.key < b.key ? -1 : a.key > b.key ? 1 : 0;
  }

  function collectLiveSwitchWorkers() {
    const now = Date.now();
    const seenPanes = new Set();
    const seenNames = new Set();
    const blocked = [];
    const errors = [];
    const busy = [];
    const recentDone = [];

    const pushItem = (item) => {
      if (item.bucket === "blocked") blocked.push(item);
      else if (item.bucket === "error") errors.push(item);
      else if (item.bucket === "busy") busy.push(item);
      else if (item.bucket === "done") recentDone.push(item);
    };

    const agents = Array.isArray(state?.agents) ? state.agents : [];
    for (let i = 0; i < agents.length; i++) {
      const a = agents[i];
      if (!a || a.ended || a.name === ROUTER) continue;
      if (a.pane_id) seenPanes.add(a.pane_id);
      if (a.name) seenNames.add(a.name);
      const st = typeof effectiveAgentStatus === "function" ? effectiveAgentStatus(a) : String(a.status || "");
      const supW = typeof findWorkerForAgent === "function" ? findWorkerForAgent(a) : null;
      const isCollieWk = !!(supW || (typeof isCollieOwned === "function" && isCollieOwned(a)));
      const wkName = isCollieWk ? (supW?.name || a.name || "") : "";
      const key = a.pane_id ? ("p:" + a.pane_id) : ("w:" + (wkName || a.name || i));
      const curMatch = mobWkItemMatchesCurrent({ worker: wkName, paneId: a.pane_id || "", histId: "" });

      let bucket = "";
      if (st === "blocked") bucket = "blocked";
      else if (st === "error") {
        if (!a.seen || curMatch) bucket = "error";
      } else if (isMobWkBusyStatus(st)) {
        bucket = "busy";
      } else if (st === "done") {
        const endMs = mobWkTimeMs(supW?.report_at) || mobWkTimeMs(supW?.ended_at) || mobWkTimeMs(a.updated) || mobWkTimeMs(a.created_at);
        if (!a.seen || curMatch || (endMs > 0 && now - endMs <= _MOB_WK_RECENT_DONE_MS)) bucket = "done";
      }
      if (!bucket) continue;

      const dispTitle = mobWkResolveTitle(a, supW, null);
      const startedMs = mobWkTimeMs(supW?.created_at) || mobWkTimeMs(a.created_at) || mobWkTimeMs(a.started);
      const doneMs = mobWkTimeMs(supW?.report_at) || mobWkTimeMs(supW?.ended_at) || mobWkTimeMs(a.updated) || startedMs;
      const tsMs = bucket === "done" ? doneMs : startedMs;
      pushItem({
        key,
        action: "drawer",
        bucket,
        status: st,
        worker: wkName,
        paneId: a.pane_id || "",
        histId: "",
        extId: "",
        title: dispTitle,
        sub: mobWkResolveSubtitle(bucket, st, a, supW, null, dispTitle),
        age: mobWkFormatAge(tsMs, bucket === "done"),
        sortMs: tsMs || 0,
        _raw: a,
      });
    }

    const workers = Array.isArray(sup?.workers) ? sup.workers : [];
    for (let i = 0; i < workers.length; i++) {
      const w = workers[i];
      if (!w || w.name === ROUTER) continue;
      if ((w.pane_id && seenPanes.has(w.pane_id)) || (w.name && seenNames.has(w.name))) continue;
      if (w.pane_id) seenPanes.add(w.pane_id);
      if (w.name) seenNames.add(w.name);
      const wst = typeof workerStatus === "function" ? workerStatus(w) : String(w.status || "");
      const curMatch = mobWkItemMatchesCurrent({ worker: w.name || "", paneId: w.pane_id || "", histId: "" });
      let bucket = "";
      if (!w.ended) {
        if (wst === "blocked") bucket = "blocked";
        else if (wst === "error") bucket = "error";
        else if ((typeof workerBusy === "function" && workerBusy(w)) || isMobWkBusyStatus(wst)) bucket = "busy";
        else if (wst === "done") {
          const ts = mobWkTimeMs(w.report_at) || mobWkTimeMs(w.updated_at) || mobWkTimeMs(w.created_at);
          if (curMatch || (ts > 0 && now - ts <= _MOB_WK_RECENT_DONE_MS)) bucket = "done";
        }
      } else if (wst !== "failed" && wst !== "error" && !(typeof isWorkerAborted === "function" && isWorkerAborted(w, null))) {
        const endMs = mobWkTimeMs(w.ended_at) || mobWkTimeMs(w.report_at);
        if (curMatch || (endMs > 0 && now - endMs <= _MOB_WK_RECENT_DONE_MS)) bucket = "done";
      }
      if (!bucket) continue;

      const dispTitle = mobWkResolveTitle(null, w, null);
      const startedMs = mobWkTimeMs(w.created_at);
      const doneMs = mobWkTimeMs(w.ended_at) || mobWkTimeMs(w.report_at) || startedMs;
      const tsMs = bucket === "done" ? doneMs : startedMs;
      pushItem({
        key: "w:" + (w.name || w.pane_id || i),
        action: "drawer",
        bucket,
        status: wst,
        worker: w.name || "",
        paneId: w.ended ? "" : (w.pane_id || ""),
        histId: "",
        extId: "",
        title: dispTitle,
        sub: mobWkResolveSubtitle(bucket, wst, null, w, null, dispTitle),
        age: mobWkFormatAge(tsMs, bucket === "done"),
        sortMs: tsMs || 0,
        _raw: w,
      });
    }

    const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
    let filter = null;
    for (let i = 0; i < extList.length; i++) {
      const e = extList[i];
      if (!e || !e.live) continue;
      const est = String(e.status || "");
      const bucket = est === "blocked" ? "blocked" : isMobWkBusyStatus(est) ? "busy" : "";
      if (!bucket) continue;
      if (!filter && typeof buildCollieSessionFilter === "function") filter = buildCollieSessionFilter();
      if (filter && filter.isCollieExternal(e)) continue;
      const dispTitle = mobWkResolveTitle(null, null, e);
      const startedMs = mobWkTimeMs(e.created_at) || mobWkTimeMs(e.started) || mobWkTimeMs(e.updated);
      pushItem({
        key: "x:" + (e.id || i),
        action: "ext",
        bucket,
        status: est,
        worker: "",
        paneId: "",
        histId: "",
        extId: e.id || "",
        title: dispTitle,
        sub: mobWkResolveSubtitle(bucket, est, null, null, e, dispTitle),
        age: mobWkFormatAge(startedMs, false),
        sortMs: startedMs || 0,
        _raw: e,
      });
    }

    blocked.sort(mobWkCompareItems);
    errors.sort(mobWkCompareItems);
    busy.sort(mobWkCompareItems);
    recentDone.sort((a, b) => (b.sortMs - a.sortMs) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
    const trimmedDone = recentDone.slice(0, _MOB_WK_RECENT_DONE_CAP);
    const active = [...blocked, ...errors, ...busy];
    const all = [...active, ...trimmedDone];

    return {
      active,
      recentDone: trimmedDone,
      all,
      activeCount: active.length,
      busyCount: busy.length,
      blockedCount: blocked.length,
      errorCount: errors.length,
      warnCount: blocked.length + errors.length,
    };
  }

  function isMobileWorkerSwitcherOpen(pop = $("#mob-wk-switch-pop")) {
    if (!pop) return false;
    if (typeof isPopoverOpen === "function" && isPopoverOpen(pop)) return true;
    return !!pop.classList?.contains?.("is-open");
  }

  function syncMobileWorkerSwitcherTriggers(open) {
    const liveBtn = $("#mob-live-btn");
    const leftIsland = $("#mob-left-island");
    const wdPill = $("#wd-switch-pill");
    const mainOpen = !!(open && _mobWkPopMode === "main");
    const drawerOpen = !!(open && _mobWkPopMode === "drawer");
    leftIsland?.classList?.toggle?.("is-pop-open", mainOpen);
    liveBtn?.setAttribute?.("aria-expanded", mainOpen ? "true" : "false");
    wdPill?.setAttribute?.("aria-expanded", drawerOpen ? "true" : "false");
    $("#wd-title-wrap")?.classList?.toggle?.("is-switch-open", drawerOpen);
  }

  function positionMobileWorkerSwitcherFallback(pop, anchorEl, mode) {
    if (!pop || !anchorEl || typeof anchorPopover !== "function") return;
    const vw = window.innerWidth || document.documentElement?.clientWidth || 390;
    const popW = Math.min(mode === "drawer" ? 334 : 318, Math.max(240, vw - 24));
    anchorPopover(pop, anchorEl, {
      checkNativeAnchor: "area",
      clearOnNative: ["left", "right", "top", "bottom", "width", "min-width", "max-width", "max-height"],
      fixed: true,
      align: "start",
      margin: 12,
      gap: 6,
      width: popW,
      useVisualViewport: true,
      resetOppositeAxis: true,
    });
  }

  function closeMobileWorkerSwitcher(opts = {}) {
    const pop = $("#mob-wk-switch-pop");
    const prevTrig = _mobWkPopTrigger;
    const immediate = !!opts.immediate;
    const wasOpen = isMobileWorkerSwitcherOpen(pop);
    if (pop) {
      if (immediate && typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
      if (wasOpen) {
        if (immediate) pop._skipClosePin = true;
        else if (typeof pinPopoverForClose === "function") pinPopoverForClose(pop);
        if (typeof pop.hidePopover === "function") {
          try { pop.hidePopover(); } catch {}
        }
        if (immediate) {
          pop._skipClosePin = false;
          if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
        }
      }
      pop.classList?.remove?.("is-open", ":popover-open");
      if (typeof clearPopoverAnchorStyles === "function") {
        clearPopoverAnchorStyles(pop, ["left", "right", "top", "bottom", "width", "min-width", "max-width", "max-height"]);
      }
    }
    _mobWkPopMode = "";
    _mobWkPopTrigger = null;
    _mobWkPopClosedAt = typeof performance !== "undefined" ? performance.now() : Date.now();
    syncMobileWorkerSwitcherTriggers(false);
    if (opts.restoreFocus && prevTrig && prevTrig.isConnected !== false && !prevTrig.hidden) {
      try { prevTrig.focus({ preventScroll: true }); } catch { try { prevTrig.focus(); } catch {} }
    }
  }

  function openSwitchWorkerItem(item, { inDrawer = false } = {}) {
    if (!item) return false;
    closeMobileWorkerSwitcher({ immediate: true });
    if (inDrawer && mobWkItemMatchesCurrent(item)) return true;
    if (item.action === "ext" && item.extId) {
      if (inDrawer && typeof closeWorkerDrawer === "function") closeWorkerDrawer({ immediate: true });
      location.hash = "#/x/" + encodeURIComponent(item.extId);
      return true;
    }
    if (typeof openWorkerDrawer === "function") {
      openWorkerDrawer({
        worker: item.worker || "",
        paneId: item.paneId || "",
        histId: item.histId || "",
        title: item.title || "",
        ...(inDrawer ? { preserveReturnStack: true } : {}),
      });
      return true;
    }
    return false;
  }

  function renderMobileWorkerSwitcherBody(pop, snap, mode) {
    if (!pop) return;
    const isDrawer = mode === "drawer";
    const headTitle = isDrawer
      ? tx("worker.switchDrawerTitle", "切换子任务")
      : tx("worker.switchMainTitle", "进行中的子任务");
    const headSub = snap.warnCount > 0
      ? (snap.blockedCount > 0 && snap.errorCount === 0
        ? tx("worker.switchHeadBlocked", "{warn} 项待确认 · 共 {n} 个在跑", { warn: snap.blockedCount, n: snap.activeCount })
        : tx("worker.switchHeadWarn", "{warn} 项待处理 · 共 {n} 个在跑", { warn: snap.warnCount, n: snap.activeCount }))
      : (snap.activeCount > 0
        ? tx("side.liveAllRunning", "{n} 个在跑", { n: snap.activeCount })
        : tx("worker.switchEmpty", "暂无在跑任务"));

    _mobWkPopItemsByKey = new Map();
    const rowHtml = (it) => {
      _mobWkPopItemsByKey.set(it.key, it);
      const isCur = isDrawer && mobWkItemMatchesCurrent(it);
      const isBlk = it.bucket === "blocked";
      const isErr = it.bucket === "error";
      const isDone = it.bucket === "done";
      const leadHtml = isDone
        ? `<svg class="mob-wk-done-ico" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`
        : `<span class="mob-live-dot${isBlk ? " is-warn" : isErr ? " is-danger" : " is-running"}" aria-hidden="true"></span>`;
      const endHtml = isCur
        ? `<svg class="mob-wk-check" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`
        : isBlk
          ? `<span class="mob-wk-cue">${esc(tx("worker.switchCueBlocked", "待确认"))}</span>`
          : isErr
            ? `<span class="mob-wk-cue is-danger">${esc(tx("st.error", "出错"))}</span>`
            : (it.age ? `<span>${esc(it.age)}</span>` : "");
      const cls = `mob-wk-row${isCur ? " is-current" : ""}${isBlk ? " is-blocked" : ""}${isErr ? " is-error" : ""}${isDone ? " is-done" : ""}`;
      return `<button type="button" class="${cls}" data-mob-wk-key="${esc(it.key)}"${isCur ? ' aria-current="true"' : ""}>`
        + `<span class="mob-wk-dot-cell">${leadHtml}</span>`
        + `<span class="mob-wk-main">`
        + `<span class="mob-wk-title">${esc(it.title)}</span>`
        + `<span class="mob-wk-sub">${esc(it.sub)}</span>`
        + `</span>`
        + `<span class="mob-wk-end">${endHtml}</span>`
        + `</button>`;
    };

    const activeHtml = snap.active.map(rowHtml).join("");
    const doneHtml = snap.recentDone.length
      ? `${snap.active.length ? '<hr class="mob-wk-sep">' : ""}${snap.recentDone.map(rowHtml).join("")}`
      : "";
    const footHtml = !isDrawer
      ? `<hr class="mob-wk-sep"><div class="mob-wk-pop-foot"><span class="mob-wk-foot-hint">${esc(tx("worker.switchMainFootHint", "点任一任务直达详情"))}</span><button type="button" class="mob-wk-foot-btn" data-mob-wk-all="1">${esc(tx("worker.switchAllWorkspaces", "全部工作区"))} →</button></div>`
      : "";
    const html = `<div class="mob-wk-pop-head"><span>${esc(headTitle)}</span><span class="mob-wk-pop-sub">${esc(headSub)}</span></div>`
      + `<div class="mob-wk-list">${activeHtml}${doneHtml}</div>${footHtml}`;
    const sig = `${mode}|${curLang()}|${html}`;
    if (sig !== _mobWkPopSig) {
      _mobWkPopSig = sig;
      pop.innerHTML = html;
    }
    pop.setAttribute?.("aria-label", headTitle);
  }

  function wireMobileWorkerSwitcherEvents() {
    const pop = $("#mob-wk-switch-pop");
    if (_mobWkPopWired || !pop) return;
    _mobWkPopWired = true;
    if (typeof guardPopoverClosePin === "function") guardPopoverClosePin(pop);

    pop.addEventListener("toggle", (ev) => {
      const open = ev.newState === "open";
      if (open) {
        if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
        syncMobileWorkerSwitcherTriggers(true);
      } else {
        if (typeof pinPopoverForClose === "function") pinPopoverForClose(pop);
        _mobWkPopClosedAt = typeof performance !== "undefined" ? performance.now() : Date.now();
        _mobWkPopMode = "";
        _mobWkPopTrigger = null;
        pop.classList?.remove?.("is-open", ":popover-open");
        if (typeof clearPopoverAnchorStyles === "function") {
          clearPopoverAnchorStyles(pop, ["left", "right", "top", "bottom", "width", "min-width", "max-width", "max-height"]);
        }
        syncMobileWorkerSwitcherTriggers(false);
      }
    });

    pop.addEventListener("click", (ev) => {
      const allBtn = ev.target?.closest?.("[data-mob-wk-all]");
      if (allBtn) {
        ev.preventDefault();
        closeMobileWorkerSwitcher({ immediate: true });
        if (typeof setMobileDrawerOpen === "function") setMobileDrawerOpen(true, { focusBack: ev.detail === 0 });
        return;
      }
      const row = ev.target?.closest?.("[data-mob-wk-key]");
      if (!row) return;
      ev.preventDefault();
      const key = row.dataset?.mobWkKey || "";
      const item = _mobWkPopItemsByKey.get(key);
      if (!item) return;
      openSwitchWorkerItem(item, { inDrawer: _mobWkPopMode === "drawer" });
    });

    pop.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        closeMobileWorkerSwitcher({ restoreFocus: true });
        return;
      }
      if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(ev.key)) return;
      const items = [...(pop.querySelectorAll?.(".mob-wk-row, .mob-wk-foot-btn") || [])].filter((el) => !el.disabled);
      if (!items.length) return;
      const cur = items.indexOf(document.activeElement);
      const next = ev.key === "Home" ? 0
        : ev.key === "End" ? items.length - 1
        : cur < 0 ? (ev.key === "ArrowUp" ? items.length - 1 : 0)
        : (cur + (ev.key === "ArrowUp" ? -1 : 1) + items.length) % items.length;
      ev.preventDefault();
      ev.stopPropagation();
      items[next]?.focus?.({ preventScroll: true });
    });

    document.addEventListener("pointerdown", (ev) => {
      if (!isMobileWorkerSwitcherOpen(pop)) {
        _mobWkPopDismissOnClick = null;
        return;
      }
      const t = ev.target;
      const liveBtn = $("#mob-live-btn");
      const titleWrap = $("#wd-title-wrap");
      const hitMain = _mobWkPopMode === "main" && liveBtn && (t === liveBtn || liveBtn.contains?.(t));
      const hitDrawer = _mobWkPopMode === "drawer" && titleWrap && (t === titleWrap || titleWrap.contains?.(t));
      if (hitMain || hitDrawer) {
        _mobWkPopDismissOnClick = { mode: _mobWkPopMode, ts: typeof performance !== "undefined" ? performance.now() : Date.now() };
        return;
      }
      _mobWkPopDismissOnClick = null;
      if (typeof pop.showPopover === "function") return;
      if (t && pop.contains?.(t)) return;
      closeMobileWorkerSwitcher();
    }, true);

    document.addEventListener("keydown", (ev) => {
      if (ev.key !== "Escape" || typeof pop.showPopover === "function" || !isMobileWorkerSwitcherOpen(pop)) return;
      ev.preventDefault();
      ev.stopPropagation();
      closeMobileWorkerSwitcher({ restoreFocus: true });
    }, true);

    const onViewportChange = () => {
      if (!isMobileWorkerSwitcherOpen(pop)) return;
      if (!narrow()) { closeMobileWorkerSwitcher({ immediate: true }); return; }
      const anchorEl = _mobWkPopMode === "drawer"
        ? ($("#worker-drawer .wd-head") || _mobWkPopTrigger)
        : ($("#mob-left-island") || _mobWkPopTrigger);
      if (anchorEl) positionMobileWorkerSwitcherFallback(pop, anchorEl, _mobWkPopMode);
    };
    window.addEventListener?.("resize", onViewportChange, { passive: true });
    window.visualViewport?.addEventListener?.("resize", onViewportChange, { passive: true });
  }

  function openMobileWorkerSwitcher(opts = {}) {
    wireMobileWorkerSwitcherEvents();
    const pop = $("#mob-wk-switch-pop");
    if (!pop || !narrow()) return false;
    const mode = opts.mode === "drawer" ? "drawer" : "main";
    const snap = opts.snap || collectLiveSwitchWorkers();
    if (!snap.all.length) {
      closeMobileWorkerSwitcher({ immediate: true });
      return false;
    }
    const triggerEl = opts.triggerEl || (mode === "drawer" ? $("#wd-switch-pill") : $("#mob-live-btn"));
    const anchorEl = mode === "drawer"
      ? ($("#worker-drawer .wd-head") || triggerEl)
      : ($("#mob-left-island") || triggerEl);
    _mobWkPopMode = mode;
    _mobWkPopTrigger = triggerEl || null;
    if (pop.dataset) pop.dataset.mode = mode;
    renderMobileWorkerSwitcherBody(pop, snap, mode);
    if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
    if (typeof pop.showPopover === "function") {
      try {
        if (!isPopoverOpen(pop)) pop.showPopover();
      } catch {
        pop.classList?.add?.("is-open");
      }
    } else {
      pop.classList?.add?.("is-open");
    }
    if (anchorEl) positionMobileWorkerSwitcherFallback(pop, anchorEl, mode);
    syncMobileWorkerSwitcherTriggers(true);
    if (opts.focusFirst) {
      const firstRow = pop.querySelector?.(".mob-wk-row");
      firstRow?.focus?.({ preventScroll: true });
    }
    return true;
  }

  function toggleMobileWorkerSwitcher(opts = {}) {
    const pop = $("#mob-wk-switch-pop");
    const mode = opts.mode === "drawer" ? "drawer" : "main";
    const now = typeof performance !== "undefined" ? performance.now() : Date.now();
    if (_mobWkPopDismissOnClick && _mobWkPopDismissOnClick.mode === mode && (now - _mobWkPopDismissOnClick.ts) < 400) {
      _mobWkPopDismissOnClick = null;
      if (isMobileWorkerSwitcherOpen(pop)) closeMobileWorkerSwitcher({ restoreFocus: !!opts.restoreFocus });
      return false;
    }
    _mobWkPopDismissOnClick = null;
    if (isMobileWorkerSwitcherOpen(pop) && _mobWkPopMode === mode) {
      closeMobileWorkerSwitcher({ restoreFocus: !!opts.restoreFocus });
      return false;
    }
    return openMobileWorkerSwitcher(opts);
  }

  function handleMobileLiveTriggerClick(ev = null) {
    if (!narrow()) return false;
    const snap = collectLiveSwitchWorkers();
    if (snap.activeCount === 1) {
      closeMobileWorkerSwitcher({ immediate: true });
      return openSwitchWorkerItem(snap.active[0], { inDrawer: false });
    }
    if (snap.activeCount >= 2 || (snap.activeCount === 0 && snap.recentDone.length > 0)) {
      return toggleMobileWorkerSwitcher({
        mode: "main",
        triggerEl: $("#mob-live-btn"),
        snap,
        focusFirst: !!(ev && ev.detail === 0),
      });
    }
    closeMobileWorkerSwitcher({ immediate: true });
    return false;
  }

  function syncWorkerDrawerSwitcher() {
    const titleWrap = $("#wd-title-wrap");
    const pill = $("#wd-switch-pill");
    const idxEl = $("#wd-switch-idx");
    const dotEl = $("#wd-switch-dot");
    if (!titleWrap || !pill) return;

    const drawerOpen = !!(activeWorkerKey && $("#worker-drawer") && !$("#worker-drawer").hidden);
    const snap = (narrow() && drawerOpen) ? collectLiveSwitchWorkers() : null;
    const active = snap ? snap.active : [];
    const switchable = !!(snap && active.length >= 2);
    const liveIdx = switchable ? active.findIndex((it) => mobWkItemMatchesCurrent(it)) : -1;
    const siblingWarn = switchable && active.some((it) => (it.bucket === "blocked" || it.bucket === "error") && !mobWkItemMatchesCurrent(it));
    const idxText = !switchable ? ""
      : liveIdx >= 0 ? `${liveIdx + 1}/${active.length}`
      : tx("side.liveAllRunning", "{n} 个在跑", { n: active.length });
    const pillAria = switchable
      ? (siblingWarn
        ? tx("worker.switchInDrawerWarnAria", "切换并行子任务（当前 {idx}，有其他任务待确认）", { idx: idxText })
        : tx("worker.switchInDrawerIdxAria", "切换并行子任务（当前 {idx}）", { idx: idxText }))
      : "";
    const popOpenDrawer = isMobileWorkerSwitcherOpen() && _mobWkPopMode === "drawer";
    const sig = `${switchable ? 1 : 0}|${idxText}|${siblingWarn ? 1 : 0}|${popOpenDrawer ? 1 : 0}|${curLang()}`;
    if (sig !== _wdSwitchSig) {
      _wdSwitchSig = sig;
      titleWrap.classList?.toggle?.("is-switchable", switchable);
      titleWrap.classList?.toggle?.("is-switch-open", switchable && popOpenDrawer);
      if (pill.hidden !== !switchable) pill.hidden = !switchable;
      pill.classList?.toggle?.("has-sibling-warn", siblingWarn);
      pill.setAttribute?.("aria-expanded", switchable && popOpenDrawer ? "true" : "false");
      if (pillAria) {
        if (pill.getAttribute?.("aria-label") !== pillAria) pill.setAttribute("aria-label", pillAria);
        if (pill.title !== pillAria) pill.title = pillAria;
      }
      if (idxEl && idxEl.textContent !== idxText) idxEl.textContent = idxText;
      if (dotEl && dotEl.hidden !== !siblingWarn) dotEl.hidden = !siblingWarn;
    }

    if (popOpenDrawer) {
      if (!switchable) {
        closeMobileWorkerSwitcher({ immediate: true });
      } else {
        renderMobileWorkerSwitcherBody($("#mob-wk-switch-pop"), snap, "drawer");
      }
    }
  }

  function refreshMobileWorkerSwitcherIfOpen() {
    const pop = $("#mob-wk-switch-pop");
    if (!isMobileWorkerSwitcherOpen(pop)) return;
    if (!narrow()) {
      closeMobileWorkerSwitcher({ immediate: true });
      return;
    }
    if (_mobWkPopMode === "drawer") {
      syncWorkerDrawerSwitcher();
      return;
    }
    if (view !== "collie" || (typeof mobDrawerOpen !== "undefined" && mobDrawerOpen)) {
      closeMobileWorkerSwitcher({ immediate: true });
      return;
    }
    const snap = collectLiveSwitchWorkers();
    if (!snap.all.length) {
      closeMobileWorkerSwitcher({ immediate: true });
      return;
    }
    renderMobileWorkerSwitcherBody(pop, snap, "main");
  }
