  function cubicBezierY(t, x1, y1, x2, y2) {
    if (t <= 0) return 0;
    if (t >= 1) return 1;
    const cx = 3 * x1, bx = 3 * (x2 - x1) - cx, ax = 1 - cx - bx;
    const cy = 3 * y1, by = 3 * (y2 - y1) - cy, ay = 1 - cy - by;
    let u = t;
    for (let i = 0; i < 6; i++) {
      const x = ((ax * u + bx) * u + cx) * u - t;
      const dx = (3 * ax * u + 2 * bx) * u + cx;
      if (Math.abs(x) < 1e-6 || Math.abs(dx) < 1e-6) break;
      u = Math.min(1, Math.max(0, u - x / dx));
    }
    return Math.min(1, Math.max(0, ((ay * u + by) * u + cy) * u));
  }
  function easeOutSilk(t) { return cubicBezierY(t, 0.22, 1, 0.36, 1); }
  function easeOutDrawerResize(t) { return cubicBezierY(t, 0.28, 0.80, 0.28, 1); }
  function easeOutSheetClose(t) { return cubicBezierY(t, 0.32, 0.72, 0, 1); }
  function deferIdle(fn, timeout = 220) {
    return typeof requestIdleCallback === "function" ? requestIdleCallback(fn, { timeout }) : setTimeout(fn, 0);
  }
  function flushDeferredToastOffset() {
    if (_toastTopOffsetDeferred) {
      _toastTopOffsetDeferred = false;
      if (toastHost?.children?.length > 0) syncToastTopOffset(toastHost);
    }
  }
  function flushPostGlideRichSync(opts) {
    if (_tablePending.size) {
      if (_tableBatchRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(_tableBatchRAF); _tableBatchRAF = 0; }
      const batch = [..._tablePending];
      _tablePending.clear();
      syncTablesBatch(batch);
    }
    if (_codePending.size) {
      if (_codeBatchRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(_codeBatchRAF); _codeBatchRAF = 0; }
      const batch = [..._codePending];
      _codePending.clear();
      syncCodeBlocksBatch(batch);
    }
    if (_codeHeightPending.size) {
      if (_codeHeightBatchRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(_codeHeightBatchRAF); _codeHeightBatchRAF = 0; }
      const batch = [..._codeHeightPending];
      _codeHeightPending.clear();
      syncCodeHeightFolds(batch);
    }
    if (_rvStagePending.size) {
      if (_rvStageRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(_rvStageRAF); _rvStageRAF = 0; }
      const batch = [..._rvStagePending];
      _rvStagePending.clear();
      for (const c of batch) if (c.isConnected) syncRichStageScroll(c);
    }
    if (_pendingHtmlCardHeights.size) {
      const entries = [..._pendingHtmlCardHeights.entries()];
      _pendingHtmlCardHeights.clear();
      for (const [rec, h] of entries) applyHtmlCardHeight(rec, h, { skipStick: true });
    }
    if (view === "collie" && !opts?.skipChromeMeasure) {
      if (typeof syncCollieTopHeight === "function") syncCollieTopHeight();
      if (typeof syncSuperCompHeight === "function") syncSuperCompHeight();
    }
    flushDeferredToastOffset();
  }
  function finishDrawerGlide(snapToEnd = true) {
    if (_drawerGlideRAF && typeof cancelAnimationFrame === "function") {
      cancelAnimationFrame(_drawerGlideRAF);
      _drawerGlideRAF = 0;
    }
    if (_drawerGlideFallbackTimer) {
      clearTimeout(_drawerGlideFallbackTimer);
      _drawerGlideFallbackTimer = 0;
    }
    const fn = _drawerGlideCleanup;
    _drawerGlideCleanup = null;
    _drawerGlideState = null;
    if (fn) fn(snapToEnd);
  }
  function captureCollieVisualShift(wasAnyDrawer, prevOpenW = 0, overrideSideW, overrideGutter) {
    if (_drawerGlideState) {
      const st = _drawerGlideState;
      const thread = st.basePadLeft != null ? (st.basePadLeft + st.curChatX) : st.curChatX;
      const comp = st.baseCompPadLeft != null ? (st.baseCompPadLeft + st.curCompX) : (st.curCompX ?? thread);
      finishDrawerGlide(true);
      return { thread, comp, fromMidGlide: true };
    }
    if (wasAnyDrawer) {
      const sc = view === "collie" ? viewScroller("collie") : null;
      const sideW = (typeof overrideSideW === "number" && overrideSideW >= 0) ? overrideSideW : currentSideW();
      const canvas = Math.max(480, innerWidth - sideW);
      const gutter = typeof overrideGutter === "number" ? overrideGutter : scrollerGutterW(sc);
      const colW = currentColW();
      const openMainW = Math.max(320, canvas - (prevOpenW || _lastDrawerW || 0));
      const hasLeftDock = isLeftDockedNotesOpen();
      const dock = hasLeftDock ? leftNotesDockFootprint(openMainW, colW) : 0;
      const fromM = threadMetrics(Math.max(240, openMainW - dock), colW, gutter, hasLeftDock ? NOTES_GUTTER_MIN : 20);
      const fullM = threadMetrics(canvas, colW, gutter);
      const fromC = composerMetrics(Math.max(240, openMainW - dock), colW, hasLeftDock ? 16 : 12);
      const fullC = composerMetrics(canvas, colW);
      return {
        thread: (dock + fromM.padLeft) - fullM.padLeft,
        comp: (dock + fromC.padLeft) - fullC.padLeft,
        compCenter: (dock + (openMainW - dock) / 2) - (canvas / 2),
        dock,
        fromMidGlide: false,
      };
    }
    const cur = _collieShiftCur || 0;
    return { thread: cur, comp: cur, compCenter: cur, dock: 0, fromMidGlide: false };
  }
  function canRunDesktopDrawerGlide(appEl = $("#app")) {
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    return !reduced && isDesktopDrawerViewport() && typeof requestAnimationFrame === "function" && !!appEl;
  }
  function captureDrawerResizeSnapshot(drawerEl) {
    const sideW = currentSideW();
    const sc = view === "collie" ? viewScroller("collie") : null;
    const gutter = scrollerGutterW(sc);
    const lockSnap = sc ? (collieLayoutLock?.snap || captureColliePos(sc)) : null;
    const mineEls = captureVisibleSuperMineEls(sc);
    if (sc && view === "collie") parkOffscreenSuperRows(sc);
    let drawerScroller = null;
    let drawerAtBottom = false;
    if (drawerEl === wdDrawer && wdThreadEl && curWdMode() === "chat") {
      drawerScroller = wdThreadEl;
      drawerAtBottom = (wdThreadEl.scrollHeight - wdThreadEl.scrollTop - wdThreadEl.clientHeight) <= 24;
    }
    return { sideW, gutter, lockSnap, mineEls, drawerScroller, drawerAtBottom };
  }
  function clearDrawerWidenSettle(drawerEl) {
    if (!drawerEl) return;
    if (drawerEl._widenSettleTimer) {
      clearTimeout(drawerEl._widenSettleTimer);
      drawerEl._widenSettleTimer = 0;
    }
    drawerEl.classList?.remove?.("is-widen-settle");
  }
  function preStageDesktopDrawer(appEl, kind, fromW = 0, toW = 0) {
    if (!canRunDesktopDrawerGlide(appEl)) return "";
    if (kind === "open") {
      appEl.style.setProperty("--drawer-stage-w", "0px");
      appEl.classList.add("is-drawer-opening");
      return "is-drawer-opening";
    }
    if (kind === "widen" && Math.max(0, toW - fromW) >= 1) {
      appEl.style.setProperty("--drawer-widen-delta", Math.round(toW - fromW) + "px");
      appEl.classList.add("is-drawer-widening");
      return "is-drawer-widening";
    }
    if (kind === "narrow" && Math.max(0, fromW - toW) >= 1) {
      appEl.classList.add("is-drawer-narrowing");
      return "is-drawer-narrowing";
    }
    return "";
  }
  function clearPreStagedDesktopDrawer(appEl, stageCls) {
    if (!appEl || !stageCls) return;
    appEl.classList.remove(stageCls);
    if (stageCls === "is-drawer-opening") appEl.style.removeProperty("--drawer-stage-w");
    else if (stageCls === "is-drawer-widening" || stageCls === "is-drawer-narrowing") {
      appEl.style.removeProperty("--drawer-widen-delta");
    }
  }
  function runDesktopDrawerGlide(cfg = {}) {
    const {
      kind, drawerEl, fromW = 0, toW = 0, startOffset = 0, targetShift = 0,
      lockSnap: passedSnap = null, resizeSnap = null,
      sideW: passedSideW = -1, gutter: passedGutter = -1, mineEls: passedMineEls = null,
      onDone = null, onPostGlide = null,
    } = cfg;
    const appEl = $("#app");
    const colEl = $("#v-collie");
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced || !isDesktopDrawerViewport() || typeof requestAnimationFrame !== "function" || !appEl) {
      finishDrawerGlide(true);
      clearDrawerWidenSettle(drawerEl);
      clearCollieShiftInline();
      _collieShiftCur = kind === "close" ? targetShift : 0;
      if (onDone) onDone();
      if (onPostGlide) onPostGlide();
      if (_parkedSuperRows.length) flushParkedSuperRows();
      return false;
    }
    finishDrawerGlide(true);
    clearDrawerWidenSettle(drawerEl);
    const glideGen = ++_drawerGlideGen;
    clearCollieShiftInline();
    const isResizeGlide = kind === "widen" || kind === "narrow";
    if (isResizeGlide) {
      const deltaW = kind === "widen" ? Math.max(0, toW - fromW) : Math.max(0, fromW - toW);
      if (deltaW < 1) { if (onDone) onDone(); if (onPostGlide) onPostGlide(); return false; }
      const sc = view === "collie" ? viewScroller("collie") : null;
      const sideW = typeof resizeSnap?.sideW === "number" ? resizeSnap.sideW : (passedSideW >= 0 ? passedSideW : currentSideW());
      const gutter = typeof resizeSnap?.gutter === "number" ? resizeSnap.gutter : (passedGutter >= 0 ? passedGutter : scrollerGutterW(sc));
      const lockSnap = resizeSnap ? (resizeSnap.lockSnap || null) : (sc ? (passedSnap || collieLayoutLock?.snap || captureColliePos(sc)) : null);
      const mineEls = Array.isArray(resizeSnap?.mineEls) ? resizeSnap.mineEls : [];
      const drawerScroller = resizeSnap?.drawerScroller || null;
      const drawerAtBottom = !!resizeSnap?.drawerAtBottom;
      const stageCls = kind === "widen" ? "is-drawer-widening" : "is-drawer-narrowing";
      if (kind === "widen") {
        appEl.style.setProperty("--drawer-widen-delta", Math.round(deltaW) + "px");
      } else {
        appEl.style.removeProperty("--drawer-widen-delta");
      }
      appEl.classList.add(stageCls);
      const canvas = Math.max(480, innerWidth - sideW);
      const colW = currentColW();
      const hasLeftDock = isLeftDockedNotesOpen(colEl);
      const fromMainW = Math.max(320, canvas - fromW);
      const toMainW = Math.max(320, canvas - toW);
      const fromDock = hasLeftDock ? leftNotesDockFootprint(fromMainW, colW) : 0;
      const toDock = hasLeftDock ? leftNotesDockFootprint(toMainW, colW) : 0;
      const tPadMin = hasLeftDock ? NOTES_GUTTER_MIN : 20;
      const cPadMin = hasLeftDock ? 16 : 12;
      const fullT = threadMetrics(canvas, colW, gutter);
      const fromT = threadMetrics(Math.max(240, fromMainW - fromDock), colW, gutter, tPadMin);
      const toT = threadMetrics(Math.max(240, toMainW - toDock), colW, gutter, tPadMin);
      const fullC = composerMetrics(canvas, colW);
      const fromC = composerMetrics(Math.max(240, fromMainW - fromDock), colW, cPadMin);
      const toC = composerMetrics(Math.max(240, toMainW - toDock), colW, cPadMin);
      const basePadLeft = (toDock + toT.padLeft) - fullT.padLeft;
      const baseCompPadLeft = (toDock + toC.padLeft) - fullC.padLeft;
      const chatFrom = (fromDock + fromT.padLeft) - (toDock + toT.padLeft);
      const mineDeltaFrom = fromT.effColW - toT.effColW;
      const threadWidthChanged = Math.abs(mineDeltaFrom) >= 1;
      const compFrom = ((fromDock + fromMainW) - (toDock + toMainW)) / 2;
      const headFrom = fromMainW - toMainW;
      const notesFrom = hasLeftDock ? (fromDock - toDock) : 0;
      const resizeThreadEl = view === "collie" && sc?.style ? sc : null;
      const resizeTodayEl = (view === "collie" && typeof todayViewActive !== "undefined" && todayViewActive && $("#today-pane")?.style)
        ? $("#today-pane")
        : null;
      const resizeProseEl = threadWidthChanged && view === "collie" && $("#super-thread")?.style ? $("#super-thread") : null;
      const resizeNotesEl = (Math.abs(notesFrom) >= 0.5 && view === "collie" && $("#notes-pane")?.style) ? $("#notes-pane") : null;
      const compEl = view === "collie" && $("#super-composer")?.style ? $("#super-composer") : null;
      const headActsEl = view === "collie" ? $("#v-collie .d-head-acts") : null;
      if (resizeNotesEl) resizeNotesEl.style.transition = "none";

      const dur = 300;
      let t0 = 0;
      const state = {
        kind, drawerEl, fromW, toW, curW: fromW,
        curChatX: chatFrom, curCompX: compFrom,
        targetW: toW, basePadLeft, baseCompPadLeft,
      };
      _drawerGlideState = state;
      const applyResizeFrame = (e) => {
        const inv = 1 - e;
        const cx = chatFrom * inv;
        const cpx = compFrom * inv;
        const curW = fromW + (toW - fromW) * e;
        const hx = headFrom * inv;
        state.curW = curW;
        state.curChatX = cx;
        state.curCompX = cpx;
        if (drawerEl?.style) {
          drawerEl.style.transform = "";
          drawerEl.style.clipPath = "";
          drawerEl.style.width = curW.toFixed(2) + "px";
        }
        if (headActsEl?.style) {
          headActsEl.style.transform = `translate3d(${hx.toFixed(2)}px, 0, 0)`;
        }
        if (resizeThreadEl && Math.abs(chatFrom) >= 0.25) {
          resizeThreadEl.style.transform = `translate3d(${cx.toFixed(2)}px, 0, 0)`;
        }
        if (resizeTodayEl && Math.abs(chatFrom) >= 0.25) {
          resizeTodayEl.style.transform = `translate3d(${cx.toFixed(2)}px, 0, 0)`;
        }
        if (resizeNotesEl) {
          resizeNotesEl.style.transform = `translate3d(${(notesFrom * inv).toFixed(2)}px, 0, 0)`;
        }
        if (threadWidthChanged && mineEls.length) {
          const mx = mineDeltaFrom * inv;
          const mtr = `translate3d(${mx.toFixed(2)}px, 0, 0)`;
          for (const m of mineEls) m.style.transform = mtr;
        }
        if (resizeProseEl) {
          const op = Math.min(1, 0.9 + 0.1 * Math.min(1, e * 1.45));
          resizeProseEl.style.opacity = op.toFixed(3);
        }
        if (compEl) {
          compEl.style.transform = `translate3d(${cpx.toFixed(2)}px, 0, 0)`;
        }
      };
      _drawerGlideCleanup = (snap) => {
        appEl.classList.remove(stageCls);
        appEl.style.removeProperty("--drawer-widen-delta");
        if (drawerEl?.style) {
          drawerEl.style.clipPath = "";
          drawerEl.style.transform = "";
          drawerEl.style.width = "";
        }
        if (headActsEl?.style) headActsEl.style.transform = "";
        if (resizeThreadEl) resizeThreadEl.style.transform = "";
        if (resizeTodayEl) resizeTodayEl.style.transform = "";
        if (resizeNotesEl) {
          resizeNotesEl.style.transform = "";
          resizeNotesEl.style.transition = "";
        }
        for (const m of mineEls) m.style.transform = "";
        if (resizeProseEl) resizeProseEl.style.opacity = "";
        if (compEl) {
          compEl.style.transform = "";
          compEl.style.transformOrigin = "";
        }
        if (snap && drawerAtBottom && drawerScroller) {
          markProgrammaticScroll(80);
          drawerScroller.scrollTop = drawerScroller.scrollHeight;
        }
        _collieShiftCur = 0;
        if (snap && onDone) onDone();
        if (collieLayoutLock && (!lockSnap || collieLayoutLock.snap === lockSnap)) {
          cancelCollieLayoutLock();
        }
        if (view === "collie") {
          if (typeof syncCollieTopHeight === "function") syncCollieTopHeight();
          if (typeof syncSuperCompHeight === "function") syncSuperCompHeight();
        }
        flushDeferredToastOffset();
        const runDeferredTail = () => {
          if (_drawerGlideGen !== glideGen || _drawerGlideState) return;
          if (snap && onPostGlide) onPostGlide();
          flushPostGlideRichSync();
          if (view === "collie" && sc) {
            scheduleUnparkSuperRows(sc);
            captureViewScroll("collie", null, navCur);
            updateSuperJump();
          }
          syncCollieResizeBaseline();
          if (activeWorkerKey && curWdMode() === "screen") fitWdTerm();
        };
        if (typeof requestAnimationFrame === "function") {
          requestAnimationFrame(() => {
            if (_drawerGlideGen !== glideGen || _drawerGlideState) return;
            deferIdle(runDeferredTail);
          });
        } else {
          runDeferredTail();
        }
      };

      applyResizeFrame(0);
      if (threadWidthChanged && view === "collie" && sc && lockSnap) {
        if (!lockSnap.atBottom) ScrollController.releaseBottomStick({ cancelRAF: true });
        applyColliePos(sc, lockSnap);
      }
      let sync = true;
      const step = (now) => {
        if (sync) { finishDrawerGlide(true); return; }
        if (!t0) t0 = now - 12;
        const p = Math.min(1, Math.max(0, (now - t0) / dur));
        if (p >= 1) { finishDrawerGlide(true); return; }
        applyResizeFrame(easeOutDrawerResize(p));
        _drawerGlideRAF = requestAnimationFrame(step);
      };
      _drawerGlideRAF = requestAnimationFrame(step);
      sync = false;
      if (!_drawerGlideState) return false;
      _drawerGlideFallbackTimer = setTimeout(() => {
        if (_drawerGlideState === state) finishDrawerGlide(true);
      }, dur + 90);
      return true;
    }

    if (kind === "open") {
      appEl.style.setProperty("--drawer-stage-w", "0px");
      appEl.classList.add("is-drawer-opening");
    }
    const toSideW = resolvedPostSideW(passedSideW);
    const fromSideW = passedSideW >= 0 ? passedSideW : toSideW;
    const fromCanvas = Math.max(480, innerWidth - fromSideW);
    const canvas = Math.max(480, innerWidth - toSideW);
    const sc = view === "collie" ? viewScroller("collie") : null;
    const gutter = passedGutter >= 0 ? passedGutter : scrollerGutterW(sc);
    const colW = currentColW();
    const lockSnap = sc ? (passedSnap || collieLayoutLock?.snap || captureColliePos(sc)) : null;
    const superThreadEl = view === "collie" ? $("#super-thread") : null;
    const superWorkingEl = view === "collie" ? $("#super-working") : null;
    const todayActiveGlide = typeof todayViewActive !== "undefined" && !!todayViewActive;
    const todayPaneGlideEl = (view === "collie" && todayActiveGlide) ? $("#today-pane") : null;
    const todayShiftEls = todayPaneGlideEl
      ? [todayPaneGlideEl.querySelector?.(".td-head"), $("#td-body")].filter((e) => e?.style)
      : [];
    const threadEls = view === "collie"
      ? [superThreadEl, superWorkingEl, ...todayShiftEls].filter((e) => e?.style)
      : [];
    const compEl = view === "collie" && $("#super-composer")?.style ? $("#super-composer") : null;
    const headActsEl = view === "collie" ? $("#v-collie .d-head-acts") : null;
    const sideEl = $(".side");
    const canGlideSide = !!(sideEl && innerWidth > 1000 && !isOverlaySidebarViewport() && Math.abs(fromSideW - toSideW) > 1);
    const sideGlideDir = canGlideSide ? (toSideW < fromSideW ? "close" : "open") : "";
    const sideAnimW = sideGlideDir === "close" ? fromSideW : (sideGlideDir === "open" ? toSideW : 0);
    const sideDeltaW = sideGlideDir ? Math.max(0, sideAnimW - SIDE_RAIL_W) : 0;
    const sideFullEl = sideGlideDir ? sideEl.querySelector?.(".side-full") : null;
    const sideRailEl = sideGlideDir ? sideEl.querySelector?.(".side-rail") : null;
    const headTitleEl = (sideGlideDir && view === "collie") ? $("#v-collie .d-head .d-title") : null;
    const startThreadOff = (startOffset && typeof startOffset === "object") ? (startOffset.thread || 0) : (typeof startOffset === "number" ? startOffset : 0);
    const startCompOff = (startOffset && typeof startOffset === "object") ? (startOffset.comp ?? startThreadOff) : startThreadOff;
    const startCompCenter = (startOffset && typeof startOffset === "object" && typeof startOffset.compCenter === "number") ? startOffset.compCenter : null;
    const startFromMidGlide = !!(startOffset && typeof startOffset === "object" && startOffset.fromMidGlide);
    const hasExplicitStart = (startOffset && typeof startOffset === "object") || typeof startOffset === "number";
    let chatFrom = 0, chatTo = 0, compFrom = 0, compTo = 0, drawerFrom = 0, drawerTo = 0;
    let closeMineEls = [];
    let closeMineDelta = 0;
    let stageCls = "";
    let fadeDrawer = false;
    let moveDrawer = false;
    let basePadLeft = null;
    let baseCompPadLeft = null;
    let useColCap = false;
    let threadWidthChanged = false;
    const applyColCap = (capColW, capCompW) => {
      if (!colEl?.style || view !== "collie") return;
      useColCap = true;
      const capStr = (Math.round(capColW * 100) / 100) + "px";
      const compStr = (Math.round(capCompW * 100) / 100) + "px";
      colEl.style.setProperty("--drawer-col-cap", capStr);
      colEl.style.setProperty("--drawer-comp-w", compStr);
      if (superThreadEl?.style) superThreadEl.style.setProperty("--drawer-col-cap", capStr);
      if (superWorkingEl?.style) superWorkingEl.style.setProperty("--drawer-col-cap", capStr);
      if (todayPaneGlideEl?.style) todayPaneGlideEl.style.setProperty("--drawer-col-cap", capStr);
      if (compEl?.style) compEl.style.setProperty("--drawer-comp-w", compStr);
      colEl.classList.add("has-drawer-col-cap");
    };
    const clearColCap = () => {
      if (!useColCap || !colEl?.style) return;
      useColCap = false;
      colEl.classList.remove("has-drawer-col-cap");
      colEl.style.removeProperty("--drawer-col-cap");
      colEl.style.removeProperty("--drawer-comp-w");
      if (superThreadEl?.style) superThreadEl.style.removeProperty("--drawer-col-cap");
      if (superWorkingEl?.style) superWorkingEl.style.removeProperty("--drawer-col-cap");
      if (todayPaneGlideEl?.style) todayPaneGlideEl.style.removeProperty("--drawer-col-cap");
      if (compEl?.style) compEl.style.removeProperty("--drawer-comp-w");
    };
    if (kind === "open") {
      stageCls = "is-drawer-opening";
      moveDrawer = true;
      const effToW = (toSideW !== fromSideW && _lastDrawerW > 0) ? _lastDrawerW : toW;
      appEl.style.setProperty("--drawer-stage-w", "0px");
      appEl.classList.add(stageCls);
      if (drawerEl?.style) drawerEl.style.width = Math.round(effToW) + "px";
      if (view === "collie" && typeof syncCollieTopThreadClearance === "function") syncCollieTopThreadClearance(effToW);
      const targetMainW = Math.max(320, canvas - effToW);
      const hasLeftDock = isLeftDockedNotesOpen(colEl);
      const dock = hasLeftDock ? leftNotesDockFootprint(targetMainW, colW) : 0;
      const tPadMin = hasLeftDock ? NOTES_GUTTER_MIN : 20;
      const cPadMin = hasLeftDock ? 16 : 12;
      const availCanvas = Math.max(240, canvas - dock);
      const fromT = threadMetrics(fromCanvas, colW, gutter);
      const startT = threadMetrics(canvas, colW, gutter);
      const targetT = threadMetrics(Math.max(240, targetMainW - dock), colW, gutter, tPadMin);
      const fromC = composerMetrics(fromCanvas, colW);
      const startC = composerMetrics(canvas, colW);
      const targetC = composerMetrics(Math.max(240, targetMainW - dock), colW, cPadMin);
      const colWidthShrank = targetT.effColW < fromT.effColW - 0.5;
      const needCap = colWidthShrank || targetC.effCompW < fromC.effCompW - 0.5;
      threadWidthChanged = colWidthShrank;
      const startVisThreadX = fromSideW + fromT.padLeft + startThreadOff;
      const startVisCompX = fromSideW + fromC.padLeft + startCompOff;
      if (needCap) {
        applyColCap(targetT.effColW, targetC.effCompW);
        const capTPadLeft = dock + threadMetrics(availCanvas, targetT.effColW, gutter, tPadMin).padLeft;
        const capCPadLeft = dock + Math.max(cPadMin, (availCanvas - targetC.effCompW) / 2);
        basePadLeft = capTPadLeft - startT.padLeft;
        baseCompPadLeft = capCPadLeft - startC.padLeft;
        chatFrom = startVisThreadX - (toSideW + capTPadLeft);
        chatTo = (dock + targetT.padLeft) - capTPadLeft;
        compFrom = startVisCompX - (toSideW + capCPadLeft);
        compTo = (dock + targetC.padLeft) - capCPadLeft;
      } else {
        basePadLeft = 0;
        baseCompPadLeft = 0;
        const baseTPadLeft = hasLeftDock ? (dock + threadMetrics(availCanvas, colW, gutter, tPadMin).padLeft) : startT.padLeft;
        const baseCPadLeft = hasLeftDock ? (dock + composerMetrics(availCanvas, colW, cPadMin).padLeft) : startC.padLeft;
        chatFrom = startVisThreadX - (toSideW + baseTPadLeft);
        chatTo = (dock + targetT.padLeft) - baseTPadLeft;
        compFrom = startVisCompX - (toSideW + baseCPadLeft);
        compTo = (dock + targetC.padLeft) - baseCPadLeft;
      }
      drawerFrom = effToW;
      drawerTo = 0;
    } else if (kind === "close") {
      fadeDrawer = true;
      moveDrawer = true;
      const startDock = (startOffset && typeof startOffset === "object" && typeof startOffset.dock === "number") ? startOffset.dock : 0;
      const startMainW = Math.max(320, fromCanvas - fromW);
      const startAvailW = Math.max(240, startMainW - startDock);
      const startT = threadMetrics(startAvailW, colW, gutter, startDock > 0 ? NOTES_GUTTER_MIN : 20);
      const targetT = threadMetrics(canvas, colW, gutter);
      const startC = composerMetrics(startAvailW, colW, startDock > 0 ? 16 : 12);
      const targetC = composerMetrics(canvas, colW);
      const sideDelta = fromSideW - toSideW;
      let effStartT, effStartC, effStartCompCenter;
      if (hasExplicitStart && sideDelta === 0) {
        effStartT = startThreadOff;
        effStartC = startCompOff;
        effStartCompCenter = startCompCenter;
      } else if (startFromMidGlide) {
        effStartT = startThreadOff + sideDelta;
        effStartC = startCompOff + sideDelta;
        effStartCompCenter = startCompCenter != null ? (startCompCenter + sideDelta) : null;
      } else {
        effStartT = (fromSideW + startDock + startT.padLeft) - (toSideW + targetT.padLeft);
        effStartC = (fromSideW + startDock + startC.padLeft) - (toSideW + targetC.padLeft);
        effStartCompCenter = (fromSideW + startDock + startAvailW / 2) - (toSideW + canvas / 2);
      }
      const widthGrew = startT.effColW < targetT.effColW - 0.5;
      threadWidthChanged = widthGrew;
      basePadLeft = 0;
      baseCompPadLeft = 0;
      chatFrom = effStartT;
      chatTo = targetShift;
      if (widthGrew && !startFromMidGlide) {
        closeMineDelta = startT.effColW - targetT.effColW;
        closeMineEls = Array.isArray(passedMineEls) ? passedMineEls : [];
      }
      if (!startFromMidGlide && compEl && Math.abs(startC.effCompW - targetC.effCompW) >= 0.5 && targetC.effCompW > 0) {
        compFrom = effStartCompCenter != null ? effStartCompCenter : ((startMainW - canvas) / 2);
        compTo = targetShift;
      } else {
        compFrom = effStartC;
        compTo = targetShift;
      }
      drawerFrom = 0;
      drawerTo = Math.max(0, fromW);
    } else {
      if (onDone) onDone();
      if (onPostGlide) onPostGlide();
      return false;
    }

    const dur = 240;
    let t0 = 0;
    const state = {
      kind, drawerEl, fromW, toW,
      curChatX: chatFrom, curCompX: compFrom, curDrawerX: drawerFrom,
      targetW: toW, basePadLeft, baseCompPadLeft,
    };
    _drawerGlideState = state;
    const applyFrame = (cx, cpx, dx, op, eVal = 0) => {
      state.curChatX = cx;
      state.curCompX = cpx;
      state.curDrawerX = dx;
      if (threadEls.length) {
        const ctr = `translate3d(${cx.toFixed(2)}px, 0, 0)`;
        for (const el of threadEls) el.style.transform = ctr;
      }
      if (closeMineEls.length && closeMineDelta) {
        const mx = closeMineDelta * (1 - eVal);
        const mtr = `translate3d(${mx.toFixed(2)}px, 0, 0)`;
        for (let i = 0; i < closeMineEls.length; i++) closeMineEls[i].style.transform = mtr;
      }
      if (compEl) {
        compEl.style.transform = `translate3d(${cpx.toFixed(2)}px, 0, 0)`;
      }
      if (headActsEl?.style) {
        if (stageCls === "is-drawer-opening") headActsEl.style.transform = `translate3d(${dx.toFixed(2)}px, 0, 0)`;
        else if (fadeDrawer) headActsEl.style.transform = `translate3d(${(dx - fromW).toFixed(2)}px, 0, 0)`;
      }
      if (drawerEl?.style && moveDrawer) {
        drawerEl.style.transform = `translate3d(${dx.toFixed(2)}px, 0, 0)`;
        if (fadeDrawer) drawerEl.style.opacity = op.toFixed(3);
      }
      if (sideGlideDir) {
        const sx = sideGlideDir === "close" ? (-sideDeltaW * eVal) : (-sideDeltaW * (1 - eVal));
        const counterX = (-sx).toFixed(2);
        sideEl.style.transform = `translate3d(${sx.toFixed(2)}px, 0, 0)`;
        if (sideFullEl?.style) {
          sideFullEl.style.transform = `translate3d(${counterX}px, 0, 0)`;
          const fullOp = sideGlideDir === "close" ? Math.max(0, 1 - eVal * 2.15) : Math.min(1, 0.2 + eVal * 1.55);
          sideFullEl.style.opacity = fullOp.toFixed(3);
        }
        if (sideRailEl?.style) {
          sideRailEl.style.transform = `translate3d(${counterX}px, 0, 0)`;
          const railOp = sideGlideDir === "close" ? Math.min(1, 0.38 + eVal * 1.35) : Math.max(0, 1 - eVal * 2.2);
          sideRailEl.style.opacity = railOp.toFixed(3);
        }
        if (headTitleEl?.style) {
          const hOff = sideGlideDir === "close" ? Math.max(0, sideDeltaW + sx) : sx;
          headTitleEl.style.transform = `translate3d(${hOff.toFixed(2)}px, 0, 0)`;
        }
      }
    };
    _drawerGlideCleanup = (snap) => {
      colEl?.classList?.remove("is-collie-gliding");
      clearColCap();
      if (sideGlideDir === "close") {
        sideEl.classList.remove("is-side-closing");
        sideEl.style.transform = "";
        sideEl.style.removeProperty("--side-anim-w");
      } else if (sideGlideDir === "open") {
        appEl.classList.remove("is-side-opening");
        sideEl.style.transform = "";
        sideEl.style.removeProperty("--side-anim-w");
      }
      if (sideFullEl?.style) { sideFullEl.style.transform = ""; sideFullEl.style.opacity = ""; }
      if (sideRailEl?.style) { sideRailEl.style.transform = ""; sideRailEl.style.opacity = ""; }
      if (headTitleEl?.style) headTitleEl.style.transform = "";
      if (stageCls) {
        appEl.classList.remove(stageCls);
        appEl.style.removeProperty("--drawer-stage-w");
        if (typeof syncCollieTopThreadClearance === "function") syncCollieTopThreadClearance(0);
      }
      if (headActsEl?.style) headActsEl.style.transform = "";
      if (drawerEl?.style) {
        drawerEl.style.transform = "";
        if (stageCls) drawerEl.style.width = "";
        if (fadeDrawer) drawerEl.style.opacity = "";
      }
      for (const el of threadEls) el.style.transform = "";
      for (let i = 0; i < closeMineEls.length; i++) closeMineEls[i].style.transform = "";
      if (compEl) {
        compEl.style.transform = "";
      }
      _collieShiftCur = kind === "close" ? targetShift : 0;
      if (snap && onDone) onDone();
      if (snap && threadWidthChanged && view === "collie" && sc && lockSnap) {
        markProgrammaticScroll(120);
        applyColliePos(sc, lockSnap);
      }
      if (collieLayoutLock && (!lockSnap || collieLayoutLock.snap === lockSnap)) {
        cancelCollieLayoutLock();
      }
      if (view === "collie") {
        if (typeof syncCollieTopHeight === "function") syncCollieTopHeight();
        if (typeof syncSuperCompHeight === "function") syncSuperCompHeight();
      }
      flushDeferredToastOffset();
      const runDeferredTail = () => {
        if (_drawerGlideGen !== glideGen || _drawerGlideState) return;
        if (snap && onPostGlide) onPostGlide();
        flushPostGlideRichSync();
        if (view === "collie" && sc) {
          scheduleUnparkSuperRows(sc);
          captureViewScroll("collie", null, navCur);
          updateSuperJump();
        }
        syncCollieResizeBaseline();
        if (activeWorkerKey && curWdMode() === "screen") fitWdTerm();
      };
      if (typeof requestAnimationFrame === "function") {
        requestAnimationFrame(() => {
          if (_drawerGlideGen !== glideGen || _drawerGlideState) return;
          deferIdle(runDeferredTail);
        });
      } else {
        runDeferredTail();
      }
    };

    if (sideGlideDir === "close") {
      sideEl.style.setProperty("--side-anim-w", sideAnimW + "px");
      sideEl.classList.add("is-side-closing");
    } else if (sideGlideDir === "open") {
      sideEl.style.setProperty("--side-anim-w", sideAnimW + "px");
      appEl.classList.add("is-side-opening");
    }
    if (threadEls.length) colEl?.classList?.add("is-collie-gliding");
    applyFrame(chatFrom, compFrom, drawerFrom, 1, 0);
    if (threadWidthChanged && view === "collie" && sc && lockSnap) {
      applyColliePos(sc, lockSnap);
    }
    const isCloseGlide = kind === "close";
    let sync = true;
    const step = (now) => {
      if (sync) {
        finishDrawerGlide(true);
        return;
      }
      if (!t0) t0 = now - (isCloseGlide ? 8 : 16.67);
      const p = Math.min(1, Math.max(0, (now - t0) / dur));
      const e = isCloseGlide ? easeOutSheetClose(p) : easeOutSilk(p);
      const cx = chatFrom + (chatTo - chatFrom) * e;
      const cpx = compFrom + (compTo - compFrom) * e;
      const dx = drawerFrom + (drawerTo - drawerFrom) * e;
      const op = fadeDrawer ? Math.max(0, 1 - Math.pow(p, 1.15)) : 1;
      if (p >= 1) {
        finishDrawerGlide(true);
        return;
      }
      applyFrame(cx, cpx, dx, op, e);
      _drawerGlideRAF = requestAnimationFrame(step);
    };
    _drawerGlideRAF = requestAnimationFrame(step);
    sync = false;
    if (!_drawerGlideState) return false;
    _drawerGlideFallbackTimer = setTimeout(() => {
      if (_drawerGlideState === state) finishDrawerGlide(true);
    }, dur + 90);
    return true;
  }

  function clearSheetWillChange(el) {
    if (!el) return;
    clearTimeout(el._wcTimer);
    el._wcTimer = 0;
    if (el._wcOnEnd) {
      el.removeEventListener("transitionend", el._wcOnEnd);
      el.removeEventListener("transitioncancel", el._wcOnEnd);
      el._wcOnEnd = null;
    }
    if (el.style) el.style.willChange = "";
  }
  function promoteSheetWillChange(el, prop = "transform", settleMs = 0) {
    if (!el?.style) return;
    clearTimeout(el._wcTimer);
    el._wcTimer = 0;
    if (el._wcOnEnd) {
      el.removeEventListener("transitionend", el._wcOnEnd);
      el.removeEventListener("transitioncancel", el._wcOnEnd);
      el._wcOnEnd = null;
    }
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced) {
      el.style.willChange = "";
      return;
    }
    el.style.willChange = prop;
    if (settleMs > 0) {
      const done = (ev) => {
        if (ev && ev.target !== el) return;
        if (ev && ev.propertyName && ev.propertyName !== prop) return;
        clearSheetWillChange(el);
      };
      el._wcOnEnd = done;
      el.addEventListener("transitionend", done);
      el.addEventListener("transitioncancel", done);
      el._wcTimer = setTimeout(done, settleMs);
    }
  }

