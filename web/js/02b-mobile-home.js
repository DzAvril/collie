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

  function mobHomeTodayAtmo(hour) {
    if (hour >= 5 && hour < 12) {
      return {
        cls: "is-morning",
        svg: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M2.2 11.5h11.6M4.5 11.5a3.5 3.5 0 0 1 7 0M8 4.2v1.6M4.2 6.2l1.1 1.1M11.8 6.2l-1.1 1.1"/></svg>',
      };
    }
    if (hour >= 12 && hour < 18) {
      return {
        cls: "is-day",
        svg: '<svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="8" cy="8" r="2.8"/><path d="M8 2.2v1.4M8 12.4v1.4M2.2 8h1.4M12.4 8h1.4M3.9 3.9l1 1M11.1 11.1l1 1M12.1 3.9l-1 1M4.9 11.1l-1 1"/></svg>',
      };
    }
    return {
      cls: "is-evening",
      svg: '<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M12.4 9.7A4.9 4.9 0 0 1 6.3 3.6a5.1 5.1 0 1 0 6.1 6.1Z"/></svg>',
    };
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
    if (doneN > 0) return { text: tx("side.mobTodayDone", "已落袋 {n} 项", { n: doneN }), isDone: true };
    if (activeN > 0) return { text: tx("side.mobTodayActive", "{n} 个话题有进展", { n: activeN }), isDone: false };
    return { text: tx("side.mobTodaySub", "今日动态与回顾"), isDone: false };
  }

  function renderMobileHomeOverview(opts = null) {
    wireMobileHomeEvents();
    const pendSec = $("#mob-pending"), topSec = $("#mob-topics");
    const quietEl = $("#mob-home-quiet"), dockEl = $("#mob-home-dock");
    const liveErrEl = $("#mob-live-err");
    const liveGrp = $("#live-group"), recGrp = $("#recent-group"), shGrp = $("#shell-group");
    if (!narrow()) {
      _mobHomePendingCount = 0;
      if (_mobHomeSig !== "desktop") {
        _mobHomeSig = "desktop";
        if (pendSec && !pendSec.hidden) pendSec.hidden = true;
        if (topSec && !topSec.hidden) topSec.hidden = true;
        if (quietEl && !quietEl.hidden) quietEl.hidden = true;
        if (dockEl && !dockEl.hidden) dockEl.hidden = true;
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
    const hour = new Date(now).getHours();
    const atmoPhase = hour >= 5 && hour < 12 ? "morning" : hour >= 12 && hour < 18 ? "day" : "evening";
    const isAllEmpty = pendingTotal === 0 && topicsTotal === 0 && liveCount === 0 && recentCount === 0 && shellCount === 0;
    const recFindOn = !!_mobHomeLastStats.recentFindOpen;

    const sig = JSON.stringify([
      curLang(),
      pendingTotal,
      shownPending.map((p) => [p.id, p.kind, p.blockedKind || "", p.errorKind || "", p.tone || "", p.title, p.cue]),
      topicsTotal,
      shownTopics.map((t) => [t.rootId, t.topicName, t.state, t.blockedKind || "", t.errorKind || "", t.cue]),
      liveCount, liveErrCount, recentCount, recFindOn ? 1 : 0, shellCount,
      hasToday ? 1 : 0, todaySum?.text || "", todaySum?.isDone ? 1 : 0, atmoPhase,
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

    // Reserved Bottom Today Entry Dock (visible iff Today View feature is present)
    if (dockEl) {
      dockEl.hidden = !hasToday;
      if (hasToday) {
        const icoEl = $("#mob-today-ico");
        if (icoEl) {
          const atmo = mobHomeTodayAtmo(hour);
          icoEl.className = `mob-today-ico ${atmo.cls}`;
          icoEl.innerHTML = atmo.svg;
        }
        const subEl = $("#mob-today-sub");
        if (subEl && todaySum) {
          setText(subEl, todaySum.text);
          subEl.classList?.toggle?.("is-done", !!todaySum.isDone);
        }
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
          if (!narrow() && (_mobHomeNotesOrigin || document.body?.classList?.contains?.("is-mob-home-notes"))) {
            if (typeof consumeMobileHomeNotesOrigin === "function") consumeMobileHomeNotesOrigin({ ensureMain: true });
          }
          if (typeof syncResponsiveSidebarGroupOpen === "function") syncResponsiveSidebarGroupOpen();
          _mobHomeSig = "";
          if (sideRenderedOnce) renderSide();
        };
        if (typeof mq.addEventListener === "function") mq.addEventListener("change", onChange);
        else if (typeof mq.addListener === "function") mq.addListener(onChange);
      } catch {}
    }
  }
