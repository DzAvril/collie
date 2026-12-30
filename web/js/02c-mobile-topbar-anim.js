  // ───────────────────────────── Mobile 3-Island Topbar & GPU Navigation Transitions (<=760px)
  // Tap-only segmented capsule (no Scrub drag), abnormal-only indicators, and GPU paired transitions.
  var _mobHomeBarWired = false;
  var _mobHomeBarSig = "";
  var _mobSegThumbAnim = null;
  var _mobSegThumbTimer = 0;
  var _mobSegThumbMeasureRAF = 0;
  var _mobSegLast = null;
  var _mobSegCapturedGeom = null;
  var _mobPendingRouteAnim = null;
  var _mobViewAnimTimer = 0;
  var _mobViewAnimEls = [];
  var _mobViewPopHideEl = null;
  var _mobViewPopPrevView = "";

  // ───────────────────────────── Mobile 3-Island Topbar & Segmented Capsule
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
    let taskWarnCount = 0;
    const seenPanes = new Set();
    const seenNames = new Set();
    const agents = Array.isArray(state?.agents) ? state.agents : [];
    for (let i = 0; i < agents.length; i++) {
      const a = agents[i];
      if (!a || a.ended || a.name === ROUTER) continue;
      if (a.pane_id) seenPanes.add(a.pane_id);
      if (a.name) seenNames.add(a.name);
      const st = typeof effectiveAgentStatus === "function" ? effectiveAgentStatus(a) : String(a.status || "");
      if (st === "blocked" || st === "error") {
        hasAlert = true;
        if (st === "blocked" || !a.seen) taskWarnCount++;
      }
    }
    const workers = Array.isArray(sup?.workers) ? sup.workers : [];
    for (let i = 0; i < workers.length; i++) {
      const w = workers[i];
      if (!w || w.ended || w.name === ROUTER) continue;
      if ((w.pane_id && seenPanes.has(w.pane_id)) || (w.name && seenNames.has(w.name))) continue;
      const wst = typeof workerStatus === "function" ? workerStatus(w) : String(w.status || "");
      if (wst === "blocked" || wst === "error") {
        hasAlert = true;
        taskWarnCount++;
      }
    }
    let filter = null;
    const extList = typeof getExtSessions === "function" ? getExtSessions() : [];
    for (let i = 0; i < extList.length; i++) {
      const e = extList[i];
      if (!e || !e.live || e.status !== "blocked") continue;
      if (!filter && typeof buildCollieSessionFilter === "function") filter = buildCollieSessionFilter();
      if (filter && filter.isCollieExternal(e)) continue;
      hasAlert = true;
      taskWarnCount++;
    }
    const runningCount = typeof countLiveBusyTasks === "function" ? countLiveBusyTasks() : 0;
    const liveTaskCount = runningCount + taskWarnCount;
    let dotKind = "idle";
    if (hasAlert) dotKind = "warn";
    else if (liveTaskCount > 0) dotKind = "ok";
    else if (rThinking) dotKind = "thinking";
    else if (r.alive && !sup?.paused) dotKind = "ok";
    return { dotKind, runningCount: liveTaskCount, liveTaskCount, taskWarnCount, hasAlert };
  }

  function stopMobSegThumbGlide() {
    if (_mobSegThumbMeasureRAF) { cancelAnimationFrame?.(_mobSegThumbMeasureRAF); _mobSegThumbMeasureRAF = 0; }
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

  function captureMobSegGeomForNextSync() {
    const seg = $("#mob-home-seg");
    const tabToday = $("#mob-seg-today");
    const tabChat = $("#mob-seg-chat");
    if (!seg || seg.hidden || !narrow() || !tabToday || !tabChat) { _mobSegCapturedGeom = null; return null; }
    const snap = {
      todayL: tabToday.offsetLeft || 0,
      todayW: tabToday.offsetWidth || 0,
      chatL: tabChat.offsetLeft || 0,
      chatW: tabChat.offsetWidth || 0,
    };
    _mobSegCapturedGeom = snap;
    return snap;
  }

  function glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, nextEl, preNextLeft = -1, preNextWidth = -1, deferMeasure = false) {
    const startGlide = (nextLeft, nextWidth) => {
      stopMobSegThumbGlide();
      if (!segEl || !thumbEl || !nextEl || !(prevWidth > 0) || !narrow() || (typeof gmLive === "function" && !gmLive()) || segEl.hidden) return false;
      if (!(nextWidth > 0) || (Math.abs(nextLeft - prevLeft) < 1 && Math.abs(nextWidth - prevWidth) < 1)) return false;
      if (typeof thumbEl.animate !== "function") return false;
      const dx = prevLeft - nextLeft;
      thumbEl.hidden = false;
      if (thumbEl.style) {
        thumbEl.style.left = `${nextLeft}px`;
        thumbEl.style.width = `${nextWidth}px`;
      }
      segEl.classList?.add?.("is-gliding");
      try {
        const kf0 = { transform: `translate3d(${dx.toFixed(1)}px, 0, 0)` };
        const kf1 = { transform: "translate3d(0, 0, 0)" };
        if (Math.abs(prevWidth - nextWidth) >= 0.5) {
          kf0.width = `${prevWidth.toFixed(1)}px`;
          kf1.width = `${nextWidth.toFixed(1)}px`;
        }
        const anim = thumbEl.animate([kf0, kf1], { duration: 190, easing: "cubic-bezier(0.22, 1, 0.36, 1)" });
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
        _mobSegThumbMeasureRAF = 0;
        if (!segEl || segEl.hidden || !nextEl || nextEl.isConnected === false) return;
        startGlide(nextEl.offsetLeft || 0, nextEl.offsetWidth || 0);
      });
      if (!ran) _mobSegThumbMeasureRAF = id;
      return true;
    }
    const nextWidth = nextEl?.offsetWidth || 0;
    const nextLeft = nextEl?.offsetLeft || 0;
    return startGlide(nextLeft, nextWidth);
  }

  function wireMobileHomeTopbarEvents() {
    if (_mobHomeBarWired) return;
    _mobHomeBarWired = true;
    const drawerBtn = $("#mob-drawer-btn");
    const liveBtn = $("#mob-live-btn");
    const segEl = $("#mob-home-seg");
    const tabToday = $("#mob-seg-today");
    const tabChat = $("#mob-seg-chat");
    const backBtn = $("#mob-sheet-back");

    drawerBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      if (typeof closeMobileWorkerSwitcher === "function") closeMobileWorkerSwitcher({ immediate: true });
      if (typeof mobDrawerOpen !== "undefined" && mobDrawerOpen) {
        if (typeof popTopMobileOverlay === "function") popTopMobileOverlay({ restoreFocus: true });
        else if (typeof setMobileDrawerOpen === "function") setMobileDrawerOpen(false, { restoreFocus: true });
      } else if (typeof setMobileDrawerOpen === "function") {
        setMobileDrawerOpen(true, { focusBack: ev.detail === 0 });
      }
    });

    liveBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      if (typeof handleMobileLiveTriggerClick === "function") handleMobileLiveTriggerClick(ev);
    });
    liveBtn?.addEventListener("keydown", (ev) => {
      if (ev.key !== "ArrowDown") return;
      ev.preventDefault();
      if (typeof handleMobileLiveTriggerClick === "function") handleMobileLiveTriggerClick({ detail: 0 });
    });

    backBtn?.addEventListener("click", (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      if (typeof popTopMobileOverlay === "function") {
        popTopMobileOverlay({ restoreFocus: ev.detail === 0 });
      } else if (typeof popMobSheetPage === "function" && typeof mobSheetDepth === "function" && mobSheetDepth() > 0) {
        popMobSheetPage({ restoreFocus: ev.detail === 0 });
      } else if (typeof setMobileDrawerOpen === "function") {
        setMobileDrawerOpen(false, { restoreFocus: true });
      }
    });

    if (typeof wireMobSheetEdgeSwipe === "function") wireMobSheetEdgeSwipe();
    if (typeof wireMobViewEdgeSwipe === "function") wireMobViewEdgeSwipe();

    const activateSeg = (which) => {
      if (typeof closeMobileWorkerSwitcher === "function") closeMobileWorkerSwitcher({ immediate: true });
      if (typeof cancelMobileDrawerFocusRestore === "function") cancelMobileDrawerFocusRestore();
      captureMobSegGeomForNextSync();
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

    window.addEventListener?.("collie:lang", () => {
      _mobHomeBarSig = "";
      stopMobSegThumbGlide();
      syncMobileHomeTopbar({ immediate: true });
      if (typeof mobDrawerOpen !== "undefined" && mobDrawerOpen && typeof mobSheetDepth === "function" && mobSheetDepth() > 0) {
        const subTitle = $("#mob-sheet-subtitle");
        const top = typeof mobSheetTopPage === "function" ? mobSheetTopPage() : "root";
        if (subTitle && typeof mobSheetSubpageTitle === "function") subTitle.textContent = mobSheetSubpageTitle(top);
        if (top !== "collie" && typeof renderMobSheetSub2 === "function") renderMobSheetSub2(top);
      }
    });
    window.addEventListener?.("resize", () => {
      if (_mobSegThumbAnim || _mobSegThumbMeasureRAF) stopMobSegThumbGlide();
    }, { passive: true });
  }

  function syncMobileHomeTopbar(arg = null) {
    const isOpts = !!(arg && typeof arg === "object" && ("immediate" in arg || "router" in arg));
    const opts = isOpts ? arg : null;
    const routerOverride = isOpts ? (arg.router || null) : arg;
    wireMobileHomeTopbarEvents();
    const colEl = $("#v-collie");
    const leftIsland = $("#mob-left-island");
    const drawerBtn = $("#mob-drawer-btn");
    const drawerDot = $("#mob-drawer-dot");
    const leftSep = $("#mob-left-sep");
    const liveBtn = $("#mob-live-btn");
    const liveDot = $("#mob-live-dot");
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
    const drawerState = showHomeBar ? computeMobileDrawerState(routerOverride) : { dotKind: "", runningCount: 0, taskWarnCount: 0, hasAlert: false };
    const drawerDotKind = drawerState.dotKind;
    const drawerRunN = drawerState.runningCount;
    const drawerTaskWarn = (drawerState.taskWarnCount || 0) > 0;

    // Abnormal-only indicators on center segmented capsule: calm when healthy.
    let todayDotKind = "";
    let chatDotWarn = false;
    if (showHomeBar) {
      const needsN = typeof collectTodayNeedsItems === "function"
        ? collectTodayNeedsItems().length
        : (typeof unifiedPendingCount === "function" ? unifiedPendingCount() : 0);
      if (needsN > 0) todayDotKind = "warn";
      if (isToday) {
        const r = routerOverride || sup?.router || {};
        const rSt = String(r.status || "");
        chatDotWarn = rSt === "blocked" || rSt === "failed"
          || ((rSt === "working" || rSt === "waiting") && r.health === "stuck");
      }
    }

    const lang = curLang();
    const isOpen = typeof mobDrawerOpen !== "undefined" && !!mobDrawerOpen;
    const sig = `${showHomeBar ? 1 : 0}|${isToday ? 1 : 0}|${isOpen ? 1 : 0}|${drawerDotKind}|${drawerRunN}|${drawerTaskWarn ? 1 : 0}|${drawerState.hasAlert ? 1 : 0}|${todayDotKind}|${chatDotWarn ? 1 : 0}|${lang}`;
    if (sig === _mobHomeBarSig) {
      if (opts?.immediate) stopMobSegThumbGlide();
      if (typeof syncMobileTopicWorkerPill === "function") syncMobileTopicWorkerPill();
      if (typeof refreshMobileWorkerSwitcherIfOpen === "function") refreshMobileWorkerSwitcherIfOpen();
      return;
    }
    _mobHomeBarSig = sig;

    const prevSeg = _mobSegLast;
    const captured = _mobSegCapturedGeom;
    _mobSegCapturedGeom = null;
    const wantGlide = !opts?.immediate && showHomeBar && !!prevSeg?.show && prevSeg.isToday !== isToday && narrow() && (typeof gmLive !== "function" || gmLive());
    let prevLeft = 0, prevWidth = 0, nextLeft = -1, nextWidth = -1;
    const dotChanging = !!((todayDot && todayDot.hidden !== !todayDotKind) || (chatDot && chatDot.hidden !== !chatDotWarn));
    if (wantGlide) {
      if (captured) {
        prevLeft = prevSeg.isToday ? captured.todayL : captured.chatL;
        prevWidth = prevSeg.isToday ? captured.todayW : captured.chatW;
        if (!dotChanging) {
          nextLeft = isToday ? captured.todayL : captured.chatL;
          nextWidth = isToday ? captured.todayW : captured.chatW;
        }
      } else {
        const prevTab = prevSeg.isToday ? tabToday : tabChat;
        const nextTab = isToday ? tabToday : tabChat;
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
    const hasLiveSplit = showHomeBar && drawerRunN > 0;
    if (leftIsland) {
      if (leftIsland.hidden !== !showHomeBar) leftIsland.hidden = !showHomeBar;
      leftIsland.classList?.toggle?.("has-live", hasLiveSplit);
    }
    if (drawerBtn) {
      if (drawerBtn.hidden !== !showHomeBar) drawerBtn.hidden = !showHomeBar;
      drawerBtn.classList?.toggle?.("has-cnt", hasLiveSplit);
      const expStr = isOpen ? "true" : "false";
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
    if (leftSep && leftSep.hidden !== !hasLiveSplit) leftSep.hidden = !hasLiveSplit;
    if (liveBtn) {
      if (liveBtn.hidden !== !hasLiveSplit) liveBtn.hidden = !hasLiveSplit;
      liveBtn.classList?.toggle?.("has-warn", hasLiveSplit && drawerTaskWarn);
      if (hasLiveSplit) {
        const liveLbl = drawerRunN === 1
          ? tx("worker.switchLiveDirectAria", "打开进行中的子任务")
          : `${tx("worker.switchLiveAria", "查看进行中的子任务")} (${drawerRunN})`;
        if (liveBtn.title !== liveLbl) liveBtn.title = liveLbl;
        if (liveBtn.getAttribute?.("aria-label") !== liveLbl) liveBtn.setAttribute("aria-label", liveLbl);
      }
    }
    if (liveDot) {
      const ldCls = `mob-live-dot${drawerTaskWarn ? " is-warn" : " is-running"}`;
      if (liveDot.className !== ldCls) liveDot.className = ldCls;
    }
    if (drawerCnt) {
      const dcHid = !hasLiveSplit;
      const dcTxt = drawerRunN > 0 ? String(drawerRunN) : "";
      const dcCls = `mob-drawer-cnt${drawerTaskWarn ? " is-warn" : ""}`;
      if (drawerCnt.hidden !== dcHid) drawerCnt.hidden = dcHid;
      if (drawerCnt.textContent !== dcTxt) drawerCnt.textContent = dcTxt;
      if (drawerCnt.className !== dcCls) drawerCnt.className = dcCls;
    }
    if (typeof syncMobileTopicWorkerPill === "function") syncMobileTopicWorkerPill();
    if (!hasLiveSplit && typeof closeMobileWorkerSwitcher === "function" && typeof isMobileWorkerSwitcherOpen === "function" && isMobileWorkerSwitcherOpen() && typeof getMobileWorkerSwitcherMode === "function" && getMobileWorkerSwitcherMode() === "main") {
      closeMobileWorkerSwitcher({ immediate: true });
    } else if (typeof refreshMobileWorkerSwitcherIfOpen === "function") {
      refreshMobileWorkerSwitcherIfOpen();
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
        const cdHid = !chatDotWarn;
        if (chatDot.hidden !== cdHid) chatDot.hidden = cdHid;
        if (chatDot.className !== "mob-seg-dot is-warn") chatDot.className = "mob-seg-dot is-warn";
      }
    }
    _mobSegLast = narrow() ? { show: showHomeBar, isToday } : null;
    if (wantGlide && thumbEl && tabToday && tabChat) {
      glideMobSegThumb(segEl, thumbEl, prevLeft, prevWidth, isToday ? tabToday : tabChat, nextLeft, nextWidth, dotChanging);
    }
  }

  // ── 1) GPU Mobile Navigation Transitions ──
  var MOB_NAV_CLASSES = [
    "is-mn-push", "is-mn-push-out",
    "is-mn-pop", "is-mn-pop-out",
    "is-mn-over", "is-mn-under", "is-mn-out",
    "is-mn-day-prev", "is-mn-day-next",
  ];
  var MOB_NAV_CFG = {
    "push": { cls: "is-mn-push", anim: "mn-push", dur: 220 },
    "push-out": { cls: "is-mn-push-out", anim: "mn-push-out", dur: 220 },
    "pop": { cls: "is-mn-pop", anim: "mn-pop", dur: 220 },
    "pop-out": { cls: "is-mn-pop-out", anim: "mn-pop-out", dur: 220 },
    "day-prev": { cls: "is-mn-day-prev", anim: "mn-day-prev", dur: 160 },
    "day-next": { cls: "is-mn-day-next", anim: "mn-day-next", dur: 160 },
  };
  var _mobNavAnims = new Map();

  function clearMobNavInlineVars(el) {
    if (!el?.style) return;
    el.style.removeProperty?.("--mn-top");
    el.style.removeProperty?.("--mn-h");
    el.style.removeProperty?.("--mn-from-x");
    el.style.removeProperty?.("--mn-under-x");
    el.style.removeProperty?.("--mn-under-op");
    el.style.removeProperty?.("--mn-dur");
    el.style.transform = "";
    el.style.opacity = "";
  }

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
      el.classList?.remove?.(...MOB_NAV_CLASSES);
      clearMobNavInlineVars(el);
      if (typeof st.onCleanup === "function") {
        try { st.onCleanup(el); } catch {}
      }
      return;
    }
    el.classList?.remove?.(...MOB_NAV_CLASSES);
    clearMobNavInlineVars(el);
  }

  function cancelAllMobNavAnims(opts = null) {
    if (!opts?.skipTodaySwitch && typeof cancelTodaySwitchAnim === "function") cancelTodaySwitchAnim();
    for (const el of Array.from(_mobNavAnims.keys())) cancelMobNavAnim(el);
    for (const sel of ["#v-collie > .viewer.chatbg", "#super-thread", "#today-pane", "#td-body"]) {
      const el = $(sel);
      if (el) {
        el.classList?.remove?.(...MOB_NAV_CLASSES, "is-mn-layer-over");
        clearMobNavInlineVars(el);
      }
    }
  }

  function isMobNavAnimating(el) {
    return !!(el && _mobNavAnims.has(el));
  }

  function playMobNavAnim(el, kind, opts = null) {
    const cfg = MOB_NAV_CFG[kind];
    const hadSame = !!(el?.classList && cfg && (el.classList.contains(cfg.cls) || _mobNavAnims.get(el)?.cls === cfg.cls));
    cancelAllMobNavAnims();
    if (!el?.classList || !cfg || !narrow() || (typeof gmLive === "function" && !gmLive())) return false;
    const dur = Math.max(80, Math.min(360, Number(opts?.dur) || cfg.dur));
    const st = { cls: cfg.cls, anim: cfg.anim, timer: 0, raf1: 0, raf2: 0, onEnd: null, onCleanup: opts?.onCleanup || null };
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
      st.timer = setTimeout(() => { if (_mobNavAnims.get(el) === st) cancelMobNavAnim(el); }, dur + 80);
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

  function playMobNavPairAnim(spec) {
    if (!spec || !spec.inEl || !spec.outEl) return false;
    const inCfg = MOB_NAV_CFG[spec.inKind];
    const outCfg = MOB_NAV_CFG[spec.outKind];
    cancelAllMobNavAnims(spec.skipTodaySwitch ? { skipTodaySwitch: true } : null);
    if (!inCfg || !outCfg || !narrow() || (typeof gmLive === "function" && !gmLive())) {
      if (typeof spec.onOutCleanup === "function") try { spec.onOutCleanup(spec.outEl); } catch {}
      return false;
    }
    const { inEl, outEl } = spec;
    const dur = Math.max(90, Math.min(340, Number(spec.swipeFrom?.dur || spec.dur || inCfg.dur)));
    const isPush = spec.inKind === "push";
    const isPop = spec.inKind === "pop";
    const topPx = Math.max(0, Number(spec.outScrollTop ?? spec.sc?.scrollTop) || 0);
    const viewH = Math.max(200, Number(spec.scH || spec.sc?.clientHeight || window.innerHeight || 640));
    const layerSc = spec.sc && (isPush || (isPop && outEl === $("#super-thread"))) ? spec.sc : null;
    if (layerSc) layerSc.classList?.add?.("is-mn-layer-over");

    outEl.hidden = false;
    outEl.setAttribute?.("aria-hidden", "true");
    if ("inert" in outEl) outEl.inert = true;
    outEl.classList?.add?.("is-mn-out", outCfg.cls);
    if (outEl.style) {
      outEl.style.setProperty?.("--mn-top", `${topPx}px`);
      outEl.style.setProperty?.("--mn-h", `${viewH}px`);
      outEl.style.setProperty?.("--mn-dur", `${dur}ms`);
      if (spec.swipeFrom && typeof spec.swipeFrom.x === "number") {
        outEl.style.setProperty?.("--mn-from-x", `${Math.max(0, Math.round(spec.swipeFrom.x))}px`);
      }
    }
    if (isPush) inEl.classList?.add?.("is-mn-over");
    if (isPop) inEl.classList?.add?.("is-mn-under");
    inEl.classList?.add?.(inCfg.cls);
    if (inEl.style) {
      inEl.style.setProperty?.("--mn-h", `${viewH}px`);
      inEl.style.setProperty?.("--mn-dur", `${dur}ms`);
      if (isPop && spec.swipeFrom && typeof spec.swipeFrom.x === "number") {
        const vw = Math.max(240, Number(spec.swipeFrom.vw) || window.innerWidth || 390);
        const p = Math.max(0, Math.min(1, spec.swipeFrom.x / vw));
        inEl.style.setProperty?.("--mn-under-x", `${(-24 * (1 - p)).toFixed(2)}%`);
        inEl.style.setProperty?.("--mn-under-op", String((0.72 + 0.28 * p).toFixed(3)));
      }
    }

    const bindOne = (el, cfg, onCleanup) => {
      const st = { cls: cfg.cls, anim: cfg.anim, timer: 0, raf1: 0, raf2: 0, onEnd: null, onCleanup };
      _mobNavAnims.set(el, st);
      st.onEnd = (ev) => {
        if (_mobNavAnims.get(el) !== st) return;
        if (ev && ev.target && ev.target !== el) return;
        cancelMobNavAnim(el);
      };
      el.addEventListener?.("animationend", st.onEnd);
      el.addEventListener?.("animationcancel", st.onEnd);
      st.timer = setTimeout(() => { if (_mobNavAnims.get(el) === st) cancelMobNavAnim(el); }, dur + 90);
    };
    const clearLayerSc = () => {
      if (layerSc && !_mobNavAnims.has(inEl) && !_mobNavAnims.has(outEl)) {
        layerSc.classList?.remove?.("is-mn-layer-over");
      }
    };
    const wrapCleanup = (fn) => (el) => {
      clearLayerSc();
      if (typeof fn === "function") fn(el);
    };
    bindOne(inEl, inCfg, wrapCleanup(spec.onInCleanup));
    bindOne(outEl, outCfg, wrapCleanup(spec.onOutCleanup));
    return true;
  }

  function clearMobileRouteViewAnim() {
    if (_mobViewAnimTimer) { clearTimeout(_mobViewAnimTimer); _mobViewAnimTimer = 0; }
    if (_mobViewPopHideEl && _mobViewPopPrevView && _mobViewPopPrevView !== view) {
      _mobViewPopHideEl.hidden = true;
    }
    _mobViewPopHideEl = null;
    _mobViewPopPrevView = "";
    for (const el of _mobViewAnimEls) {
      el?.classList?.remove?.("is-mob-view-push", "is-mob-view-pop", "is-mob-view-pop-in");
      clearMobNavInlineVars(el);
    }
    _mobViewAnimEls = [];
    $("#app")?.classList?.remove?.("mob-drawer-popping", "mob-drawer-entering");
  }

  function queueMobileRouteAnim(kind, extra = null) {
    _mobPendingRouteAnim = narrow() ? { kind, ...(extra || null) } : null;
  }

  function mobViewElementOf(v) {
    if (!v) return null;
    return v === "pane" ? $("#detail") : $("#v-" + v);
  }

  function consumeMobileRouteAnim(prevView, nextView) {
    const req = _mobPendingRouteAnim;
    _mobPendingRouteAnim = null;
    clearMobileRouteViewAnim();
    if (!req || !narrow() || (typeof gmLive === "function" && !gmLive())) return false;
    const nextEl = mobViewElementOf(nextView);
    const prevEl = mobViewElementOf(prevView);
    if (req.kind === "push" && nextEl) {
      nextEl.classList?.add?.("is-mob-view-push");
      _mobViewAnimEls = [nextEl];
      _mobViewAnimTimer = setTimeout(clearMobileRouteViewAnim, 280);
      return true;
    }
    if (req.kind === "pop") {
      const appEl = $("#app");
      const dur = Math.max(120, Math.min(280, Number(req.swipeFrom?.dur) || 240));
      if (prevEl && prevView !== nextView) {
        prevEl.hidden = false;
        prevEl.classList?.add?.("is-mob-view-pop");
        if (prevEl.style) {
          prevEl.style.setProperty?.("--mn-dur", `${dur}ms`);
          if (req.swipeFrom && typeof req.swipeFrom.x === "number") {
            prevEl.style.setProperty?.("--mn-from-x", `${Math.max(0, Math.round(req.swipeFrom.x))}px`);
          }
        }
        _mobViewAnimEls.push(prevEl);
        _mobViewPopHideEl = prevEl;
        _mobViewPopPrevView = prevView;
      }
      if (req.toMobDrawer) {
        appEl?.classList?.add?.("mob-drawer-popping");
      } else if (nextEl) {
        nextEl.classList?.add?.("is-mob-view-pop-in");
        _mobViewAnimEls.push(nextEl);
      }
      _mobViewAnimTimer = setTimeout(clearMobileRouteViewAnim, dur + 50);
      return true;
    }
    return false;
  }

  document?.addEventListener?.("visibilitychange", () => {
    if (!document.hidden) return;
    cancelAllMobNavAnims();
    clearMobileRouteViewAnim();
    if (typeof stopMobSegThumbGlide === "function") stopMobSegThumbGlide();
  });

