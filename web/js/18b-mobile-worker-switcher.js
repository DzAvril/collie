  // Shared Parallel Worker Switcher (mobile left island + mobile topic island + desktop/mobile drawer header).
  var _mobWkPopWired = false;
  var _mobWkPopMode = ""; // "main" | "topic" | "drawer" | ""
  var _mobWkPopTrigger = null;
  var _mobWkPopSig = "";
  var _mobWkPopClosedAt = 0;
  var _mobWkPopDismissOnClick = null;
  var _mobWkPopItemsByKey = new Map();
  var _wdSwitchSig = "";
  var _mobTopicWkSig = "";
  var _MOB_WK_RECENT_DONE_MS = 10 * 60 * 1000;
  var _MOB_WK_RECENT_DONE_CAP = 3;
  var _MOB_WK_CLR = ["left", "right", "top", "bottom", "width", "min-width", "max-width", "max-height"];

  function mobWkPopClosedAt() { return _mobWkPopClosedAt; }
  function getMobileWorkerSwitcherMode() { return _mobWkPopMode; }

  function isMobWkBusyStatus(st) {
    return st === "working" || st === "waiting" || st === "starting" || st === "retrying" || st === "queued";
  }

  function mobWkItemMatchesCurrent(it) {
    if (!it || !activeWorkerKey) return false;
    return !!(
      (it.worker && (it.worker === wdWorkerName || it.worker === activeWorkerKey))
      || (it.paneId && (it.paneId === wdPaneId || it.paneId === activeWorkerKey))
      || (wdHistId && it.histId === wdHistId)
    );
  }

  function mobWkTimeMs(v) {
    if (typeof toValidTs === "function") return toValidTs(v) || 0;
    const ms = typeof v === "number" ? v : (v ? Date.parse(v) : 0);
    return Number.isFinite(ms) ? ms : 0;
  }

  function mobWkFormatAge(ms, isDone = false) {
    if (!ms) return "";
    return isDone && typeof when === "function" ? when(ms)
      : typeof formatCompactElapsed === "function" ? formatCompactElapsed(ms) : "";
  }

  function mobWkResolveTitle(a, supW, extObj) {
    const def = tx("worker.defaultTitle", "进行中任务");
    if (a) {
      return (typeof agentLabelOf === "function" && agentLabelOf(a))
        || (supW && typeof workerLabelOf === "function" && workerLabelOf(supW))
        || (typeof title === "function" && title(a))
        || String(a.topic || a.name || a.pane_id || def);
    }
    if (supW) return (typeof workerLabelOf === "function" && workerLabelOf(supW)) || String(supW.topic || supW.name || def);
    if (extObj) return (typeof extName === "function" && extName(extObj)) || String(extObj.label || extObj.title || extObj.id || def);
    return def;
  }

  function mobWkResolveSubtitle(bucket, st, a, supW, extObj, dispTitle) {
    const sum = a && typeof agentTaskSummary === "function" ? agentTaskSummary(a, supW, null, null) : null;
    if (bucket === "blocked") {
      if (extObj) return tx("ext.st.blocked", "等电脑那边确认");
      const defCue = tx("side.herdBlockedCue", "等你确认");
      const cue = typeof blockedWorkerLabel === "function" ? blockedWorkerLabel(a || supW, defCue, supW) : defCue;
      const sumTxt = sum?.short ? String(sum.short).replace(/^等待确认[：:]\s*/, "").trim() : "";
      return sumTxt && sumTxt !== dispTitle && sumTxt !== cue ? `${cue} · ${sumTxt}` : cue;
    }
    if (bucket === "error") {
      if (typeof isQuotaWorkerState === "function" && isQuotaWorkerState(a, supW)) return tx("side.errQuotaSub", "配额受限，点开查看");
      const lastErr = typeof effectiveAgentLastError === "function" ? effectiveAgentLastError(a, supW) : String(supW?.last_error || a?.last_error || "");
      return lastErr ? String(lastErr).trim().slice(0, 80) : tx("side.errInterruptedSub", "执行出错，点开查看");
    }
    if (bucket === "done") {
      const rep = String(supW?.last_report || "").replace(/\s+/g, " ").trim();
      const prefix = tx("worker.switchRecentDone", "刚完工");
      return rep ? `${prefix} · ${rep.slice(0, 72)}` : prefix;
    }
    if (extObj) return (typeof tilde === "function" && extObj.cwd ? tilde(extObj.cwd) : "") || tx("ext.st.running", "正在运行");
    const todoRaw = a?.todo || a?.progress || supW?.todo || supW?.progress || null;
    const todoInfo = todoRaw && typeof formatSidebarTodo === "function" ? formatSidebarTodo(todoRaw) : null;
    if (todoInfo?.text) return todoInfo.text;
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

    const pushItem = (bucket, st, a, supW, extObj, tsMs, extra) => {
      const dispTitle = mobWkResolveTitle(a, supW, extObj);
      const it = {
        action: "drawer", worker: "", paneId: "", histId: "", extId: "", bucket, status: st,
        title: dispTitle, sub: mobWkResolveSubtitle(bucket, st, a, supW, extObj, dispTitle),
        age: mobWkFormatAge(tsMs, bucket === "done"), sortMs: tsMs || 0, _raw: a || supW || extObj, ...extra,
      };
      (bucket === "blocked" ? blocked : bucket === "error" ? errors : bucket === "busy" ? busy : recentDone).push(it);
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
      else if (st === "error") { if (!a.seen || curMatch) bucket = "error"; }
      else if (isMobWkBusyStatus(st)) bucket = "busy";
      else if (st === "done") {
        const endMs = mobWkTimeMs(supW?.report_at) || mobWkTimeMs(supW?.ended_at) || mobWkTimeMs(a.updated) || mobWkTimeMs(a.created_at);
        if (!a.seen || curMatch || (endMs > 0 && now - endMs <= _MOB_WK_RECENT_DONE_MS)) bucket = "done";
      }
      if (!bucket) continue;

      const startedMs = mobWkTimeMs(supW?.created_at) || mobWkTimeMs(a.created_at) || mobWkTimeMs(a.started);
      const doneMs = mobWkTimeMs(supW?.report_at) || mobWkTimeMs(supW?.ended_at) || mobWkTimeMs(a.updated) || startedMs;
      pushItem(bucket, st, a, supW, null, bucket === "done" ? doneMs : startedMs, { key, worker: wkName, paneId: a.pane_id || "" });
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

      const startedMs = mobWkTimeMs(w.created_at);
      const doneMs = mobWkTimeMs(w.ended_at) || mobWkTimeMs(w.report_at) || startedMs;
      pushItem(bucket, wst, null, w, null, bucket === "done" ? doneMs : startedMs, {
        key: "w:" + (w.name || w.pane_id || i), worker: w.name || "", paneId: w.ended ? "" : (w.pane_id || ""),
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
      const startedMs = mobWkTimeMs(e.created_at) || mobWkTimeMs(e.started) || mobWkTimeMs(e.updated);
      pushItem(bucket, est, null, null, e, startedMs, { key: "x:" + (e.id || i), action: "ext", extId: e.id || "" });
    }

    blocked.sort(mobWkCompareItems);
    errors.sort(mobWkCompareItems);
    busy.sort(mobWkCompareItems);
    recentDone.sort((a, b) => (b.sortMs - a.sortMs) || (a.key < b.key ? -1 : a.key > b.key ? 1 : 0));
    const trimmedDone = recentDone.slice(0, _MOB_WK_RECENT_DONE_CAP);
    const active = [...blocked, ...errors, ...busy];
    return {
      active, recentDone: trimmedDone, all: [...active, ...trimmedDone],
      activeCount: active.length, busyCount: busy.length,
      blockedCount: blocked.length, errorCount: errors.length, warnCount: blocked.length + errors.length,
    };
  }

  function resolveCurrentTopicWorkerContext() {
    const activeRoot = typeof activeThreadRoot === "string" ? activeThreadRoot : "";
    if (!activeRoot) return null;
    const norm = (s) => (typeof normalizeTopicKey === "function" ? normalizeTopicKey(s) : String(s || "").trim().toLowerCase());
    const fallbackKey = norm(typeof _topicFilterFallbackTopic === "string" ? _topicFilterFallbackTopic : "");
    const pools = [
      ...(Array.isArray(sup?.topics) ? sup.topics : []),
      ...(Array.isArray(sup?.threads) ? sup.threads : []),
    ];
    const det = typeof activeThreadTopic === "function" ? activeThreadTopic() : null;
    if (det) pools.push(det);
    let topicObj = pools.find((t) => t && t.root_id === activeRoot) || null;
    if (!topicObj && fallbackKey) {
      topicObj = pools.find((t) => t && norm(t.topic || "") === fallbackKey) || null;
    }
    const topicKey = norm(topicObj?.topic || "") || fallbackKey;
    const activeNames = new Set();
    const ownedNames = new Set();
    const excludedNames = new Set();
    if (topicObj) {
      for (const n of (topicObj.active_workers || [])) {
        const s = String(n || "").trim();
        if (s) activeNames.add(s);
      }
      const links = topicObj.worker_links && typeof topicObj.worker_links === "object" ? topicObj.worker_links : null;
      if (links) {
        for (const [k, v] of Object.entries(links)) {
          if (v && v.owns === false) excludedNames.add(String(k || "").trim());
        }
      }
      for (const n of (topicObj.workers || [])) {
        const s = String(n || "").trim();
        if (s && !excludedNames.has(s)) ownedNames.add(s);
      }
    }
    return { activeRoot, topicKey, activeNames, ownedNames, excludedNames };
  }

  function collectTopicSwitchWorkers(globalSnap = null) {
    const base = globalSnap || collectLiveSwitchWorkers();
    const ctx = resolveCurrentTopicWorkerContext();
    if (!ctx) {
      return {
        active: [], recentDone: [], otherActive: base.active, otherRecentDone: base.recentDone,
        all: base.all, activeCount: 0, busyCount: 0, blockedCount: 0, errorCount: 0, warnCount: 0,
      };
    }
    const norm = (s) => (typeof normalizeTopicKey === "function" ? normalizeTopicKey(s) : String(s || "").trim().toLowerCase());
    const workerByName = new Map();
    for (const w of (Array.isArray(sup?.workers) ? sup.workers : [])) {
      if (w?.name) workerByName.set(w.name, w);
    }
    const matchesTopic = (it) => {
      if (!it || it.action === "ext") return false;
      const wn = String(it.worker || it._raw?.name || "").trim();
      if (wn && ctx.excludedNames.has(wn)) return false;
      if (wn && (ctx.activeNames.has(wn) || ctx.ownedNames.has(wn))) return true;
      const supW = wn ? workerByName.get(wn) : null;
      const rawRoot = String(it._raw?.root_id || it._raw?.thread_root || supW?.root_id || supW?.thread_root || "").trim();
      if (rawRoot && rawRoot === ctx.activeRoot) return true;
      if (ctx.topicKey) {
        const rawTk = norm(it._raw?.topic || supW?.topic || "");
        if (rawTk && rawTk === ctx.topicKey) return true;
      }
      return false;
    };
    const active = [];
    const otherActive = [];
    for (const it of base.active) (matchesTopic(it) ? active : otherActive).push(it);
    const recentDone = [];
    const otherRecentDone = [];
    for (const it of base.recentDone) (matchesTopic(it) ? recentDone : otherRecentDone).push(it);
    const blockedCount = active.filter((it) => it.bucket === "blocked").length;
    const errorCount = active.filter((it) => it.bucket === "error").length;
    const busyCount = active.filter((it) => it.bucket === "busy").length;
    return {
      active, recentDone, otherActive, otherRecentDone,
      all: [...active, ...recentDone, ...otherActive],
      activeCount: active.length, busyCount, blockedCount, errorCount, warnCount: blockedCount + errorCount,
    };
  }

  function isMobileWorkerSwitcherOpen(pop = $("#mob-wk-switch-pop")) {
    return !!pop && ((typeof isPopoverOpen === "function" && isPopoverOpen(pop)) || !!pop.classList?.contains?.("is-open"));
  }

  function syncMobileWorkerSwitcherTriggers(open) {
    const mainOpen = !!(open && _mobWkPopMode === "main");
    const topicOpen = !!(open && _mobWkPopMode === "topic");
    const drawerOpen = !!(open && _mobWkPopMode === "drawer");
    $("#mob-left-island")?.classList?.toggle?.("is-pop-open", mainOpen);
    $("#mob-live-btn")?.setAttribute?.("aria-expanded", mainOpen ? "true" : "false");
    $("#topic-crumb")?.classList?.toggle?.("is-pop-open", topicOpen);
    $("#mob-topic-wk-btn")?.setAttribute?.("aria-expanded", topicOpen ? "true" : "false");
    $("#wd-switch-pill")?.setAttribute?.("aria-expanded", drawerOpen ? "true" : "false");
    $("#wd-title-wrap")?.classList?.toggle?.("is-switch-open", drawerOpen);
  }

  function positionMobileWorkerSwitcherFallback(pop, anchorEl, mode) {
    if (!pop || !anchorEl || typeof anchorPopover !== "function") return;
    const vw = window.innerWidth || document.documentElement?.clientWidth || 390;
    const popW = Math.min(mode === "drawer" ? 334 : 318, Math.max(240, vw - 24));
    anchorPopover(pop, anchorEl, {
      checkNativeAnchor: "area",
      clearOnNative: _MOB_WK_CLR,
      fixed: true,
      align: "start",
      margin: 12,
      gap: 6,
      width: popW,
      useVisualViewport: true,
      resetOppositeAxis: true,
    });
  }

  function _clearMobWkPop(pop) {
    _mobWkPopMode = "";
    _mobWkPopTrigger = null;
    _mobWkPopClosedAt = typeof performance !== "undefined" ? performance.now() : Date.now();
    pop?.classList?.remove?.("is-open", ":popover-open");
    if (pop && typeof clearPopoverAnchorStyles === "function") clearPopoverAnchorStyles(pop, _MOB_WK_CLR);
    syncMobileWorkerSwitcherTriggers(false);
  }

  function closeMobileWorkerSwitcher(opts = {}) {
    const pop = $("#mob-wk-switch-pop");
    const prevTrig = _mobWkPopTrigger;
    const immediate = !!opts.immediate;
    if (pop) {
      if (immediate && typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
      if (isMobileWorkerSwitcherOpen(pop)) {
        if (immediate) pop._skipClosePin = true;
        else if (typeof pinPopoverForClose === "function") pinPopoverForClose(pop);
        try { pop.hidePopover?.(); } catch {}
        if (immediate) {
          pop._skipClosePin = false;
          if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
        }
      }
    }
    _clearMobWkPop(pop);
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
    const isTopic = mode === "topic";
    const isTopicDrawer = isDrawer && Array.isArray(snap.otherActive);
    const otherActive = (isTopic || isTopicDrawer) && Array.isArray(snap.otherActive) ? snap.otherActive : [];
    const totalActive = isTopicDrawer ? snap.activeCount + otherActive.length : snap.activeCount;
    const totalBlocked = isTopicDrawer ? snap.blockedCount + otherActive.filter((it) => it.bucket === "blocked").length : snap.blockedCount;
    const totalError = isTopicDrawer ? snap.errorCount + otherActive.filter((it) => it.bucket === "error").length : snap.errorCount;
    const totalWarn = isTopicDrawer ? totalBlocked + totalError : snap.warnCount;
    const headTitle = isDrawer
      ? tx("worker.switchDrawerTitle", "切换子任务")
      : isTopic
        ? tx("worker.switchTopicTitle", "本话题子任务")
        : tx("worker.switchMainTitle", "进行中的子任务");
    const headSub = totalWarn > 0
      ? (totalBlocked > 0 && totalError === 0
        ? tx("worker.switchHeadBlocked", "{warn} 项待确认 · 共 {n} 个在跑", { warn: totalBlocked, n: totalActive })
        : tx("worker.switchHeadWarn", "{warn} 项待处理 · 共 {n} 个在跑", { warn: totalWarn, n: totalActive }))
      : (totalActive > 0
        ? tx("side.liveAllRunning", "{n} 个在跑", { n: totalActive })
        : tx("worker.switchEmpty", "暂无在跑任务"));

    _mobWkPopItemsByKey = new Map();
    const chkSvg = (c) => `<svg class="${c}" viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`;
    const rowHtml = (it) => {
      _mobWkPopItemsByKey.set(it.key, it);
      const isCur = isDrawer && mobWkItemMatchesCurrent(it);
      const isBlk = it.bucket === "blocked", isErr = it.bucket === "error", isDone = it.bucket === "done";
      const leadHtml = isDone ? chkSvg("mob-wk-done-ico")
        : `<span class="mob-live-dot${isBlk ? " is-warn" : isErr ? " is-danger" : " is-running"}" aria-hidden="true"></span>`;
      const endHtml = isCur ? chkSvg("mob-wk-check")
        : isBlk ? `<span class="mob-wk-cue">${esc(tx("worker.switchCueBlocked", "待确认"))}</span>`
        : isErr ? `<span class="mob-wk-cue is-danger">${esc(tx("st.error", "出错"))}</span>`
        : (it.age ? `<span>${esc(it.age)}</span>` : "");
      const cls = `mob-wk-row${isCur ? " is-current" : ""}${isBlk ? " is-blocked" : ""}${isErr ? " is-error" : ""}${isDone ? " is-done" : ""}`;
      return `<button type="button" class="${cls}" data-mob-wk-key="${esc(it.key)}"${isCur ? ' aria-current="true"' : ""}>`
        + `<span class="mob-wk-dot-cell">${leadHtml}</span>`
        + `<span class="mob-wk-main"><span class="mob-wk-title">${esc(it.title)}</span><span class="mob-wk-sub">${esc(it.sub)}</span></span>`
        + `<span class="mob-wk-end">${endHtml}</span></button>`;
    };

    const activeHtml = isTopicDrawer
      ? (snap.active.length
        ? `<div class="mob-wk-subhead"><span>${esc(tx("worker.switchThisTopicGroup", "本话题"))} · ${snap.active.length}</span></div>${snap.active.map(rowHtml).join("")}`
        : "")
      : snap.active.map(rowHtml).join("");
    const doneHtml = snap.recentDone.length
      ? `${snap.active.length ? '<hr class="mob-wk-sep">' : ""}${snap.recentDone.map(rowHtml).join("")}`
      : "";
    const otherHtml = otherActive.length
      ? `${(snap.active.length || snap.recentDone.length) ? '<hr class="mob-wk-sep">' : ""}`
        + (isTopicDrawer
          ? `<div class="mob-wk-subhead"><span>${esc(tx("worker.switchOtherTopicsGroup", "其他话题"))} · ${otherActive.length}</span></div>`
          : `<div class="mob-wk-subhead"><span>${esc(tx("worker.switchOtherActive", "其他在跑"))}</span><span>${otherActive.length}</span></div>`)
        + otherActive.map(rowHtml).join("")
      : "";
    const footBtn = !isDrawer
      ? `<button type="button" class="mob-wk-foot-btn" data-mob-wk-all="1">${esc(tx("worker.switchAllWorkspaces", "全部工作区"))} →</button>`
      : (!narrow() && (typeof isTopbarSidebarCollapsed === "function" ? isTopbarSidebarCollapsed() : !!$("#app")?.classList?.contains?.("side-collapsed")))
        ? `<button type="button" class="mob-wk-foot-btn" data-mob-wk-all="side">${esc(tx("side.expand", "展开侧栏"))} →</button>`
        : "";
    const footHtml = footBtn ? `<hr class="mob-wk-sep"><div class="mob-wk-pop-foot">${footBtn}</div>` : "";
    const html = `<div class="mob-wk-pop-head"><span>${esc(headTitle)}</span><span class="mob-wk-pop-sub">${esc(headSub)}</span></div>`
      + `<div class="mob-wk-list">${activeHtml}${doneHtml}${otherHtml}</div>${footHtml}`;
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
      if (ev.newState === "open") {
        if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
        syncMobileWorkerSwitcherTriggers(true);
      } else {
        if (typeof pinPopoverForClose === "function") pinPopoverForClose(pop);
        _clearMobWkPop(pop);
      }
    });

    pop.addEventListener("click", (ev) => {
      const foot = ev.target?.closest?.("[data-mob-wk-all]");
      if (foot) {
        ev.preventDefault();
        closeMobileWorkerSwitcher({ immediate: true });
        if (foot.dataset?.mobWkAll === "side") {
          if (typeof expandSidebarToWorkers === "function") expandSidebarToWorkers({ fromKeyboard: ev.detail === 0 });
          else if (typeof setSideCollapsed === "function") setSideCollapsed(false);
        } else if (typeof setMobileDrawerOpen === "function") {
          setMobileDrawerOpen(true, { focusBack: ev.detail === 0 });
        }
        return;
      }
      const row = ev.target?.closest?.("[data-mob-wk-key]");
      if (!row) return;
      ev.preventDefault();
      const item = _mobWkPopItemsByKey.get(row.dataset?.mobWkKey || "");
      if (item) openSwitchWorkerItem(item, { inDrawer: _mobWkPopMode === "drawer" });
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
      const hitEl = _mobWkPopMode === "main"
        ? $("#mob-live-btn")
        : _mobWkPopMode === "topic"
          ? $("#mob-topic-wk-btn")
          : _mobWkPopMode === "drawer" ? $("#wd-title-wrap") : null;
      if (hitEl && (t === hitEl || hitEl.contains?.(t))) {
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
      if ((_mobWkPopMode === "main" || _mobWkPopMode === "topic") && !narrow()) { closeMobileWorkerSwitcher({ immediate: true }); return; }
      const anchorEl = _mobWkPopMode === "drawer"
        ? ($("#worker-drawer .wd-head") || _mobWkPopTrigger)
        : _mobWkPopMode === "topic"
          ? ($("#topic-crumb") || _mobWkPopTrigger)
          : ($("#mob-left-island") || _mobWkPopTrigger);
      if (anchorEl) positionMobileWorkerSwitcherFallback(pop, anchorEl, _mobWkPopMode);
    };
    window.addEventListener?.("resize", onViewportChange, { passive: true });
    window.visualViewport?.addEventListener?.("resize", onViewportChange, { passive: true });
  }

  function openMobileWorkerSwitcher(opts = {}) {
    wireMobileWorkerSwitcherEvents();
    const pop = $("#mob-wk-switch-pop");
    const mode = opts.mode === "drawer" ? "drawer" : opts.mode === "topic" ? "topic" : "main";
    if (!pop || ((mode === "main" || mode === "topic") && !narrow())) return false;
    const isTopicDrawer = mode === "drawer" && typeof activeThreadRoot === "string" && !!activeThreadRoot;
    const baseSnap = opts.snap || (mode === "topic" ? collectTopicSwitchWorkers() : collectLiveSwitchWorkers());
    const snap = isTopicDrawer && !Array.isArray(baseSnap.otherActive) ? collectTopicSwitchWorkers(baseSnap) : baseSnap;
    if (!snap.all.length) { closeMobileWorkerSwitcher({ immediate: true }); return false; }
    const triggerEl = opts.triggerEl || $(mode === "drawer" ? "#wd-switch-pill" : mode === "topic" ? "#mob-topic-wk-btn" : "#mob-live-btn");
    const anchorEl = $(mode === "drawer" ? "#worker-drawer .wd-head" : mode === "topic" ? "#topic-crumb" : "#mob-left-island") || triggerEl;
    _mobWkPopMode = mode;
    _mobWkPopTrigger = triggerEl || null;
    if (pop.dataset) pop.dataset.mode = mode;
    renderMobileWorkerSwitcherBody(pop, snap, mode);
    if (typeof releasePopoverClosePin === "function") releasePopoverClosePin(pop);
    try {
      if (typeof pop.showPopover === "function") { if (!isPopoverOpen(pop)) pop.showPopover(); }
      else pop.classList?.add?.("is-open");
    } catch { pop.classList?.add?.("is-open"); }
    if (anchorEl) positionMobileWorkerSwitcherFallback(pop, anchorEl, mode);
    syncMobileWorkerSwitcherTriggers(true);
    if (opts.focusFirst) pop.querySelector?.(".mob-wk-row")?.focus?.({ preventScroll: true });
    return true;
  }

  function toggleMobileWorkerSwitcher(opts = {}) {
    const pop = $("#mob-wk-switch-pop");
    const mode = opts.mode === "drawer" ? "drawer" : opts.mode === "topic" ? "topic" : "main";
    const now = typeof performance !== "undefined" ? performance.now() : Date.now();
    const bounce = _mobWkPopDismissOnClick && _mobWkPopDismissOnClick.mode === mode && (now - _mobWkPopDismissOnClick.ts) < 400;
    _mobWkPopDismissOnClick = null;
    if (bounce || (isMobileWorkerSwitcherOpen(pop) && _mobWkPopMode === mode)) {
      if (isMobileWorkerSwitcherOpen(pop)) closeMobileWorkerSwitcher({ restoreFocus: !!opts.restoreFocus });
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
      return toggleMobileWorkerSwitcher({ mode: "main", triggerEl: $("#mob-live-btn"), snap, focusFirst: !!(ev && ev.detail === 0) });
    }
    closeMobileWorkerSwitcher({ immediate: true });
    return false;
  }

  function handleMobileTopicWorkerTriggerClick(ev = null) {
    if (!narrow() || !activeThreadRoot) return false;
    const snap = collectTopicSwitchWorkers();
    if (!snap.all.length) {
      closeMobileWorkerSwitcher({ immediate: true });
      return false;
    }
    return toggleMobileWorkerSwitcher({ mode: "topic", triggerEl: $("#mob-topic-wk-btn"), snap, focusFirst: !!(ev && ev.detail === 0) });
  }

  function wireMobileTopicWorkerPillEvents() {
    const btn = $("#mob-topic-wk-btn");
    if (!btn || btn._mobTopicWkWired) return;
    btn._mobTopicWkWired = true;
    btn.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      handleMobileTopicWorkerTriggerClick(ev);
    });
    btn.addEventListener("keydown", (ev) => {
      if (ev.key !== "ArrowDown") return;
      ev.preventDefault();
      ev.stopPropagation();
      handleMobileTopicWorkerTriggerClick({ detail: 0 });
    });
  }

  function syncMobileTopicWorkerPill() {
    wireMobileTopicWorkerPillEvents();
    const crumb = $("#topic-crumb");
    const sep = $("#mob-topic-sep");
    const btn = $("#mob-topic-wk-btn");
    const dot = $("#mob-topic-wk-dot");
    const cnt = $("#mob-topic-wk-cnt");
    if (!crumb || !btn) return;
    const superInp = $("#super-input");
    const topbarGated = !!cachePreAuth || superInp?.dataset?.onbGated === "1";
    const isTopic = typeof activeThreadRoot === "string" && !!activeThreadRoot;
    const isMobTopic = narrow() && view === "collie" && isTopic && !topbarGated;
    const snap = isMobTopic ? collectTopicSwitchWorkers() : null;
    const count = snap ? snap.activeCount : 0;
    const show = isMobTopic && count >= 1;
    const isWarn = show && snap.blockedCount > 0;
    const isDanger = show && !isWarn && snap.errorCount > 0;
    const sig = `${+show}|${count}|${+isWarn}|${+isDanger}|${curLang()}`;
    if (sig !== _mobTopicWkSig) {
      _mobTopicWkSig = sig;
      crumb.classList?.toggle?.("has-topic-wk", show);
      if (sep && sep.hidden !== !show) sep.hidden = !show;
      if (btn.hidden !== !show) btn.hidden = !show;
      btn.classList?.toggle?.("has-warn", isWarn);
      btn.classList?.toggle?.("has-danger", isDanger);
      if (show) {
        const lbl = `${tx("worker.switchTopicAria", "查看本话题进行中的子任务")} (${count})`;
        if (btn.title !== lbl) btn.title = lbl;
        if (btn.getAttribute?.("aria-label") !== lbl) btn.setAttribute("aria-label", lbl);
      }
      if (dot) {
        const dotCls = `mob-live-dot${isWarn ? " is-warn" : isDanger ? " is-danger" : " is-running"}`;
        if (dot.className !== dotCls) dot.className = dotCls;
      }
      if (cnt) {
        const txt = show ? String(count) : "";
        const cntCls = `mob-drawer-cnt${isWarn ? " is-warn" : isDanger ? " is-danger" : ""}`;
        if (cnt.hidden !== !show) cnt.hidden = !show;
        if (cnt.textContent !== txt) cnt.textContent = txt;
        if (cnt.className !== cntCls) cnt.className = cntCls;
      }
    }
    if (!show && isMobileWorkerSwitcherOpen() && _mobWkPopMode === "topic") {
      closeMobileWorkerSwitcher({ immediate: true });
    }
  }

  function syncWorkerDrawerSwitcher() {
    const titleWrap = $("#wd-title-wrap"), pill = $("#wd-switch-pill");
    if (!titleWrap || !pill) return;
    const idxEl = $("#wd-switch-idx"), dotEl = $("#wd-switch-dot");
    const drawerOpen = !!(activeWorkerKey && $("#worker-drawer") && !$("#worker-drawer").hidden);
    const isMob = typeof narrow === "function" && narrow();
    const snap = drawerOpen ? collectLiveSwitchWorkers() : null;
    const active = snap ? snap.active : [];
    const switchable = !!(snap && (isMob ? active.length >= 2 : active.length >= 1));
    const liveIdx = switchable ? active.findIndex(mobWkItemMatchesCurrent) : -1;
    const siblingWarn = switchable && active.some((it) => (it.bucket === "blocked" || it.bucket === "error") && !mobWkItemMatchesCurrent(it));
    const idxText = !switchable ? "" : liveIdx >= 0 ? `${liveIdx + 1}/${active.length}` : tx("side.liveAllRunning", "{n} 个在跑", { n: active.length });
    const pillAria = switchable ? tx(siblingWarn ? "worker.switchInDrawerWarnAria" : "worker.switchInDrawerIdxAria", "", { idx: idxText }) : "";
    const popOpenDrawer = isMobileWorkerSwitcherOpen() && _mobWkPopMode === "drawer";
    const sideHidden = !isMob && (typeof isTopbarSidebarCollapsed === "function" ? isTopbarSidebarCollapsed() : !!$("#app")?.classList?.contains?.("side-collapsed"));
    const sig = `${+isMob}|${+switchable}|${idxText}|${+siblingWarn}|${+popOpenDrawer}|${+sideHidden}|${curLang()}`;
    if (sig !== _wdSwitchSig) {
      _wdSwitchSig = sig;
      const ok = !!(switchable && popOpenDrawer);
      titleWrap.classList?.toggle?.("is-switchable", switchable);
      titleWrap.classList?.toggle?.("is-switch-open", ok);
      if (pill.hidden !== !switchable) pill.hidden = !switchable;
      pill.classList?.toggle?.("has-sibling-warn", siblingWarn);
      pill.setAttribute?.("aria-expanded", ok ? "true" : "false");
      if (pillAria) {
        if (pill.getAttribute?.("aria-label") !== pillAria) pill.setAttribute("aria-label", pillAria);
        if (pill.title !== pillAria) pill.title = pillAria;
      }
      if (idxEl && idxEl.textContent !== idxText) idxEl.textContent = idxText;
      if (dotEl && dotEl.hidden !== !siblingWarn) dotEl.hidden = !siblingWarn;
    }
    if (popOpenDrawer) {
      if (!switchable) closeMobileWorkerSwitcher({ immediate: true });
      else {
        const isTopicDrawer = typeof activeThreadRoot === "string" && !!activeThreadRoot;
        const popSnap = isTopicDrawer ? collectTopicSwitchWorkers(snap) : snap;
        renderMobileWorkerSwitcherBody($("#mob-wk-switch-pop"), popSnap, "drawer");
      }
    }
  }

  function refreshMobileWorkerSwitcherIfOpen() {
    const pop = $("#mob-wk-switch-pop");
    if (!isMobileWorkerSwitcherOpen(pop)) return;
    if (_mobWkPopMode === "drawer") { syncWorkerDrawerSwitcher(); return; }
    if (!narrow() || view !== "collie" || (typeof mobDrawerOpen !== "undefined" && mobDrawerOpen)) {
      closeMobileWorkerSwitcher({ immediate: true });
      return;
    }
    if (_mobWkPopMode === "topic") {
      if (!activeThreadRoot) { closeMobileWorkerSwitcher({ immediate: true }); return; }
      const snap = collectTopicSwitchWorkers();
      if (!snap.activeCount && !snap.all.length) closeMobileWorkerSwitcher({ immediate: true });
      else renderMobileWorkerSwitcherBody(pop, snap, "topic");
      return;
    }
    const snap = collectLiveSwitchWorkers();
    if (!snap.all.length) closeMobileWorkerSwitcher({ immediate: true });
    else renderMobileWorkerSwitcherBody(pop, snap, "main");
  }
