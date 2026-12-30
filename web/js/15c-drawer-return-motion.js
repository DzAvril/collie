  const DRAWER_HISTORY_MAX_W = 1000;
  const isDrawerHistorySyncEnabled = () => innerWidth <= DRAWER_HISTORY_MAX_W;
  const DRAWER_RETURN_LABELS = {
    notes: "小本本",
    worker: "任务",
    "mob-drawer": "导航",
  };
  const DRAWER_KIND_RANK = { notes: 0, "mob-drawer": 0, worker: 1 };
  let drawerReturnStack = [];
  let drawerHistoryGen = 0;
  let drawerHistorySyncActive = isDrawerHistorySyncEnabled();
  let _pendingDrawerUnwind = 0;
  let _pendingDrawerUnwindTimer = 0;
  let _notesReturnAnimTimer = 0;

  function drawerReturnMeta(entry) {
    const kind = DRAWER_KIND_RANK[entry?.kind] !== undefined ? entry.kind : "notes";
    const label = kind === "worker"
      ? tx("drawer.returnWorker", DRAWER_RETURN_LABELS.worker)
      : kind === "mob-drawer"
        ? tx("drawer.returnNav", DRAWER_RETURN_LABELS["mob-drawer"])
        : tx("drawer.returnNotes", DRAWER_RETURN_LABELS.notes);
    const ariaLabel = tx("drawer.returnTo", "返回{label}", { label });
    return { kind, label, ariaLabel, title: ariaLabel };
  }
  function peekDrawerReturn() {
    return drawerReturnStack.length ? drawerReturnStack[drawerReturnStack.length - 1] : null;
  }
  function captureNotesReturnTo() {
    if (!notesOpen || isWideNotesViewport()) return null;
    return {
      kind: "notes",
      tab: normalizeNotesTab(sidePaneActiveMode),
      scrollTop: npBodyEl ? Math.max(0, Math.round(npBodyEl.scrollTop || 0)) : 0,
    };
  }
  function captureWorkerReturnTo() {
    if (!activeWorkerKey) return null;
    return {
      kind: "worker",
      key: activeWorkerKey,
      worker: wdWorkerName || "",
      paneId: wdPaneId || "",
      histId: wdHistId || "",
      ...(wdArchiveOnly ? { archiveOnly: true } : {}),
      fromThreadRoot: wdFromThread || "",
      title: wdTaskTitle || "",
      note: wdTaskNote || "",
      scrollTop: wdThreadEl ? Math.max(0, Math.round(wdThreadEl.scrollTop || 0)) : 0,
    };
  }
  function totalDrawerReturnDepth() {
    return drawerReturnStack.length + (isDrawerHistorySyncEnabled() ? fileNavStack.length : 0);
  }
  function popFileNavStack(opts = {}) {
    if (!fileNavStack.length) return false;
    const fromHistory = !!opts.fromHistory;
    const targetFileDepth = typeof opts.targetDepth === "number"
      ? Math.max(0, Math.min(opts.targetDepth - drawerReturnStack.length, fileNavStack.length - 1))
      : fileNavStack.length - 1;
    let entry = null;
    while (fileNavStack.length > targetFileDepth) {
      entry = fileNavStack.pop();
    }
    if (!entry) return false;
    if (!fromHistory && isDrawerHistorySyncEnabled()) {
      unwindDrawerHistoryTo(totalDrawerReturnDepth());
    }
    openFile(entry.reqPath || entry.path, {
      restoringFileNav: true,
      preserveReturnStack: true,
      machine: entry.machine || "",
      restoreScrollTop: Math.max(0, Number(entry.scrollTop) || 0),
      restoreScrollLeft: Math.max(0, Number(entry.scrollLeft) || 0),
      restoreCsvMode: entry.csvMode || "",
      restoreCsvPage: Math.max(0, Number(entry.csvPage) || 0),
    });
    return true;
  }
  function syncDrawerBackButtons() {
    const top = peekDrawerReturn();
    const meta = top ? drawerReturnMeta(top) : null;
    const activeKind = activeWorkerKey ? "worker"
      : ($("#app")?.classList?.contains("has-file") ? "file" : "");
    for (const [kind, btnId, lblId] of [
      ["file", "#fv-return", "#fv-return-label"],
      ["worker", "#wd-return", "#wd-return-label"],
    ]) {
      const btn = $(btnId);
      if (!btn) continue;
      if (kind === "file" && activeKind === "file" && fileNavStack.length > 0) {
        const prev = fileNavStack[fileNavStack.length - 1];
        const prevName = prev?.name || cleanAttachName(prev?.path || prev?.reqPath || "");
        const aria = prevName ? tx("file.navBackTo", "返回 {name}", { name: prevName }) : tx("file.navBack");
        if (btn.hidden) btn.hidden = false;
        btn.classList?.add("is-file-nav");
        btn.parentElement?.classList?.add("has-back");
        btn.dataset.returnKind = "file";
        btn.setAttribute("aria-label", aria);
        btn.title = aria;
        const lbl = $(lblId);
        if (lbl) lbl.textContent = prevName || tx("common.back", "返回");
        continue;
      }
      if (kind === "file") btn.classList?.remove("is-file-nav");
      const redundantNotesBack = meta?.kind === "notes" && notesOpen && isWideNotesViewport();
      const show = !!(meta && !redundantNotesBack && activeKind === kind && meta.kind !== kind);
      if (btn.hidden !== !show) btn.hidden = !show;
      btn.parentElement?.classList?.toggle("has-back", show);
      if (show) {
        btn.dataset.returnKind = meta.kind;
        btn.setAttribute("aria-label", meta.ariaLabel);
        btn.title = meta.title;
        const lbl = $(lblId);
        if (lbl) lbl.textContent = meta.label;
      } else {
        delete btn.dataset.returnKind;
      }
    }
  }
  function currentDrawerHistoryDepth() {
    if (!drawerHistoryGen) return 0;
    const st = history.state;
    if (st && st.collieDrawerGen === drawerHistoryGen) {
      return Math.max(0, Number(st.collieDrawerDepth) || 0);
    }
    return 0;
  }
  function pushDrawerHistoryDepth(depth) {
    if (depth <= 0 || typeof history?.pushState !== "function") return;
    if (!isDrawerHistorySyncEnabled()) return;
    if (!drawerHistoryGen || depth === 1) drawerHistoryGen++;
    try {
      const base = history.state && typeof history.state === "object" ? history.state : {};
      const nextState = { ...base, collieIdx: navCur, collieDrawerGen: drawerHistoryGen, collieDrawerDepth: depth };
      if (base.collieDrawerGen === drawerHistoryGen && Number(base.collieDrawerDepth) === depth) {
        history.replaceState(nextState, "", location.href);
      } else {
        history.pushState(nextState, "", location.href);
      }
    } catch {}
  }
  function unwindDrawerHistoryTo(targetDepth) {
    const curDepth = currentDrawerHistoryDepth();
    const delta = curDepth - Math.max(0, targetDepth);
    if (delta <= 0) return;
    _pendingDrawerUnwind++;
    clearTimeout(_pendingDrawerUnwindTimer);
    _pendingDrawerUnwindTimer = setTimeout(() => { _pendingDrawerUnwind = 0; _pendingDrawerUnwindTimer = 0; }, 160);
    try {
      if (delta === 1 && typeof history.back === "function") history.back();
      else if (typeof history.go === "function") history.go(-delta);
      else if (typeof history.back === "function") history.back();
    } catch {
      _pendingDrawerUnwind = Math.max(0, _pendingDrawerUnwind - 1);
    }
  }
  function clearDrawerReturnStack(opts = {}) {
    const hadStack = drawerReturnStack.length > 0;
    drawerReturnStack = [];
    if (opts.syncHistory) {
      unwindDrawerHistoryTo(0);
    } else if (hadStack || currentDrawerHistoryDepth() > 0) {
      drawerHistoryGen++;
    }
    syncDrawerBackButtons();
  }
  function trimDrawerReturnToKind(keepKind) {
    const prevLen = drawerReturnStack.length;
    drawerReturnStack = drawerReturnStack.filter((e) => e.kind === keepKind);
    if (drawerReturnStack.length < prevLen && isDrawerHistorySyncEnabled()) {
      unwindDrawerHistoryTo(drawerReturnStack.length);
    }
    syncDrawerBackButtons();
  }
  function pushDrawerReturn(entry) {
    if (!entry) return false;
    const rank = DRAWER_KIND_RANK[entry.kind];
    if (rank === undefined) return false;
    drawerReturnStack = drawerReturnStack
      .filter((e) => (DRAWER_KIND_RANK[e.kind] ?? -1) < rank)
      .concat([entry]);
    pushDrawerHistoryDepth(drawerReturnStack.length);
    return true;
  }
  function applyDrawerReturnOnOpen(opts = {}) {
    if (opts.restoring) return;
    if (opts.returnTo) {
      pushDrawerReturn(opts.returnTo);
    } else if (!opts.preserveReturnStack) {
      if (drawerReturnStack.length) clearDrawerReturnStack({ syncHistory: false });
    }
  }
  function holdScrimImmediate(scrimEl) {
    if (!scrimEl) return;
    scrimEl.classList.add("is-scrim-hold");
    const release = () => scrimEl.classList.remove("is-scrim-hold");
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => requestAnimationFrame(release));
    } else {
      release();
    }
  }
  function clearMobileSheetSwap(drawerEl) {
    if (!drawerEl) return;
    clearTimeout(drawerEl._sdSwapTimer);
    drawerEl._sdSwapTimer = 0;
    drawerEl.classList.remove("is-drill-in", "is-return-in");
  }
  function playMobileSheetSwap(drawerEl, dir) {
    if (!drawerEl || isDesktopDrawerViewport()) return;
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced) return;
    const cls = dir === "return" ? "is-return-in" : "is-drill-in";
    clearMobileSheetSwap(drawerEl);
    drawerEl.classList.add(cls);
    drawerEl._sdSwapTimer = setTimeout(() => {
      drawerEl._sdSwapTimer = 0;
      drawerEl.classList.remove(cls);
    }, 220);
  }
  function restoreDrawerReturnEntry(entry) {
    if (!entry) return false;
    if (entry.kind === "notes") {
      const targetTab = normalizeNotesTab(entry.tab);
      sidePaneActiveMode = targetTab;
      DrawerShell.setNotesOverlay(targetTab);
      if (targetTab === "threads") {
        const entries = allKnownEntries();
        renderCollieThreadsMenu(computeReplyThreads(entries), entries);
      }
      holdScrimImmediate(notesScrim);
      clearMobileSheetSwap(notesPane);
      const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
      if (!reduced && notesPane) {
        notesPane.classList.add("is-return-in");
        clearTimeout(_notesReturnAnimTimer);
        _notesReturnAnimTimer = setTimeout(() => {
          _notesReturnAnimTimer = 0;
          notesPane.classList.remove("is-return-in");
        }, 220);
      }
      syncNotebookVisibility({ immediate: reduced });
      const targetScrollTop = Math.max(0, Number(entry.scrollTop) || 0);
      const restoreScroll = () => {
        if (npBodyEl && notesOpen) npBodyEl.scrollTop = targetScrollTop;
      };
      if (typeof requestAnimationFrame === "function") requestAnimationFrame(restoreScroll);
      else restoreScroll();
      syncDrawerBackButtons();
      return true;
    }
    if (entry.kind === "mob-drawer") {
      if (typeof setMobileDrawerOpen === "function" && narrow()) {
        setMobileDrawerOpen(true, {
          keepScroll: true,
          ...(typeof entry.scrollTop === "number" ? { scrollTop: entry.scrollTop } : null),
          immediate: true,
          skipHistory: true,
        });
      }
      syncDrawerBackButtons();
      return true;
    }
    if (entry.kind === "worker") {
      openWorkerDrawer({
        worker: entry.worker || "",
        paneId: entry.paneId || "",
        histId: entry.histId || "",
        archiveOnly: !!entry.archiveOnly,
        fromThreadRoot: entry.fromThreadRoot || "",
        title: entry.title || "",
        note: entry.note || "",
        restoring: true,
        restoreScrollTop: Math.max(0, Number(entry.scrollTop) || 0),
      });
      return !!activeWorkerKey;
    }
    return false;
  }
  function popDrawerReturnStack(opts = {}) {
    if (!drawerReturnStack.length) return false;
    const fromHistory = !!opts.fromHistory;
    const targetDepth = typeof opts.targetDepth === "number"
      ? Math.max(0, Math.min(opts.targetDepth, drawerReturnStack.length - 1))
      : drawerReturnStack.length - 1;
    let entry = null;
    while (drawerReturnStack.length > targetDepth) {
      entry = drawerReturnStack.pop();
    }
    const appEl = $("#app");
    if (entry?.kind === "notes" && isWideNotesViewport() && !opts.immediate) {
      const targetTab = normalizeNotesTab(entry.tab);
      sidePaneActiveMode = targetTab;
      if (sidePanePref !== targetTab) sidePanePref = targetTab;
      if (targetTab === "threads") {
        const entries = allKnownEntries();
        renderCollieThreadsMenu(computeReplyThreads(entries), entries);
      }
      const hadFile = !!appEl?.classList?.contains("has-file");
      const hadWorker = !!activeWorkerKey;
      if (!fromHistory && isDrawerHistorySyncEnabled()) unwindDrawerHistoryTo(drawerReturnStack.length);
      if (hadWorker) closeWorkerDrawer({ skipReturnPop: true });
      else if (hadFile) closeFilePane({ skipReturnPop: true });
      else syncNotebookVisibility({ immediate: false });
      const targetScrollTop = Math.max(0, Number(entry.scrollTop) || 0);
      const restoreScroll = () => {
        if (npBodyEl && notesOpen) npBodyEl.scrollTop = targetScrollTop;
      };
      restoreScroll();
      if (typeof requestAnimationFrame === "function") requestAnimationFrame(restoreScroll);
      syncDrawerBackButtons();
      return true;
    }
    DrawerShell.closeRightDrawersForSwitch();
    if (!fromHistory && isDrawerHistorySyncEnabled()) unwindDrawerHistoryTo(drawerReturnStack.length);
    while (entry) {
      if (restoreDrawerReturnEntry(entry)) return true;
      entry = drawerReturnStack.pop() || null;
      if (!fromHistory && entry && isDrawerHistorySyncEnabled()) unwindDrawerHistoryTo(drawerReturnStack.length);
    }
    syncAppDrawerClasses();
    syncNotebookVisibility({ immediate: true });
    syncDrawerBackButtons();
    return false;
  }
  function shouldHandleDrawerPopFirst() {
    return _pendingDrawerUnwind > 0 || (isDrawerHistorySyncEnabled() && totalDrawerReturnDepth() > 0);
  }
  function handleDrawerPopState() {
    if (_pendingDrawerUnwind > 0) {
      _pendingDrawerUnwind--;
      if (_pendingDrawerUnwind === 0) {
        clearTimeout(_pendingDrawerUnwindTimer);
        _pendingDrawerUnwindTimer = 0;
      }
      return view === "collie" && (location.hash === "#/collie" || location.hash.startsWith("#/collie?"));
    }
    const totalDepth = totalDrawerReturnDepth();
    // Wide viewports never created synthetic drawer history entries, so let
    // the popstate fall through to the normal hash router (desktop Back).
    if (!isDrawerHistorySyncEnabled() || totalDepth <= 0) return false;
    if (view === "collie" && location.hash !== "#/collie" && !location.hash.startsWith("#/collie?")) {
      fileNavStack = [];
      clearDrawerReturnStack({ syncHistory: false });
      return false;
    }
    const targetDepth = currentDrawerHistoryDepth();
    if (targetDepth < totalDepth) {
      if (fileNavStack.length > 0 && targetDepth >= drawerReturnStack.length) {
        popFileNavStack({ fromHistory: true, targetDepth });
        return true;
      }
      fileNavStack = [];
      if (drawerReturnStack.length > 0) {
        popDrawerReturnStack({ fromHistory: true, targetDepth });
      } else {
        syncDrawerBackButtons();
      }
      return true;
    }
    return false;
  }
  for (const id of ["#fv-return", "#wd-return"]) {
    $(id)?.addEventListener("click", (e) => {
      e.preventDefault();
      e.stopPropagation();
      if (id === "#fv-return" && popFileNavStack()) return;
      popDrawerReturnStack();
    });
  }

  function computeSheetDismissPhysics(releaseVel, currentOffset, totalDist) {
    const MIN_MS = 90;
    const MAX_MS = 210;
    const BASE_MS = 200;
    const total = Math.max(120, Number(totalDist) || 600);
    const offset = Math.max(0, Math.min(total, Number(currentOffset) || 0));
    const remainingPx = Math.max(0, total - offset);
    const velocity = Math.max(0, Number(releaseVel) || 0);
    // Uniform-acceleration exit kinematics: s(t) = v*t + 0.5*a*t^2 with a = 2*total / BASE_MS^2.
    // Preserves ~200ms from rest over full travel, shortens naturally with remainingPx^0.5 when
    // dragged past halfway, and shortens further for fast flicks, clamped safely to [90, 210]ms.
    const accel = (2 * total) / (BASE_MS * BASE_MS);
    const rawMs = remainingPx <= 1
      ? MIN_MS
      : (-velocity + Math.sqrt(velocity * velocity + 2 * accel * remainingPx)) / accel;
    const durationMs = Math.round(Math.max(MIN_MS, Math.min(MAX_MS, rawMs)));
    // Match CSS cubic-bezier initial slope y'(0) = alpha = v * T / remainingPx via degree-elevated
    // quadratic Bezier y(t) = alpha*t + (1 - alpha)*t^2 (strictly monotonic with 0 overshoot on [0, 2]).
    const alpha = remainingPx > 1
      ? Math.max(0, Math.min(2, (velocity * durationMs) / remainingPx))
      : (velocity > 0.2 ? 1 : 0);
    const y1 = Math.max(0, Math.min(0.667, alpha / 3));
    const y2 = Math.max(0.333, Math.min(1, (1 + alpha) / 3));
    const fmt = (n) => String(Number(n.toFixed(3)));
    const timingFn = `cubic-bezier(.33, ${fmt(y1)}, .67, ${fmt(y2)})`;
    return { durationMs, remainingPx, velocity, alpha, timingFn };
  }
  function applySheetDismissMotion(el, scrimEl, motion) {
    if (!motion || typeof motion.durationMs !== "number") return;
    const durStr = `${motion.durationMs}ms`;
    const ease = motion.timingFn || "cubic-bezier(.36, 0, .66, 1)";
    for (const node of [el, scrimEl]) {
      if (!node?.style) continue;
      // .notepane.is-hidden transitions (transform, visibility 0ms linear dur); keep visibility at 0ms.
      const isNotePane = !!node.classList?.contains("notepane");
      node.style.transitionDuration = isNotePane ? `${durStr}, 0ms` : durStr;
      node.style.transitionTimingFunction = isNotePane ? `${ease}, linear` : ease;
      node.style.setProperty?.("--sheet-dismiss-dur", durStr);
      node.style.setProperty?.("--sheet-dismiss-ease", ease);
    }
  }
  function clearSheetDismissMotion(el, scrimEl = null) {
    for (const node of [el, scrimEl]) {
      if (!node?.style) continue;
      node.style.transitionDuration = "";
      node.style.transitionTimingFunction = "";
      node.style.removeProperty?.("--sheet-dismiss-dur");
      node.style.removeProperty?.("--sheet-dismiss-ease");
    }
  }
  function clearOverlaySheetClose(drawerEl, scrimEl = null) {
    if (drawerEl) {
      if (drawerEl._sdHideTimer) {
        clearTimeout(drawerEl._sdHideTimer);
        drawerEl._sdHideTimer = 0;
      }
      if (drawerEl._sdCloseOnEnd) {
        drawerEl.removeEventListener?.("transitionend", drawerEl._sdCloseOnEnd);
        drawerEl.removeEventListener?.("transitioncancel", drawerEl._sdCloseOnEnd);
        drawerEl.removeEventListener?.("animationend", drawerEl._sdCloseOnEnd);
        drawerEl.removeEventListener?.("animationcancel", drawerEl._sdCloseOnEnd);
        drawerEl._sdCloseOnEnd = null;
      }
      const wasClosing = !!drawerEl.classList?.contains("is-sheet-closing") || !!drawerEl.classList?.contains("is-drag-dismissing");
      drawerEl.classList?.remove("is-sheet-closing", "is-drag-dismissing");
      clearSheetDismissMotion(drawerEl);
      if (wasClosing && !isAnyMobileSheetAnimating()) {
        flushDeferredSheetUpdates();
        if (!isLayoutGliding()) flushPostGlideRichSync({ skipChromeMeasure: true });
      }
    }
    if (scrimEl) {
      scrimEl.classList?.remove("is-scrim-closing", "is-drag-dismissing");
      clearSheetDismissMotion(scrimEl);
    }
  }
  function playOverlaySheetClose(drawerEl, scrimEl, onHide, motion = null) {
    if (!drawerEl) {
      if (onHide) onHide();
      return 0;
    }
    if (drawerEl._sdHideTimer) {
      clearTimeout(drawerEl._sdHideTimer);
      drawerEl._sdHideTimer = 0;
    }
    if (drawerEl._sdCloseOnEnd) {
      drawerEl.removeEventListener?.("transitionend", drawerEl._sdCloseOnEnd);
      drawerEl.removeEventListener?.("transitioncancel", drawerEl._sdCloseOnEnd);
      drawerEl._sdCloseOnEnd = null;
    }
    const isNarrowVP = innerWidth <= 760;
    clearSheetDismissMotion(drawerEl, scrimEl);
    drawerEl.classList?.add("is-sheet-closing");
    if (scrimEl) scrimEl.classList?.add("is-scrim-closing");
    const hasMotion = !!(motion && typeof motion.durationMs === "number");
    if (hasMotion) {
      drawerEl.classList?.add("is-drag-dismissing");
      if (scrimEl) scrimEl.classList?.add("is-drag-dismissing");
      applySheetDismissMotion(drawerEl, scrimEl, motion);
    } else {
      drawerEl.classList?.remove("is-drag-dismissing");
      if (scrimEl) scrimEl.classList?.remove("is-drag-dismissing");
    }
    let settled = false;
    const done = (ev) => {
      if (settled) return;
      if (ev && ev.target !== drawerEl) return;
      if (ev && ev.propertyName && ev.propertyName !== "transform") return;
      settled = true;
      clearOverlaySheetClose(drawerEl, scrimEl);
      if (onHide) onHide();
    };
    drawerEl._sdCloseOnEnd = done;
    drawerEl.addEventListener?.("transitionend", done);
    const fallbackMs = hasMotion ? motion.durationMs + 70 : (isNarrowVP ? 270 : 265);
    drawerEl._sdHideTimer = setTimeout(done, fallbackMs);
    return drawerEl._sdHideTimer;
  }
  function clearMobileSheetOpen(el, opts = null) {
    if (!el) return;
    if (el._sdPrepRAF1 && typeof cancelAnimationFrame === "function") cancelAnimationFrame(el._sdPrepRAF1);
    if (el._sdPrepRAF2 && typeof cancelAnimationFrame === "function") cancelAnimationFrame(el._sdPrepRAF2);
    el._sdPrepRAF1 = 0;
    el._sdPrepRAF2 = 0;
    el._onPrepFrame = null;
    clearTimeout(el._sdOpenTimer);
    el._sdOpenTimer = 0;
    el._slideSettleAt = 0;
    if (el._sdOpenOnRun) {
      el.removeEventListener?.("transitionrun", el._sdOpenOnRun);
      el._sdOpenOnRun = null;
    }
    if (el._sdOpenOnEnd) {
      el.removeEventListener?.("transitionend", el._sdOpenOnEnd);
      el.removeEventListener?.("transitioncancel", el._sdOpenOnEnd);
      el.removeEventListener?.("animationend", el._sdOpenOnEnd);
      el.removeEventListener?.("animationcancel", el._sdOpenOnEnd);
      el._sdOpenOnEnd = null;
    }
    const wasOpening = !!el.classList?.contains("is-sheet-opening") || !!el.classList?.contains("is-sheet-prep");
    el.classList?.remove("is-sheet-prep", "is-sheet-opening", "is-scrim-prep", "is-scrim-opening");
    if (wasOpening && !isAnyMobileSheetAnimating()) {
      const flush = () => {
        if (!isAnyMobileSheetAnimating()) {
          flushDeferredSheetUpdates();
          if (!isLayoutGliding()) flushPostGlideRichSync({ skipChromeMeasure: true });
        }
      };
      if (opts?.deferFlush) setTimeout(flush, 24);
      else flush();
    }
  }
  function playMobileSheetOpen(drawerEl, scrimEl, opts = null) {
    if (!drawerEl) return;
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    const resume = !!opts?.resume;
    clearMobileSheetOpen(drawerEl);
    clearOverlaySheetClose(drawerEl, scrimEl);
    if (scrimEl) clearMobileSheetOpen(scrimEl);
    if (reduced) {
      clearSheetWillChange(drawerEl);
      if (scrimEl) clearSheetWillChange(scrimEl);
      const cb = drawerEl._onSlideSettled;
      drawerEl._onSlideSettled = null;
      if (cb) cb();
      if (drawerEl === wdDrawer) flushWdPendingLive();
      return;
    }
    const mobile = innerWidth <= 760;
    const durMs = mobile ? 340 : 270;
    const scrimDurMs = mobile ? 320 : 250;
    drawerEl._slideSettleAt = performance.now() + durMs + (resume ? 30 : 60);
    promoteSheetWillChange(drawerEl, "transform", 0);
    if (resume) {
      drawerEl.classList?.add("is-sheet-opening");
    } else {
      drawerEl.classList?.add("is-sheet-opening", "is-sheet-prep");
    }
    if (scrimEl) {
      promoteSheetWillChange(scrimEl, "opacity", 0);
      if (resume) scrimEl.classList?.add("is-scrim-opening");
      else scrimEl.classList?.add("is-scrim-opening", "is-scrim-prep");
    }
    let drawerOpenStarted = !resume;
    const onDrawerRun = (ev) => {
      if (ev && ev.target !== drawerEl) return;
      if (ev && ev.propertyName && ev.propertyName !== "transform") return;
      drawerOpenStarted = true;
    };
    const doneDrawer = (ev) => {
      if (ev && ev.target !== drawerEl) return;
      if (ev && drawerEl.classList?.contains("is-sheet-prep")) return;
      if (ev && ev.type === "transitioncancel" && !drawerOpenStarted) return;
      if (ev && ev.propertyName && ev.propertyName !== "transform") return;
      const cb = drawerEl._onSlideSettled;
      drawerEl._onSlideSettled = null;
      clearMobileSheetOpen(drawerEl, { deferFlush: !!cb });
      clearSheetWillChange(drawerEl);
      if (cb) cb();
      if (drawerEl === wdDrawer) flushWdPendingLive();
    };
    drawerEl._sdOpenOnRun = onDrawerRun;
    drawerEl._sdOpenOnEnd = doneDrawer;
    drawerEl.addEventListener?.("transitionrun", onDrawerRun);
    drawerEl.addEventListener?.("transitionend", doneDrawer);
    drawerEl.addEventListener?.("transitioncancel", doneDrawer);
    drawerEl.addEventListener?.("animationend", doneDrawer);
    drawerEl.addEventListener?.("animationcancel", doneDrawer);
    drawerEl._sdOpenTimer = setTimeout(doneDrawer, durMs + 120);
    if (scrimEl) {
      let scrimOpenStarted = !resume;
      const onScrimRun = (ev) => {
        if (ev && ev.target !== scrimEl) return;
        if (ev && ev.propertyName && ev.propertyName !== "opacity") return;
        scrimOpenStarted = true;
      };
      const doneScrim = (ev) => {
        if (ev && ev.target !== scrimEl) return;
        if (ev && scrimEl.classList?.contains("is-scrim-prep")) return;
        if (ev && ev.type === "transitioncancel" && !scrimOpenStarted) return;
        if (ev && ev.propertyName && ev.propertyName !== "opacity") return;
        clearMobileSheetOpen(scrimEl);
        clearSheetWillChange(scrimEl);
      };
      scrimEl._sdOpenOnRun = onScrimRun;
      scrimEl._sdOpenOnEnd = doneScrim;
      scrimEl.addEventListener?.("transitionrun", onScrimRun);
      scrimEl.addEventListener?.("transitionend", doneScrim);
      scrimEl.addEventListener?.("transitioncancel", doneScrim);
      scrimEl.addEventListener?.("animationend", doneScrim);
      scrimEl.addEventListener?.("animationcancel", doneScrim);
      scrimEl._sdOpenTimer = setTimeout(doneScrim, scrimDurMs + 130);
    }
    if (resume) {
      if (typeof requestAnimationFrame === "function") {
        drawerEl._sdPrepRAF1 = requestAnimationFrame(() => {
          drawerEl._sdPrepRAF1 = 0;
          const prepFn = drawerEl._onPrepFrame;
          drawerEl._onPrepFrame = null;
          if (prepFn) prepFn();
        });
      } else {
        const prepFn = drawerEl._onPrepFrame;
        drawerEl._onPrepFrame = null;
        if (prepFn) prepFn();
      }
      return;
    }
    let lateYielded = false;
    const releasePrep = () => {
      drawerEl._sdPrepRAF1 = 0;
      drawerEl._sdPrepRAF2 = 0;
      if (!drawerEl.classList?.contains("is-sheet-prep")) return;
      const latePrep = drawerEl._onPrepFrame;
      drawerEl._onPrepFrame = null;
      if (latePrep) {
        latePrep();
        // A fast local transcript landed between rAF #1 and rAF #2: give WebKit/Blink
        // one clean offscreen paint with the newly mounted content before starting slide.
        if (!lateYielded && typeof requestAnimationFrame === "function") {
          lateYielded = true;
          drawerEl._sdPrepRAF2 = requestAnimationFrame(releasePrep);
          return;
        }
      }
      if (drawerEl === wdDrawer && wdThreadEl && wdThreadEl._trackedAtBottom !== false && !wdThreadEl._restore && wdThreadEl.querySelector?.(":scope > .turn")) {
        pinWdThreadBottomOnce(wdThreadEl);
      }
      drawerEl._slideSettleAt = performance.now() + durMs + 30;
      drawerEl.classList.remove("is-sheet-prep");
      if (scrimEl) scrimEl.classList?.remove("is-scrim-prep");
    };
    if (typeof requestAnimationFrame === "function") {
      drawerEl._sdPrepRAF1 = requestAnimationFrame(() => {
        drawerEl._sdPrepRAF1 = 0;
        if (!drawerEl.classList?.contains("is-sheet-prep")) return;
        const prepFn = drawerEl._onPrepFrame;
        drawerEl._onPrepFrame = null;
        if (prepFn) prepFn();
        drawerEl._sdPrepRAF2 = requestAnimationFrame(releasePrep);
      });
    } else {
      const prepFn = drawerEl._onPrepFrame;
      drawerEl._onPrepFrame = null;
      if (prepFn) prepFn();
      releasePrep();
    }
  }
  const resetDrawerMotion = (el, opts = {}) => {
    if (!el) return;
    if (!opts.fromDragReset && typeof el._cancelSheetDrag === "function") el._cancelSheetDrag();
    clearTimeout(el._sdAnimTimer);
    el._sdAnimTimer = 0;
    if (el._sdAnimOnEnd) {
      el.removeEventListener?.("animationend", el._sdAnimOnEnd);
      el.removeEventListener?.("animationcancel", el._sdAnimOnEnd);
      el._sdAnimOnEnd = null;
    }
    el._pendingDismissMotion = null;
    clearMobileSheetOpen(el);
    clearOverlaySheetClose(el);
    clearMobileSheetSwap(el);
    el.classList.remove("is-closing", "is-css-closing", "is-closing-wide", "is-sheet-closing", "is-entering", "is-switching", "is-dragging", "is-sheet-spring", "is-drag-dismissing", "is-drag-closed");
    el.style?.removeProperty?.("--drawer-close-w");
    clearSheetDismissMotion(el);
    el.style.transform = "";
    el.style.opacity = "";
    if (!opts.keepWillChange) clearSheetWillChange(el);
  };
  const playDrawerTransition = (el, wasDrawerOpen) => {
    if (!el || !isDesktopDrawerViewport()) return;
    resetDrawerMotion(el);
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (reduced) return;
    const cls = wasDrawerOpen ? "is-switching" : "is-entering";
    const animName = wasDrawerOpen ? "sd-swap" : "sd-enter";
    el.classList.add(cls);
    const clear = (ev) => {
      if (ev && ev.animationName && ev.animationName !== animName) return;
      clearTimeout(el._sdAnimTimer);
      el._sdAnimTimer = 0;
      if (el._sdAnimOnEnd) {
        el.removeEventListener?.("animationend", el._sdAnimOnEnd);
        el.removeEventListener?.("animationcancel", el._sdAnimOnEnd);
        el._sdAnimOnEnd = null;
      }
      el.classList.remove(cls);
    };
    el._sdAnimOnEnd = clear;
    el.addEventListener?.("animationend", clear);
    el.addEventListener?.("animationcancel", clear);
    el._sdAnimTimer = setTimeout(clear, 230);
  };
  function playDesktopDrawerClose(drawerEl, onHide) {
    if (!drawerEl) {
      if (onHide) onHide();
      return 0;
    }
    drawerEl.classList?.add("is-css-closing");
    if (drawerEl._sdHideTimer) {
      clearTimeout(drawerEl._sdHideTimer);
      drawerEl._sdHideTimer = 0;
    }
    if (drawerEl._sdCloseOnEnd) {
      drawerEl.removeEventListener?.("transitionend", drawerEl._sdCloseOnEnd);
      drawerEl.removeEventListener?.("transitioncancel", drawerEl._sdCloseOnEnd);
      drawerEl.removeEventListener?.("animationend", drawerEl._sdCloseOnEnd);
      drawerEl.removeEventListener?.("animationcancel", drawerEl._sdCloseOnEnd);
      drawerEl._sdCloseOnEnd = null;
    }
    let settled = false;
    const done = (ev) => {
      if (settled) return;
      if (ev && ev.target !== drawerEl) return;
      if (ev && ev.animationName && ev.animationName !== "sd-close") return;
      settled = true;
      if (drawerEl._sdHideTimer) {
        clearTimeout(drawerEl._sdHideTimer);
        drawerEl._sdHideTimer = 0;
      }
      if (drawerEl._sdCloseOnEnd) {
        drawerEl.removeEventListener?.("animationend", drawerEl._sdCloseOnEnd);
        drawerEl.removeEventListener?.("animationcancel", drawerEl._sdCloseOnEnd);
        drawerEl._sdCloseOnEnd = null;
      }
      if (onHide) onHide();
    };
    drawerEl._sdCloseOnEnd = done;
    drawerEl.addEventListener?.("animationend", done);
    drawerEl.addEventListener?.("animationcancel", done);
    drawerEl._sdHideTimer = setTimeout(done, 190);
    return drawerEl._sdHideTimer;
  }
