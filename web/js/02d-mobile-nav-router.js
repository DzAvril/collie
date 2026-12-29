  // ───────────────────────────── Mobile 100dvh Secondary Page & Single History Router (<=760px)
  // Single source of truth over window.history.state.collieMobPage.
  // Zero parallel history counters, zero async unwind timers, zero prototype patching.
  var mobDrawerOpen = false;
  var _mobRouterGen = 1;
  var _mobDrawerSavedScroll = 0;
  var _mobDrawerCloseTimer = 0;
  var _mobDrawerCloseOnEnd = null;
  var _mobDrawerEnterTimer = 0;
  var _mobDrawerCloseGen = 0;
  var _mobDrawerFocusRAF = 0;
  var _mobSheetStack = ["root"];
  var _mobSheetPaneTimers = { collie: 0, sub: 0 };
  var _mobSheetPaneOnEnds = { collie: null, sub: null };
  var _mobSheetFocusGen = 0;
  var _mobSheetFocusRAF = 0;
  var _mobModalDedupDepth = 0;
  var _mobSheetUnwindPending = 0;
  var _mobSheetUnwindTimer = 0;

  // ── 2) Single Browser History Router & 100dvh Dog Secondary Page ──
  function isCurrentHistoryMobPage() {
    const mp = typeof history !== "undefined" ? history.state?.collieMobPage : null;
    return !!(mp && typeof mp === "object" && mp.gen === _mobRouterGen && Array.isArray(mp.stack) && mp.stack.length > 0);
  }

  function stripMobPageFromState(raw) {
    if (!raw || typeof raw !== "object") return {};
    const copy = { ...raw };
    delete copy.collieMobPage;
    delete copy.collieFromMobPage;
    return copy;
  }

  function makeMobPageHistoryState(stack, modal = "", baseIdx = null) {
    const idx = typeof baseIdx === "number" ? baseIdx : (typeof navCur === "number" ? navCur : 0);
    return {
      collieMobPage: {
        gen: _mobRouterGen,
        stack: Array.isArray(stack) && stack.length ? stack.slice() : ["root"],
        modal: String(modal || ""),
        baseIdx: idx,
      },
    };
  }

  function writeMobPageHistoryState(method, stack, modal = "") {
    if (typeof history === "undefined" || typeof history[method] !== "function") return;
    const prevBase = history.state?.collieMobPage?.baseIdx;
    const baseIdx = typeof prevBase === "number" ? prevBase : (typeof navCur === "number" ? navCur : 0);
    try { history[method](makeMobPageHistoryState(stack, modal, baseIdx), "", location.href); } catch {}
  }
  function pushMobPageHistoryState(stack, modal = "") { writeMobPageHistoryState("pushState", stack, modal); }
  function replaceMobPageHistoryState(stack, modal = "") { writeMobPageHistoryState("replaceState", stack, modal); }
  function isMobileBottomSheetActive() { return !!(mobDrawerOpen && narrow() && document.body?.classList?.contains?.("show-main")); }
  function mobSheetDepth() { return Math.max(0, _mobSheetStack.length - 1); }
  function mobSheetTopPage() { return _mobSheetStack[_mobSheetStack.length - 1] || "root"; }
  function getMobSheetStack() { return _mobSheetStack.slice(); }

  function mobSheetSubpageTitle(page) {
    if (page === "collie") return typeof identityDisplayName === "function" ? identityDisplayName() : "Collie";
    if (page === "engine") return tx("collie.head.chooseEngine", "选择引擎");
    if (page === "maint") return tx("collie.head.maintFold", "排障与维护");
    if (page === "plugins") return tx("side.pluginPages", "插件页面");
    return "";
  }

  function cancelMobileDrawerFocusRestore() {
    _mobDrawerCloseGen++;
    if (_mobDrawerFocusRAF) { cancelAnimationFrame?.(_mobDrawerFocusRAF); _mobDrawerFocusRAF = 0; }
  }

  function cancelMobSheetPageFocus() {
    _mobSheetFocusGen++;
    if (_mobSheetFocusRAF) { cancelAnimationFrame?.(_mobSheetFocusRAF); _mobSheetFocusRAF = 0; }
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
    if (typeof requestAnimationFrame === "function") _mobSheetFocusRAF = requestAnimationFrame(apply);
    else apply();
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
        try { if (el.getAnimations().length === 0) settle(); } catch {}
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
    if (backBtn) backBtn.hidden = !sheetVisible;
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

  function applyMobSheetStackState(nextStack, opts = {}) {
    const target = Array.isArray(nextStack) && nextStack.length ? nextStack.slice() : ["root"];
    const top = target[target.length - 1] || "root";
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    _mobSheetStack = target;
    if (target.includes("collie")) {
      if (typeof prepareMobSheetColliePage === "function") prepareMobSheetColliePage({ ...opts, focusInside: false });
    } else if (typeof clearMobSheetCollieState === "function") {
      clearMobSheetCollieState();
    }
    if (top === "engine" || top === "maint" || top === "plugins") {
      renderMobSheetSub2(top);
      const s2 = $("#mob-sheet-sub2-scroll");
      if (s2 && !opts.keepSubScroll) s2.scrollTop = 0;
    }
    syncMobSheetStackDOM(opts);
  }

  function pushMobSheetPage(page, opts = {}) {
    if (page !== "collie" && page !== "engine" && page !== "maint" && page !== "plugins") return false;
    if (!isMobileBottomSheetActive()) return false;
    if (mobSheetTopPage() === page) return true;
    const nextStack = page === "collie"
      ? ["root", "collie"]
      : (page === "engine" || page === "maint")
        ? ["root", "collie", page]
        : ["root", "plugins"];
    applyMobSheetStackState(nextStack, opts);
    if (!opts.fromHistory && !opts.skipHistory) {
      pushMobPageHistoryState(_mobSheetStack, "");
    }
    if (opts.focusInside) {
      scheduleMobSheetFocus(page, () => {
        if (page === "collie") {
          const innerEl = $("#mob-sheet-ctrl-inner");
          return innerEl?.querySelector?.('[role="radio"][aria-checked="true"], [data-sheet-push="engine"], button:not(:disabled)') || $("#mob-sheet-back");
        }
        return $("#mob-sheet-sub2-scroll")?.querySelector?.("button:not(:disabled), a[href]") || $("#mob-sheet-back");
      });
    }
    return true;
  }

  function popMobSheetPage(opts = {}) {
    if (_mobSheetStack.length <= 1) return false;
    if (!opts.fromHistory && !opts.skipHistory && isCurrentHistoryMobPage() && typeof history?.back === "function") {
      history.back();
      return true;
    }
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

  function popMobSheetToRoot(opts = {}) {
    const curMp = typeof history !== "undefined" ? history.state?.collieMobPage : null;
    const histDepth = (curMp && curMp.gen === _mobRouterGen && Array.isArray(curMp.stack))
      ? Math.max(0, curMp.stack.length - 1)
      : 0;
    const wantUnwind = !opts.fromHistory && !opts.skipHistory && mobDrawerOpen && histDepth > 0;
    if (opts.immediate) {
      resetMobSheetStack({ immediate: true });
    } else {
      cancelMobSheetEdgeSwipe();
      cancelMobSheetPageFocus();
      _mobSheetStack = ["root"];
      if (typeof clearMobSheetCollieState === "function") clearMobSheetCollieState();
      syncMobSheetStackDOM(opts);
    }
    if (!wantUnwind) return;
    _mobModalDedupDepth = 0;
    _mobSheetUnwindPending++;
    clearTimeout(_mobSheetUnwindTimer);
    _mobSheetUnwindTimer = setTimeout(() => { _mobSheetUnwindPending = 0; _mobSheetUnwindTimer = 0; }, 160);
    try {
      if (histDepth === 1 && typeof history.back === "function") {
        history.back();
      } else if (typeof history.go === "function") {
        history.go(-histDepth);
      } else if (typeof history.back === "function") {
        history.back();
      } else {
        _mobSheetUnwindPending = Math.max(0, _mobSheetUnwindPending - 1);
        replaceMobPageHistoryState(["root"], "");
      }
    } catch {
      _mobSheetUnwindPending = Math.max(0, _mobSheetUnwindPending - 1);
      replaceMobPageHistoryState(["root"], "");
    }
  }

  function saveMobileDrawerScroll() {
    const rootScroll = $("#mob-sheet-root-scroll");
    if (rootScroll) _mobDrawerSavedScroll = Math.max(0, Math.round(rootScroll.scrollTop || 0));
    return _mobDrawerSavedScroll;
  }

  function clearMobileDrawerMotion(appEl = $("#app"), sideEl = $(".side")) {
    cancelMobSheetEdgeSwipe();
    cancelMobSheetPageFocus();
    if (_mobDrawerCloseTimer) { clearTimeout(_mobDrawerCloseTimer); _mobDrawerCloseTimer = 0; }
    if (_mobDrawerEnterTimer) { clearTimeout(_mobDrawerEnterTimer); _mobDrawerEnterTimer = 0; }
    if (_mobDrawerFocusRAF) {
      cancelAnimationFrame?.(_mobDrawerFocusRAF);
      _mobDrawerFocusRAF = 0;
    }
    if (_mobDrawerCloseOnEnd && sideEl) {
      sideEl.removeEventListener?.("transitionend", _mobDrawerCloseOnEnd);
      sideEl.removeEventListener?.("transitioncancel", _mobDrawerCloseOnEnd);
      _mobDrawerCloseOnEnd = null;
    }
    appEl?.classList?.remove?.("mob-drawer-closing", "mob-drawer-entering");
    if (sideEl) {
      sideEl.classList?.remove?.("is-dragging");
      if (typeof clearSheetDismissMotion === "function") clearSheetDismissMotion(sideEl);
      if (typeof clearSheetWillChange === "function") clearSheetWillChange(sideEl);
      if (sideEl.style) sideEl.style.transform = "";
    }
  }

  function setMobileDrawerOpen(next, opts = {}) {
    const appEl = $("#app");
    const sideEl = $(".side");
    const sf = $("#side-full") || $(".side .side-full");
    const mainEl = $(".main");
    const btn = $("#mob-drawer-btn");
    const sheetHeadBtn = $("#mob-sheet-head-btn");
    const backBtn = $("#mob-sheet-back");
    const subTitle = $("#mob-sheet-subtitle");
    if (!appEl) return;
    const canOpen = narrow() && !!document.body?.classList?.contains?.("show-main");
    const want = canOpen && !!next;
    const wasOpen = mobDrawerOpen || appEl.classList.contains("mob-drawer-open");
    const rootScroll = $("#mob-sheet-root-scroll");
    const preRootTop = want && rootScroll ? (rootScroll.scrollTop || 0) : 0;
    const closeGen = ++_mobDrawerCloseGen;
    clearMobileDrawerMotion(appEl, sideEl);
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
      if (!opts.immediate && !opts.fromPopReturn && (typeof gmLive !== "function" || gmLive())) {
        appEl.classList.add("mob-drawer-entering");
        _mobDrawerEnterTimer = setTimeout(() => {
          _mobDrawerEnterTimer = 0;
          appEl.classList.remove("mob-drawer-entering");
        }, 280);
      }
      if (typeof syncElVH === "function") syncElVH(sideEl);
      const thOpen = $("#toasts");
      if (thOpen?.children?.length > 0 && typeof syncToastTopOffset === "function") syncToastTopOffset(thOpen);
      expandMobileEngineeringGroups();
      if (Array.isArray(opts.restoreStack) && opts.restoreStack.length > 0) {
        applyMobSheetStackState(opts.restoreStack, { immediate: true, keepSubScroll: true });
      } else {
        resetMobSheetStack({ immediate: true });
      }
      if (rootScroll) {
        let targetTop = 0;
        if (typeof opts.scrollTop === "number") {
          _mobDrawerSavedScroll = Math.max(0, Math.round(opts.scrollTop));
          targetTop = _mobDrawerSavedScroll;
        } else if (opts.keepScroll) {
          if (wasOpen && preRootTop > 0) _mobDrawerSavedScroll = Math.round(preRootTop);
          targetTop = Math.max(0, Number(_mobDrawerSavedScroll) || 0);
        }
        if (preRootTop !== targetTop) rootScroll.scrollTop = targetTop;
      }
      if (sheetHeadBtn) sheetHeadBtn.hidden = false;
      if (backBtn) backBtn.hidden = false;
      if (typeof renderCollieHead === "function") renderCollieHead();
      btn?.setAttribute?.("aria-expanded", "true");
      if (typeof sideDirtyWhileClosed !== "undefined" && sideDirtyWhileClosed) {
        sideDirtyWhileClosed = false;
        if (typeof renderSide === "function") renderSide();
      } else if (typeof renderSide === "function" && !sideRenderedOnce) {
        renderSide();
      }
      if (!opts.fromHistory && !opts.skipHistory) {
        pushMobPageHistoryState(_mobSheetStack, "");
      }
      if (booted && !document.hidden && typeof loadExternal === "function") {
        setTimeout(() => { if (booted && !document.hidden && mobDrawerOpen) loadExternal({ minIntervalMs: 12000 }); }, 0);
      }
      if (opts.focusBack && backBtn) backBtn.focus?.({ preventScroll: true });
      if (typeof syncMobileHomeTopbar === "function") syncMobileHomeTopbar({ immediate: true });
      return;
    }

    if (opts.keepScroll) {
      saveMobileDrawerScroll();
    }
    _mobModalDedupDepth = 0;
    appEl.classList.remove("mob-drawer-open");
    const thClose = $("#toasts");
    if (thClose?.children?.length > 0 && typeof syncToastTopOffset === "function") syncToastTopOffset(thClose);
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
    if (!opts.fromHistory && !opts.skipHistory && !opts.pushingView && isCurrentHistoryMobPage()) {
      _mobRouterGen++;
      try { history.replaceState(stripMobPageFromState(history.state), "", location.href); } catch {}
    }

    const reduced = typeof vpReducedMotion === "function" ? vpReducedMotion() : false;
    const animateClose = wasOpen && !opts.immediate && narrow() && !reduced;
    const deferStackDOM = animateClose && typeof sideEl?.getAnimations === "function";
    resetMobSheetStack({ deferDOM: deferStackDOM });

    const hideChrome = () => {
      if (mobDrawerOpen) return;
      resetMobSheetStack({ immediate: true });
      if (sheetHeadBtn) sheetHeadBtn.hidden = true;
      if (backBtn) backBtn.hidden = true;
      if (subTitle) subTitle.hidden = true;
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
        if (_mobDrawerFocusRAF) cancelAnimationFrame?.(_mobDrawerFocusRAF);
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
      let settled = false;
      const settleClose = (ev) => {
        if (settled) return;
        if (ev && ev.target !== sideEl) return;
        if (ev && ev.propertyName && ev.propertyName !== "transform") return;
        settled = true;
        clearMobileDrawerMotion(appEl, sideEl);
        hideChrome();
        scheduleRestoreFocus();
      };
      _mobDrawerCloseOnEnd = settleClose;
      sideEl?.addEventListener?.("transitionend", settleClose);
      sideEl?.addEventListener?.("transitioncancel", settleClose);
      _mobDrawerCloseTimer = setTimeout(settleClose, 290);
    } else {
      clearMobileDrawerMotion(appEl, sideEl);
      hideChrome();
      restoreBtnFocus();
    }
    if (typeof syncMobileHomeTopbar === "function") syncMobileHomeTopbar({ immediate: true });
  }

  function dismissMobileDrawerForce() {
    _mobRouterGen++;
    if (mobDrawerOpen || $("#app")?.classList?.contains?.("mob-drawer-closing")) {
      setMobileDrawerOpen(false, { immediate: true, skipHistory: true });
    }
    if (typeof history !== "undefined" && history.state?.collieMobPage) {
      try { history.replaceState(stripMobPageFromState(history.state), "", location.href); } catch {}
    }
  }

  function popTopMobileOverlay(opts = {}) {
    if (!mobDrawerOpen) return false;
    if (isCurrentHistoryMobPage() && typeof history?.back === "function") {
      history.back();
      return true;
    }
    if (mobSheetDepth() > 0) return popMobSheetPage({ ...opts, fromHistory: true });
    setMobileDrawerOpen(false, { ...opts, fromHistory: true });
    return true;
  }

  function syncMobileModalHistory(modalName = "") {
    if (!mobDrawerOpen || !narrow()) return;
    const want = String(modalName || "");
    const cur = history.state?.collieMobPage;
    if (want) {
      if (!cur || cur.gen !== _mobRouterGen || cur.modal !== want) {
        _mobModalDedupDepth = 0;
        pushMobPageHistoryState(_mobSheetStack, want);
      }
      return;
    }
    if (cur && cur.gen === _mobRouterGen && cur.modal) {
      replaceMobPageHistoryState(_mobSheetStack, "");
      _mobModalDedupDepth++;
    }
  }

  function isIntModalDialogOpen() {
    const dlg = $("#int-modal");
    return !!(dlg && dlg.open && typeof dlg.close === "function");
  }

  function isQuotaPopoverOpen() {
    const pop = $("#quota-popover");
    if (!pop) return false;
    try { if (pop.matches?.(":popover-open")) return true; } catch {}
    return !!pop.classList?.contains?.(":popover-open");
  }

  function closeQuotaPopoverOverlay() {
    const pop = $("#quota-popover");
    if (!pop) return;
    if (typeof window !== "undefined" && typeof window.__collieQuota?.close === "function") {
      try { window.__collieQuota.close(); return; } catch {}
    }
    try { if (typeof pop.hidePopover === "function") pop.hidePopover(); } catch {}
    pop.classList?.remove?.(":popover-open");
  }

  function syncMobileNavHistoryDepth() {
    const modal = isQuotaPopoverOpen() ? "quota" : (isIntModalDialogOpen() ? "peers" : "");
    syncMobileModalHistory(modal);
  }

  function navigateFromMobileDrawer(targetHash, opts = {}) {
    const dest = String(targetHash || "").trim();
    if (!dest) return false;
    const isCollieHome = dest === "#/collie" || dest.startsWith("#/collie?");
    if (isCollieHome) {
      dismissMobileDrawerForce();
      if (location.hash !== dest) location.hash = dest;
      else if (typeof route === "function") route();
      return true;
    }
    // Secondary view push: preserve the Dog Page history entry right beneath so
    // Back / edge-swipe returns directly to the Dog Page at its exact stack & scroll.
    if (!isCurrentHistoryMobPage() && mobDrawerOpen) {
      replaceMobPageHistoryState(_mobSheetStack, "");
    }
    const rootScroll = $("#mob-sheet-root-scroll");
    if (rootScroll) _mobDrawerSavedScroll = Math.max(0, rootScroll.scrollTop || 0);
    queueMobileRouteAnim("push", { fromMobDrawer: true });
    setMobileDrawerOpen(false, { immediate: true, skipHistory: true, keepScroll: true, pushingView: true });
    const nextIdx = (typeof navCur === "number" ? navCur : 0) + 1;
    if (typeof history !== "undefined" && typeof history.pushState === "function") {
      try {
        history.pushState({ collieIdx: nextIdx, collieFromMobPage: true }, "", dest);
      } catch {
        location.hash = dest;
      }
    } else {
      location.hash = dest;
    }
    if (typeof route === "function") route();
    return true;
  }

  function stacksEqual(a, b) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
    for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
    return true;
  }

  function handleMobileNavPopState() {
    if (!narrow()) {
      if (mobDrawerOpen) dismissMobileDrawerForce();
      return false;
    }
    const mp = typeof history !== "undefined" ? history.state?.collieMobPage : null;
    const intModal = $("#int-modal");
    const intModalOpen = isIntModalDialogOpen();
    const quotaOpen = isQuotaPopoverOpen();

    if (_mobSheetUnwindPending > 0) {
      _mobSheetUnwindPending--;
      if (_mobSheetUnwindPending === 0) {
        clearTimeout(_mobSheetUnwindTimer);
        _mobSheetUnwindTimer = 0;
      }
      if (mp && mp.gen === _mobRouterGen && mobDrawerOpen) {
        const targetStack = Array.isArray(mp.stack) && mp.stack.length ? mp.stack : ["root"];
        if (!stacksEqual(targetStack, _mobSheetStack)) applyMobSheetStackState(targetStack, { fromHistory: true });
        return true;
      }
      return true;
    }

    // Stale entry from a forcibly dismissed session: leave drawer closed cleanly.
    if (mp && mp.gen !== _mobRouterGen) {
      if (mobDrawerOpen) setMobileDrawerOpen(false, { immediate: true, fromHistory: true });
      return false;
    }

    // Target state has an active mobile secondary page.
    if (mp && mp.gen === _mobRouterGen) {
      if (typeof mp.baseIdx === "number" && typeof navCur === "number") navCur = mp.baseIdx;
      const targetStack = Array.isArray(mp.stack) && mp.stack.length ? mp.stack : ["root"];
      const targetModal = String(mp.modal || "");

      // Returning from a secondary view (#/auto, #/devices, #/prefs, #/p/..., #/x/..., #/h/...)
      if (!mobDrawerOpen) {
        const fromOtherView = typeof view !== "undefined" && view !== "collie";
        if (fromOtherView) queueMobileRouteAnim("pop", { toMobDrawer: true });
        if (fromOtherView && typeof route === "function") route({ keepMobDrawer: true });
        setMobileDrawerOpen(true, {
          fromHistory: true,
          keepScroll: true,
          fromPopReturn: fromOtherView,
          immediate: !fromOtherView,
          restoreStack: targetStack,
        });
        return true;
      }

      // Already open: close Quota popover first if popped out of its modal frame.
      if (targetModal !== "quota" && quotaOpen) {
        closeQuotaPopoverOverlay();
        return true;
      }

      // Already open: close Peers modal if popped out of modal frame.
      if (targetModal !== "peers" && intModalOpen) {
        if (typeof closeIntModal === "function") closeIntModal("cancel");
        else try { intModal.close(); } catch {}
        return true;
      }

      // Deduplicate pre-modal frame ONLY when a modal frame was replaced in-place via ×/scrim/Esc.
      if (!targetModal && !intModalOpen && !quotaOpen && _mobModalDedupDepth > 0 && stacksEqual(targetStack, _mobSheetStack)) {
        _mobModalDedupDepth--;
        if (typeof history?.back === "function") history.back();
        return true;
      }

      applyMobSheetStackState(targetStack, { fromHistory: true });
      return true;
    }

    // Target state has no collieMobPage: if Dog Page was open, pop it closed cleanly.
    if (mobDrawerOpen) {
      if (quotaOpen) closeQuotaPopoverOverlay();
      if (intModalOpen) {
        if (typeof closeIntModal === "function") closeIntModal("cancel");
        else try { intModal.close(); } catch {}
      }
      setMobileDrawerOpen(false, { fromHistory: true, restoreFocus: true });
      return true;
    }
    return false;
  }

  $("#quota-popover")?.addEventListener?.("toggle", () => {
    if (mobDrawerOpen && narrow()) syncMobileNavHistoryDepth();
  });

