  const setFileW = (w) => {
    const px = Math.round(w);
    _lastFileW = px;
    if (pane) {
      pane.style.setProperty("--file-w", px + "px");
      pane.style.setProperty("--drawer-w", px + "px");
    }
    setAppDrawerW(px);
  };
  // The widest the panel may be: unified with #worker-drawer (#t12811).
  const fileMax = () => drawerDragMaxW();
  let paneTimer = 0;
  function syncFileWidenUI() {
    if (!fvWidenBtn) return;
    const on = !!(drawerWide && isDesktopDrawerViewport() && !pane?.hidden);
    fvWidenBtn.setAttribute("aria-pressed", on ? "true" : "false");
    const lbl = on ? tx("drawer.restoreWidth") : tx("drawer.widen");
    fvWidenBtn.title = lbl;
    fvWidenBtn.setAttribute("aria-label", lbl);
    syncAppDrawerClasses();
  }
  function showFilePane(opts = {}) {
    const appEl = $("#app");
    const hadFile = !!appEl?.classList?.contains("has-file");
    const wasAnyDrawer = isAnyRightDrawerOpen();
    const desktopMode = isDesktopDrawerViewport();
    const closingNotesOverlay = !isWideNotesViewport() && notesOpen;
    const prevOpenW = wasAnyDrawer ? (_drawerGlideState ? _drawerGlideState.targetW : _lastDrawerW) : 0;
    const sc = desktopMode && view === "collie" ? viewScroller("collie") : null;
    const preM = desktopMode ? captureDesktopDrawerMetrics(sc) : null;
    const preSideW = preM ? preM.sideW : -1;
    const preGutter = preM ? preM.gutter : -1;
    const lockSnap = preM ? preM.lockSnap : null;
    const prevVisualShift = desktopMode ? captureCollieVisualShift(wasAnyDrawer, prevOpenW, preSideW, preGutter) : 0;
    const baseW = desktopMode ? unifiedDrawerW(preSideW) : unifiedDrawerW();
    if (desktopMode && !hadFile && !wasAnyDrawer && !opts.immediate && sc && mainColWidthChangesForDrawer(baseW, preSideW, preGutter)) {
      parkOffscreenSuperRows(sc);
    }
    applyDrawerReturnOnOpen(opts);
    if (activeWorkerKey) closeWorkerDrawer({ immediate: true, switching: true });
    if (closingNotesOverlay) {
      DrawerShell.clearNotesOverlay({ force: true, sync: true, immediate: true });
    }
    const closingSideOverlay = !desktopMode && sideOverlayOpen && isOverlaySidebarViewport();
    if (closingSideOverlay) DrawerShell.setSidebarOverlay(false);
    clearTimeout(paneTimer);
    paneTimer = 0;
    if (pane) pane._sdHideTimer = 0;
    const wasClosingOverlay = !desktopMode && !hadFile && !!pane && !pane.hidden;
    resetDrawerMotion(pane, { keepWillChange: wasClosingOverlay });
    if (desktopMode) {
      setFileW(baseW);
    } else {
      if (pane?.style) pane.style.width = "";
      clearCollieShiftInline();
    }
    const mobileSwap = !desktopMode && (!!opts.returnTo || !!opts.restoring || closingNotesOverlay || wasAnyDrawer);
    if (!desktopMode && rootVHSyncTimer) syncRootVHNow();
    else if (!desktopMode && rootVHSyncPending) syncRootVHNow(true);
    const wasHidden = !!pane.hidden;
    if (wasHidden) pane.hidden = false;
    if ("inert" in pane) pane.inert = false;
    pane.setAttribute("aria-hidden", "false");
    if (fileScrim) {
      clearMobileSheetOpen(fileScrim);
      fileScrim.classList.remove("is-dragging", "is-scrim-closing", "is-drag-dismissing");
      clearSheetDismissMotion(fileScrim);
      fileScrim.style.opacity = "";
      if (desktopMode) {
        fileScrim.hidden = true;
      } else {
        if (mobileSwap || closingSideOverlay) holdScrimImmediate(fileScrim);
        fileScrim.hidden = false;
      }
    }
    if (!desktopMode && !hadFile && !opts.immediate) {
      if (wasHidden && !mobileSwap) {
        playMobileSheetOpen(pane, closingSideOverlay ? null : fileScrim);
      } else if (!wasHidden && !mobileSwap) {
        playMobileSheetOpen(pane, closingSideOverlay ? null : fileScrim, { resume: true });
      } else {
        promoteSheetWillChange(pane, "transform", 340);
        if (fileScrim) promoteSheetWillChange(fileScrim, "opacity", 340);
      }
    }
    let preStaged = "";
    const fileStageKind = (!hadFile && desktopMode && !opts.immediate)
      ? (!wasAnyDrawer ? "open" : (baseW > prevOpenW + 1 ? "widen" : (baseW < prevOpenW - 1 ? "narrow" : "")))
      : "";
    if (fileStageKind) {
      preStaged = preStageDesktopDrawer(appEl, fileStageKind, wasAnyDrawer ? prevOpenW : 0, baseW);
    }
    appEl?.classList?.add("has-file");
    syncFileWidenUI();
    syncDrawerBackButtons();
    if (!closingNotesOverlay) {
      syncNotebookVisibility({ immediate: wasAnyDrawer || !!opts.immediate, deferShift: !hadFile && !opts.immediate && desktopMode, sideW: preSideW, fromDrawer: true });
    }
    let glided = false;
    if (mobileSwap && !hadFile && !opts.immediate) {
      playMobileSheetSwap(pane, opts.restoring ? "return" : "drill");
    } else if (!hadFile && desktopMode && !opts.immediate) {
      if (!wasAnyDrawer) {
        glided = runDesktopDrawerGlide({ kind: "open", drawerEl: pane, fromW: 0, toW: baseW, startOffset: prevVisualShift, lockSnap, sideW: preSideW, gutter: preGutter });
        if (!glided) playDrawerTransition(pane, false);
      } else {
        if (baseW > prevOpenW + 1) glided = runDesktopDrawerGlide({ kind: "widen", drawerEl: pane, fromW: prevOpenW, toW: baseW, lockSnap, sideW: preSideW, gutter: preGutter });
        else if (baseW < prevOpenW - 1) glided = runDesktopDrawerGlide({ kind: "narrow", drawerEl: pane, fromW: prevOpenW, toW: baseW, lockSnap, sideW: preSideW, gutter: preGutter });
        playDrawerTransition(pane, true);
      }
    }
    if (!glided && preStaged) clearPreStagedDesktopDrawer(appEl, preStaged);
    if (!glided && _parkedSuperRows.length) scheduleUnparkSuperRows(sc);
    if (desktopMode && lockSnap && view === "collie") {
      beginCollieLayoutLock(lockSnap, { trackTransition: false, duration: 240, skipInitialApply: glided });
    }
  }
  function closeFilePane(opts = {}) {
    if (typeof cancelPendingLazyFileOpen === "function") cancelPendingLazyFileOpen();
    if (typeof stopLoadedFileRefresh === "function") stopLoadedFileRefresh();
    stopPreviewMedia(pane);
    const appEl = $("#app");
    const hadFile = !!appEl?.classList?.contains("has-file");
    const wasOpen = hadFile || (!!pane && !pane.hidden);
    const switching = !!opts.switching;
    const preserveTabs = !!opts.preserveTabs;
    const desktopMode = isDesktopDrawerViewport();
    const dismissAll = !!opts.dismissAll;
    if (!opts.immediate && !switching && !hadFile && pane && !pane.hidden && (pane.classList?.contains("is-closing") || pane.classList?.contains("is-sheet-closing"))) {
      return;
    }
    if (!preserveTabs && typeof FileDrawerTabs !== "undefined") {
      FileDrawerTabs.onPaneClosed(FileDrawerTabs.currentScope(), { explicit: !switching });
    }
    const hadFileNav = fileNavStack.length > 0;
    fileNavStack = [];
    fvCur = null;
    fvLastReqPath = "";
    fvLastMachine = "";
    if (!switching && !opts.immediate && !dismissAll && !opts.skipReturnPop && hadFile && drawerReturnStack.length > 0) {
      if (popDrawerReturnStack()) return;
    }
    if (!switching && (dismissAll || opts.immediate)) {
      if (dismissAll) DrawerShell.clearNotesOverlay();
      clearDrawerReturnStack({ syncHistory: dismissAll });
    } else if (!switching && hadFileNav && isDrawerHistorySyncEnabled()) {
      unwindDrawerHistoryTo(drawerReturnStack.length);
    }
    const ae = document.activeElement;
    if (ae && pane?.contains?.(ae) && typeof ae.blur === "function") ae.blur();
    const sc = desktopMode && wasOpen && !switching && view === "collie" ? viewScroller("collie") : null;
    const closingW = _lastFileW || _lastDrawerW || 520;
    const preM = desktopMode && !switching && hadFile ? captureDesktopDrawerMetrics(sc, { captureMine: true }) : null;
    const preSideW = preM ? preM.sideW : -1;
    const preGutter = preM ? preM.gutter : -1;
    const lockSnap = preM ? preM.lockSnap : (sc ? (collieLayoutLock?.snap || captureColliePos(sc)) : null);
    const startOffset = desktopMode && !switching && hadFile ? captureCollieVisualShift(true, closingW, preSideW, preGutter) : 0;
    if (switching || opts.immediate) finishDrawerGlide(true);
    fileSeq++;
    clearTimeout(paneTimer);
    paneTimer = 0;
    if (pane) pane._sdHideTimer = 0;
    const dragMotion = pane?._pendingDismissMotion || null;
    if (pane) pane._pendingDismissMotion = null;
    const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    const desktopCloseAnim = !opts.immediate && !switching && !reduced && hadFile && desktopMode && pane && !pane.hidden;
    const overlayCloseAnim = !opts.immediate && !switching && !reduced && !desktopMode && wasOpen && pane && !pane.hidden;
    if (desktopCloseAnim && sc && mainColWidthChangesForDrawer(closingW, preSideW, preGutter)) {
      parkOffscreenSuperRows(sc);
    }
    if (desktopCloseAnim) {
      resetDrawerMotion(pane);
      pane.style.setProperty("--drawer-close-w", closingW + "px");
      pane.classList.add("is-closing");
      if (appEl?.classList?.contains("drawer-wide")) pane.classList.add("is-closing-wide");
    } else if (overlayCloseAnim) {
      resetDrawerMotion(pane, { keepWillChange: true });
      pane.classList.add("is-sheet-closing");
      promoteSheetWillChange(pane, "transform", 0);
    } else {
      resetDrawerMotion(pane);
    }
    if (fileScrim) {
      clearMobileSheetOpen(fileScrim);
      fileScrim.classList.remove("is-dragging", "is-scrim-closing", "is-drag-dismissing");
      clearSheetDismissMotion(fileScrim);
      fileScrim.style.opacity = "";
      if (overlayCloseAnim) {
        fileScrim.classList.add("is-scrim-closing");
        promoteSheetWillChange(fileScrim, "opacity", 0);
      } else clearSheetWillChange(fileScrim);
      if (desktopMode) fileScrim.hidden = true;
    }
    appEl?.classList?.remove("has-file");
    if (!switching) syncAppDrawerClasses();
    syncFileWidenUI();
    if (!switching) syncDrawerBackButtons();
    if (!switching) ensureDockedSidebarInteractive();
    pane?.setAttribute?.("aria-hidden", "true");
    if (!switching) syncNotebookVisibility({ immediate: !!opts.immediate, deferShift: desktopCloseAnim, fromDrawerClose: desktopCloseAnim, fromDrawer: true, sideW: preSideW });
    let userScrolled = false;
    const onUserScroll = () => { if (performance.now() >= programmaticScrollUntil) userScrolled = true; };
    if (sc && lockSnap) sc.addEventListener("scroll", onUserScroll, { passive: true });
    let glided = false;
    const postCloseRender = () => {
      if (appEl?.classList?.contains("has-file")) return;
      if (desktopMode && !switching && view === "collie") {
        const useRestore = lockSnap && !userScrolled ? { restore: lockSnap, once: true } : undefined;
        renderSuper(useRestore);
      }
    };
    const hideNow = () => {
      paneTimer = 0;
      if (pane) pane._sdHideTimer = 0;
      if (sc) sc.removeEventListener("scroll", onUserScroll);
      if (appEl?.classList?.contains("has-file")) return;
      resetDrawerMotion(pane);
      if (pane) {
        stopPreviewMedia(pane);
        stopPreviewMedia($("#fv-body"), true);
        pane.hidden = true;
        if ("inert" in pane) pane.inert = true;
        if (pane.style) pane.style.width = "";
      }
      if (fileScrim) {
        fileScrim.classList.remove("is-dragging", "is-scrim-prep", "is-scrim-opening", "is-scrim-closing", "is-scrim-hold", "is-drag-dismissing");
        clearSheetDismissMotion(fileScrim);
        clearSheetWillChange(fileScrim);
        fileScrim.style.opacity = "";
        fileScrim.hidden = true;
      }
      if (fileUrl) URL.revokeObjectURL(fileUrl), fileUrl = "";
      if (!glided && desktopMode && !switching && view === "collie") {
        postCloseRender();
      } else if (!desktopMode && !switching) {
        reconcileMobileViewportAfterReturn();
        flushPendingUnreadAnchor();
      }
    };
    if (opts.immediate || switching || reduced) {
      hideNow();
    } else if (desktopCloseAnim) {
      const targetShift = view === "collie" && $("#v-collie")?.classList?.contains("has-notes") && isWideNotesViewport()
        ? computeCollieShiftPx(280, resolvedPostSideW(preSideW)) : 0;
      glided = runDesktopDrawerGlide({
        kind: "close", drawerEl: pane, fromW: closingW, toW: 0, startOffset, targetShift, lockSnap,
        sideW: preSideW, gutter: preGutter, mineEls: preM?.mineEls || [],
        onDone: hideNow, onPostGlide: postCloseRender,
      });
      if (!glided) paneTimer = playDesktopDrawerClose(pane, hideNow);
    } else if (overlayCloseAnim) {
      paneTimer = playOverlaySheetClose(pane, fileScrim, hideNow, dragMotion);
    } else {
      hideNow();
    }
    if (!desktopMode && !switching) {
      if (isKbFlipActive()) clearKbFlip({ flushVH: true });
      reconcileMobileViewportAfterReturn();
    }
    if (desktopMode && lockSnap && view === "collie") {
      beginCollieLayoutLock(lockSnap, { trackTransition: false, duration: 240, skipInitialApply: glided });
    }
  }
  pane?.addEventListener("click", (e) => {
    if (e.target.closest("[data-fv-nav-back]")) {
      e.preventDefault();
      popFileNavStack();
      return;
    }
    if (e.target.closest("[data-fv-close]")) closeFilePane({ dismissAll: true });
  });
  fileScrim?.addEventListener("click", () => closeFilePane({ dismissAll: true }));
  fvWidenBtn?.addEventListener("click", (e) => {
    if (!isDesktopDrawerViewport() || pane?.hidden) return;
    if (e?.detail > 0 && typeof fvWidenBtn.blur === "function") fvWidenBtn.blur();
    const midW = (_drawerGlideState?.drawerEl === pane && _drawerGlideState?.curW > 0) ? _drawerGlideState.curW : 0;
    finishDrawerGlide(true);
    const prevW = midW || _lastFileW || _lastDrawerW || drawerDefaultW();
    const resizeSnap = captureDrawerResizeSnapshot(pane);
    const lockSnap = resizeSnap.lockSnap;
    const appEl = $("#app");
    setUnifiedDrawerWide(!drawerWide, { fromToggle: true });
    const nextW = unifiedDrawerW(resizeSnap.sideW);
    const stageKind = nextW > prevW + 1 ? "widen" : (nextW < prevW - 1 ? "narrow" : "");
    const preStaged = stageKind ? preStageDesktopDrawer(appEl, stageKind, prevW, nextW) : "";
    setFileW(nextW);
    syncFileWidenUI();
    let glided = false;
    if (stageKind) glided = runDesktopDrawerGlide({ kind: stageKind, drawerEl: pane, fromW: prevW, toW: nextW, lockSnap, resizeSnap });
    if (!glided && preStaged) clearPreStagedDesktopDrawer(appEl, preStaged);
    if (!glided && _parkedSuperRows.length) scheduleUnparkSuperRows(viewScroller("collie"));
    if (lockSnap && view === "collie") beginCollieLayoutLock(lockSnap, { trackTransition: false, duration: 300, skipInitialApply: glided });
  });
  document.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || e.defaultPrevented || !$("#app")?.classList?.contains("has-file") || pane?.hidden) return;
    if (e.isComposing || e.keyCode === 229) return;
    if (superSearchOpen || document.querySelector("dialog[open]") || pickOpen || dirCtx) return;
    e.preventDefault();
    closeFilePane({ dismissAll: true });
  });
  $("#fv-grip")?.addEventListener("pointerdown", (e) => {
    if (!isDesktopDrawerViewport()) return;
    e.preventDefault();
    finishDrawerGlide(true);
    const grip = e.currentTarget;
    grip.setPointerCapture(e.pointerId);
    document.body.classList.add("dragging");
    const sc = view === "collie" ? viewScroller("collie") : null;
    const dragSnap = sc ? captureColliePos(sc) : null;
    const max = fileMax();
    const startX = e.clientX;
    let moved = false;
    const move = (ev) => {
      if (!moved && Math.abs(ev.clientX - startX) < 2) return;
      moved = true;
      const nextW = Math.max(360, Math.min(Math.round(innerWidth - ev.clientX), max));
      if (nextW === _lastFileW) return;
      setFileW(nextW);
      if (dragSnap && sc && view === "collie") applyColliePos(sc, dragSnap);
    };
    let ended = false;
    const up = () => {
      if (ended) return;
      ended = true;
      grip.removeEventListener("pointermove", move);
      grip.removeEventListener("pointerup", up);
      grip.removeEventListener("pointercancel", up);
      grip.removeEventListener("lostpointercapture", up);
      document.body.classList.remove("dragging");
      if (moved) {
        const finalW = _lastFileW || drawerDefaultW();
        if (finalW >= drawerGripWideCut()) {
          setUnifiedDrawerWide(true);
        } else {
          setUnifiedDrawerWide(false);
          store.set("drawerW", finalW);
        }
        syncFileWidenUI();
      }
      if (dragSnap && sc && view === "collie") applyColliePos(sc, dragSnap);
    };
    grip.addEventListener("pointermove", move);
    grip.addEventListener("pointerup", up, { once: true });
    grip.addEventListener("pointercancel", up, { once: true });
    grip.addEventListener("lostpointercapture", up, { once: true });
  });

  function bindDrawerSheetDrag(drawerEl, scrimEl, zones, isOpenFn, closeFn, opts = null) {
    if (!drawerEl) return;
    const zoneList = Array.isArray(zones) ? zones.filter(Boolean) : [];
    const opt = opts && typeof opts === "object" ? opts : {};
    const isSheetMode = typeof opt.isSheetMode === "function" ? opt.isSheetMode : () => innerWidth <= 760;
    const isDialog = !!opt.isDialog;
    const slideOutOnDismiss = !!opt.slideOutOnDismiss;
    const stopTouchProp = !!opt.stopTouchPropagation;
    const fadeRatio = typeof opt.fadeRatio === "number" ? opt.fadeRatio : 0.5;
    const fadeMin = typeof opt.fadeMin === "number" ? opt.fadeMin : 240;
    const thresholdRatio = typeof opt.thresholdRatio === "number" ? opt.thresholdRatio : 0.16;
    const thresholdMin = typeof opt.thresholdMin === "number" ? opt.thresholdMin : 78;
    const thresholdMax = typeof opt.thresholdMax === "number" ? opt.thresholdMax : 96;
    const ignoreContentSel = opt.ignoreContentSelector
      || 'input, textarea, select, [contenteditable="true"], [contenteditable=""], [data-no-sheet-pull], .xterm, iframe';
    const scrollAreas = (Array.isArray(opt.scrollAreas) ? opt.scrollAreas : (opt.scrollArea ? [opt.scrollArea] : [])).filter(Boolean);
    const AXIS_RATIO = 1.3;
    const LONG_PRESS_MS = 320;
    let skipClickUntil = 0;
    const cancelers = drawerEl._sheetDragCancelers || (drawerEl._sheetDragCancelers = []);
    drawerEl._cancelSheetDrag = () => {
      for (const fn of cancelers) fn();
    };
    const isReducedMotion = () => typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
    const computeMetrics = () => {
      const h = drawerEl.offsetHeight || 600;
      return {
        h,
        fadeDist: Math.max(fadeMin, h * fadeRatio),
        threshold: Math.min(thresholdMax, Math.max(thresholdMin, h * thresholdRatio)),
      };
    };
    const hasActiveTextSelection = () => {
      try {
        const sel = typeof window.getSelection === "function" ? window.getSelection() : null;
        return !!(sel && !sel.isCollapsed && String(sel).trim().length > 0);
      } catch {
        return false;
      }
    };
    const isInsideDirectZone = (target) => {
      if (!target) return false;
      for (let i = 0; i < zoneList.length; i++) {
        const z = zoneList[i];
        if (z && (target === z || (typeof z.contains === "function" && z.contains(target)))) return true;
      }
      return false;
    };
    let springTimer = 0, springOnEnd = null;
    const clearSpringBack = () => {
      if (springTimer) { clearTimeout(springTimer); springTimer = 0; }
      if (springOnEnd) {
        drawerEl.removeEventListener?.("transitionend", springOnEnd);
        drawerEl.removeEventListener?.("transitioncancel", springOnEnd);
        springOnEnd = null;
      }
      drawerEl.classList.remove("is-sheet-spring");
      if (scrimEl) scrimEl.classList.remove("is-sheet-spring");
    };
    const armSpringBack = () => {
      clearSpringBack();
      if (isReducedMotion()) return;
      drawerEl.classList.add("is-sheet-spring");
      if (scrimEl) scrimEl.classList.add("is-sheet-spring");
      const done = (ev) => {
        if (ev && ev.target !== drawerEl) return;
        if (ev && ev.propertyName && ev.propertyName !== "transform") return;
        clearSpringBack();
      };
      springOnEnd = done;
      drawerEl.addEventListener?.("transitionend", done);
      drawerEl.addEventListener?.("transitioncancel", done);
      springTimer = setTimeout(done, 340);
    };
    let dismissing = false, dismissTimer = 0, dismissOnEnd = null, dragClosedTimer = 0;
    const clearDismissState = (keepDragClosed = false) => {
      if (dismissTimer) { clearTimeout(dismissTimer); dismissTimer = 0; }
      if (!keepDragClosed && dragClosedTimer) { clearTimeout(dragClosedTimer); dragClosedTimer = 0; }
      if (dismissOnEnd) {
        drawerEl.removeEventListener?.("transitionend", dismissOnEnd);
        drawerEl.removeEventListener?.("transitioncancel", dismissOnEnd);
        dismissOnEnd = null;
      }
      dismissing = false;
      drawerEl._pendingDismissMotion = null;
      if (keepDragClosed && isDialog) drawerEl.classList.add("is-drag-closed");
      else drawerEl.classList.remove("is-drag-closed");
      drawerEl.classList.remove("is-dragging", "is-sheet-spring", "is-drag-dismissing");
      clearSheetDismissMotion(drawerEl, scrimEl);
      drawerEl.style.transform = "";
      if (isDialog) drawerEl.style?.removeProperty?.("--sheet-backdrop-opacity");
      clearSheetWillChange(drawerEl);
      if (scrimEl) {
        scrimEl.classList.remove("is-dragging", "is-sheet-spring", "is-drag-dismissing");
        scrimEl.style.opacity = "";
        clearSheetWillChange(scrimEl);
      }
    };
    const dismissWithSlideOut = (releaseVel = 0, currentOffset = 0, totalDist = 0) => {
      clearSpringBack();
      if (isReducedMotion()) {
        clearDismissState();
        closeFn();
        return;
      }
      if (dismissTimer) { clearTimeout(dismissTimer); dismissTimer = 0; }
      if (dismissOnEnd) {
        drawerEl.removeEventListener?.("transitionend", dismissOnEnd);
        drawerEl.removeEventListener?.("transitioncancel", dismissOnEnd);
        dismissOnEnd = null;
      }
      const motion = computeSheetDismissPhysics(releaseVel, currentOffset, totalDist);
      const armDismissEnd = (onDone) => {
        let settled = false;
        const onEnd = (ev) => {
          if (settled || (ev && ev.target !== drawerEl) || (ev?.propertyName && ev.propertyName !== "transform")) return;
          settled = true;
          onDone();
        };
        dismissOnEnd = onEnd;
        drawerEl.addEventListener?.("transitionend", onEnd);
        drawerEl.addEventListener?.("transitioncancel", onEnd);
        dismissTimer = setTimeout(onEnd, motion.durationMs + 70);
      };
      const startMotion = () => {
        dismissing = true;
        drawerEl.classList.add("is-drag-dismissing");
        promoteSheetWillChange(drawerEl, "transform", 0);
        if (scrimEl) {
          scrimEl.classList.add("is-drag-dismissing");
          promoteSheetWillChange(scrimEl, "opacity", 0);
        }
        applySheetDismissMotion(drawerEl, scrimEl, motion);
      };
      drawerEl.classList.remove("is-dragging", "is-sheet-spring");
      drawerEl.style.transform = "";
      if (scrimEl) {
        scrimEl.classList.remove("is-dragging", "is-sheet-spring");
        scrimEl.style.opacity = "";
      }
      if (!slideOutOnDismiss) {
        drawerEl._pendingDismissMotion = motion;
        closeFn();
        if (drawerEl._pendingDismissMotion === motion) {
          drawerEl._pendingDismissMotion = null;
          startMotion();
          armDismissEnd(() => clearDismissState());
        }
        return;
      }
      if (!scrimEl && isDialog) drawerEl.style?.setProperty?.("--sheet-backdrop-opacity", "0");
      startMotion();
      armDismissEnd(() => {
        clearDismissState(true);
        closeFn();
        if (isDialog) {
          const releaseClosed = () => {
            if (dragClosedTimer) { clearTimeout(dragClosedTimer); dragClosedTimer = 0; }
            drawerEl.classList.remove("is-drag-closed");
          };
          if (typeof requestAnimationFrame === "function") requestAnimationFrame(releaseClosed);
          dragClosedTimer = setTimeout(releaseClosed, 48);
        }
      });
    };
    const applyDragStyles = (firstFrame, offset, fadeDist) => {
      if (firstFrame) {
        clearSpringBack();
        clearMobileSheetOpen(drawerEl);
        clearMobileSheetSwap(drawerEl);
        promoteSheetWillChange(drawerEl, "transform", 0);
        drawerEl.classList.add("is-dragging");
        if (scrimEl) {
          clearMobileSheetOpen(scrimEl);
          promoteSheetWillChange(scrimEl, "opacity", 0);
          scrimEl.classList.add("is-dragging");
        }
      }
      drawerEl.style.transform = `translate3d(0, ${offset}px, 0)`;
      const ratio = Math.min(1, offset / fadeDist);
      const alpha = Math.max(0, 1 - ratio);
      if (scrimEl) {
        scrimEl.style.opacity = String(alpha);
      } else if (isDialog) {
        drawerEl.style?.setProperty?.("--sheet-backdrop-opacity", String(alpha));
      }
    };
    const clearDragStyles = (hadApplied, keepWillChangeForSettle, springBack) => {
      drawerEl.classList.remove("is-dragging");
      if (scrimEl) scrimEl.classList.remove("is-dragging");
      if (springBack && hadApplied) armSpringBack();
      else clearSpringBack();
      drawerEl.style.transform = "";
      if (isDialog) drawerEl.style?.removeProperty?.("--sheet-backdrop-opacity");
      if (scrimEl) scrimEl.style.opacity = "";
      if (hadApplied) {
        if (keepWillChangeForSettle) {
          promoteSheetWillChange(drawerEl, "transform", 320);
          if (scrimEl) promoteSheetWillChange(scrimEl, "opacity", 320);
        } else {
          clearSheetWillChange(drawerEl);
          if (scrimEl) clearSheetWillChange(scrimEl);
        }
      }
    };
    const createVel = () => {
      let prevY = 0, prevT = 0, smooth = 0, lastMoveT = 0;
      return {
        reset(y, t) { prevY = y; prevT = t; smooth = 0; lastMoveT = t; },
        sample(y, t) {
          const dt = t - prevT;
          if (dt >= 4) {
            const inst = (y - prevY) / dt;
            smooth = prevT === lastMoveT && smooth === 0 ? inst : (smooth * 0.35 + inst * 0.65);
            prevY = y;
            prevT = t;
          }
          lastMoveT = t;
        },
        release(totalDy, startT, nowT) {
          if (nowT - lastMoveT > 110) return 0;
          const avg = totalDy / Math.max(1, nowT - startT);
          return Math.max(smooth, avg);
        },
      };
    };
    cancelers.push(() => {
      clearSpringBack();
      if (dismissing || drawerEl.classList?.contains("is-drag-dismissing") || drawerEl.classList?.contains("is-drag-closed")) {
        clearDismissState();
      }
    });
    if (isDialog) {
      drawerEl.addEventListener("close", () => {
        clearSpringBack();
        if (!dismissing) clearDismissState();
        else drawerEl.classList.remove("is-drag-closed");
      });
    }
    drawerEl.addEventListener("click", (e) => {
      if (performance.now() < skipClickUntil) {
        e.preventDefault();
        e.stopPropagation();
      }
    }, true);
    const handleBtn = opt.handleClickCloses !== false ? zoneList[0] : null;
    handleBtn?.addEventListener("click", () => {
      if (performance.now() < skipClickUntil) return;
      closeFn();
    });

    // 1) Direct drag zones (top grabber pill & header bar): PointerEvents + touch PTR guard.
    for (const zone of zoneList) {
      if (!zone) continue;
      let startY = 0, startX = 0, startT = 0, lastY = 0, pid = null;
      let dragging = false, appliedDrag = false, pendingDy = 0, rafId = 0;
      let cachedH = 600, cachedFadeDist = 300, cachedThreshold = 96;
      let winBound = false, lastMoveEv = null;
      const vel = createVel();
      const cancelFrame = () => {
        if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId);
        rafId = 0;
      };
      const flushFrame = () => {
        rafId = 0;
        if (!dragging) return;
        const first = !appliedDrag;
        if (first) appliedDrag = true;
        applyDragStyles(first, pendingDy, cachedFadeDist);
      };
      const scheduleFrame = () => {
        if (rafId) return;
        if (typeof requestAnimationFrame === "function") {
          rafId = requestAnimationFrame(flushFrame);
        } else {
          flushFrame();
        }
      };
      const onMove = (e) => {
        if (e === lastMoveEv || pid !== e.pointerId) return;
        lastMoveEv = e;
        const dy = e.clientY - startY, dx = e.clientX - startX;
        const now = performance.now();
        lastY = e.clientY;
        if (!dragging) {
          if (Math.abs(dx) > 10 && Math.abs(dy) <= Math.abs(dx) * AXIS_RATIO) { resetDrag(false, false); return; }
          if (dy < 9) return;
          dragging = true;
          vel.reset(startY, startT);
          try { zone.setPointerCapture(e.pointerId); } catch {}
        }
        vel.sample(e.clientY, now);
        pendingDy = Math.max(0, dy);
        scheduleFrame();
      };
      const onWinUp = (e) => finish(e, false);
      const onWinCancel = (e) => finish(e, true);
      const onAbort = () => {
        if (pid !== null || dragging || appliedDrag) resetDrag(false, false);
      };
      const onVisChange = () => {
        if (document.hidden) onAbort();
      };
      const unbindWin = () => {
        if (!winBound) return;
        winBound = false;
        window.removeEventListener?.("pointermove", onMove);
        window.removeEventListener?.("pointerup", onWinUp);
        window.removeEventListener?.("pointercancel", onWinCancel);
        window.removeEventListener?.("blur", onAbort);
        document.removeEventListener?.("visibilitychange", onVisChange);
      };
      const bindWin = () => {
        if (winBound) return;
        winBound = true;
        window.addEventListener?.("pointermove", onMove);
        window.addEventListener?.("pointerup", onWinUp);
        window.addEventListener?.("pointercancel", onWinCancel);
        window.addEventListener?.("blur", onAbort);
        document.addEventListener?.("visibilitychange", onVisChange);
      };
      const resetDrag = (keepWillChangeForSettle = false, springBack = false) => {
        unbindWin();
        cancelFrame();
        pid = null;
        lastMoveEv = null;
        dragging = false;
        const hadApplied = appliedDrag;
        appliedDrag = false;
        clearDragStyles(hadApplied, keepWillChangeForSettle, springBack);
      };
      const finish = (e, cancelled) => {
        if (pid === null || (e && typeof e.pointerId === "number" && pid !== e.pointerId)) return;
        const wasDragging = dragging;
        const dy = Math.max(0, lastY - startY);
        const now = performance.now();
        const vy = wasDragging ? vel.release(dy, startT, now) : 0;
        const shouldClose = wasDragging && !cancelled && (dy >= cachedThreshold || (dy > 40 && vy > 0.45));
        if (wasDragging) skipClickUntil = now + 180;
        if (shouldClose) {
          unbindWin();
          cancelFrame();
          pid = null;
          lastMoveEv = null;
          dragging = false;
          appliedDrag = false;
          dismissWithSlideOut(vy, dy, cachedH);
          return;
        }
        resetDrag(wasDragging, wasDragging && !shouldClose);
      };
      cancelers.push(() => {
        if (pid !== null || dragging || appliedDrag || drawerEl.classList?.contains("is-dragging")) {
          resetDrag(false, false);
        }
      });
      const isBlockedDirectZoneTarget = (tgt) => {
        const hit = tgt?.closest?.("button:not(.sd-handle):not(.np-handle):not(.mob-sheet-handle), a, input, textarea, select, [popover]");
        if (!hit) return false;
        if (typeof opt.allowDragControl === "function" && opt.allowDragControl(hit)) return false;
        return true;
      };
      let tStartX = 0, tStartY = 0, tTracking = false, tIsControl = false;
      zone.addEventListener("touchstart", (e) => {
        tTracking = false;
        tIsControl = false;
        if (dismissing || !isSheetMode() || !isOpenFn() || !e.touches || e.touches.length !== 1) return;
        const tgt = typeof e.target?.closest === "function" ? e.target : e.target?.parentElement;
        if (isBlockedDirectZoneTarget(tgt)) return;
        tIsControl = !!(typeof opt.allowDragControl === "function" && opt.allowDragControl(tgt?.closest?.("button, a, [role='button']")));
        tStartX = e.touches[0].clientX;
        tStartY = e.touches[0].clientY;
        tTracking = true;
      }, { passive: true });
      zone.addEventListener("touchmove", (e) => {
        if (!tTracking || dismissing || !isSheetMode() || !isOpenFn() || !e.touches || e.touches.length !== 1) return;
        const dy = e.touches[0].clientY - tStartY;
        const dx = e.touches[0].clientX - tStartX;
        // Block CriOS / Safari native pull-to-refresh once past tap slop (9px on draggable control buttons, 4px elsewhere).
        const minPreventDy = tIsControl ? 9 : 4;
        if (dy >= minPreventDy && Math.abs(dy) >= Math.abs(dx) && e.cancelable) {
          e.preventDefault();
        }
      }, { passive: false });
      zone.addEventListener("touchend", () => { tTracking = false; tIsControl = false; }, { passive: true });
      zone.addEventListener("touchcancel", () => { tTracking = false; tIsControl = false; }, { passive: true });
      zone.addEventListener("pointerdown", (e) => {
        if (dismissing || !isSheetMode() || !isOpenFn()) return;
        if (e.pointerType === "mouse" && e.button !== 0) return;
        const tgt = typeof e.target?.closest === "function" ? e.target : e.target?.parentElement;
        if (isBlockedDirectZoneTarget(tgt)) return;
        cancelFrame();
        clearSpringBack();
        pid = e.pointerId;
        lastMoveEv = null;
        startY = lastY = e.clientY;
        startX = e.clientX;
        startT = performance.now();
        vel.reset(startY, startT);
        dragging = false;
        appliedDrag = false;
        pendingDy = 0;
        // Cache layout height once on pointerdown: zero layout reads during pointermove or release.
        const m = computeMetrics();
        cachedH = m.h;
        cachedFadeDist = m.fadeDist;
        cachedThreshold = m.threshold;
        bindWin();
      });
      zone.addEventListener("pointermove", onMove);
      zone.addEventListener("pointerup", (e) => finish(e, false));
      zone.addEventListener("pointercancel", (e) => finish(e, true));
      zone.addEventListener("lostpointercapture", (e) => {
        if (e.target !== zone) return;
        if (pid === null || (e && typeof e.pointerId === "number" && pid !== e.pointerId)) return;
        // Capture dropped mid-drag (e.g. iOS Safari edge/home-bar gesture hijack without pointerup):
        // never leave .is-dragging or an invisible opacity:0 scrim blocking #v-collie.
        finish(e, false);
      });
    }

    for (const area of scrollAreas) {
      if (!area) continue;
      let state = "idle"; // "idle" | "armed" | "dragging" | "rejected"
      let startX = 0, startY = 0, startT = 0, dragOriginY = 0, lastY = 0;
      let appliedDrag = false, pendingDy = 0, rafId = 0, tapControl = false;
      let cachedH = 600, cachedFadeDist = 300, cachedThreshold = 96;
      let trackedScrollers = [];
      let winBound = false;
      const vel = createVel();
      const cancelFrame = () => {
        if (rafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rafId);
        rafId = 0;
      };
      const flushTouchFrame = () => {
        rafId = 0;
        if (state !== "dragging") return;
        const first = !appliedDrag;
        if (first) appliedDrag = true;
        applyDragStyles(first, pendingDy, cachedFadeDist);
      };
      const scheduleTouchFrame = () => {
        if (rafId) return;
        if (typeof requestAnimationFrame === "function") {
          rafId = requestAnimationFrame(flushTouchFrame);
        } else {
          flushTouchFrame();
        }
      };
      const onTouchAbort = () => {
        if (state === "dragging" || appliedDrag) resetTouchDrag(false, false);
        else { unbindTouchWin(); state = "idle"; trackedScrollers = []; }
      };
      const onTouchVisChange = () => {
        if (document.hidden) onTouchAbort();
      };
      const unbindTouchWin = () => {
        if (!winBound) return;
        winBound = false;
        window.removeEventListener?.("blur", onTouchAbort);
        document.removeEventListener?.("visibilitychange", onTouchVisChange);
      };
      const bindTouchWin = () => {
        if (winBound) return;
        winBound = true;
        window.addEventListener?.("blur", onTouchAbort);
        document.addEventListener?.("visibilitychange", onTouchVisChange);
      };
      const resetTouchDrag = (keepWillChangeForSettle = false, springBack = false) => {
        unbindTouchWin();
        cancelFrame();
        state = "idle";
        trackedScrollers = [];
        const hadApplied = appliedDrag;
        appliedDrag = false;
        pendingDy = 0;
        clearDragStyles(hadApplied, keepWillChangeForSettle, springBack);
      };
      const rejectTouch = () => {
        unbindTouchWin();
        cancelFrame();
        state = "rejected";
        trackedScrollers = [];
      };
      const collectScrollAncestors = (target) => {
        const list = [];
        let cur = target;
        let sawArea = false;
        for (let depth = 0; cur && depth < 24; depth++) {
          if (typeof cur.scrollTop === "number") {
            if (cur.scrollTop > 0.5 || cur.scrollTop < -0.5) return null;
            list.push(cur);
          }
          if (cur === area) { sawArea = true; break; }
          cur = cur.parentElement;
        }
        if (!sawArea && typeof area.scrollTop === "number") {
          if (area.scrollTop > 0.5 || area.scrollTop < -0.5) return null;
          list.push(area);
        }
        return list;
      };
      cancelers.push(() => {
        if (state === "armed" || state === "dragging" || appliedDrag) {
          resetTouchDrag(false, false);
        } else {
          state = "idle";
          trackedScrollers = [];
        }
      });
      area.addEventListener("touchstart", (e) => {
        if (state === "dragging" || appliedDrag) resetTouchDrag(false, false);
        state = "idle";
        trackedScrollers = [];
        tapControl = false;
        if (dismissing || !isSheetMode() || !isOpenFn()) return;
        if (!e.touches || e.touches.length !== 1 || e._collieSheetPullClaimed) return;
        const rawTgt = e.target;
        const tgt = typeof rawTgt?.closest === "function" ? rawTgt : rawTgt?.parentElement;
        if (isInsideDirectZone(tgt || rawTgt)) return;
        if (typeof opt.canPullContent === "function" && !opt.canPullContent(tgt || rawTgt)) return;
        if (tgt?.closest?.(ignoreContentSel)) return;
        if (hasActiveTextSelection()) return;
        const scrollers = collectScrollAncestors(tgt || rawTgt);
        if (!scrollers) return;
        const m = computeMetrics();
        cachedH = m.h;
        cachedFadeDist = m.fadeDist;
        cachedThreshold = m.threshold;
        const t = e.touches[0];
        startX = t.clientX;
        startY = lastY = dragOriginY = t.clientY;
        startT = performance.now();
        vel.reset(startY, startT);
        pendingDy = 0;
        appliedDrag = false;
        tapControl = !!tgt?.closest?.('button, summary, a, label, [role="button"], [role="option"], [role="radio"]');
        trackedScrollers = scrollers;
        state = "armed";
        bindTouchWin();
      }, { passive: true });
      area.addEventListener("touchmove", (e) => {
        if (state !== "armed" && state !== "dragging") return;
        if (!e.touches || e.touches.length !== 1) {
          if (state === "dragging") resetTouchDrag(true, true);
          else rejectTouch();
          return;
        }
        const t = e.touches[0];
        const cx = t.clientX, cy = t.clientY;
        const dx = cx - startX, dy = cy - startY;
        const absDx = Math.abs(dx), absDy = Math.abs(dy);
        const now = performance.now();
        if (state === "armed") {
          if (e.cancelable === false) { rejectTouch(); return; }
          if (dy < -3) { rejectTouch(); return; }
          if (absDx > 5 && absDy <= absDx * AXIS_RATIO) { rejectTouch(); return; }
          for (let i = 0; i < trackedScrollers.length; i++) {
            const st = trackedScrollers[i].scrollTop;
            if (st > 0.5 || st < -0.5) { rejectTouch(); return; }
          }
          if (dy <= 3) return;
          if (absDy <= absDx * AXIS_RATIO) {
            if (absDx > 4) rejectTouch();
            return;
          }
          if ((now - startT) > LONG_PRESS_MS || hasActiveTextSelection()) {
            rejectTouch();
            return;
          }
          // Delay preventDefault until drag activates so tap jitter (<=8px) still clicks on WebKit,
          // while keeping tapControl (9px) below iOS UIKit's ~10pt scroll recognition threshold.
          const dragStartDist = tapControl ? 9 : 8;
          if (dy < dragStartDist) return;
          if (e.cancelable) e.preventDefault();
          if (stopTouchProp) e.stopPropagation();
          state = "dragging";
          trackedScrollers = [];
          dragOriginY = startY + dragStartDist;
          lastY = cy;
          vel.reset(dragOriginY, startT);
          vel.sample(cy, now);
          e._collieSheetPullClaimed = true;
          pendingDy = Math.max(0, cy - dragOriginY);
          scheduleTouchFrame();
          return;
        }
        if (e.cancelable === false) { resetTouchDrag(true, true); return; }
        if (e.cancelable) e.preventDefault();
        if (stopTouchProp) e.stopPropagation();
        e._collieSheetPullClaimed = true;
        lastY = cy;
        vel.sample(cy, now);
        pendingDy = Math.max(0, cy - dragOriginY);
        scheduleTouchFrame();
      }, { passive: false });
      const finishTouch = (cancelled) => {
        if (state !== "armed" && state !== "dragging") {
          state = "idle";
          trackedScrollers = [];
          return;
        }
        const wasDragging = state === "dragging";
        const moved = Math.max(0, lastY - dragOriginY);
        const now = performance.now();
        const vy = wasDragging ? vel.release(moved, startT, now) : 0;
        const shouldClose = wasDragging && !cancelled && (moved >= cachedThreshold || (moved > 36 && vy > 0.45));
        if (wasDragging) skipClickUntil = now + 140;
        if (shouldClose) {
          unbindTouchWin();
          cancelFrame();
          state = "idle";
          trackedScrollers = [];
          appliedDrag = false;
          pendingDy = 0;
          dismissWithSlideOut(vy, moved, cachedH);
          return;
        }
        resetTouchDrag(wasDragging, wasDragging && !shouldClose);
      };
      area.addEventListener("touchend", () => finishTouch(false), { passive: true });
      area.addEventListener("touchcancel", () => finishTouch(true), { passive: true });
    }

    // 3) Right-sliding touch drawers (761-1000px + pointer: coarse): horizontal right-swipe dismiss (pure translate3d(dx, 0, 0)).
    const allowRightSwipe = opt.allowRightSwipe !== undefined ? !!opt.allowRightSwipe : (!isDialog && !opt.isSheetMode);
    if (allowRightSwipe) {
      const isRightSwipeMode = () => isOverlaySidebarViewport() && isCoarsePrimary();
      let rState = "idle"; // "idle" | "armed" | "dragging" | "rejected"
      let rStartX = 0, rStartY = 0, rStartT = 0, rOriginX = 0, rLastX = 0;
      let rApplied = false, rPendingDx = 0, rRafId = 0;
      let rTotalW = 460, rFadeDist = 280, rThreshold = 96;
      let rTrackedHScrollers = [];
      let rWinBound = false;
      const rVel = createVel();
      const cancelRFrame = () => {
        if (rRafId && typeof cancelAnimationFrame === "function") cancelAnimationFrame(rRafId);
        rRafId = 0;
      };
      const applyRightDragStyles = (firstFrame, offset) => {
        if (firstFrame) {
          clearSpringBack();
          clearMobileSheetOpen(drawerEl);
          clearMobileSheetSwap(drawerEl);
          promoteSheetWillChange(drawerEl, "transform", 0);
          drawerEl.classList.add("is-dragging");
          if (scrimEl) {
            clearMobileSheetOpen(scrimEl);
            promoteSheetWillChange(scrimEl, "opacity", 0);
            scrimEl.classList.add("is-dragging");
          }
        }
        drawerEl.style.transform = `translate3d(${offset}px, 0, 0)`;
        const ratio = Math.min(1, offset / rFadeDist);
        const alpha = Math.max(0, 1 - ratio);
        if (scrimEl) scrimEl.style.opacity = String(alpha);
      };
      const flushRFrame = () => {
        rRafId = 0;
        if (rState !== "dragging") return;
        const first = !rApplied;
        if (first) rApplied = true;
        applyRightDragStyles(first, rPendingDx);
      };
      const scheduleRFrame = () => {
        if (rRafId) return;
        if (typeof requestAnimationFrame === "function") rRafId = requestAnimationFrame(flushRFrame);
        else flushRFrame();
      };
      const onRAbort = () => {
        if (rState === "dragging" || rApplied) resetRightDrag(false, false);
        else { unbindRWin(); rState = "idle"; rTrackedHScrollers = []; }
      };
      const onRVisChange = () => { if (document.hidden) onRAbort(); };
      const unbindRWin = () => {
        if (!rWinBound) return;
        rWinBound = false;
        window.removeEventListener?.("blur", onRAbort);
        document.removeEventListener?.("visibilitychange", onRVisChange);
      };
      const bindRWin = () => {
        if (rWinBound) return;
        rWinBound = true;
        window.addEventListener?.("blur", onRAbort);
        document.addEventListener?.("visibilitychange", onRVisChange);
      };
      const resetRightDrag = (keepWillChangeForSettle = false, springBack = false) => {
        unbindRWin();
        cancelRFrame();
        rState = "idle";
        drawerEl._sheetDragActive = false;
        rTrackedHScrollers = [];
        const hadApplied = rApplied;
        rApplied = false;
        rPendingDx = 0;
        clearDragStyles(hadApplied, keepWillChangeForSettle, springBack);
      };
      const rejectRight = () => {
        unbindRWin();
        cancelRFrame();
        rState = "rejected";
        rTrackedHScrollers = [];
      };
      const collectHScrollAncestors = (target) => {
        const list = [];
        let cur = target;
        for (let depth = 0; cur && depth < 24; depth++) {
          if (typeof cur.scrollLeft === "number") {
            if (cur.scrollLeft > 0.5) return null;
            list.push(cur);
          }
          if (cur === drawerEl) break;
          cur = cur.parentElement;
        }
        return list;
      };
      cancelers.push(() => {
        if (rState === "armed" || rState === "dragging" || rApplied) {
          resetRightDrag(false, false);
        } else {
          rState = "idle";
          rTrackedHScrollers = [];
        }
      });
      drawerEl.addEventListener("touchstart", (e) => {
        if (rState === "dragging" || rApplied) resetRightDrag(false, false);
        rState = "idle";
        rTrackedHScrollers = [];
        if (dismissing || !isRightSwipeMode() || !isOpenFn()) return;
        if (!e.touches || e.touches.length !== 1 || e._collieSheetPullClaimed) return;
        const tgt = e.target;
        if (tgt?.closest?.(ignoreContentSel)) return;
        if (hasActiveTextSelection()) return;
        const hScrollers = collectHScrollAncestors(tgt);
        if (!hScrollers) return;
        const w = drawerEl.offsetWidth || 460;
        rTotalW = w;
        rFadeDist = Math.max(200, w * 0.6);
        rThreshold = Math.min(110, Math.max(72, w * 0.24));
        const t = e.touches[0];
        rStartX = rLastX = rOriginX = t.clientX;
        rStartY = t.clientY;
        rStartT = performance.now();
        rVel.reset(rStartX, rStartT);
        rPendingDx = 0;
        rApplied = false;
        rTrackedHScrollers = hScrollers;
        rState = "armed";
        bindRWin();
      }, { passive: true });
      drawerEl.addEventListener("touchmove", (e) => {
        if (rState !== "armed" && rState !== "dragging") return;
        if (!e.touches || e.touches.length !== 1) {
          if (rState === "dragging") resetRightDrag(true, true);
          else rejectRight();
          return;
        }
        const t = e.touches[0];
        const cx = t.clientX, cy = t.clientY;
        const dx = cx - rStartX, dy = cy - rStartY;
        const absDx = Math.abs(dx), absDy = Math.abs(dy);
        const now = performance.now();
        if (rState === "armed") {
          if (dx < -3) { rejectRight(); return; }
          if (absDy > 5 && absDx <= absDy * AXIS_RATIO) { rejectRight(); return; }
          for (let i = 0; i < rTrackedHScrollers.length; i++) {
            if (rTrackedHScrollers[i].scrollLeft > 0.5) { rejectRight(); return; }
          }
          if (dx <= 3) return;
          if (absDx <= absDy * AXIS_RATIO) {
            if (absDy > 4) rejectRight();
            return;
          }
          if ((now - rStartT) > LONG_PRESS_MS || hasActiveTextSelection()) {
            rejectRight();
            return;
          }
          if (e.cancelable) e.preventDefault();
          if (dx < 8) return;
          rState = "dragging";
          drawerEl._sheetDragActive = true;
          rTrackedHScrollers = [];
          rOriginX = rStartX + 8;
          rLastX = cx;
          rVel.reset(rOriginX, rStartT);
          rVel.sample(cx, now);
          e._collieSheetPullClaimed = true;
          rPendingDx = Math.max(0, cx - rOriginX);
          scheduleRFrame();
          return;
        }
        if (e.cancelable) e.preventDefault();
        e._collieSheetPullClaimed = true;
        rLastX = cx;
        rVel.sample(cx, now);
        rPendingDx = Math.max(0, cx - rOriginX);
        scheduleRFrame();
      }, { passive: false });
      const finishRightTouch = (cancelled) => {
        if (rState !== "armed" && rState !== "dragging") {
          rState = "idle";
          rTrackedHScrollers = [];
          return;
        }
        const wasDragging = rState === "dragging";
        const moved = Math.max(0, rLastX - rOriginX);
        const now = performance.now();
        const vx = wasDragging ? rVel.release(moved, rStartT, now) : 0;
        const shouldClose = wasDragging && !cancelled && (moved >= rThreshold || (moved > 36 && vx > 0.45));
        if (wasDragging) skipClickUntil = now + 140;
        if (shouldClose) {
          unbindRWin();
          cancelRFrame();
          rState = "idle";
          drawerEl._sheetDragActive = false;
          rTrackedHScrollers = [];
          rApplied = false;
          rPendingDx = 0;
          dismissWithSlideOut(vx, moved, rTotalW);
          return;
        }
        resetRightDrag(wasDragging, wasDragging && !shouldClose);
      };
      drawerEl.addEventListener("touchend", () => finishRightTouch(false), { passive: true });
      drawerEl.addEventListener("touchcancel", () => finishRightTouch(true), { passive: true });
    }
  }
  bindDrawerSheetDrag(
    pane,
    fileScrim,
    [$("#fv-handle"), pane?.querySelector(".fv-head")],
    () => !!pane && !pane.hidden,
    () => {
      DrawerShell.clearNotesOverlay();
      closeFilePane({ dismissAll: true });
    },
    { scrollAreas: [$("#fv-body")] },
  );

