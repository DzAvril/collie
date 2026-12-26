  // ───────────────────────────── Mobile Home Overview v0.5.1 (#t96640)
  // Strict mobile-only projection (<=760px) reusing existing pending/topic/live
  // state with signature caching, zero desktop side-effects, and dual-state
  // compatibility with the parallel Today View feature.
  var _mobHomeSig = "";
  var _mobHomeWired = false;
  var _mobHomePendingCount = 0;
  var _mobHomeLastStats = { totalLive: 0, errLive: 0, recentTotal: 0, recentFindOpen: false };

  function mobHomeHasTodayView() {
    return typeof enterTodayView === "function" && !!$("#today-pane");
  }

  function isMobilePendingOverviewVisible() {
    if (!narrow()) return false;
    const sec = $("#mob-pending");
    return _mobHomePendingCount > 0 || !!(sec && !sec.hidden);
  }

  function mobHomeChevronSVG() {
    return '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.25 3.75L10.5 8l-4.25 4.25"/></svg>';
  }

  function mobHomeCleanSnippet(raw) {
    return String(raw || "")
      .replace(/```[\s\S]*?```/g, " ")
      .replace(/\[image:[^\]]+\]/g, " ")
      .replace(/\[([^\]\n]+)\]\([^)\n]+\)/g, "$1")
      .replace(/(?:^|\n)\s*(?:>\s?)*#{1,6}\s+/g, " ")
      .replace(/(?:^|\n)\s*>\s?/g, " ")
      .replace(/\*\*|__|`|~~/g, "")
      .replace(/\s+/g, " ")
      .trim()
      .slice(0, 96);
  }

  function computeMobileCollieSub(r, navErr, navStText, allEntries) {
    const st = String(r?.status || "asleep");
    if (sup.paused || navErr || st === "blocked" || st === "failed" || st === "starting") {
      return { text: navStText, isPreview: false };
    }
    if (st === "working" || st === "waiting") {
      const running = (sup.workers || []).filter((w) => w && !w.ended && (typeof workerBusy === "function" ? workerBusy(w) : false)).length;
      const suffix = running ? tx("side.runningTasks", "", { n: running }) : "";
      return { text: (navStText || collieStatus(st)) + suffix, isPreview: false };
    }
    const entries = Array.isArray(allEntries) ? allEntries : [];
    const now = Date.now();
    const readN = typeof entryIdNum === "function" ? entryIdNum(readCursorId) : 0;
    for (let i = entries.length - 1; i >= 0; i--) {
      const e = entries[i];
      if (!e || (typeof isPendingChatDelete === "function" && isPendingChatDelete(e.id))) continue;
      if (e.role !== "collie") continue;
      const eNum = typeof entryIdNum === "function" ? entryIdNum(e.id) : 0;
      const atMs = typeof toValidTs === "function" ? toValidTs(e.at) : (+new Date(e.at || 0) || 0);
      const isUnread = eNum > 0 && readN > 0 && eNum > readN;
      const isFresh = atMs > 0 && (now - atMs) <= 30 * 60 * 1000;
      if (isUnread || isFresh) {
        const snippet = mobHomeCleanSnippet(e.text);
        if (snippet) return { text: snippet, isPreview: true };
      }
      break;
    }
    if (st === "idle") return { text: tx("side.mobCollieOnline", "在线"), isPreview: false };
    if (st === "asleep" || !r?.alive) {
      if (!entries.length && !(sup.workers || []).some((w) => w && !w.ended)) {
        return { text: tx("side.mobCollieReady", "随时可聊"), isPreview: false };
      }
      return { text: navStText || collieStatus("asleep"), isPreview: false };
    }
    return { text: navStText, isPreview: false };
  }

  function collectMobilePendingItems(allEntries, now) {
    const rawQ = typeof unifiedPendingQueue === "function" ? unifiedPendingQueue() : [];
    const entries = Array.isArray(allEntries) ? allEntries : [];
    const byId = entries.length ? new Map(entries.filter((e) => e?.id).map((e) => [e.id, e])) : null;
    const seen = new Set();
    const out = [];
    const sep = curLang() === "en" ? ": " : "：";

    const buildTitle = (topic, summary, fallback) => {
      const tp = typeof cleanTopicText === "function" ? cleanTopicText(topic) : String(topic || "").trim();
      const sm = mobHomeCleanSnippet(summary);
      if (tp && sm) {
        if (sm.toLowerCase().startsWith(tp.toLowerCase())) return sm;
        return `${tp}${sep}${sm}`;
      }
      return sm || tp || String(fallback || "").trim();
    };

    for (let i = 0; i < rawQ.length; i++) {
      const p = rawQ[i];
      if (!p?.id || seen.has(p.id)) continue;
      seen.add(p.id);
      const kind = typeof pendingKindOf === "function" ? pendingKindOf(p) : (p.kind || "check");
      const blockedKind = kind === "ask" ? (p.isRouterLogin ? "human" : (p.blockedKind || "human")) : "";
      const errorKind = kind === "ask" ? String(p.agent?.error_kind || p.worker?.error_kind || "") : "";
      const tone = kind === "ask"
        ? (blockedKind === "quota" ? "quota" : blockedKind === "router" ? "router" : "warn")
        : (kind === "opt" ? "warn" : "");
      const isDec = tone === "warn";
      const meta = typeof pendingItemMeta === "function" ? pendingItemMeta(p, entries, null, byId) : { topic: p.topic || "", kind };
      const title = kind === "ask"
        ? buildTitle(p.topic || p.who, p.summary, p.who)
        : buildTitle(meta.topic || p.topic, p.summary, meta.actionLabel);
      const atMs = typeof toValidTs === "function" ? toValidTs(p.at) : (+new Date(p.at || 0) || 0);
      const cue = tone === "quota"
        ? (meta.actionLabel || tx("collie.pendingQuotaTag", "配额受限"))
        : tone === "router"
          ? (meta.actionLabel || tx("collie.pendingRouterTag", "待主路由处理"))
          : (atMs ? formatCompactElapsed(atMs, now) : "");
      out.push({
        id: p.id,
        kind,
        blockedKind,
        errorKind,
        tone,
        isDecision: isDec,
        paneId: p.paneId || "",
        title,
        cue,
      });
    }

    const todos = Array.isArray(sup?.todos) ? sup.todos : [];
    for (let i = 0; i < todos.length; i++) {
      const td = todos[i];
      if (!td?.id || seen.has(td.id)) continue;
      if (typeof isPendingChatDelete === "function" && isPendingChatDelete(td.id)) continue;
      if (typeof optimisticallyResolved === "function" && optimisticallyResolved(td, entries)) continue;
      seen.add(td.id);
      const title = buildTitle(td.topic, td.summary, tx("collie.todoCue", "待处理"));
      let cue = "";
      if (td.remind_at && typeof formatNotebookTimerClock === "function") {
        cue = formatNotebookTimerClock(td.remind_at);
      } else if (td.at) {
        const atMs = typeof toValidTs === "function" ? toValidTs(td.at) : (+new Date(td.at || 0) || 0);
        cue = atMs ? formatCompactElapsed(atMs, now) : (typeof sepTime === "function" ? sepTime(td.at) : "");
      }
      out.push({
        id: td.id,
        kind: "todo",
        blockedKind: "",
        errorKind: "",
        tone: "",
        isDecision: false,
        paneId: "",
        title,
        cue,
      });
    }
    return out;
  }

  function collectMobileTopicItems(now) {
    if (typeof collectNotebookTopicRows !== "function") return [];
    const data = collectNotebookTopicRows(now);
    const activeRows = Array.isArray(data?.activeRows) ? data.activeRows : [];
    if (!activeRows.length) return [];
    const doneTopicKeys = new Set();
    for (const w of (sup?.workers || [])) {
      if (!w || !w.topic) continue;
      const st = String(w.status || "").toLowerCase();
      if (w.ended || st === "done" || st === "idle") {
        const tk = typeof normalizeTopicKey === "function" ? normalizeTopicKey(w.topic) : String(w.topic).trim().toLowerCase();
        if (tk) doneTopicKeys.add(tk);
      }
    }
    const workerByName = typeof getWorkerLookup === "function" ? getWorkerLookup().byName : null;
    const agentByName = typeof getAgentByName === "function" ? getAgentByName() : null;
    const out = [];
    for (let i = 0; i < activeRows.length; i++) {
      const r = activeRows[i];
      if (!r?.th) continue;
      const th = r.th;
      const rawTopic = typeof cleanTopicText === "function" ? cleanTopicText(th.topic) : String(th.topic || "").trim();
      // Exclude untagged single-turn main-chat unread stubs from Mobile Home Active Topics
      // so they do not inflate the count or duplicate the #nav-collie-sub preview (Notebook stays untouched).
      if (r.isStub && !rawTopic) continue;
      const rootId = String(th.rootId || "");
      const topicName = typeof cleanNotebookTitle === "function"
        ? (cleanNotebookTitle(th.topic || th.title) || cleanTopicText(th.title) || "")
        : String(th.title || th.topic || "").trim();
      if (!topicName) continue;
      const focusId = String(r.urgentTargetId || th.latest?.id || rootId);
      const elapsed = r.latestAt ? formatCompactElapsed(r.latestAt, now) : "";
      let hasHumanBlocked = false, hasQuotaBlocked = false, hasRouterBlocked = false, hasQuotaErr = false;
      for (const aw of (r.activeWorkers || [])) {
        const wObj = workerByName && aw?.name ? workerByName.get(aw.name) : null;
        const aObj = agentByName && aw?.name ? agentByName.get(aw.name) : null;
        const effSt = aw?.status || (aObj ? effectiveAgentStatus(aObj) : (wObj ? workerStatus(wObj) : ""));
        if (effSt === "blocked") {
          const bk = typeof resolveBlockedDialogKind === "function" ? resolveBlockedDialogKind(aObj, wObj) : "human";
          if (bk === "quota") hasQuotaBlocked = true;
          else if (bk === "router") hasRouterBlocked = true;
          else hasHumanBlocked = true;
        } else if ((effSt === "error" || effSt === "failed") && typeof isQuotaWorkerState === "function" && isQuotaWorkerState(aObj, wObj)) {
          hasQuotaErr = true;
        }
      }
      const blockedKind = hasHumanBlocked ? "human" : hasQuotaBlocked ? "quota" : hasRouterBlocked ? "router" : "";
      const errorKind = hasQuotaErr ? "quota" : "";
      let state = "calm", ind = "idle", cue = "", cueCls = "", rowCls = "is-calm";
      if (r.hasBlockedWorker) {
        if (hasHumanBlocked) {
          state = "stuck"; ind = "warn"; rowCls = "is-strong"; cueCls = "is-warn";
          cue = tx("notes.stuckCue", "卡住了");
        } else if (hasQuotaBlocked || hasQuotaErr) {
          state = "quota"; ind = "danger"; rowCls = "is-strong"; cueCls = "is-danger";
          cue = tx("worker.quotaLimit", "额度已满");
        } else if (hasRouterBlocked) {
          state = "router"; ind = "muted"; rowCls = "is-calm"; cueCls = "is-muted";
          cue = tx("collie.pendingRouterTag", "待主路由处理");
        } else {
          state = "stuck"; ind = "warn"; rowCls = "is-strong"; cueCls = "is-warn";
          cue = tx("notes.stuckCue", "卡住了");
        }
      } else if (r.pending) {
        state = "pending"; ind = "warn"; rowCls = "is-strong"; cueCls = "is-warn";
        cue = r.pendingKind === "opt" ? tx("collie.needsDecision", "待拍板") : tx("collie.todoCue", "待处理");
      } else if (r.unread && !r.hasActiveWorker && !r.hasCollieBusy) {
        const tk = th.topicKey || (typeof normalizeTopicKey === "function" ? normalizeTopicKey(topicName) : "");
        const isDelivered = !!(r.progress && r.progress.total > 0 && r.progress.done >= r.progress.total) || (tk && doneTopicKeys.has(tk));
        state = isDelivered ? "delivered" : "unread";
        ind = isDelivered ? "ok" : "info";
        rowCls = "is-strong";
        cueCls = isDelivered ? "is-ok" : "is-info";
        cue = isDelivered
          ? (elapsed ? tx("side.mobTopicDelivered", "刚完工 · {t}", { t: elapsed }) : tx("side.mobTopicDeliveredNow", "刚完工"))
          : (elapsed ? tx("side.mobTopicUnread", "新进展 · {t}", { t: elapsed }) : tx("side.mobTopicUnreadNow", "新进展"));
      } else if (r.hasActiveWorker) {
        state = "running"; ind = "spin"; rowCls = ""; cueCls = "";
        cue = tx("side.mobTopicRunning", "{n} 个在跑", { n: r.activeWorkers.length });
      } else if (r.hasCollieBusy) {
        state = "busy"; ind = "spin"; rowCls = ""; cueCls = "";
        cue = tx("collie.st.working", "在想…");
      } else if (r.hasWaitingTimer) {
        state = "waiting"; ind = "idle"; rowCls = "is-calm"; cueCls = "";
        cue = typeof formatNotebookTimerClock === "function" ? formatNotebookTimerClock(r.waitingTimerNextRun) : "";
      } else {
        cue = r.latestAt
          ? ((now - r.latestAt) < 6 * 3600 * 1000 ? elapsed : (typeof formatHHMM24 === "function" ? formatHHMM24(r.latestAt) : elapsed))
          : "";
      }
      out.push({ rootId, topicName, focusId, state, ind, cue, cueCls, rowCls, blockedKind, errorKind });
    }
    return out;
  }

  function computeMobileTodaySummary(now) {
    const topics = Array.isArray(sup?.topics) ? sup.topics : [];
    const todayKey = typeof localCalendarDayKey === "function" ? localCalendarDayKey(now) : "";
    let doneN = 0, activeN = 0;
    if (todayKey) {
      for (let i = 0; i < topics.length; i++) {
        const tp = topics[i];
        if (!tp?.latest_at) continue;
        const ts = typeof toValidTs === "function" ? toValidTs(tp.latest_at) : (+new Date(tp.latest_at) || 0);
        if (!ts || localCalendarDayKey(ts) !== todayKey) continue;
        if (tp.closed) doneN++;
        else activeN++;
      }
    }
    if (doneN > 0) return { text: tx("side.mobTodayDone", "已收尾 {n} 项", { n: doneN }), isDone: true, hasActivity: true };
    if (activeN > 0) return { text: tx("side.mobTodayActive", "{n} 个话题有进展", { n: activeN }), isDone: false, hasActivity: true };
    return { text: tx("side.mobTodaySub", "今日动态与回顾"), isDone: false, hasActivity: false };
  }

  function renderMobileHomeOverview(opts = null) {
    wireMobileHomeEvents();
    const pendSec = $("#mob-pending"), topSec = $("#mob-topics");
    const quietEl = $("#mob-home-quiet"), todayEl = $("#mob-today-entry"), todayDotEl = $("#mob-today-dot");
    const liveErrEl = $("#mob-live-err");
    const liveGrp = $("#live-group"), recGrp = $("#recent-group"), shGrp = $("#shell-group");
    if (!narrow()) {
      _mobHomePendingCount = 0;
      if (_mobHomeSig !== "desktop") {
        _mobHomeSig = "desktop";
        if (pendSec && !pendSec.hidden) pendSec.hidden = true;
        if (topSec && !topSec.hidden) topSec.hidden = true;
        if (quietEl && !quietEl.hidden) quietEl.hidden = true;
        if (todayEl && !todayEl.hidden) todayEl.hidden = true;
        if (todayDotEl && !todayDotEl.hidden) todayDotEl.hidden = true;
        if (liveErrEl && !liveErrEl.hidden) liveErrEl.hidden = true;
        liveGrp?.classList?.remove?.("is-mob-empty", "has-mob-err");
        recGrp?.classList?.remove?.("is-mob-empty");
        shGrp?.classList?.remove?.("is-mob-empty");
        $("#nav-collie-sub")?.classList?.remove?.("is-preview");
      }
      return;
    }

    const now = Date.now();
    const allEntries = opts?.allEntries || chatEntries();
    const pendingAll = collectMobilePendingItems(allEntries, now);
    const topicsAll = collectMobileTopicItems(now);
    const pendingTotal = pendingAll.length;
    const topicsTotal = topicsAll.length;
    const pendingCap = 3;
    const pendingOverflow = pendingTotal > pendingCap;
    const topicsCap = (pendingOverflow && topicsTotal > 4) ? 4 : 5;
    const shownPending = pendingAll.slice(0, pendingCap);
    const shownTopics = topicsAll.slice(0, topicsCap);
    _mobHomePendingCount = pendingTotal;

    const liveCount = typeof opts?.liveCount === "number" ? opts.liveCount : (_mobHomeLastStats.totalLive || 0);
    const liveErrCount = typeof opts?.liveErrCount === "number" ? opts.liveErrCount : (_mobHomeLastStats.errLive || 0);
    const recentCount = typeof opts?.recentCount === "number" ? opts.recentCount : (_mobHomeLastStats.recentTotal || 0);
    const shellCount = typeof opts?.shellCount === "number" ? opts.shellCount : (state.shells || []).length;
    const hasToday = mobHomeHasTodayView();
    const todaySum = hasToday ? computeMobileTodaySummary(now) : null;
    const isAllEmpty = pendingTotal === 0 && topicsTotal === 0 && liveCount === 0 && recentCount === 0 && shellCount === 0;
    const recFindOn = !!_mobHomeLastStats.recentFindOpen;

    const sig = JSON.stringify([
      curLang(),
      pendingTotal,
      shownPending.map((p) => [p.id, p.kind, p.blockedKind || "", p.errorKind || "", p.tone || "", p.title, p.cue]),
      topicsTotal,
      shownTopics.map((t) => [t.rootId, t.topicName, t.state, t.blockedKind || "", t.errorKind || "", t.cue]),
      liveCount, liveErrCount, recentCount, recFindOn ? 1 : 0, shellCount,
      hasToday ? 1 : 0, todaySum?.hasActivity ? 1 : 0, todaySum?.text || "",
    ]);
    if (sig === _mobHomeSig) return;
    _mobHomeSig = sig;

    const chev = mobHomeChevronSVG();

    // ① Pending Card
    if (pendSec) {
      pendSec.hidden = pendingTotal === 0;
      if (pendingTotal > 0) {
        setText($("#mob-pending-cnt"), String(pendingTotal));
        const listEl = $("#mob-pending-list");
        if (listEl) {
          listEl.innerHTML = shownPending.map((p) => {
            const lead = p.tone === "quota"
              ? '<span class="mh-dot is-danger" aria-hidden="true"></span>'
              : p.tone === "router"
                ? '<span class="mh-dot is-muted" aria-hidden="true"></span>'
                : p.isDecision
                  ? '<span class="mh-dot is-warn" aria-hidden="true"></span>'
                  : "";
            const rowCls = p.tone === "quota"
              ? "mh-row is-strong is-quota-limit"
              : p.tone === "router"
                ? "mh-row is-calm is-router-handled"
                : p.isDecision
                  ? "mh-row is-strong"
                  : "mh-row";
            const cueCls = p.tone === "quota"
              ? "mh-cue is-danger"
              : p.tone === "router"
                ? "mh-cue is-muted"
                : p.isDecision
                  ? "mh-cue is-warn"
                  : "mh-cue";
            const attrs = p.kind === "ask"
              ? `data-mob-ask-pane="${esc(p.paneId)}"${p.blockedKind ? ` data-blocked-kind="${esc(p.blockedKind)}"` : ""}`
              : `data-mob-pending-id="${esc(p.id)}"`;
            return `<li class="mh-item"><button type="button" class="${rowCls}" ${attrs}><span class="mh-lead" aria-hidden="true">${lead}</span><span class="mh-title">${esc(p.title)}</span>${p.cue ? `<span class="${cueCls}">${esc(p.cue)}</span>` : ""}</button></li>`;
          }).join("");
        }
        const moreEl = $("#mob-pending-more");
        if (moreEl) {
          moreEl.hidden = !pendingOverflow;
          if (pendingOverflow) {
            moreEl.innerHTML = `<span>${esc(tx("side.mobPendingMore", "查看全部 {n} 项", { n: pendingTotal }))}</span>${chev}`;
          }
        }
      }
    }

    // ② Active Topics Card
    if (topSec) {
      topSec.hidden = topicsTotal === 0;
      if (topicsTotal > 0) {
        setText($("#mob-topics-cnt"), String(topicsTotal));
        const listEl = $("#mob-topics-list");
        if (listEl) {
          listEl.innerHTML = shownTopics.map((t) => {
            const hasSpin = t.ind === "spin";
            const lead = (t.ind === "warn" || t.ind === "ok" || t.ind === "info" || t.ind === "danger" || t.ind === "muted")
              ? `<span class="mh-dot is-${t.ind}" aria-hidden="true"></span>`
              : "";
            const rowCls = t.rowCls ? `mh-row ${t.rowCls}` : "mh-row";
            const cueCls = `${t.cueCls ? `mh-cue ${t.cueCls}` : "mh-cue"}${hasSpin ? " has-spin" : ""}`;
            const cueInner = hasSpin
              ? `<span class="mh-cue-spin" aria-hidden="true"></span><span>${esc(t.cue)}</span>`
              : esc(t.cue);
            const rootAttr = t.rootId ? ` data-mob-topic-root="${esc(t.rootId)}"` : "";
            const focusAttr = t.focusId ? ` data-mob-topic-focus="${esc(t.focusId)}"` : "";
            return `<li class="mh-item"><button type="button" class="${rowCls}"${rootAttr}${focusAttr} data-mob-topic-name="${esc(t.topicName)}"><span class="mh-lead" aria-hidden="true">${lead}</span><span class="mh-title">${esc(t.topicName)}</span>${t.cue ? `<span class="${cueCls}">${cueInner}</span>` : ""}</button></li>`;
          }).join("");
        }
        const moreEl = $("#mob-topics-more");
        const hasTopicMore = topicsTotal > shownTopics.length;
        if (moreEl) {
          moreEl.hidden = !hasTopicMore;
          if (hasTopicMore) {
            moreEl.innerHTML = `<span>${esc(tx("side.mobTopicsMore", "查看全部 {n} 个话题", { n: topicsTotal }))}</span>${chev}`;
          }
        }
      }
    }

    // ③ Working & secondary group empty visibility + silent error badge
    liveGrp?.classList?.toggle?.("is-mob-empty", liveCount === 0);
    liveGrp?.classList?.toggle?.("has-mob-err", liveErrCount > 0);
    if (liveErrEl) {
      liveErrEl.hidden = !(liveErrCount > 0);
      setText(liveErrEl, liveErrCount > 0 ? tx("side.mobLiveErr", "{n} 异常", { n: liveErrCount }) : "");
    }
    recGrp?.classList?.toggle?.("is-mob-empty", recentCount === 0 && !recFindOn);
    // Keep Terminals (#shell-group) always visible on mobile so the "+" create entry stays reachable at 0 shells.
    shGrp?.classList?.remove?.("is-mob-empty");

    // Calm empty whisper when nothing pending, active, running, or stray
    if (quietEl) quietEl.hidden = !isAllEmpty;

    // Top-right header Today entry (visible iff Today View feature is present)
    if (todayEl) {
      todayEl.hidden = !hasToday;
      if (hasToday) {
        if (todayDotEl) todayDotEl.hidden = !todaySum?.hasActivity;
        const todayLbl = tx("side.mobToday", "今日");
        const tip = todaySum?.text ? `${todayLbl} · ${todaySum.text}` : todayLbl;
        if (todayEl.title !== tip) todayEl.title = tip;
        if (todayEl.getAttribute?.("aria-label") !== tip) todayEl.setAttribute?.("aria-label", tip);
      }
    }
  }

  function openMobileHomeNotebook(tab = "threads") {
    const fromMobHome = narrow() && view !== "collie";
    if (fromMobHome) {
      _mobHomeNotesOrigin = true;
      _pendingMobHomeNotesTab = tab || "threads";
      document.body?.classList?.add?.("is-mob-home-notes");
    }
    if (location.hash !== "#/collie") {
      location.hash = "#/collie";
      if (view !== "collie") route();
    } else if (view !== "collie") {
      route();
    } else if (typeof openNotesSheetFromMobile === "function") {
      openNotesSheetFromMobile(tab);
    }
  }

  function openMobileTodayEntry(ev) {
    ev?.preventDefault?.();
    if (mobHomeHasTodayView()) {
      if (view === "collie" && typeof enterTodayView === "function") {
        enterTodayView("");
        return;
      }
      if (location.hash === "#/collie?view=today") {
        route();
      } else {
        location.hash = "#/collie?view=today";
        if (view !== "collie") route();
      }
      return;
    }
    if (location.hash === "#/collie") route();
    else {
      location.hash = "#/collie";
      if (view !== "collie") route();
    }
  }

  function wireMobileHomeEvents() {
    if (_mobHomeWired) return;
    _mobHomeWired = true;
    const pendSec = $("#mob-pending");
    pendSec?.addEventListener("click", (ev) => {
      const askBtn = ev.target.closest?.("[data-mob-ask-pane]");
      if (askBtn) {
        ev.preventDefault();
        const paneId = String(askBtn.dataset.mobAskPane || "").trim();
        if (!paneId) return;
        const ag = (state.agents || []).find((a) => a && (a.pane_id === paneId || a.id === paneId));
        if (ag && ag.name && ag.name !== ROUTER && typeof openWorkerFromAnywhere === "function") {
          openWorkerFromAnywhere({ worker: ag.name, paneId: ag.pane_id || paneId });
          return;
        }
        if (typeof openPendingAskContext === "function") {
          openPendingAskContext(paneId);
          return;
        }
        location.hash = "#/p/" + encodeURIComponent(paneId);
        return;
      }
      const itemBtn = ev.target.closest?.("[data-mob-pending-id]");
      if (itemBtn) {
        ev.preventDefault();
        const id = String(itemBtn.dataset.mobPendingId || "").trim();
        if (id && typeof jumpToEntry === "function") jumpToEntry(id);
        return;
      }
      if (ev.target.closest?.("[data-mob-pending-more]")) {
        ev.preventDefault();
        const qLen = typeof unifiedPendingQueue === "function" ? unifiedPendingQueue().length : 0;
        if (qLen >= 2) {
          pendingOpen = true;
          if (location.hash === "#/collie") {
            if (view !== "collie") route();
          } else {
            location.hash = "#/collie";
            if (view !== "collie") route();
          }
          if (view === "collie" && typeof renderPendingBar === "function") renderPendingBar();
        } else {
          openMobileHomeNotebook("threads");
        }
      }
    });

    const topSec = $("#mob-topics");
    topSec?.addEventListener("click", (ev) => {
      const btn = ev.target.closest?.("[data-mob-topic-name], [data-mob-topic-root]");
      if (btn) {
        ev.preventDefault();
        const rootId = String(btn.dataset.mobTopicRoot || "").trim();
        const focusId = String(btn.dataset.mobTopicFocus || "").trim();
        const topic = String(btn.dataset.mobTopicName || "").trim();
        if (rootId && /^e\d+$/.test(rootId) && typeof openThreadFromAnywhere === "function") {
          openThreadFromAnywhere(rootId, focusId, topic ? { fallbackTopic: topic } : null);
          return;
        }
        if (topic) {
          if (view === "collie" && typeof openTopicByTitle === "function") {
            openTopicByTitle(topic);
            return;
          }
          const wantHash = "#/collie?topic=" + encodeURIComponent(topic);
          if (location.hash === wantHash) route();
          else {
            location.hash = wantHash;
            if (view !== "collie") route();
          }
        }
        return;
      }
      if (ev.target.closest?.("[data-mob-topics-more]")) {
        ev.preventDefault();
        openMobileHomeNotebook("threads");
      }
    });

    $("#mob-today-entry")?.addEventListener("click", openMobileTodayEntry);

    if (typeof matchMedia === "function") {
      try {
        const mq = matchMedia("(max-width: 760px)");
        const onChange = () => {
          cancelAllMobNavAnims();
          stopMobSegThumbGlide();
          if (!narrow()) {
            setMobileDrawerOpen(false, { immediate: true });
            if (_mobHomeNotesOrigin || document.body?.classList?.contains?.("is-mob-home-notes")) {
              if (typeof consumeMobileHomeNotesOrigin === "function") consumeMobileHomeNotesOrigin({ ensureMain: true });
            }
          }
          if (typeof syncResponsiveSidebarGroupOpen === "function") syncResponsiveSidebarGroupOpen();
          _mobHomeSig = "";
          if (sideRenderedOnce) renderSide();
          syncMobileHomeTopbar({ immediate: true });
        };
        if (typeof mq.addEventListener === "function") mq.addEventListener("change", onChange);
        else if (typeof mq.addListener === "function") mq.addListener(onChange);
      } catch {}
    }
  }

  // ───────────────────────────── Mobile Today Home & Adaptive Landing (#t100923)
  var mobDrawerOpen = false;
  var _mobDrawerCloseTimer = 0;
  var _mobHomeBarWired = false;
  var _mobHomeBarSig = "";
  var MOB_NAV_CLASSES = ["is-mn-tab-fwd", "is-mn-tab-back", "is-mn-push", "is-mn-pop", "is-mn-day-prev", "is-mn-day-next"];
  var MOB_NAV_CFG = {
    "tab-fwd": { cls: "is-mn-tab-fwd", anim: "mn-tab-fwd", dur: 190 },
    "tab-back": { cls: "is-mn-tab-back", anim: "mn-tab-back", dur: 190 },
    "push": { cls: "is-mn-push", anim: "mn-push", dur: 210 },
    "pop": { cls: "is-mn-pop", anim: "mn-pop", dur: 200 },
    "day-prev": { cls: "is-mn-day-prev", anim: "mn-day-prev", dur: 160 },
    "day-next": { cls: "is-mn-day-next", anim: "mn-day-next", dur: 160 },
  };
  var _mobNavAnims = new Map();
  var _mobSegThumbAnim = null;
  var _mobSegThumbTimer = 0;
  var _mobSegLast = null;

  function cancelMobNavAnim(el) {
    if (!el) return;
    const st = _mobNavAnims.get(el);
    if (st) {
      _mobNavAnims.delete(el);
      if (st.raf1) cancelAnimationFrame?.(st.raf1);
      if (st.raf2) cancelAnimationFrame?.(st.raf2);
      if (st.timer) clearTimeout(st.timer);
      if (st.onEnd) {
        el.removeEventListener?.("animationend", st.onEnd);
        el.removeEventListener?.("animationcancel", st.onEnd);
      }
    }
    el.classList?.remove?.(...MOB_NAV_CLASSES);
  }

  function cancelAllMobNavAnims() {
    for (const el of Array.from(_mobNavAnims.keys())) cancelMobNavAnim(el);
    for (const sel of ["#super-thread", "#today-pane", "#td-body"]) {
      const el = $(sel);
      if (el) el.classList?.remove?.(...MOB_NAV_CLASSES);
    }
  }

  function isMobNavAnimating(el) {
    return !!(el && _mobNavAnims.has(el));
  }

  function playMobNavAnim(el, kind) {
    const cfg = MOB_NAV_CFG[kind];
    const hadSame = !!(el?.classList && cfg && (el.classList.contains(cfg.cls) || _mobNavAnims.get(el)?.cls === cfg.cls));
    cancelAllMobNavAnims();
    if (!el?.classList || !cfg || !narrow() || (typeof gmLive === "function" && !gmLive())) return false;
    const st = { cls: cfg.cls, anim: cfg.anim, timer: 0, raf1: 0, raf2: 0, onEnd: null };
    _mobNavAnims.set(el, st);
    const go = () => {
      if (_mobNavAnims.get(el) !== st) return;
      st.raf1 = st.raf2 = 0;
      if (el.isConnected === false || !narrow() || (typeof gmLive === "function" && !gmLive())) {
        cancelMobNavAnim(el);
        return;
      }
      el.classList.add(cfg.cls);
      st.onEnd = (ev) => {
        if (_mobNavAnims.get(el) !== st) return;
        if (ev && ev.target && ev.target !== el) return;
        if (ev?.animationName && ev.animationName !== cfg.anim) return;
        cancelMobNavAnim(el);
      };
      el.addEventListener?.("animationend", st.onEnd);
      el.addEventListener?.("animationcancel", st.onEnd);
      st.timer = setTimeout(() => { if (_mobNavAnims.get(el) === st) cancelMobNavAnim(el); }, cfg.dur + 80);
    };
    if (hadSame && typeof requestAnimationFrame === "function") {
      let r1 = 0;
      const id1 = requestAnimationFrame(() => {
        r1 = 1;
        if (_mobNavAnims.get(el) !== st) return;
        st.raf1 = 0;
        if (el.isConnected === false || !narrow() || (typeof gmLive === "function" && !gmLive())) {
          cancelMobNavAnim(el);
          return;
        }
        let r2 = 0;
        const id2 = requestAnimationFrame(() => { r2 = 1; go(); });
        if (!r2 && _mobNavAnims.get(el) === st) st.raf2 = id2;
      });
      if (!r1 && _mobNavAnims.get(el) === st) st.raf1 = id1;
    } else {
      go();
    }
    return true;
  }

  function stopMobSegThumbGlide() {
    if (_mobSegThumbTimer) { clearTimeout(_mobSegThumbTimer); _mobSegThumbTimer = 0; }
    if (_mobSegThumbAnim) {
      const a = _mobSegThumbAnim;
      _mobSegThumbAnim = null;
      try { a.cancel?.(); } catch {}
    }
    $("#mob-home-seg")?.classList?.remove?.("is-gliding");
    const thumb = $("#mob-seg-thumb");
    if (thumb) {
      thumb.hidden = true;
      if (thumb.style) {
        thumb.style.left = "";
        thumb.style.width = "";
        thumb.style.transform = "";
        thumb.style.transformOrigin = "";
      }
    }
  }

  function glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, nextEl) {
    stopMobSegThumbGlide();
    if (!segEl || !thumbEl || !nextEl || !(prevWidth > 0) || !narrow() || (typeof gmLive === "function" && !gmLive())) return false;
    const nextWidth = nextEl.offsetWidth || 0;
    const nextLeft = nextEl.offsetLeft || 0;
    if (!(nextWidth > 0) || (Math.abs(nextLeft - prevLeft) < 1 && Math.abs(nextWidth - prevWidth) < 1)) return false;
    if (typeof thumbEl.animate !== "function") return false;
    const dx = prevLeft - nextLeft;
    const sx = prevWidth / nextWidth;
    thumbEl.hidden = false;
    if (thumbEl.style) {
      thumbEl.style.left = `${nextLeft}px`;
      thumbEl.style.width = `${nextWidth}px`;
      thumbEl.style.transformOrigin = "left center";
    }
    segEl.classList?.add?.("is-gliding");
    try {
      const anim = thumbEl.animate([
        { transform: `translate3d(${dx.toFixed(1)}px, 0, 0) scaleX(${sx.toFixed(4)})` },
        { transform: "translate3d(0, 0, 0) scaleX(1)" },
      ], { duration: 190, easing: "cubic-bezier(0.22, 1, 0.36, 1)" });
      _mobSegThumbAnim = anim;
      const done = () => {
        if (_mobSegThumbAnim !== anim) return;
        stopMobSegThumbGlide();
      };
      anim.onfinish = done;
      anim.oncancel = done;
      _mobSegThumbTimer = setTimeout(done, 270);
      return true;
    } catch {
      stopMobSegThumbGlide();
      return false;
    }
  }

  document?.addEventListener?.("visibilitychange", () => {
    if (!document.hidden) return;
    cancelAllMobNavAnims();
    stopMobSegThumbGlide();
  });

  function safeDecodeURIComponent(raw) {
    try { return decodeURIComponent(String(raw || "")); } catch { return ""; }
  }

  function isValidMobileLastRoute(raw) {
    const h = String(raw || "").trim();
    if (!h || h === "#" || h === "#/" || h === "#/file" || h.startsWith("#/file?")) return false;
    if (h === "#/collie" || h.startsWith("#/collie?")) return true;
    if (h === "#/auto" || h.startsWith("#/auto?")) return true;
    if (h === "#/devices") return true;
    if (h === "#/prefs" || h.startsWith("#/prefs?")) return true;
    if (h.startsWith("#/p/")) {
      const pid = safeDecodeURIComponent(h.slice(4)).trim();
      if (!pid) return false;
      if (typeof find === "function" && find(pid)) return true;
      // Preserve #/p/ hot resume when /api/state has not settled yet (or during SWR pre-auth)
      // so slow /api/state (>40ms) never drops the pane or overwrites mobLast.
      if (cachePreAuth || (!state?.ok && !(state?.agents?.length) && !(state?.shells?.length))) return true;
      return false;
    }
    if (h.startsWith("#/x/")) {
      const xid = safeDecodeURIComponent(h.slice(4)).trim();
      if (!xid) return false;
      const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
      if (extList.length > 0) return extList.some((e) => e && e.id === xid);
      return !(typeof hasExtLoadedOnce === "function" && hasExtLoadedOnce());
    }
    if (h.startsWith("#/h/")) {
      return safeDecodeURIComponent(h.slice(4)).trim().length > 0;
    }
    return false;
  }

  function saveMobileLastRoute(hash) {
    if (!narrow() || cachePreAuth) return;
    const h = String(hash || "").trim();
    if (!h || h === "#" || h === "#/" || h === "#/file" || h.startsWith("#/file?")) return;
    store.set("mobLast", h);
  }

  function clearMobileLastRoute() {
    store.set("mobLast", "");
  }

  function hasMobileTodayContent(now = Date.now()) {
    const cachedToday = (typeof _todayCache !== "undefined" && typeof TODAY_LIVE_KEY !== "undefined" && _todayCache?.get?.(TODAY_LIVE_KEY))
      || (typeof _todayData !== "undefined" && _todayData?.is_today ? _todayData : null);
    if (cachedToday) {
      const rLen = Array.isArray(cachedToday.recent) ? cachedToday.recent.length : 0;
      const dLen = Array.isArray(cachedToday.done) ? cachedToday.done.length : 0;
      const tLen = Array.isArray(cachedToday.remaining_timers) ? cachedToday.remaining_timers.length : 0;
      if (rLen + dLen + tLen > 0) return true;
    }
    if (typeof activePending === "function" && activePending().length > 0) return true;
    const entries = typeof chatEntries === "function" ? chatEntries() : (Array.isArray(sup?.entries) ? sup.entries : []);
    const todos = Array.isArray(sup?.todos) ? sup.todos : [];
    for (let i = 0; i < todos.length; i++) {
      const td = todos[i];
      if (!td?.id) continue;
      if (typeof isPendingChatDelete === "function" && isPendingChatDelete(td.id)) continue;
      if (typeof optimisticallyResolved === "function" && optimisticallyResolved(td, entries)) continue;
      return true;
    }
    if ((sup?.workers || []).some((w) => w && !w.ended)) return true;
    if ((Number(sup?.timers_count) || 0) > 0 || !!sup?.follow?.next || (Array.isArray(sup?.waiting_timers) && sup.waiting_timers.length > 0)) {
      return true;
    }
    const todayKey = typeof localCalendarDayKey === "function" ? localCalendarDayKey(now) : "";
    const topics = Array.isArray(sup?.topics) ? sup.topics : [];
    for (let i = 0; i < topics.length; i++) {
      const tp = topics[i];
      if (!tp?.latest_at) continue;
      const ts = typeof toValidTs === "function" ? toValidTs(tp.latest_at) : (+new Date(tp.latest_at) || 0);
      if (ts && todayKey && localCalendarDayKey(ts) === todayKey) return true;
    }
    const rSt = String(sup?.router?.status || "");
    if (rSt === "working" || rSt === "waiting" || rSt === "starting" || rSt === "blocked" || rSt === "dreaming") return true;
    for (let i = entries.length - 1; i >= 0; i--) {
      const e = entries[i];
      if (!e || (typeof isPendingChatDelete === "function" && isPendingChatDelete(e.id))) continue;
      const ts = typeof toValidTs === "function" ? toValidTs(e.at) : (+new Date(e.at || 0) || 0);
      if (!ts) continue;
      if ((todayKey && localCalendarDayKey(ts) === todayKey) || (now - ts >= 0 && now - ts <= 24 * 3600 * 1000)) {
        return true;
      }
      break;
    }
    return false;
  }

  function hasMobileRelaySessions() {
    const agents = Array.isArray(state?.agents) ? state.agents : [];
    for (let i = 0; i < agents.length; i++) {
      const a = agents[i];
      if (!a || a.ended) continue;
      if (typeof isCollieOwned === "function" ? !isCollieOwned(a) : (a.name !== ROUTER && !(typeof isWorker === "function" && isWorker(a.name)))) {
        return true;
      }
    }
    const filter = typeof buildCollieSessionFilter === "function" ? buildCollieSessionFilter() : null;
    const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
    for (let i = 0; i < extList.length; i++) {
      const e = extList[i];
      if (!e || !e.live) continue;
      if (filter && filter.isCollieExternal(e)) continue;
      return true;
    }
    return Array.isArray(state?.shells) && state.shells.length > 0;
  }

  function resolveMobileColdLandingHash(now = Date.now()) {
    const last = String(store.get("mobLast", "") || "").trim();
    if (last && isValidMobileLastRoute(last)) return last;
    if (mobHomeHasTodayView() && hasMobileTodayContent(now)) return "#/collie?view=today";
    if (hasMobileRelaySessions()) return "";
    // During SWR pre-auth paint, snapCache omits external sessions (ext), so do not
    // speculatively redirect empty-Today workspaces until live /api/super & /api/external settle.
    if (cachePreAuth) return "";
    if (!(sup?.entries?.length) && !sup?.router?.alive) return "#/collie";
    return mobHomeHasTodayView() ? "#/collie?view=today" : "#/collie";
  }

  function expandMobileEngineeringGroups() {
    const lg = $("#live-group");
    if (lg && !lg.open) {
      lg._progOpen = true;
      lg.open = true;
    }
    const sh = $("#shell-group");
    if (sh && !sh.open) sh.open = true;
    if (typeof setRecentGroupOpen === "function" && (_mobHomeLastStats.recentTotal || 0) > 0) {
      setRecentGroupOpen(true, { persist: false });
    }
  }

  function setMobileDrawerOpen(next, opts = {}) {
    const appEl = $("#app");
    const sf = $("#side-full") || $(".side .side-full");
    const mainEl = $(".main");
    const btn = $("#mob-drawer-btn");
    const closeBtn = $("#mob-drawer-close");
    if (!appEl) return;
    const canOpen = narrow() && !!document.body?.classList?.contains?.("show-main");
    const want = canOpen && !!next;
    const wasOpen = mobDrawerOpen || appEl.classList.contains("mob-drawer-open");
    if (_mobDrawerCloseTimer) { clearTimeout(_mobDrawerCloseTimer); _mobDrawerCloseTimer = 0; }
    mobDrawerOpen = want;
    if (want) {
      const ae = document.activeElement;
      if (ae && typeof ae.blur === "function" && (ae.tagName === "INPUT" || ae.tagName === "TEXTAREA" || ae.isContentEditable)) {
        ae.blur();
      }
      if (typeof closeAllColliePopovers === "function") closeAllColliePopovers();
      if (sf) {
        if ("inert" in sf) sf.inert = false;
        sf.removeAttribute?.("inert");
        sf.removeAttribute?.("aria-hidden");
        sf.setAttribute?.("role", "dialog");
        sf.setAttribute?.("aria-modal", "true");
        sf.setAttribute?.("aria-label", tx("side.mobDrawerNavAria", "工作区导航"));
      }
      if (mainEl) {
        if ("inert" in mainEl) mainEl.inert = true;
        mainEl.setAttribute?.("aria-hidden", "true");
      }
      appEl.classList.remove("mob-drawer-closing");
      appEl.classList.add("mob-drawer-open");
      if (typeof syncElVH === "function") syncElVH($(".side"));
      expandMobileEngineeringGroups();
      if (closeBtn) closeBtn.hidden = false;
      btn?.setAttribute?.("aria-expanded", "true");
      if (typeof renderSide === "function" && !sideRenderedOnce) renderSide();
      if (booted && !document.hidden && typeof loadExternal === "function") {
        setTimeout(() => { if (booted && !document.hidden && mobDrawerOpen) loadExternal({ minIntervalMs: 12000 }); }, 0);
      }
      if (opts.focusClose && closeBtn) closeBtn.focus?.({ preventScroll: true });
      return;
    }
    appEl.classList.remove("mob-drawer-open");
    if (mainEl) {
      if ("inert" in mainEl) mainEl.inert = false;
      mainEl.removeAttribute?.("aria-hidden");
    }
    if (sf && !(typeof getViewportSnap === "function" && getViewportSnap().overlaySide)) {
      sf.removeAttribute?.("role");
      sf.removeAttribute?.("aria-modal");
      sf.removeAttribute?.("aria-label");
    }
    if (closeBtn) closeBtn.hidden = true;
    btn?.setAttribute?.("aria-expanded", "false");
    if (typeof closeSidePluginsPop === "function") closeSidePluginsPop();
    if (typeof closeHubSwitchPop === "function") closeHubSwitchPop();
    const reduced = typeof vpReducedMotion === "function" ? vpReducedMotion() : false;
    if (wasOpen && !opts.immediate && narrow() && !reduced) {
      appEl.classList.add("mob-drawer-closing");
      _mobDrawerCloseTimer = setTimeout(() => {
        _mobDrawerCloseTimer = 0;
        appEl.classList?.remove?.("mob-drawer-closing");
      }, 240);
    } else {
      appEl.classList.remove("mob-drawer-closing");
    }
    if (wasOpen && opts.restoreFocus && btn && !btn.hidden) {
      btn.focus?.({ preventScroll: true });
    }
  }

  function computeMobileDrawerDotState() {
    const intErr = Math.max(0, Number(sup?.integrations_summary?.error) || 0) + Math.max(0, Number(sup?.plugins_summary?.error) || 0);
    const peerPending = Math.max(0, Number(sup?.peers_summary?.pending_incoming) || 0);
    if (intErr > 0 || peerPending > 0 || (Number(sup?.queued) || 0) > 0) return "warn";
    let hasRunning = false;
    const agents = Array.isArray(state?.agents) ? state.agents : [];
    for (let i = 0; i < agents.length; i++) {
      const a = agents[i];
      if (!a || a.ended || a.name === ROUTER) continue;
      const st = typeof effectiveAgentStatus === "function" ? effectiveAgentStatus(a) : String(a.status || "");
      if (st === "blocked" || st === "error") return "warn";
      if (st === "working" || st === "waiting" || st === "starting" || st === "retrying" || st === "queued") hasRunning = true;
    }
    const filter = typeof buildCollieSessionFilter === "function" ? buildCollieSessionFilter() : null;
    const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
    for (let i = 0; i < extList.length; i++) {
      const e = extList[i];
      if (!e || !e.live) continue;
      if (filter && filter.isCollieExternal(e)) continue;
      if (e.status === "blocked") return "warn";
      if (e.status !== "idle" && e.status !== "unknown") hasRunning = true;
    }
    return hasRunning ? "ok" : "";
  }

  function wireMobileHomeTopbarEvents() {
    if (_mobHomeBarWired) return;
    _mobHomeBarWired = true;
    const drawerBtn = $("#mob-drawer-btn");
    const closeBtn = $("#mob-drawer-close");
    const segEl = $("#mob-home-seg");
    const tabToday = $("#mob-seg-today");
    const tabChat = $("#mob-seg-chat");
    drawerBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      setMobileDrawerOpen(!mobDrawerOpen, { focusClose: ev.detail === 0 });
    });
    closeBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      setMobileDrawerOpen(false, { restoreFocus: true });
    });
    $("#mob-drawer-scrim")?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      setMobileDrawerOpen(false, { restoreFocus: true });
    });
    const activateSeg = (which) => {
      if (which === "today") {
        if (typeof todayViewActive === "undefined" || !todayViewActive) {
          if (typeof enterTodayView === "function") enterTodayView("", { navKind: "tab-back" });
        }
      } else if (which === "chat") {
        if (typeof todayViewActive !== "undefined" && todayViewActive) {
          if (typeof exitTodayView === "function") exitTodayView({ navKind: "tab-fwd" });
        }
      }
      syncMobileHomeTopbar();
    };
    segEl?.addEventListener("click", (ev) => {
      const btn = ev.target?.closest?.("[data-mob-seg]");
      if (!btn) return;
      ev.preventDefault();
      activateSeg(btn.dataset.mobSeg);
    });
    segEl?.addEventListener("keydown", (ev) => {
      if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(ev.key)) return;
      const curIsToday = typeof todayViewActive !== "undefined" && !!todayViewActive;
      let next = curIsToday ? "today" : "chat";
      if (ev.key === "Home") next = "today";
      else if (ev.key === "End") next = "chat";
      else next = curIsToday ? "chat" : "today";
      ev.preventDefault();
      activateSeg(next);
      (next === "today" ? tabToday : tabChat)?.focus?.({ preventScroll: true });
    });
    // Swipe-left gesture on .side to close mobile light drawer smoothly.
    const sideEl = $(".side");
    if (sideEl) {
      let sx = 0, sy = 0, tracking = false;
      sideEl.addEventListener("touchstart", (ev) => {
        if (!mobDrawerOpen || !narrow() || ev.touches?.length !== 1) return;
        sx = ev.touches[0].clientX;
        sy = ev.touches[0].clientY;
        tracking = true;
      }, { passive: true });
      sideEl.addEventListener("touchend", (ev) => {
        if (!tracking || !mobDrawerOpen) { tracking = false; return; }
        tracking = false;
        const t = ev.changedTouches?.[0];
        if (!t) return;
        const dx = t.clientX - sx, dy = t.clientY - sy;
        if (dx < -48 && Math.abs(dx) > Math.abs(dy) * 1.3) {
          setMobileDrawerOpen(false);
        }
      }, { passive: true });
      sideEl.addEventListener("touchcancel", () => { tracking = false; }, { passive: true });
    }
    window.addEventListener?.("collie:lang", () => {
      _mobHomeBarSig = "";
      stopMobSegThumbGlide();
      syncMobileHomeTopbar({ immediate: true });
    });
    window.addEventListener?.("resize", () => {
      if (_mobSegThumbAnim) stopMobSegThumbGlide();
    }, { passive: true });
  }

  function syncMobileHomeTopbar(opts = null) {
    wireMobileHomeTopbarEvents();
    const colEl = $("#v-collie");
    const drawerBtn = $("#mob-drawer-btn");
    const drawerDot = $("#mob-drawer-dot");
    const segEl = $("#mob-home-seg");
    const thumbEl = $("#mob-seg-thumb");
    const tabToday = $("#mob-seg-today");
    const tabChat = $("#mob-seg-chat");
    const todayDot = $("#mob-seg-today-dot");
    const chatDot = $("#mob-seg-chat-dot");
    const superInp = $("#super-input");
    const topbarGated = !!cachePreAuth || superInp?.dataset?.onbGated === "1";
    const isToday = typeof todayViewActive !== "undefined" && !!todayViewActive;
    const isTopic = typeof hasActiveTopicFilter === "function" ? hasActiveTopicFilter() : false;
    const showHomeBar = narrow() && view === "collie" && !isTopic && !topbarGated && mobHomeHasTodayView();
    const drawerDotKind = showHomeBar ? computeMobileDrawerDotState() : "";
    let todayDotKind = "";
    let chatDotOn = false;
    if (showHomeBar) {
      const needsN = typeof collectTodayNeedsItems === "function" ? collectTodayNeedsItems().length : (typeof unifiedPendingCount === "function" ? unifiedPendingCount() : 0);
      if (needsN > 0) todayDotKind = "warn";
      else if (computeMobileTodaySummary(Date.now()).hasActivity) todayDotKind = "ok";
      if (isToday) {
        const unreadN = typeof computeUnreadInfo === "function" ? computeUnreadInfo(chatEntries(), readCursorId).count : 0;
        const rSt = String(sup?.router?.status || "");
        chatDotOn = unreadN > 0 || rSt === "working" || rSt === "waiting" || rSt === "starting" || rSt === "dreaming";
      }
    }
    const lang = curLang();
    const sig = `${showHomeBar ? 1 : 0}|${isToday ? 1 : 0}|${mobDrawerOpen ? 1 : 0}|${drawerDotKind}|${todayDotKind}|${chatDotOn ? 1 : 0}|${lang}`;
    if (sig === _mobHomeBarSig) {
      if (opts?.immediate) stopMobSegThumbGlide();
      return;
    }
    _mobHomeBarSig = sig;
    const prevSeg = _mobSegLast;
    const wantGlide = !opts?.immediate && showHomeBar && !!prevSeg?.show && prevSeg.isToday !== isToday && narrow() && (typeof gmLive !== "function" || gmLive());
    let prevLeft = 0, prevWidth = 0;
    if (wantGlide) {
      const prevTab = prevSeg.isToday ? tabToday : tabChat;
      prevLeft = prevTab?.offsetLeft || 0;
      prevWidth = prevTab?.offsetWidth || 0;
    } else if (!showHomeBar || opts?.immediate) {
      stopMobSegThumbGlide();
    }
    colEl?.classList?.toggle?.("is-mob-home-bar", showHomeBar);
    if (drawerBtn) {
      drawerBtn.hidden = !showHomeBar;
      drawerBtn.setAttribute("aria-expanded", mobDrawerOpen ? "true" : "false");
    }
    if (drawerDot) {
      drawerDot.hidden = !showHomeBar || !drawerDotKind;
      drawerDot.className = `mob-drawer-dot${drawerDotKind ? " is-" + drawerDotKind : ""}`;
    }
    if (segEl) segEl.hidden = !showHomeBar;
    if (showHomeBar && tabToday && tabChat) {
      const todayLbl = tx("today.tab", "今日");
      const chatLbl = tx("topic.mainAnchor", "主对话");
      const todayLblEl = tabToday.querySelector?.(".mob-seg-lbl");
      const chatLblEl = tabChat.querySelector?.(".mob-seg-lbl");
      if (todayLblEl && todayLblEl.dataset) todayLblEl.dataset.lbl = todayLbl;
      if (chatLblEl && chatLblEl.dataset) chatLblEl.dataset.lbl = chatLbl;
      tabToday.classList.toggle("is-selected", isToday);
      tabToday.setAttribute("aria-selected", isToday ? "true" : "false");
      tabToday.tabIndex = isToday ? 0 : -1;
      if (isToday) tabToday.setAttribute("focusgroupstart", "");
      else tabToday.removeAttribute("focusgroupstart");
      tabChat.classList.toggle("is-selected", !isToday);
      tabChat.setAttribute("aria-selected", !isToday ? "true" : "false");
      tabChat.tabIndex = !isToday ? 0 : -1;
      if (!isToday) tabChat.setAttribute("focusgroupstart", "");
      else tabChat.removeAttribute("focusgroupstart");
      if (todayDot) {
        todayDot.hidden = !todayDotKind;
        todayDot.className = `mob-seg-dot${todayDotKind ? " is-" + todayDotKind : ""}`;
      }
      if (chatDot) {
        chatDot.hidden = !chatDotOn;
        chatDot.className = "mob-seg-dot is-info";
      }
    }
    _mobSegLast = narrow() ? { show: showHomeBar, isToday } : null;
    if (wantGlide && thumbEl && tabToday && tabChat) {
      glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, isToday ? tabToday : tabChat);
    }
  }
