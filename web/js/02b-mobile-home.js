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
  var _mobDrawerCloseOnEnd = null;
  var _mobDrawerCloseGen = 0;
  var _mobDrawerFocusRAF = 0;
  var _mobHomeBarWired = false;
  var _mobHomeBarSig = "";
  var _mobSheetStack = ["root"];
  var _mobSheetPaneTimers = { collie: 0, sub: 0 };
  var _mobSheetPaneOnEnds = { collie: null, sub: null };
  var _mobSheetEdgeWired = false;
  var _cancelMobSheetEdgeSwipe = null;
  var _mobSheetFocusGen = 0;
  var _mobSheetFocusRAF = 0;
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

  let _mobSegGlideRAF = 0;
  let _mobSegPreRead = null;

  function captureMobSegGeomForNextSync() {
    if (!narrow()) return null;
    const segEl = $("#mob-home-seg");
    const tabToday = $("#mob-seg-today");
    const tabChat = $("#mob-seg-chat");
    if (!segEl || segEl.hidden || !tabToday || !tabChat) return null;
    const snap = {
      todayL: tabToday.offsetLeft || 0,
      todayW: tabToday.offsetWidth || 0,
      chatL: tabChat.offsetLeft || 0,
      chatW: tabChat.offsetWidth || 0,
    };
    _mobSegPreRead = snap;
    return snap;
  }

  function stopMobSegThumbGlide() {
    if (_mobSegGlideRAF) { cancelAnimationFrame?.(_mobSegGlideRAF); _mobSegGlideRAF = 0; }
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

  function glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, nextEl, preNextLeft = -1, preNextWidth = -1, deferMeasure = false) {
    const startGlide = (nextLeft, nextWidth) => {
      stopMobSegThumbGlide();
      if (!segEl || !thumbEl || !nextEl || !(prevWidth > 0) || !narrow() || (typeof gmLive === "function" && !gmLive())) return false;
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
    };
    if (preNextWidth > 0) return startGlide(preNextLeft, preNextWidth);
    if (deferMeasure && typeof requestAnimationFrame === "function") {
      stopMobSegThumbGlide();
      let ran = false;
      const id = requestAnimationFrame(() => {
        ran = true;
        _mobSegGlideRAF = 0;
        if (!segEl || segEl.hidden || !nextEl || nextEl.isConnected === false) return;
        startGlide(nextEl.offsetLeft || 0, nextEl.offsetWidth || 0);
      });
      if (!ran) _mobSegGlideRAF = id;
      return true;
    }
    // Read target geometry BEFORE stopMobSegThumbGlide() mutates classes/styles (zero click-frame forced reflow).
    const nextWidth = nextEl?.offsetWidth || 0;
    const nextLeft = nextEl?.offsetLeft || 0;
    return startGlide(nextLeft, nextWidth);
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

  function cancelMobileDrawerFocusRestore() {
    _mobDrawerCloseGen++;
    if (_mobDrawerFocusRAF) {
      if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(_mobDrawerFocusRAF);
      _mobDrawerFocusRAF = 0;
    }
  }

  function cancelMobSheetPageFocus() {
    _mobSheetFocusGen++;
    if (_mobSheetFocusRAF) {
      if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(_mobSheetFocusRAF);
      _mobSheetFocusRAF = 0;
    }
  }

  function cancelMobSheetEdgeSwipe() {
    if (typeof _cancelMobSheetEdgeSwipe === "function") _cancelMobSheetEdgeSwipe();
  }

  function isMobSheetFocusTargetAlive(el) {
    if (!el || typeof el.focus !== "function" || el.disabled || el.hidden || el.isConnected === false) return false;
    if (el.closest?.("[hidden], [inert], [aria-hidden='true']")) return false;
    return true;
  }

  function scheduleMobSheetFocus(expectedPage, pickTarget) {
    cancelMobSheetPageFocus();
    const gen = _mobSheetFocusGen;
    const apply = () => {
      _mobSheetFocusRAF = 0;
      if (gen !== _mobSheetFocusGen || !isMobileBottomSheetActive() || mobSheetTopPage() !== expectedPage) return;
      const target = typeof pickTarget === "function" ? pickTarget() : null;
      if (!isMobSheetFocusTargetAlive(target)) return;
      try { target.focus({ preventScroll: true }); } catch { try { target.focus(); } catch {} }
    };
    if (typeof requestAnimationFrame === "function") {
      _mobSheetFocusRAF = requestAnimationFrame(apply);
    } else {
      apply();
    }
  }

  function isMobileBottomSheetActive() {
    return !!(mobDrawerOpen && narrow() && document.body?.classList?.contains?.("show-main"));
  }

  function mobSheetDepth() {
    return Math.max(0, _mobSheetStack.length - 1);
  }

  function mobSheetTopPage() {
    return _mobSheetStack[_mobSheetStack.length - 1] || "root";
  }

  function getMobSheetStack() {
    return _mobSheetStack.slice();
  }

  function mobSheetSubpageTitle(page) {
    if (page === "collie") return typeof identityDisplayName === "function" ? identityDisplayName() : "Collie";
    if (page === "engine") return tx("collie.head.chooseEngine", "选择引擎");
    if (page === "maint") return tx("collie.head.maintFold", "排障与维护");
    if (page === "plugins") return tx("side.pluginPages", "插件页面");
    return "";
  }

  function clearMobSheetPaneHide(key, el) {
    if (_mobSheetPaneTimers[key]) {
      clearTimeout(_mobSheetPaneTimers[key]);
      _mobSheetPaneTimers[key] = 0;
    }
    if (_mobSheetPaneOnEnds[key] && el) {
      el.removeEventListener?.("transitionend", _mobSheetPaneOnEnds[key]);
      el.removeEventListener?.("transitioncancel", _mobSheetPaneOnEnds[key]);
      _mobSheetPaneOnEnds[key] = null;
    }
  }

  function setMobSheetPaneInert(el, isInert) {
    if (!el) return;
    if (isInert) {
      const ae = document.activeElement;
      if (ae && (ae === el || el.contains?.(ae))) {
        try { ae.blur?.(); } catch {}
      }
    }
    if ("inert" in el) el.inert = !!isInert;
    if (isInert) {
      el.setAttribute?.("inert", "");
      el.setAttribute?.("aria-hidden", "true");
    } else {
      el.removeAttribute?.("inert");
      el.setAttribute?.("aria-hidden", "false");
    }
  }

  function hideMobSheetPane(key, el, immediate) {
    if (!el) return;
    clearMobSheetPaneHide(key, el);
    el.classList?.remove?.("is-edge-dragging");
    if (el.style) { el.style.transform = ""; el.style.opacity = ""; }
    setMobSheetPaneInert(el, true);
    const reduced = typeof vpReducedMotion === "function" ? vpReducedMotion() : false;
    const canAnim = !immediate && !reduced && !el.hidden && typeof el.getAnimations === "function";
    if (!canAnim) {
      el.classList?.remove?.("is-active", "is-under", "is-off-right", "is-open");
      el.hidden = true;
      return;
    }
    el.classList?.remove?.("is-active", "is-under");
    el.classList?.add?.("is-off-right");
    const settle = (ev) => {
      if (ev && ev.target !== el) return;
      if (ev && ev.propertyName && ev.propertyName !== "transform") return;
      clearMobSheetPaneHide(key, el);
      if (!el.classList?.contains?.("is-active") && !el.classList?.contains?.("is-under")) {
        el.classList?.remove?.("is-off-right", "is-open");
        el.hidden = true;
      }
    };
    _mobSheetPaneOnEnds[key] = settle;
    el.addEventListener?.("transitionend", settle);
    el.addEventListener?.("transitioncancel", settle);
    _mobSheetPaneTimers[key] = setTimeout(settle, 260);
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => {
        if (!_mobSheetPaneOnEnds[key]) return;
        try {
          if (el.getAnimations().length === 0) settle();
        } catch {}
      });
    }
  }

  function syncMobSheetStackDOM(opts = {}) {
    const sideEl = $(".side");
    const backBtn = $("#mob-sheet-back");
    const subTitle = $("#mob-sheet-subtitle");
    const headBtn = $("#mob-sheet-head-btn");
    const rootPane = $("#mob-sheet-pane-root");
    const colliePane = $("#mob-sheet-ctrl");
    const subPane = $("#mob-sheet-sub2");
    const depth = mobSheetDepth();
    const top = mobSheetTopPage();
    const hasCollie = _mobSheetStack.includes("collie");
    const hasSub = top === "engine" || top === "maint" || top === "plugins";
    const immediate = !!opts.immediate;
    const sheetVisible = mobDrawerOpen || !!$("#app")?.classList?.contains?.("mob-drawer-open");

    if (sideEl) {
      if (sideEl.dataset) sideEl.dataset.sheetDepth = String(depth);
      sideEl.classList?.toggle?.("is-ctrl-open", hasCollie);
    }
    if (backBtn) backBtn.hidden = !sheetVisible || depth === 0;
    if (subTitle) {
      subTitle.hidden = !sheetVisible || depth === 0;
      if (depth > 0) subTitle.textContent = mobSheetSubpageTitle(top);
    }
    headBtn?.setAttribute?.("aria-expanded", hasCollie ? "true" : "false");

    if (rootPane) {
      rootPane.classList?.remove?.("is-edge-dragging");
      if (rootPane.style) { rootPane.style.transform = ""; rootPane.style.opacity = ""; }
      if (depth === 0) {
        rootPane.classList?.add?.("is-active");
        rootPane.classList?.remove?.("is-under", "is-off-right");
        setMobSheetPaneInert(rootPane, false);
      } else {
        rootPane.classList?.add?.("is-under");
        rootPane.classList?.remove?.("is-active", "is-off-right");
        setMobSheetPaneInert(rootPane, true);
      }
    }

    if (colliePane) {
      if (hasCollie) {
        clearMobSheetPaneHide("collie", colliePane);
        colliePane.classList?.remove?.("is-edge-dragging");
        if (colliePane.style) { colliePane.style.transform = ""; colliePane.style.opacity = ""; }
        colliePane.hidden = false;
        colliePane.classList?.add?.("is-open");
        if (top === "collie") {
          colliePane.classList?.add?.("is-active");
          colliePane.classList?.remove?.("is-under", "is-off-right");
          setMobSheetPaneInert(colliePane, false);
        } else {
          colliePane.classList?.add?.("is-under");
          colliePane.classList?.remove?.("is-active", "is-off-right");
          setMobSheetPaneInert(colliePane, true);
        }
      } else {
        hideMobSheetPane("collie", colliePane, immediate);
      }
    }

    if (subPane) {
      if (hasSub) {
        clearMobSheetPaneHide("sub", subPane);
        subPane.classList?.remove?.("is-edge-dragging");
        if (subPane.style) { subPane.style.transform = ""; subPane.style.opacity = ""; }
        if (subPane.dataset) subPane.dataset.subPage = top;
        subPane.hidden = false;
        subPane.classList?.add?.("is-open", "is-active");
        subPane.classList?.remove?.("is-under", "is-off-right");
        setMobSheetPaneInert(subPane, false);
      } else {
        hideMobSheetPane("sub", subPane, immediate);
      }
    }
  }

  function renderMobSheetSub2(page) {
    const box = $("#mob-sheet-sub2-scroll");
    if (!box) return;
    if (page === "engine" && typeof renderMobSheetEngineSubpage === "function") {
      renderMobSheetEngineSubpage(box);
    } else if (page === "maint" && typeof renderMobSheetMaintSubpage === "function") {
      renderMobSheetMaintSubpage(box);
    } else if (page === "plugins" && typeof renderMobSheetPluginsSubpage === "function") {
      renderMobSheetPluginsSubpage(box);
    }
  }

  function pushMobSheetPage(page, opts = {}) {
    if (page !== "collie" && page !== "engine" && page !== "maint" && page !== "plugins") return false;
    if (!isMobileBottomSheetActive()) return false;
    if (mobSheetTopPage() === page) return true;
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    if (page === "collie") {
      _mobSheetStack = ["root", "collie"];
      if (typeof prepareMobSheetColliePage === "function") prepareMobSheetColliePage({ ...opts, focusInside: false });
      syncMobSheetStackDOM(opts);
      if (opts.focusInside) {
        scheduleMobSheetFocus("collie", () => {
          const innerEl = $("#mob-sheet-ctrl-inner");
          return innerEl?.querySelector?.('[role="radio"][aria-checked="true"], [data-sheet-push="engine"], button:not(:disabled)') || $("#mob-sheet-back");
        });
      }
      return true;
    }
    if (page === "engine" || page === "maint") {
      if (!_mobSheetStack.includes("collie")) {
        if (typeof prepareMobSheetColliePage === "function") prepareMobSheetColliePage({});
      }
      _mobSheetStack = ["root", "collie", page];
      renderMobSheetSub2(page);
      const s2 = $("#mob-sheet-sub2-scroll");
      if (s2) s2.scrollTop = 0;
      syncMobSheetStackDOM(opts);
      if (opts.focusInside) {
        scheduleMobSheetFocus(page, () => $("#mob-sheet-sub2-scroll")?.querySelector?.("button:not(:disabled), a[href]") || $("#mob-sheet-back"));
      }
      return true;
    }
    if (page === "plugins") {
      if (typeof clearMobSheetCollieState === "function") clearMobSheetCollieState();
      _mobSheetStack = ["root", "plugins"];
      renderMobSheetSub2("plugins");
      const s2 = $("#mob-sheet-sub2-scroll");
      if (s2) s2.scrollTop = 0;
      syncMobSheetStackDOM(opts);
      if (opts.focusInside) {
        scheduleMobSheetFocus("plugins", () => $("#mob-sheet-sub2-scroll")?.querySelector?.("a[href], button:not(:disabled)") || $("#mob-sheet-back"));
      }
      return true;
    }
    return false;
  }

  function popMobSheetPage(opts = {}) {
    if (_mobSheetStack.length <= 1) return false;
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    const popped = _mobSheetStack.pop();
    if (!_mobSheetStack.includes("collie") && typeof clearMobSheetCollieState === "function") {
      clearMobSheetCollieState();
    }
    syncMobSheetStackDOM(opts);
    if (opts.restoreFocus) {
      const top = mobSheetTopPage();
      let focusEl = null;
      if (top === "root") {
        focusEl = popped === "plugins" ? ($("#nav-plugins-btn") || $("#mob-sheet-head-btn")) : $("#mob-sheet-head-btn");
      } else if (top === "collie") {
        focusEl = $("#mob-sheet-ctrl-inner")?.querySelector?.(popped === "engine" ? '[data-sheet-push="engine"]' : '[data-sheet-push="maint"]') || $("#mob-sheet-back");
      }
      if (isMobSheetFocusTargetAlive(focusEl)) {
        try { focusEl.focus({ preventScroll: true }); } catch { try { focusEl.focus(); } catch {} }
      }
    }
    return true;
  }

  function resetMobSheetStack(opts = {}) {
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    _mobSheetStack = ["root"];
    if (typeof clearMobSheetCollieState === "function") clearMobSheetCollieState();
    if (!opts.deferDOM) {
      syncMobSheetStackDOM({ immediate: true });
      const s2 = $("#mob-sheet-sub2-scroll");
      if (s2 && s2.innerHTML) s2.innerHTML = "";
    }
  }

  function wireMobSheetEdgeSwipe() {
    if (_mobSheetEdgeWired) return;
    const stage = $("#mob-sheet-stage");
    if (!stage) return;
    _mobSheetEdgeWired = true;
    // Stay strictly clear of iOS Safari's 0-20px system edge-back gesture zone.
    const EDGE_MIN_X = 22;
    const EDGE_MAX_X = 64;
    const VEL_STALE_MS = 110;
    let state = "idle"; // "idle" | "armed" | "dragging" | "rejected"
    let startX = 0, startY = 0, startT = 0, lastX = 0, prevX = 0, prevT = 0, lastMoveT = 0, smoothVx = 0, stageW = 390;
    let topPane = null, underPane = null, winBound = false;
    const clearInline = () => {
      for (const p of [topPane, underPane]) {
        if (!p) continue;
        p.classList?.remove?.("is-edge-dragging");
        if (p.style) { p.style.transform = ""; p.style.opacity = ""; }
      }
      topPane = null;
      underPane = null;
    };
    const resetVel = () => {
      prevX = prevT = lastMoveT = smoothVx = 0;
    };
    const onEdgeAbort = () => {
      if (state === "idle") return;
      unbindEdgeWin();
      state = "idle";
      resetVel();
      clearInline();
    };
    const onEdgeVisChange = () => {
      if (document.hidden) onEdgeAbort();
    };
    const unbindEdgeWin = () => {
      if (!winBound) return;
      winBound = false;
      window.removeEventListener?.("blur", onEdgeAbort);
      document.removeEventListener?.("visibilitychange", onEdgeVisChange);
    };
    const bindEdgeWin = () => {
      if (winBound) return;
      winBound = true;
      window.addEventListener?.("blur", onEdgeAbort);
      document.addEventListener?.("visibilitychange", onEdgeVisChange);
    };
    _cancelMobSheetEdgeSwipe = onEdgeAbort;
    stage.addEventListener("touchstart", (e) => {
      if (state !== "idle") onEdgeAbort();
      if (!isMobileBottomSheetActive() || mobSheetDepth() <= 0) return;
      if (!e.touches || e.touches.length !== 1) return;
      const t = e.touches[0];
      if (t.clientX < EDGE_MIN_X || t.clientX > EDGE_MAX_X) return;
      const top = mobSheetTopPage();
      topPane = top === "collie" ? $("#mob-sheet-ctrl") : $("#mob-sheet-sub2");
      const underName = _mobSheetStack[_mobSheetStack.length - 2] || "root";
      underPane = underName === "collie" ? $("#mob-sheet-ctrl") : $("#mob-sheet-pane-root");
      if (!topPane || !underPane) return;
      startX = lastX = prevX = t.clientX;
      startY = t.clientY;
      startT = prevT = lastMoveT = performance.now();
      smoothVx = 0;
      stageW = Math.max(240, stage.clientWidth || window.innerWidth || 390);
      state = "armed";
      bindEdgeWin();
    }, { passive: true });
    stage.addEventListener("touchmove", (e) => {
      if (state !== "armed" && state !== "dragging") return;
      if (!e.touches || e.touches.length !== 1 || !isMobileBottomSheetActive() || mobSheetDepth() <= 0) {
        onEdgeAbort();
        return;
      }
      if (e.cancelable === false) {
        if (state === "dragging") onEdgeAbort();
        else { unbindEdgeWin(); state = "rejected"; resetVel(); topPane = underPane = null; }
        return;
      }
      const t = e.touches[0];
      const dx = t.clientX - startX;
      const dy = t.clientY - startY;
      const now = performance.now();
      if (state === "armed") {
        if (dx < -4 || (Math.abs(dy) > 8 && Math.abs(dy) >= Math.abs(dx))) {
          unbindEdgeWin();
          state = "rejected";
          resetVel();
          topPane = underPane = null;
          return;
        }
        if (dx < 10 || dx <= Math.abs(dy) * 1.25) return;
        state = "dragging";
        prevX = startX;
        prevT = startT;
        lastMoveT = now;
        smoothVx = 0;
        topPane?.classList?.add?.("is-edge-dragging");
        underPane?.classList?.add?.("is-edge-dragging");
      }
      if (e.cancelable) e.preventDefault();
      e.stopPropagation();
      const clamped = Math.max(0, Math.min(stageW, dx));
      const dt = now - prevT;
      if (dt >= 4) {
        const inst = (t.clientX - prevX) / dt;
        smoothVx = (prevT === startT && smoothVx === 0) ? inst : (smoothVx * 0.35 + inst * 0.65);
        prevX = t.clientX;
        prevT = now;
      }
      lastX = t.clientX;
      lastMoveT = now;
      const progress = Math.max(0, Math.min(1, clamped / stageW));
      if (topPane?.style) topPane.style.transform = `translate3d(${clamped}px, 0, 0)`;
      if (underPane?.style) {
        underPane.style.transform = `translate3d(${(-26 * (1 - progress)).toFixed(2)}%, 0, 0)`;
        underPane.style.opacity = String((0.72 + 0.28 * progress).toFixed(3));
      }
    }, { passive: false });
    const finishEdge = (cancelled) => {
      if (state !== "dragging") {
        unbindEdgeWin();
        state = "idle";
        resetVel();
        topPane = underPane = null;
        return;
      }
      unbindEdgeWin();
      const dx = Math.max(0, lastX - startX);
      const now = performance.now();
      const vx = (now - lastMoveT) > VEL_STALE_MS ? 0 : Math.max(0, smoothVx);
      const shouldPop = !cancelled && (dx >= stageW * 0.28 || (dx >= 44 && vx >= 0.45));
      state = "idle";
      resetVel();
      clearInline();
      if (shouldPop) popMobSheetPage();
    };
    stage.addEventListener("touchend", () => finishEdge(false), { passive: true });
    stage.addEventListener("touchcancel", () => finishEdge(true), { passive: true });
  }
  function clearMobileDrawerMotion(appEl = $("#app"), sideEl = $(".side"), scrimEl = $("#mob-drawer-scrim")) {
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    if (_mobDrawerCloseTimer) { clearTimeout(_mobDrawerCloseTimer); _mobDrawerCloseTimer = 0; }
    if (_mobDrawerFocusRAF) {
      if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(_mobDrawerFocusRAF);
      _mobDrawerFocusRAF = 0;
    }
    if (_mobDrawerCloseOnEnd && sideEl) {
      sideEl.removeEventListener?.("transitionend", _mobDrawerCloseOnEnd);
      sideEl.removeEventListener?.("transitioncancel", _mobDrawerCloseOnEnd);
      _mobDrawerCloseOnEnd = null;
    }
    appEl?.classList?.remove?.("mob-drawer-closing");
    for (const el of [sideEl, scrimEl]) {
      if (!el) continue;
      el.classList?.remove?.("is-dragging", "is-sheet-spring", "is-drag-dismissing");
      if (typeof clearSheetDismissMotion === "function") clearSheetDismissMotion(el);
      if (typeof clearSheetWillChange === "function") clearSheetWillChange(el);
    }
    if (sideEl?.style) sideEl.style.transform = "";
    if (scrimEl?.style) scrimEl.style.opacity = "";
  }

  function setMobileDrawerOpen(next, opts = {}) {
    const appEl = $("#app");
    const sideEl = $(".side");
    const scrimEl = $("#mob-drawer-scrim");
    const sf = $("#side-full") || $(".side .side-full");
    const mainEl = $(".main");
    const btn = $("#mob-drawer-btn");
    const closeBtn = $("#mob-drawer-close");
    const handleBtn = $("#mob-sheet-handle");
    const sheetHeadBtn = $("#mob-sheet-head-btn");
    const backBtn = $("#mob-sheet-back");
    const subTitle = $("#mob-sheet-subtitle");
    if (!appEl) return;
    const canOpen = narrow() && !!document.body?.classList?.contains?.("show-main");
    const want = canOpen && !!next;
    const wasOpen = mobDrawerOpen || appEl.classList.contains("mob-drawer-open");
    const dragMotion = !want && sideEl?._pendingDismissMotion ? sideEl._pendingDismissMotion : null;
    if (sideEl) sideEl._pendingDismissMotion = null;
    if (want || !dragMotion) sideEl?._cancelSheetDrag?.();
    const closeGen = ++_mobDrawerCloseGen;
    clearMobileDrawerMotion(appEl, sideEl, scrimEl);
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
      if (typeof syncElVH === "function") syncElVH(sideEl);
      const toastElOpen = $("#toasts");
      if (toastElOpen?.children?.length > 0 && typeof syncToastTopOffset === "function") {
        if (typeof requestAnimationFrame === "function" && !opts.immediate) {
          requestAnimationFrame(() => { if (mobDrawerOpen && toastElOpen.children?.length > 0) syncToastTopOffset(toastElOpen); });
        } else {
          syncToastTopOffset(toastElOpen);
        }
      } else if (toastElOpen) {
        toastElOpen.classList?.add?.("is-mob-sheet-top");
        toastElOpen.style?.removeProperty?.("--toast-top");
      }
      expandMobileEngineeringGroups();
      resetMobSheetStack({ immediate: true });
      const rootScroll = $("#mob-sheet-root-scroll");
      if (rootScroll) {
        if (typeof requestAnimationFrame === "function" && !opts.immediate) {
          requestAnimationFrame(() => { if (mobDrawerOpen && rootScroll.scrollTop !== 0) rootScroll.scrollTop = 0; });
        } else if (rootScroll.scrollTop !== 0) {
          rootScroll.scrollTop = 0;
        }
      }
      if (handleBtn) handleBtn.hidden = false;
      if (sheetHeadBtn) sheetHeadBtn.hidden = false;
      if (closeBtn) closeBtn.hidden = false;
      if (typeof renderCollieHead === "function") renderCollieHead();
      btn?.setAttribute?.("aria-expanded", "true");
      if (typeof renderSide === "function" && !sideRenderedOnce) renderSide();
      if (booted && !document.hidden && typeof loadExternal === "function") {
        setTimeout(() => { if (booted && !document.hidden && mobDrawerOpen) loadExternal({ minIntervalMs: 12000 }); }, 0);
      }
      if (opts.focusClose && closeBtn) closeBtn.focus?.({ preventScroll: true });
      return;
    }
    appEl.classList.remove("mob-drawer-open");
    const toastElClose = $("#toasts");
    if (toastElClose?.children?.length > 0 && typeof syncToastTopOffset === "function") {
      if (typeof requestAnimationFrame === "function" && !opts.immediate) {
        requestAnimationFrame(() => { if (!mobDrawerOpen && toastElClose.children?.length > 0) syncToastTopOffset(toastElClose); });
      } else {
        syncToastTopOffset(toastElClose);
      }
    } else if (toastElClose) {
      toastElClose.classList?.remove?.("is-mob-sheet-top");
    }
    if (mainEl) {
      if ("inert" in mainEl) mainEl.inert = false;
      mainEl.removeAttribute?.("aria-hidden");
    }
    if (sf && !(typeof getViewportSnap === "function" && getViewportSnap().overlaySide)) {
      sf.removeAttribute?.("role");
      sf.removeAttribute?.("aria-modal");
      sf.removeAttribute?.("aria-label");
    }
    btn?.setAttribute?.("aria-expanded", "false");
    if (typeof closeCollieHeadPop === "function" && typeof isCollieHeadPopOpen === "function" && isCollieHeadPopOpen()) closeCollieHeadPop();
    if (typeof closeSidePluginsPop === "function") closeSidePluginsPop();
    if (typeof closeHubSwitchPop === "function") closeHubSwitchPop();
    const reduced = typeof vpReducedMotion === "function" ? vpReducedMotion() : false;
    const animateClose = wasOpen && !opts.immediate && narrow() && !reduced;
    const deferStackDOM = animateClose && typeof sideEl?.getAnimations === "function";
    resetMobSheetStack({ deferDOM: deferStackDOM });
    const hideChrome = () => {
      if (mobDrawerOpen) return;
      resetMobSheetStack({ immediate: true });
      if (handleBtn) handleBtn.hidden = true;
      if (sheetHeadBtn) sheetHeadBtn.hidden = true;
      if (backBtn) backBtn.hidden = true;
      if (subTitle) subTitle.hidden = true;
      if (closeBtn) closeBtn.hidden = true;
    };
    const canRestoreBtnFocus = () => {
      if (closeGen !== _mobDrawerCloseGen || mobDrawerOpen) return false;
      if (!wasOpen || !opts.restoreFocus || !btn || btn.hidden || btn.isConnected === false) return false;
      if (!narrow() || !document.body?.classList?.contains?.("show-main")) return false;
      if (typeof view !== "undefined" && view !== "collie") return false;
      const colEl = $("#v-collie");
      if (!colEl || colEl.hidden || colEl.classList?.contains?.("is-parked") || colEl.getAttribute?.("aria-hidden") === "true") return false;
      if (colEl.classList?.contains?.("is-topic-filtered")) return false;
      if (mainEl && (("inert" in mainEl && mainEl.inert) || mainEl.getAttribute?.("aria-hidden") === "true")) return false;
      if (typeof isMainOverlayBlocked === "function" && isMainOverlayBlocked()) return false;
      if (typeof isSuperSearchOpen === "function" && isSuperSearchOpen()) return false;
      const searchEl = $("#super-search");
      if (searchEl && !searchEl.hidden) return false;
      if (typeof isLoginVisible === "function" && isLoginVisible()) return false;
      const openDlg = document.querySelector?.("dialog[open]");
      if (openDlg && (openDlg.open || openDlg.hasAttribute?.("open"))) return false;
      const ae = document.activeElement;
      if (ae && ae !== document.body && ae !== document.documentElement && ae !== btn && !sideEl?.contains?.(ae)) return false;
      return true;
    };
    const restoreBtnFocus = () => {
      if (!canRestoreBtnFocus()) return;
      btn.focus?.({ preventScroll: true });
    };
    const scheduleRestoreFocus = () => {
      if (closeGen !== _mobDrawerCloseGen || mobDrawerOpen || !wasOpen || !opts.restoreFocus) return;
      if (typeof requestAnimationFrame === "function") {
        if (_mobDrawerFocusRAF && typeof cancelAnimationFrame === "function") cancelAnimationFrame(_mobDrawerFocusRAF);
        _mobDrawerFocusRAF = requestAnimationFrame(() => {
          _mobDrawerFocusRAF = 0;
          restoreBtnFocus();
        });
      } else {
        restoreBtnFocus();
      }
    };
    if (animateClose) {
      appEl.classList.add("mob-drawer-closing");
      if (dragMotion && sideEl) {
        sideEl.classList.add("is-drag-dismissing");
        scrimEl?.classList?.add?.("is-drag-dismissing");
        if (typeof applySheetDismissMotion === "function") applySheetDismissMotion(sideEl, scrimEl, dragMotion);
      }
      const closeMs = dragMotion ? dragMotion.durationMs : 230;
      let settled = false;
      const settleClose = (ev) => {
        if (settled) return;
        if (ev && ev.target !== sideEl) return;
        if (ev && ev.propertyName && ev.propertyName !== "transform") return;
        settled = true;
        clearMobileDrawerMotion(appEl, sideEl, scrimEl);
        hideChrome();
        scheduleRestoreFocus();
      };
      _mobDrawerCloseOnEnd = settleClose;
      sideEl?.addEventListener?.("transitionend", settleClose);
      sideEl?.addEventListener?.("transitioncancel", settleClose);
      _mobDrawerCloseTimer = setTimeout(settleClose, closeMs + 60);
    } else {
      clearMobileDrawerMotion(appEl, sideEl, scrimEl);
      hideChrome();
      restoreBtnFocus();
    }
  }

  function computeMobileDrawerState(routerOverride = null) {
    const intErr = Math.max(0, Number(sup?.integrations_summary?.error) || 0) + Math.max(0, Number(sup?.plugins_summary?.error) || 0);
    const peerPending = Math.max(0, Number(sup?.peers_summary?.pending_incoming) || 0);
    const r = routerOverride || sup?.router || {};
    const rSt = String(r.status || "");
    const rPct = Math.max(0, Math.min(100, Math.round(Number(r.context) || 0)));
    const nudgePct = typeof mobDogCtxWarnPct === "function" ? mobDogCtxWarnPct() : 70;
    const rWarn = !!(r.alive && rPct >= nudgePct)
      || rSt === "blocked" || rSt === "failed"
      || ((rSt === "working" || rSt === "waiting") && (r.health === "stuck" || r.health === "slow"));
    const rThinking = !!r.handover || rSt === "working" || rSt === "waiting" || rSt === "starting" || rSt === "dreaming";
    let hasAlert = intErr > 0 || peerPending > 0 || (Number(sup?.queued) || 0) > 0 || rWarn;
    const agents = Array.isArray(state?.agents) ? state.agents : [];
    for (let i = 0; i < agents.length; i++) {
      const a = agents[i];
      if (!a || a.ended || a.name === ROUTER) continue;
      const st = typeof effectiveAgentStatus === "function" ? effectiveAgentStatus(a) : String(a.status || "");
      if (st === "blocked" || st === "error") hasAlert = true;
    }
    const filter = typeof buildCollieSessionFilter === "function" ? buildCollieSessionFilter() : null;
    const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
    for (let i = 0; i < extList.length; i++) {
      const e = extList[i];
      if (!e || !e.live) continue;
      if (filter && filter.isCollieExternal(e)) continue;
      if (e.status === "blocked") hasAlert = true;
    }
    const runningCount = typeof countLiveBusyTasks === "function" ? countLiveBusyTasks() : 0;
    let dotKind = "idle";
    if (hasAlert) dotKind = "warn";
    else if (runningCount > 0) dotKind = "ok";
    else if (rThinking) dotKind = "thinking";
    else if (r.alive && !sup?.paused) dotKind = "ok";
    return { dotKind, runningCount, hasAlert };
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
    const backBtn = $("#mob-sheet-back");
    backBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      popMobSheetPage({ restoreFocus: ev.detail === 0 });
    });
    wireMobSheetEdgeSwipe();
    const scrimEl = $("#mob-drawer-scrim");
    scrimEl?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      setMobileDrawerOpen(false, { restoreFocus: true });
    });
    scrimEl?.addEventListener("touchmove", (ev) => {
      if (mobDrawerOpen && ev.cancelable) ev.preventDefault();
    }, { passive: false });
    const activateSeg = (which) => {
      cancelMobileDrawerFocusRestore();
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
    // Native-feel bottom-sheet drag-to-dismiss on grab handle, full sheet header (any depth),
    // and Page 0 root scroll body only (Page 1/2 content pull never accidentally dismisses sheet).
    const sideEl = $(".side");
    if (sideEl && typeof bindDrawerSheetDrag === "function") {
      bindDrawerSheetDrag(
        sideEl,
        scrimEl,
        [$("#mob-sheet-handle"), $(".side .side-head")],
        () => mobDrawerOpen && narrow() && !!document.body?.classList?.contains?.("show-main"),
        () => setMobileDrawerOpen(false, { restoreFocus: true }),
        {
          isSheetMode: () => narrow() && !!document.body?.classList?.contains?.("show-main"),
          scrollAreas: [$("#mob-sheet-root-scroll") || $(".side .side-scroll")],
          canPullContent: () => mobSheetDepth() === 0,
          allowDragControl: (hit) => !!(
            hit?.id === "mob-sheet-head-btn"
            || hit?.id === "mob-sheet-back"
            || hit?.classList?.contains?.("mob-sheet-master")
            || hit?.classList?.contains?.("mob-sheet-back")
          ),
          allowRightSwipe: false,
        },
      );
      const origCancelSheetDrag = sideEl._cancelSheetDrag;
      sideEl._cancelSheetDrag = () => {
        cancelMobSheetEdgeSwipe();
        if (typeof origCancelSheetDrag === "function") origCancelSheetDrag();
      };
    }
    window.addEventListener?.("collie:lang", () => {
      _mobHomeBarSig = "";
      stopMobSegThumbGlide();
      syncMobileHomeTopbar({ immediate: true });
      if (mobDrawerOpen && mobSheetDepth() > 0) {
        const subTitle = $("#mob-sheet-subtitle");
        if (subTitle) subTitle.textContent = mobSheetSubpageTitle(mobSheetTopPage());
        if (mobSheetTopPage() !== "collie") renderMobSheetSub2(mobSheetTopPage());
      }
    });
    window.addEventListener?.("resize", () => {
      if (_mobSegThumbAnim) stopMobSegThumbGlide();
    }, { passive: true });
  }

  function syncMobileHomeTopbar(arg = null) {
    const isOpts = !!(arg && typeof arg === "object" && ("immediate" in arg || "router" in arg));
    const opts = isOpts ? arg : null;
    const routerOverride = isOpts ? (arg.router || null) : arg;
    wireMobileHomeTopbarEvents();
    const colEl = $("#v-collie");
    const drawerBtn = $("#mob-drawer-btn");
    const drawerDot = $("#mob-drawer-dot");
    const drawerCnt = $("#mob-drawer-cnt");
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
    const drawerState = showHomeBar ? computeMobileDrawerState(routerOverride) : { dotKind: "", runningCount: 0, hasAlert: false };
    const drawerDotKind = drawerState.dotKind;
    const drawerRunN = drawerState.runningCount;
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
    const preSeg = _mobSegPreRead;
    _mobSegPreRead = null;
    const sig = `${showHomeBar ? 1 : 0}|${isToday ? 1 : 0}|${mobDrawerOpen ? 1 : 0}|${drawerDotKind}|${drawerRunN}|${drawerState.hasAlert ? 1 : 0}|${todayDotKind}|${chatDotOn ? 1 : 0}|${lang}`;
    if (sig === _mobHomeBarSig) {
      if (opts?.immediate) stopMobSegThumbGlide();
      return;
    }
    _mobHomeBarSig = sig;
    const prevSeg = _mobSegLast;
    const wantGlide = !opts?.immediate && showHomeBar && !!prevSeg?.show && prevSeg.isToday !== isToday && narrow() && (typeof gmLive !== "function" || gmLive());
    const dotChanging = !!(todayDot && todayDot.hidden !== !todayDotKind);
    let prevLeft = 0, prevWidth = 0, nextLeft = -1, nextWidth = -1;
    if (wantGlide) {
      const prevTab = prevSeg.isToday ? tabToday : tabChat;
      const nextTab = isToday ? tabToday : tabChat;
      if (preSeg && preSeg.todayW > 0 && preSeg.chatW > 0) {
        prevLeft = prevSeg.isToday ? preSeg.todayL : preSeg.chatL;
        prevWidth = prevSeg.isToday ? preSeg.todayW : preSeg.chatW;
        if (!dotChanging) {
          nextLeft = isToday ? preSeg.todayL : preSeg.chatL;
          nextWidth = isToday ? preSeg.todayW : preSeg.chatW;
        }
      } else {
        prevLeft = prevTab?.offsetLeft || 0;
        prevWidth = prevTab?.offsetWidth || 0;
        if (!dotChanging) {
          nextLeft = nextTab?.offsetLeft || 0;
          nextWidth = nextTab?.offsetWidth || 0;
        }
      }
    } else if (!showHomeBar || opts?.immediate) {
      stopMobSegThumbGlide();
    }
    colEl?.classList?.toggle?.("is-mob-home-bar", showHomeBar);
    if (drawerBtn) {
      if (drawerBtn.hidden !== !showHomeBar) drawerBtn.hidden = !showHomeBar;
      const expStr = mobDrawerOpen ? "true" : "false";
      if (drawerBtn.getAttribute?.("aria-expanded") !== expStr) drawerBtn.setAttribute("aria-expanded", expStr);
      if (showHomeBar) {
        const baseLbl = tx("side.mobDrawerOpenAria", "打开工作区抽屉");
        const suffix = drawerRunN > 0 ? ` · ${tx("collie.head.tasksRunning", "{n} 个任务在跑", { n: drawerRunN })}` : "";
        const fullLbl = baseLbl + suffix;
        if (drawerBtn.title !== fullLbl) drawerBtn.title = fullLbl;
        if (drawerBtn.getAttribute("aria-label") !== fullLbl) drawerBtn.setAttribute("aria-label", fullLbl);
      }
    }
    if (drawerDot) {
      const ddHid = !showHomeBar || !drawerDotKind;
      const ddCls = `mob-drawer-dot${drawerDotKind ? " is-" + drawerDotKind : ""}`;
      if (drawerDot.hidden !== ddHid) drawerDot.hidden = ddHid;
      if (drawerDot.className !== ddCls) drawerDot.className = ddCls;
    }
    if (drawerCnt) {
      const dcHid = !showHomeBar || !(drawerRunN > 0);
      const dcTxt = drawerRunN > 0 ? String(drawerRunN) : "";
      const dcCls = `mob-drawer-cnt${drawerState.hasAlert ? " is-warn" : ""}`;
      if (drawerCnt.hidden !== dcHid) drawerCnt.hidden = dcHid;
      if (drawerCnt.textContent !== dcTxt) drawerCnt.textContent = dcTxt;
      if (drawerCnt.className !== dcCls) drawerCnt.className = dcCls;
    }
    if (segEl && segEl.hidden !== !showHomeBar) segEl.hidden = !showHomeBar;
    if (showHomeBar && tabToday && tabChat) {
      const todayLbl = tx("today.tab", "今日");
      const chatLbl = tx("topic.mainAnchor", "主对话");
      const todayLblEl = tabToday.querySelector?.(".mob-seg-lbl");
      const chatLblEl = tabChat.querySelector?.(".mob-seg-lbl");
      if (todayLblEl?.dataset && todayLblEl.dataset.lbl !== todayLbl) todayLblEl.dataset.lbl = todayLbl;
      if (chatLblEl?.dataset && chatLblEl.dataset.lbl !== chatLbl) chatLblEl.dataset.lbl = chatLbl;
      for (const [tab, on] of [[tabToday, isToday], [tabChat, !isToday]]) {
        tab.classList.toggle("is-selected", on);
        const selStr = on ? "true" : "false";
        if (tab.getAttribute?.("aria-selected") !== selStr) tab.setAttribute("aria-selected", selStr);
        const ti = on ? 0 : -1;
        if (tab.tabIndex !== ti) tab.tabIndex = ti;
        if (on) { if (!tab.hasAttribute?.("focusgroupstart")) tab.setAttribute("focusgroupstart", ""); }
        else if (tab.hasAttribute?.("focusgroupstart")) tab.removeAttribute("focusgroupstart");
      }
      if (todayDot) {
        const tdHid = !todayDotKind;
        const tdCls = `mob-seg-dot${todayDotKind ? " is-" + todayDotKind : ""}`;
        if (todayDot.hidden !== tdHid) todayDot.hidden = tdHid;
        if (todayDot.className !== tdCls) todayDot.className = tdCls;
      }
      if (chatDot) {
        const cdHid = !chatDotOn;
        if (chatDot.hidden !== cdHid) chatDot.hidden = cdHid;
        if (chatDot.className !== "mob-seg-dot is-info") chatDot.className = "mob-seg-dot is-info";
      }
    }
    _mobSegLast = narrow() ? { show: showHomeBar, isToday } : null;
    if (wantGlide && thumbEl && tabToday && tabChat) {
      glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, isToday ? tabToday : tabChat, nextLeft, nextWidth, dotChanging);
    }
  }
