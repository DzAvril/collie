  const KB_FLIP_MIN_DELTA = 100;
  const KB_FLIP_MAX_DELTA = 360;
  const KB_FLIP_MS = 240;
  const KB_FLIP_TRANSITION = `transform ${KB_FLIP_MS}ms cubic-bezier(0.32, 0.72, 0, 1)`;
  // Cubic-bezier(0.32, 0.72, 0, 1) evaluator for iOS keyboard glide.
  function easeKbFlip(x) {
    if (x <= 0) return 0;
    if (x >= 1) return 1;
    let t = x;
    for (let i = 0; i < 5; i++) {
      const mt = 1 - t;
      const cx = 3 * mt * mt * t * 0.32 + 3 * mt * t * t * 0 + t * t * t;
      const dx = 3 * mt * mt * 0.32 + 6 * mt * t * (0 - 0.32) + 3 * t * t * (1 - 0);
      if (Math.abs(dx) < 1e-6) break;
      t = Math.min(1, Math.max(0, t - (cx - x) / dx));
    }
    const mt = 1 - t;
    return 3 * mt * mt * t * 0.72 + 3 * mt * t * t * 1 + t * t * t;
  }
  var lastVH = "";
  let lastVWNum = 0, lastVTop = "", setVHRAF = 0, setVHPinRAF = 0;
  let lastNarrow = null, lastBaseH = 0, lastSideLockH = "";
  var lastVHNum = 0, lastFH = 0, narrowBaseH = 0;
  var lastKI = -1, lastKT = -1, lastKbBottom = "", lastIsKbOpen = false, lastShortVp = false;
  var lastBlurAt = 0, kbBlurCheckTimer = 0, kbBlurResetTimer = 0, kbBlurFollowupTimer = 0;
  var kbUnfocusedHealTimer = 0, mobileReturnHealTimer1 = 0, mobileReturnHealTimer2 = 0;
  var staleVVUntilNextFocus = false;
  let rootVHSyncTimer = 0, rootVHStale = false, vvLastHeightTickAt = 0, vvLastShrankAt = 0, vvSettleTimer = 0, vvCapTimer = 0, vvMovingTimer = 0;
  function clearVVMoving() {
    if (vvMovingTimer) { clearTimeout(vvMovingTimer); vvMovingTimer = 0; }
    $("#app")?.classList?.remove?.("is-vv-moving");
  }
  function markVVMoving(ms = 220) {
    if (!narrow()) return;
    $("#app")?.classList?.add?.("is-vv-moving");
    if (vvMovingTimer) clearTimeout(vvMovingTimer);
    vvMovingTimer = setTimeout(clearVVMoving, ms);
  }
  function clearKbFlip(opts = {}) {
    if (kbFlipRAF && typeof cancelAnimationFrame === "function") {
      cancelAnimationFrame(kbFlipRAF);
    }
    kbFlipRAF = 0;
    if (kbFlipTimer) {
      clearTimeout(kbFlipTimer);
      kbFlipTimer = 0;
    }
    if (kbFlipPrimary && kbFlipOnEnd) {
      kbFlipPrimary.removeEventListener?.("transitionend", kbFlipOnEnd);
      kbFlipPrimary.removeEventListener?.("transitioncancel", kbFlipOnEnd);
    }
    const sc = kbFlipScroller;
    const hadMargin = kbFlipScrollerMargin;
    const pinTop = kbFlipScrollerPinTop;
    const prevEls = kbFlipEls;
    kbFlipPrimary = null;
    kbFlipOnEnd = null;
    kbFlipDir = 0;
    kbFlipFocusedEl = null;
    kbFlipScroller = null;
    kbFlipScrollerStartY = 0;
    kbFlipScrollerTargetY = 0;
    kbFlipScrollerCurY = 0;
    kbFlipScrollerPinTop = -1;
    kbFlipScrollerMargin = false;
    kbFlipBars = [];
    kbFlipBarStartY = 0;
    kbFlipBarCurY = 0;
    kbFlipEls = [];
    for (const el of prevEls) {
      if (!el?.style) continue;
      el.style.transition = "";
      el.style.transform = "";
      el.style.willChange = "";
    }
    if (sc?.style && hadMargin) {
      sc.style.marginBottom = "";
      if (!opts.deferPin && pinTop >= 0 && sc.isConnected) {
        markProgrammaticScroll(140);
        sc.scrollTop = pinTop;
        if (view === "collie" && sc === viewScroller("collie")) syncCollieResizeBaseline();
      }
    }
    $("#app")?.classList?.remove("kb-flip-open");
    if (opts.flushVH) {
      if (rootVHSyncPending) syncRootVHNow(true);
      if (view === "collie" && typeof syncSuperCompHeight === "function") syncSuperCompHeight();
      if (deferredViewportMask && !vvTransitioning) {
        const pending = deferredViewportMask;
        deferredViewportMask = 0;
        scheduleLiveUpdates(pending);
      }
      ensureInlineVisibleAfterViewportSettle();
    }
  }
  function startKbFlipTransition(rafNow) {
    kbFlipRAF = 0;
    if (!kbFlipEls.length) {
      clearKbFlip({ flushVH: true });
      return;
    }
    if (kbFlipScroller) {
      let t0 = 0;
      const step = (now) => {
        kbFlipRAF = 0;
        if (!kbFlipEls.length) return;
        const ts = typeof now === "number" && now > 0 ? now : performance.now();
        if (!t0) t0 = ts - 16.67;
        const p = Math.min(1, Math.max(0, (ts - t0) / KB_FLIP_MS));
        if (p >= 1) {
          clearKbFlip({ flushVH: true });
          return;
        }
        const e = easeKbFlip(p);
        kbFlipBarCurY = kbFlipBarStartY * (1 - e);
        const barTr = `translate3d(0, ${kbFlipBarCurY.toFixed(2)}px, 0)`;
        for (const el of kbFlipBars) {
          if (el?.style && el.isConnected) el.style.transform = barTr;
        }
        if (kbFlipScroller?.style && kbFlipScroller.isConnected) {
          kbFlipScrollerCurY = kbFlipScrollerStartY + (kbFlipScrollerTargetY - kbFlipScrollerStartY) * e;
          kbFlipScroller.style.transform = `translate3d(0, ${kbFlipScrollerCurY.toFixed(2)}px, 0)`;
        }
        kbFlipRAF = requestAnimationFrame(step);
      };
      step(typeof rafNow === "number" && rafNow > 0 ? rafNow : performance.now());
      return;
    }
    for (const el of kbFlipEls) {
      if (!el?.style || !el.isConnected) continue;
      el.style.transition = KB_FLIP_TRANSITION;
      el.style.transform = "translate3d(0, 0, 0)";
    }
    kbFlipPrimary = kbFlipEls.find((e) => e?.isConnected) || null;
    if (kbFlipPrimary) {
      kbFlipOnEnd = (ev) => {
        if (ev && ev.target !== kbFlipPrimary) return;
        if (ev && ev.propertyName && ev.propertyName !== "transform") return;
        clearKbFlip({ flushVH: true });
      };
      kbFlipPrimary.addEventListener?.("transitionend", kbFlipOnEnd);
      kbFlipPrimary.addEventListener?.("transitioncancel", kbFlipOnEnd);
    }
    if (kbFlipTimer) clearTimeout(kbFlipTimer);
    kbFlipTimer = setTimeout(() => clearKbFlip({ flushVH: true }), KB_FLIP_MS + 70);
  }
  function readKbFlipPlan(deltaH, pinInfo) {
    if (document.activeElement?.id === "recent-find-input") return null;
    const deltaPx = Math.min(Math.abs(deltaH), KB_FLIP_MAX_DELTA);
    const dir = deltaH > 0 ? 1 : -1;
    const bars = [];
    let scroller = null;
    const pushVis = (arr, el) => {
      if (el && el.style && !el.hidden && el.offsetParent) arr.push(el);
    };
    if (activeWorkerKey) {
      if (wdDrawer?.classList?.contains("is-sheet-opening")) return null;
      const wdComp = $("#wd-composer");
      if (wdComp && !wdComp.hidden) pushVis(bars, wdComp);
      else pushVis(bars, $("#wd-peek-foot"));
    } else if (view === "collie") {
      pushVis(bars, $("#super-composer"));
      scroller = $("#super-thread")?.parentElement || null;
    } else if (view === "ext") {
      pushVis(bars, $("#x-composer"));
      pushVis(bars, $("#v-ext")?.querySelector?.(".ext-bar"));
      scroller = $("#x-thread")?.parentElement || null;
    } else if (view === "pane") {
      pushVis(bars, $("#composer"));
      const keysEl = $("#keys");
      if (keysEl && curMode() === "screen") pushVis(bars, keysEl);
    }
    let contentShiftPx = 0;
    let pinScrollTop = -1;
    let barStartY = dir > 0 ? -deltaPx : deltaPx;
    const midOpenReversal = dir > 0 && kbFlipDir < 0 && kbFlipScrollerMargin && scroller && scroller === kbFlipScroller;
    if (scroller && scroller.style && scroller.offsetParent) {
      if (midOpenReversal) {
        // Mid-open dismiss: reverse smoothly from current visual Y.
        contentShiftPx = Math.min(Math.abs(kbFlipScrollerCurY), deltaPx);
        barStartY = Math.min(0, -deltaPx + kbFlipBarCurY);
      } else if (dir > 0) {
        // Keyboard dismiss: compute scrollTop clamp delta without mutating it.
        const oldSH = scroller.scrollHeight;
        const oldCH = scroller.clientHeight;
        const oldST = scroller.scrollTop;
        const newMaxST = Math.max(0, oldSH - (oldCH + deltaH));
        const clampedST = Math.min(oldST, newMaxST);
        contentShiftPx = Math.min(Math.max(0, oldST - clampedST), deltaPx);
      } else if (pinInfo.has(scroller)) {
        // Hold pre-shrink height, GPU-glide up, then commit scrollTop.
        const { sh: oldSH, ch: oldCH, st: oldST } = pinInfo.get(scroller);
        let contentH = oldSH;
        if (oldSH <= oldCH + 1) {
          let childBottom = 0;
          for (const ch of scroller.children || []) {
            if (!ch || ch.hidden || !ch.offsetHeight) continue;
            childBottom = Math.max(childBottom, (ch.offsetTop || 0) + ch.offsetHeight);
          }
          if (childBottom > 0) contentH = childBottom;
        }
        const newCH = Math.max(0, oldCH - Math.abs(deltaH));
        const newMaxST = Math.max(0, contentH - newCH);
        contentShiftPx = Math.min(Math.max(0, newMaxST - oldST), deltaPx);
        pinScrollTop = newMaxST;
      }
    }
    if (contentShiftPx < 2) {
      scroller = null;
      contentShiftPx = 0;
      pinScrollTop = -1;
    }
    if (!bars.length && !scroller) return null;
    return { dir, deltaPx, barStartY, bars, scroller, contentShiftPx, pinScrollTop };
  }
  function beginKbFlip(plan) {
    clearKbFlip({ deferPin: true });
    if (!plan) return;
    const { dir, deltaPx, barStartY, bars, scroller, contentShiftPx, pinScrollTop } = plan;
    kbFlipDir = dir;
    kbFlipFocusedEl = document.activeElement || null;
    const startY = typeof barStartY === "number" ? barStartY : (dir > 0 ? -deltaPx : deltaPx);
    kbFlipBarStartY = startY;
    kbFlipBarCurY = startY;
    kbFlipBars = bars.slice();
    if (dir < 0) $("#app")?.classList?.add("kb-flip-open");
    for (const el of bars) {
      el.style.willChange = "transform";
      el.style.transition = "none";
      el.style.transform = `translate3d(0, ${startY}px, 0)`;
      kbFlipEls.push(el);
    }
    if (scroller && contentShiftPx >= 2) {
      kbFlipScroller = scroller;
      scroller.style.willChange = "transform";
      scroller.style.transition = "none";
      if (dir > 0) {
        kbFlipScrollerStartY = -contentShiftPx;
        kbFlipScrollerTargetY = 0;
        kbFlipScrollerCurY = -contentShiftPx;
        scroller.style.transform = `translate3d(0, ${-contentShiftPx}px, 0)`;
        kbFlipScrollerMargin = false;
        kbFlipScrollerPinTop = -1;
      } else {
        kbFlipScrollerStartY = 0;
        kbFlipScrollerTargetY = -contentShiftPx;
        kbFlipScrollerCurY = 0;
        scroller.style.marginBottom = `${-contentShiftPx}px`;
        scroller.style.transform = "translate3d(0, 0px, 0)";
        kbFlipScrollerMargin = true;
        kbFlipScrollerPinTop = pinScrollTop;
      }
      kbFlipEls.push(scroller);
    }
    kbFlipTimer = setTimeout(() => clearKbFlip({ flushVH: true }), KB_FLIP_MS + 110);
    if (typeof requestAnimationFrame === "function") {
      kbFlipRAF = requestAnimationFrame(startKbFlipTransition);
    } else {
      clearKbFlip({ flushVH: true });
    }
  }
  function hasViewportOverlayOpen() {
    return !!(
      activeWorkerKey || notesOpen || superSearchOpen
      || pickOpen || dirCtx
      || ($("#file-view") && !$("#file-view").hidden)
      || ($("#lightbox") && $("#lightbox").open)
      || document.querySelector("dialog[open]")
    );
  }
  function hasWideRootVHOverlayOpen() {
    return !!(superSearchOpen || pickOpen || dirCtx || $("#lightbox")?.open || document.querySelector("dialog[open]"));
  }
  function isIPadTouchDevice() {
    const plat = typeof navigator !== "undefined" ? String(navigator.platform || "") : "";
    const ua = typeof navigator !== "undefined" ? String(navigator.userAgent || "") : "";
    const mtp = typeof navigator !== "undefined" ? Number(navigator.maxTouchPoints || 0) : 0;
    if (/iPad|iPhone|iPod/i.test(plat) || /iPad|iPhone|iPod/i.test(ua)) return true;
    return /Mac/i.test(plat) && mtp > 1;
  }
  // Resolve real drawable viewport height in narrow mode.
  // Never inflate from screen.height or a stale baseline: when iOS PWA WebKit
  // leaves both innerHeight and visualViewport.height shrunk after keyboard
  // dismiss, stretching #app beyond the real viewport clips content and hides
  // the bottom composer past the viewport edge.
  function resolveNarrowFullHeight(winH, vvH, zoomed = false) {
    return Math.max(winH > 0 ? winH : 0, (!zoomed && vvH > 0) ? vvH : 0);
  }
  function isTabletTouchLockEligible() { return isCoarsePrimary() || isIPadTouchDevice(); }
  function isKeyboardEditableEl(el) {
    if (!el) return false;
    const tag = String(el.tagName || "").toUpperCase();
    const nonKbType = /^(file|checkbox|radio|button|submit|reset|image|range|color|hidden)$/i;
    if (tag === "TEXTAREA") return !el.disabled && !el.readOnly;
    if (tag === "INPUT") {
      const type = String(el.type || el.getAttribute?.("type") || "text").trim();
      return !nonKbType.test(type) && !el.disabled && !el.readOnly;
    }
    if (el.isContentEditable) return true;
    if (typeof el.matches === "function") {
      if (el.matches("textarea, [contenteditable]")) return !el.disabled && !el.readOnly;
      if (el.matches("input")) {
        const type = String(el.type || el.getAttribute?.("type") || "text").trim();
        return !nonKbType.test(type) && !el.disabled && !el.readOnly;
      }
    }
    return false;
  }
  function isEditableFocused() {
    return isKeyboardEditableEl(document.activeElement);
  }
  function setCSSVar(el, k, v) {
    const st = el?.style;
    if (typeof st?.setProperty !== "function") return;
    if (v === "") { if (st.getPropertyValue?.(k)) st.removeProperty?.(k); }
    else if (st.getPropertyValue?.(k) !== v) st.setProperty(k, v);
  }
  function applyWideKeyboardInsets(kbTop, kbInset) {
    for (const sel of [".main", "#v-collie", "#file-view", "#worker-drawer", "#notes-pane", "#super-search"]) {
      const el = $(sel);
      setCSSVar(el, "--kb-top", kbTop);
      setCSSVar(el, "--kb-inset", kbInset);
    }
  }
  function cancelUnfocusedViewportHeal() {
    if (kbUnfocusedHealTimer) { clearTimeout(kbUnfocusedHealTimer); kbUnfocusedHealTimer = 0; }
  }
  function cancelMobileReturnHealTimers() {
    if (mobileReturnHealTimer1) { clearTimeout(mobileReturnHealTimer1); mobileReturnHealTimer1 = 0; }
    if (mobileReturnHealTimer2) { clearTimeout(mobileReturnHealTimer2); mobileReturnHealTimer2 = 0; }
  }
  function forceResetStuckViewport(opts = {}) {
    if (isEditableFocused()) return false;
    const appEl = $("#app");
    const isN = narrow();
    const v = window.visualViewport;
    const vvH = (v && typeof v.height === "number" && v.height > 0) ? Math.round(v.height) : 0;
    const vvTop = v ? Math.max(0, Math.round(v.offsetTop || 0)) : 0;
    const zoomed = !!(v && typeof v.scale === "number" && v.scale > 1.02);
    if (zoomed) return false;
    const curScrollY = window.scrollY || 0;
    const curScrollX = window.scrollX || 0;
    const scheduleJumpSync = () => {
      if (view !== "collie" || opts.skipJump) return;
      if (typeof requestAnimationFrame === "function") {
        requestAnimationFrame(() => { if (view === "collie") updateSuperJump(); });
      } else {
        updateSuperJump();
      }
    };
    if (isN) {
      const winH = (typeof innerHeight === "number" && innerHeight > 0) ? Math.round(innerHeight) : 0;
      const fhNow = resolveNarrowFullHeight(winH, vvH, zoomed) || lastVHNum;
      const appHeightRaw = appEl?.style?.height || "";
      const appHeightNum = appHeightRaw ? parseFloat(appHeightRaw) : NaN;
      const vvGap = (vvH > 0 && fhNow > 0) ? (fhNow - vvH) : 0;
      // Narrow iOS form accessory bar / bottom toolbar (24px < gap <= 100px):
      // respect real visualViewport.height instead of pulling #app back to fh.
      const narrowAccessoryBar = vvGap > 24 && vvGap <= 100;
      const targetH = narrowAccessoryBar ? vvH : fhNow;
      const targetKbBottom = narrowAccessoryBar ? (vvGap + "px") : "0px";
      const vvStuck = vvGap > 100;
      const appHeightZero = Number.isFinite(appHeightNum) && appHeightNum <= 0;
      const appStuck = targetH > 0 && (
        appHeightZero
        || lastVH === "0px"
        || (lastVHNum > 0 && (narrowAccessoryBar ? Math.abs(lastVHNum - targetH) > 2 : Math.abs(lastVHNum - targetH) > 24))
        || (appHeightNum > 0 && (narrowAccessoryBar ? Math.abs(appHeightNum - targetH) > 2 : Math.abs(appHeightNum - targetH) > 24))
      );
      const vtopStuck = !!(lastVTop && lastVTop !== "0px");
      const wideInsetStuck = (lastKI > 0) || (lastKT > 0);
      const kbBottomStuck = !!(lastKbBottom && lastKbBottom !== targetKbBottom);
      const needsReset = !!(vvStuck || appStuck || vtopStuck || wideInsetStuck || kbBottomStuck || lastIsKbOpen || vvTop > 2);
      if (!needsReset) return false;
      if (isKbFlipActive()) clearKbFlip();
      clearVVMoving();
      if (vvStuck || vvTop > 2) staleVVUntilNextFocus = true;
      if (wideInsetStuck) {
        lastKI = 0;
        lastKT = 0;
        applyWideKeyboardInsets("0px", "0px");
      }
      if (targetH > 0) {
        if (appEl?.style) {
          appEl.style.height = targetH + "px";
          appEl.style.setProperty("--vtop", "0px");
        }
        lastVH = targetH + "px";
        lastVHNum = targetH;
        lastFH = fhNow;
        narrowBaseH = fhNow;
        lastVTop = "0px";
        lastKbBottom = targetKbBottom;
        rootVHStale = false;
        syncMobileOverlayInsets("0px", targetKbBottom);
        setRootVH(lastVH);
      }
      if (lastIsKbOpen) {
        lastIsKbOpen = false;
        appEl?.classList?.remove?.("is-kb-open");
      }
      if (view === "collie" && typeof scheduleSuperCompHeightSync === "function") scheduleSuperCompHeightSync();
      try { window.scrollTo?.(0, 0); } catch {}
      scheduleJumpSync();
      activeJump?.scheduleRecheck?.();
      return true;
    }
    const winH = (typeof innerHeight === "number" && innerHeight > 0) ? Math.round(innerHeight) : 0;
    const mightBeStuck = (lastKI > 0) || (lastKT > 0) || lastIsKbOpen || (vvH > 0 && winH > 0 && vvH < winH - 40);
    if (!mightBeStuck) return false;
    const rawAppH = (appEl && !appEl.hidden && !appEl.style?.height && typeof appEl.clientHeight === "number" && appEl.clientHeight > 0)
      ? Math.round(appEl.clientHeight) : 0;
    const appHNow = rawAppH > 0 ? rawAppH : winH;
    const vvStuck = vvH > 0 && appHNow > 0 && vvH < appHNow - 40;
    if ((lastKI > 0) || (lastKT > 0) || vvStuck || lastIsKbOpen) {
      clearVVMoving();
      if (vvStuck || vvTop > 2) staleVVUntilNextFocus = true;
      lastKI = 0;
      lastKT = 0;
      applyWideKeyboardInsets("0px", "0px");
      if (lastIsKbOpen) {
        lastIsKbOpen = false;
        appEl?.classList?.remove?.("is-kb-open");
      }
      if (view === "collie" && typeof scheduleSuperCompHeightSync === "function") scheduleSuperCompHeightSync();
      if (curScrollY > 0) {
        try { window.scrollTo?.(0, 0); } catch {}
      }
      scheduleJumpSync();
      activeJump?.scheduleRecheck?.();
      return true;
    }
    return false;
  }
  function scheduleUnfocusedViewportHeal(delayMs = 450) {
    cancelUnfocusedViewportHeal();
    kbUnfocusedHealTimer = setTimeout(() => {
      kbUnfocusedHealTimer = 0;
      if (!isEditableFocused()) forceResetStuckViewport();
    }, delayMs);
  }
  function resetWideKeyboardInsetsOnRoute() {
    if (isEditableFocused()) {
      const ae = document.activeElement;
      const aeView = ae?.closest?.(".view");
      const aeInHiddenSide = narrow() && !!document.body?.classList?.contains?.("show-main") && !!ae?.closest?.(".side");
      if ((aeView && (aeView.hidden || aeView.classList?.contains?.("is-parked"))) || aeInHiddenSide) {
        ae.blur?.();
      } else {
        return;
      }
    }
    if (narrow()) {
      forceResetStuckViewport({ skipJump: true });
      return;
    }
    if ((lastKI > 0) || (lastKT > 0)) {
      staleVVUntilNextFocus = true;
      lastKI = 0;
      lastKT = 0;
      applyWideKeyboardInsets("0px", "0px");
      const appEl = $("#app");
      if (lastIsKbOpen) {
        lastIsKbOpen = false;
        appEl?.classList?.remove?.("is-kb-open");
      }
      if ((window.scrollY || 0) > 0) {
        try { window.scrollTo?.(0, 0); } catch {}
      }
    }
  }
  function syncMobileOverlayInsets(vtop, kbBottom, activeOnly = false) {
    for (const sel of ["#login", "#super-search", "#toasts"]) {
      const el = $(sel);
      if (!activeOnly || !el?.hidden) setCSSVar(el, "--vtop", vtop);
    }
    const kbTargets = [dirPop, pickPop, $("#quota-popover")];
    for (const dlg of document?.querySelectorAll?.(activeOnly ? "dialog[open]" : "dialog") || []) {
      kbTargets.push(dlg);
      const dst = dlg?.style;
      if (dst?.setProperty && dst.getPropertyValue?.("--vtop") !== vtop) dst.setProperty("--vtop", vtop);
    }
    for (const el of kbTargets) if (!activeOnly || !el?.hidden || el?.open) setCSSVar(el, "--kb-bottom", kbBottom);
  }
  function applyWideBaseHeight(h) {
    for (const sel of [".side", "#side-full"]) {
      const st = $(sel)?.style;
      if (typeof st?.setProperty !== "function") continue;
      if (h) {
        if (st.getPropertyValue?.("--side-full-h") !== h) st.setProperty("--side-full-h", h);
      } else if (st.getPropertyValue?.("--side-full-h")) {
        st.removeProperty?.("--side-full-h");
      }
    }
  }
  function setVHProp(el, v) {
    const st = el?.style;
    if (typeof st?.setProperty === "function" && st.getPropertyValue?.("--vh") !== v) st.setProperty("--vh", v);
  }
  function syncElVH(el, v = lastVH) {
    const val = v || (typeof window !== "undefined" && window.innerHeight > 0 ? window.innerHeight + "px" : "");
    if (el && val) setVHProp(el, val);
  }
  function syncVHConsumers(v, opts = null) {
    if (!v) return;
    const activeOnly = !!opts?.activeOnly;
    for (const sel of [
      ".side",
      "#super-input", "#input", "#x-input", "#wd-input",
      "#file-view", "#worker-drawer", "#notes-pane",
      "#super-search", "#super-search-card", "#super-search-list",
      "#login", "#quota-popover", "#collie-head-pop", "#side-plugins-pop", "#hub-switch-pop", "#pending-list", "#cite-suggest",
      "#wd-topic-menu", "#wd-more-menu", "#mob-wk-switch-pop", "#tsb-more-menu", "#msg-more-menu",
    ]) {
      const el = $(sel);
      if (activeOnly && el?.hidden) continue;
      setVHProp(el, v);
    }
    if (!activeOnly || !pickPop?.hidden) setVHProp(pickPop, v);
    if (!activeOnly || !dirPop?.hidden) setVHProp(dirPop, v);
    const lb = $("#lightbox");
    if (lb && (!activeOnly || lb.open)) {
      setVHProp(lb, v);
      setVHProp($(".lb-img", lb), v);
      setVHProp($(".lb-svg", lb), v);
    }
    if (typeof document?.querySelectorAll === "function") {
      for (const dlg of document.querySelectorAll(activeOnly ? "dialog[open]" : "dialog")) setVHProp(dlg, v);
    }
    if ($("#file-view") && !$("#file-view").hidden) {
      setVHProp($("#file-view")?.querySelector?.(".att-video-el"), v);
      setVHProp($("#file-view")?.querySelector?.(".fv-html-sandbox"), v);
    }
    if ($("#worker-drawer") && !$("#worker-drawer").hidden) {
      syncStartupBriefVH($("#wd-thread"), lastVH || v);
    }
    if (view === "pane") {
      syncStartupBriefVH($("#thread"), lastVH || v);
    }
    if (document.body?.classList?.contains("reading-file")) {
      setVHProp($(".rv-video .att-video-el"), v);
      setVHProp($(".rv-container.is-csv .csv-stage"), v);
      setVHProp($("#rv-body .fv-html-sandbox"), v);
    }
  }
  function setRootVH(v, opts = {}) {
    if (!opts.consumersOnly) setVHProp(document.documentElement, v);
    syncVHConsumers(v, opts);
  }
  function syncRootVHNow(force = false) {
    if (rootVHSyncTimer) { clearTimeout(rootVHSyncTimer); rootVHSyncTimer = 0; }
    if (!lastVH) return;
    const isN = narrow();
    if (!force && isN && isKbFlipActive() && !hasViewportOverlayOpen()) {
      rootVHSyncPending = true;
      return;
    }
    rootVHSyncPending = false;
    if (isN) {
      const writeRoot = rootVHStale || (force && !lastIsKbOpen);
      rootVHStale = false;
      setRootVH(lastVH, { consumersOnly: !writeRoot });
      return;
    }
    rootVHStale = false;
    const ov = hasWideRootVHOverlayOpen();
    setRootVH((!ov && lastBaseH > 0) ? (lastBaseH + "px") : lastVH, { consumersOnly: !force && ov });
  }
  let commentKbSettleTimer1 = 0, commentKbSettleTimer2 = 0;
  function cancelCommentKeyboardSettle() {
    if (commentKbSettleTimer1) { clearTimeout(commentKbSettleTimer1); commentKbSettleTimer1 = 0; }
    if (commentKbSettleTimer2) { clearTimeout(commentKbSettleTimer2); commentKbSettleTimer2 = 0; }
  }
  function scheduleCommentKeyboardSettle() {
    cancelCommentKeyboardSettle();
    const run = () => {
      setVH();
      ensureInlineVisibleAfterViewportSettle(true);
    };
    commentKbSettleTimer1 = setTimeout(() => { commentKbSettleTimer1 = 0; run(); }, 160);
    commentKbSettleTimer2 = setTimeout(() => { commentKbSettleTimer2 = 0; run(); }, 340);
  }
  function ensureInlineVisibleAfterViewportSettle(force = false) {
    const recentShrink = !!(vvLastShrankAt && performance.now() - vvLastShrankAt <= 1500);
    const kbNow = !!(lastIsKbOpen || lastKI > 0 || lastKT > 0);
    if (!force && !recentShrink) return;
    if (openInlineDecisionId) {
      let cur = getActiveInlineFocus();
      if (!cur && lastInlineFocusMeta?.id === openInlineDecisionId) {
        const sc = inlineScroller();
        if (sc?.isConnected) cur = { entryId: openInlineDecisionId, scroller: sc };
      }
      if (cur && cur.entryId === openInlineDecisionId && cur.scroller?.isConnected && (recentShrink || kbNow)) {
        ensureInlineCardVisible(cur.scroller, cur.entryId, { instant: true });
      }
      return;
    }
    if (view === "collie" && replyTo?.entry && (recentShrink || kbNow || narrow())) {
      const ae = document.activeElement;
      const reDraftVisible = !$("#re-draft")?.hidden;
      if (ae?.id === "super-input" || reDraftVisible) {
        const sc = viewScroller("collie");
        if (sc?.isConnected) ensureReplyTargetVisible(sc, replyTo.entry, { instant: true });
      }
    }
  }
  function endViewportTransition() {
    if (vvSettleTimer) { clearTimeout(vvSettleTimer); vvSettleTimer = 0; }
    if (vvCapTimer) { clearTimeout(vvCapTimer); vvCapTimer = 0; }
    vvTransitioning = false;
    clearVVMoving();
    syncRootVHNow();
    if (narrow()) syncMobileOverlayInsets(lastVTop || "0px", lastKbBottom || "0px");
    if (deferredViewportMask && !isKbFlipActive()) {
      const pending = deferredViewportMask;
      deferredViewportMask = 0;
      scheduleLiveUpdates(pending);
    }
    if (view === "collie" && !isKbFlipActive() && typeof syncSuperCompHeight === "function") {
      syncSuperCompHeight();
    }
    if (typeof reanchorCollieOnViewportChange === "function" && view === "collie" && !isKbFlipActive()) {
      reanchorCollieOnViewportChange();
    }
    scheduleSyncComposerPopovers();
    ensureInlineVisibleAfterViewportSettle();
  }
  function noteViewportHeightTick() {
    const now = performance.now();
    const rapidBurst = vvLastHeightTickAt > 0 && (now - vvLastHeightTickAt) <= 120;
    vvLastHeightTickAt = now;
    if (rapidBurst) {
      vvTransitioning = true;
      if (!vvCapTimer) {
        vvCapTimer = setTimeout(() => {
          vvCapTimer = 0;
          if (vvTransitioning) endViewportTransition();
        }, 380);
      }
    }
    if (vvSettleTimer) clearTimeout(vvSettleTimer);
    vvSettleTimer = setTimeout(() => {
      vvSettleTimer = 0;
      if (vvTransitioning) endViewportTransition();
      else {
        syncRootVHNow();
        scheduleSyncComposerPopovers();
        ensureInlineVisibleAfterViewportSettle();
      }
    }, 130);
  }
  let orientSettleUntil = 0, orientSyncRAF = 0, orientSyncTimer1 = 0, orientSyncTimer2 = 0;
  function setVH() {
    refreshViewportSnap();
    const v = window.visualViewport, isN = narrow();
    const appEl = $("#app");
    const nextVHNum = Math.round(v ? v.height : innerHeight);
    const nextVWNum = Math.round((v && typeof v.width === "number" && v.width > 0) ? v.width : innerWidth);
    const nextVTopNum = v ? Math.max(0, Math.round(v.offsetTop)) : 0;
    const rawWinH = (typeof innerHeight === "number" && innerHeight > 0) ? Math.round(innerHeight) : 0;
    const zoomed = !!(v && typeof v.scale === "number" && v.scale > 1.02);
    const widthChanged = !!lastVH && lastVWNum > 0 && Math.abs(nextVWNum - lastVWNum) > 2;
    const modeChg = lastNarrow !== null && lastNarrow !== isN;
    const anyEditable = isEditableFocused();
    const settlingOrientNarrow = isN && orientSettleUntil > 0 && performance.now() < orientSettleUntil && !anyEditable;
    const fh = isN
      ? (resolveNarrowFullHeight(rawWinH, nextVHNum, zoomed) || nextVHNum)
      : (rawWinH > 0 ? rawWinH : nextVHNum);

    const rawAppH = (!isN && !modeChg && appEl && !appEl.hidden && !appEl.style?.height
      && typeof appEl.clientHeight === "number" && appEl.clientHeight > 0)
      ? Math.round(appEl.clientHeight)
      : 0;
    const appH = !isN ? (rawAppH > 0 ? rawAppH : fh) : fh;
    const coarsePrimary = !isN && isCoarsePrimary();
    const tabletTouch = !isN && isTabletTouchLockEligible();
    const editable = !isN && anyEditable;
    let effVHNum = nextVHNum;
    let effVTopNum = nextVTopNum;
    const narrowVVGap = (isN && !zoomed && fh > 0 && nextVHNum > 0) ? (fh - nextVHNum) : 0;
    const narrowAccessoryBar = narrowVVGap > 24 && narrowVVGap <= 100;
    if (!lastVH && isN && !zoomed && !anyEditable && narrowVVGap > 100) {
      staleVVUntilNextFocus = true;
    }
    if (staleVVUntilNextFocus) {
      const recovered = anyEditable || widthChanged || modeChg || ((isN ? (nextVHNum >= fh - 24) : (nextVHNum >= appH - 20)) && nextVTopNum <= 2);
      if (recovered) {
        staleVVUntilNextFocus = false;
      } else if (narrowAccessoryBar) {
        effVHNum = nextVHNum;
        effVTopNum = nextVTopNum <= 2 ? nextVTopNum : 0;
      } else {
        effVHNum = isN ? fh : appH;
        effVTopNum = 0;
      }
    }
    if (!(effVHNum > 0)) return;
    let nextBaseH = 0;
    let nextNarrowBaseH = 0;
    let nextSideLockH = "";
    if (!isN) {
      const maxCurH = Math.max(fh, appH, effVHNum);
      const settlingOrient = orientSettleUntil > 0 && performance.now() < orientSettleUntil && !editable && !lastKI;
      if (!lastBaseH || widthChanged || modeChg || settlingOrient) {
        nextBaseH = maxCurH;
      } else if (maxCurH >= lastBaseH) {
        nextBaseH = maxCurH;
      } else {
        const drop = lastBaseH - Math.min(fh, appH);
        const keepLock = (coarsePrimary && (editable || drop >= 100 || lastKI > 0 || lastVHNum < lastBaseH))
          || (tabletTouch && (editable || drop >= 100 || lastKI > 0 || lastVHNum < lastBaseH));
        nextBaseH = keepLock ? lastBaseH : maxCurH;
      }
      const kbActive = !zoomed && (Math.min(effVHNum, appH) < nextBaseH || effVTopNum > 0);
      const alwaysLockBase = coarsePrimary || (tabletTouch && typeof matchMedia === "function" && matchMedia("(hover: none)").matches);
      nextSideLockH = (alwaysLockBase || (tabletTouch && kbActive)) ? (nextBaseH + "px") : "";
    } else {
      const maxCurH = Math.max(fh, effVHNum);
      if (!narrowBaseH || widthChanged || modeChg || settlingOrientNarrow) {
        nextNarrowBaseH = maxCurH;
      } else if (maxCurH >= narrowBaseH) {
        nextNarrowBaseH = maxCurH;
      } else {
        const drop = narrowBaseH - maxCurH;
        const keepBase = anyEditable || (lastIsKbOpen && drop >= 100);
        nextNarrowBaseH = keepBase ? narrowBaseH : maxCurH;
      }
    }

    let visH = (!isN && !zoomed) ? Math.min(effVHNum, appH) : effVHNum;
    // Clamp anomalous keyboard insets.
    if (!isN && !zoomed && appH >= 360) {
      const minVisH = Math.min(200, Math.round(appH * 0.35));
      if (visH < minVisH) visH = minVisH;
    }
    const wideDismissGuard = !isN && !zoomed && !editable && !!kbBlurResetTimer && !widthChanged && !modeChg;
    if (wideDismissGuard && lastVHNum > 0 && visH < lastVHNum) {
      visH = Math.min(appH, lastVHNum);
    }
    const maxPan = !isN ? Math.max(0, appH - visH) : 0;
    let kt = (!isN && !zoomed) ? Math.min(effVTopNum, maxPan) : 0;
    if (wideDismissGuard && kt > lastKT) {
      kt = lastKT;
    }
    let ki = (!isN && !zoomed) ? Math.max(0, appH - visH - kt) : 0;
    // iPadOS wide PWA: appH (layout viewport) can recover before visualViewport.height
    // does when the keyboard dismisses. visH is held at lastVHNum above, so the raw
    // inset would spike by the whole desync distance and squeeze #v-collie to half
    // screen for a frame or two. The inset may recover downward during the guard
    // window, but must never grow back up until the guard ends or focus returns.
    if (wideDismissGuard && lastKI >= 0 && ki > lastKI) ki = lastKI;
    if (isN && !zoomed && !anyEditable && !widthChanged && !modeChg && lastBlurAt > 0 && fh - nextVHNum > 100 && lastVHNum > 0 && visH < lastVHNum) {
      visH = Math.min(fh, lastVHNum);
    }
    if (!(visH > 0)) return;
    const kbBottomNum = (isN && !zoomed) ? Math.max(0, fh - visH - effVTopNum) : 0;
    const nextKbBottom = kbBottomNum + "px";
    const nextIsKbOpen = !zoomed && (isN
      ? (fh - visH > 100 || (nextNarrowBaseH > 0 && nextNarrowBaseH - visH > 100))
      : (ki > 40 || kt > 40 || (nextBaseH > 0 && appH < nextBaseH - 80)));
    narrowBaseH = nextNarrowBaseH;
    const nextVH = visH + "px";
    let nextVTop = effVTopNum + "px";
    const vhChanged = nextVH !== lastVH, vtopChanged = nextVTop !== lastVTop;
    const kbChg = ki !== lastKI || kt !== lastKT;
    const kbBottomChg = nextKbBottom !== lastKbBottom;
    const kbOpenChg = nextIsKbOpen !== lastIsKbOpen;
    const baseChg = nextBaseH !== lastBaseH, lockChg = nextSideLockH !== lastSideLockH;
    if (!isN) ensureDockedSidebarInteractive();
    const needWideDismissScrollReset = wideDismissGuard && !kt && (window.scrollY || 0) > 0;
    if (!vhChanged && !vtopChanged && !widthChanged && !modeChg && !kbChg && !kbBottomChg && !kbOpenChg && !baseChg && !lockChg && !needWideDismissScrollReset) return;
    const root = document.documentElement.style;
    const isInitial = !lastVH, prevVHNum = lastVHNum, deltaH = isInitial ? 0 : (visH - prevVHNum);
    const kbGrew = !isN && !isInitial && (ki > lastKI || kt > lastKT);
    const vhShrank = !isInitial && (deltaH < 0 || kbGrew);
    const wantKbFlip = vhChanged && !isInitial && !widthChanged
      && isN && !prefersReducedMotion() && !document.hidden
      && !vvTransitioning && !activeJump && Math.abs(deltaH) >= KB_FLIP_MIN_DELTA;

    // 1) Read phase (strictly before any DOM/style writes — zero forced synchronous reflow).
    let screenPinned = false, wdScreenPinned = false, kbFlipPlan = null, activeInline = null, activeReplyTarget = null;
    const pinTargets = [], pinInfo = new Map();
    const curScrollY = (!isN && !isInitial && !kt && (!ki || wideDismissGuard)) ? (window.scrollY || 0) : 0;
    const curNarrowScrollY = (isN && !isInitial && !anyEditable && !nextIsKbOpen && visH >= fh - 100) ? (window.scrollY || 0) : 0;
    const curAppScrollTop = (!isN && appEl) ? (appEl.scrollTop || 0) : 0;
    if (curNarrowScrollY > 0) nextVTop = "0px";
    const colSc = view === "collie" ? viewScroller("collie") : null;
    if ((vhChanged || widthChanged || kbGrew) && !isInitial) {
      if (vhShrank && !widthChanged) {
        activeInline = getActiveInlineFocus();
        if (!activeInline && openInlineDecisionId && lastInlineFocusMeta?.id === openInlineDecisionId) {
          const sc = inlineScroller();
          if (isVoidInlineFocus(document.activeElement, sc)) activeInline = { inp: null, entryId: openInlineDecisionId, scroller: sc };
        }
        if (!activeInline && view === "collie" && replyTo?.entry && colSc?.isConnected
          && (document.activeElement?.id === "super-input" || !$("#re-draft")?.hidden)) {
          activeReplyTarget = { entryId: replyTo.entry, scroller: colSc };
        }
      }
      screenPinned = view === "pane" && curMode() === "screen" && !!term?.buffer?.active && screenNearBottom();
      wdScreenPinned = !!activeWorkerKey && curWdMode() === "screen" && !!wdTerm?.buffer?.active && wdScreenNearBottom();
      if (vhShrank) {
        for (const el of document.querySelectorAll(".viewer, #log, #wd-thread, #wd-log")) {
          if (!el.offsetParent || (activeInline && activeInline.scroller === el) || (activeReplyTarget && activeReplyTarget.scroller === el)) continue;
          if (el === colSc && (!collieStickBottom || activeJump || isCollieAutoScrollLocked())) continue;
          const sh = el.scrollHeight, ch = el.clientHeight, st = el.scrollTop;
          if (sh - st - ch <= AT_BOTTOM_PX || (widthChanged && el === colSc && collieStickBottom && !activeJump && !isCollieAutoScrollLocked())) {
            pinTargets.push({ el, sh });
            pinInfo.set(el, { sh, ch, st });
          }
        }
      } else if (widthChanged && colSc && colSc.offsetParent && collieStickBottom && !activeJump && !isCollieAutoScrollLocked() && !(activeInline && activeInline.scroller === colSc)) {
        // Keep bottom-pinned chat glued across orientation change.
        pinTargets.push({ el: colSc, sh: colSc.scrollHeight });
      }
      if (wantKbFlip) {
        kbFlipPlan = readKbFlipPlan(deltaH, pinInfo);
        if (kbFlipPlan && kbFlipPlan.dir < 0 && kbFlipPlan.scroller) {
          for (let i = pinTargets.length - 1; i >= 0; i--) {
            if (pinTargets[i].el === kbFlipPlan.scroller) pinTargets.splice(i, 1);
          }
        }
      }
    }

    // 2) Write phase (style mutations only; zero post-write layout reads).
    const hadWideInsets = (lastKI > 0) || (lastKT > 0);
    if (vhChanged || widthChanged || modeChg) clearKbFlip({ deferPin: true });
    lastNarrow = isN; lastVWNum = nextVWNum; lastFH = fh; lastBaseH = nextBaseH; lastSideLockH = nextSideLockH; lastKI = ki; lastKT = kt;
    lastKbBottom = nextKbBottom;
    if (kbOpenChg) {
      lastIsKbOpen = nextIsKbOpen;
      appEl?.classList?.toggle?.("is-kb-open", nextIsKbOpen);
    }
    const nextShortVp = isN && visH > 0 && visH <= 560;
    if (nextShortVp !== lastShortVp) {
      lastShortVp = nextShortVp;
      appEl?.classList?.toggle?.("is-short-vp", nextShortVp);
    }
    if (vhShrank && !widthChanged) vvLastShrankAt = performance.now();
    if (vhChanged) {
      lastVH = nextVH; lastVHNum = visH;
    }
    if (vtopChanged || curNarrowScrollY > 0) lastVTop = nextVTop;

    if (isN) {
      if (modeChg || hadWideInsets) {
        applyWideKeyboardInsets("0px", "0px");
        if (modeChg) applyWideBaseHeight("");
      }
      if (vhChanged || modeChg || widthChanged) {
        if (!isInitial && vhChanged && !widthChanged && !modeChg) markVVMoving();
        if (appEl?.style) appEl.style.height = nextVH;
        if (isInitial || modeChg || widthChanged || hasViewportOverlayOpen()) {
          if (rootVHSyncTimer) { clearTimeout(rootVHSyncTimer); rootVHSyncTimer = 0; }
          rootVHSyncPending = false;
          const consumersOnly = !isInitial && !widthChanged && !modeChg && nextIsKbOpen;
          if (!consumersOnly) rootVHStale = false;
          setRootVH(nextVH, { consumersOnly, activeOnly: vvTransitioning });
        } else {
          if ((kbOpenChg && !nextIsKbOpen) || (!nextIsKbOpen && Math.abs(deltaH) > 24)) {
            rootVHStale = true;
          }
          rootVHSyncPending = true;
          if (rootVHSyncTimer) clearTimeout(rootVHSyncTimer);
          rootVHSyncTimer = setTimeout(syncRootVHNow, 140);
        }
        if (!isInitial && vhChanged) noteViewportHeightTick();
      }
      if (vtopChanged || modeChg || curNarrowScrollY > 0) {
        if (appEl?.style) appEl.style.setProperty("--vtop", nextVTop);
        else root.setProperty("--vtop", nextVTop);
      }
      if (vtopChanged || kbBottomChg || modeChg || isInitial || curNarrowScrollY > 0) {
        syncMobileOverlayInsets(nextVTop, nextKbBottom, !isInitial && !modeChg && nextIsKbOpen);
      }
      if (curNarrowScrollY > 0) {
        try { window.scrollTo?.(0, 0); } catch {}
      }
    } else {
      if (appEl?.style) {
        if (appEl.style.height) appEl.style.height = "";
        if (appEl.style.getPropertyValue?.("--vtop")) appEl.style.removeProperty?.("--vtop");
      }
      if (modeChg || kbBottomChg) syncMobileOverlayInsets("0px", "0px");
      if (lockChg || modeChg || isInitial) applyWideBaseHeight(nextSideLockH);
      if (kbChg || modeChg || isInitial) {
        applyWideKeyboardInsets(kt + "px", ki + "px");
        if (hadWideInsets && ki === 0 && kt === 0 && view === "collie") {
          if (typeof requestAnimationFrame === "function") {
            requestAnimationFrame(() => { if (view === "collie") updateSuperJump(); });
          } else {
            updateSuperJump();
          }
        }
      }
      const ov = hasWideRootVHOverlayOpen();
      if (isInitial || baseChg || modeChg || ov) {
        if (rootVHSyncTimer) { clearTimeout(rootVHSyncTimer); rootVHSyncTimer = 0; }
        rootVHSyncPending = false;
        const consumersOnly = !isInitial && !baseChg && !modeChg && ov;
        setRootVH(ov ? nextVH : (nextBaseH + "px"), { consumersOnly, activeOnly: vvTransitioning });
      }
      if (vhChanged) {
        if (activeWorkerKey) syncStartupBriefVH($("#wd-thread"), nextVH);
        if (view === "pane") syncStartupBriefVH($("#thread"), nextVH);
      }
      if (!isInitial && vhChanged) noteViewportHeightTick();
      if (curAppScrollTop > 0 && appEl) appEl.scrollTop = 0;
      if (curScrollY > 0) {
        try { window.scrollTo?.(0, 0); } catch {}
      }
    }
    if (kbFlipPlan) beginKbFlip(kbFlipPlan);
    else if (kbOpenChg && view === "collie" && typeof scheduleSuperCompHeightSync === "function") scheduleSuperCompHeightSync();

    // Watchdog for stuck keyboard splits when focus is gone.
    if (!zoomed && !anyEditable && ((isN && (fh - visH > 100 || nextIsKbOpen)) || (!isN && (ki > 40 || kt > 40)))) {
      if (!kbBlurResetTimer) scheduleUnfocusedViewportHeal(600);
    } else {
      cancelUnfocusedViewportHeal();
    }
    if (!isInitial && (vhChanged || vtopChanged || kbChg || curNarrowScrollY > 0)) {
      activeJump?.scheduleRecheck?.();
      scheduleSyncComposerPopovers();
    }

    // 3) Post-layout pin phase (deferred to next clean frame; zero forced reflow).
    if (pinTargets.length || screenPinned || wdScreenPinned || (vhShrank && (activeInline || activeReplyTarget))) {
      const applyPin = () => {
        setVHPinRAF = 0;
        if (pinTargets.length) {
          markProgrammaticScroll(140);
          for (const { el } of pinTargets) {
            if (!el.isConnected) continue;
            const sh = el.scrollHeight, ch = el.clientHeight;
            if (sh - el.scrollTop - ch > 1) {
              if (el === colSc) ScrollController.snapToBottom(el, 140, sh, ch);
              else el.scrollTop = sh;
            }
          }
        }
        if (screenPinned) { fitTerm(); term?.scrollToBottom?.(); }
        if (wdScreenPinned) { fitWdTerm(); wdTerm?.scrollToBottom?.(); }
        if (vhShrank && activeInline && openInlineDecisionId === activeInline.entryId) {
          if (!isInlineInputEl(document.activeElement) && isVoidInlineFocus(document.activeElement, activeInline.scroller)) focusInlineDecisionInput(activeInline.entryId);
          if (activeInline.scroller?.isConnected) ensureInlineCardVisible(activeInline.scroller, activeInline.entryId, { instant: true });
        }
        if (vhShrank && activeReplyTarget && replyTo?.entry === activeReplyTarget.entryId && activeReplyTarget.scroller?.isConnected) {
          ensureReplyTargetVisible(activeReplyTarget.scroller, activeReplyTarget.entryId, { instant: true });
        }
      };
      if (typeof requestAnimationFrame === "function") {
        if (setVHPinRAF) cancelAnimationFrame(setVHPinRAF);
        setVHPinRAF = requestAnimationFrame(applyPin);
      } else {
        applyPin();
      }
    }
  }
  function scheduleSetVH() {
    if (setVHRAF) return;
    if (typeof requestAnimationFrame === "function") {
      setVHRAF = requestAnimationFrame(() => { setVHRAF = 0; setVH(); });
    } else {
      setVH();
    }
  }
  function reconcileMobileViewportAfterReturn() {
    const opts = arguments[0] && typeof arguments[0] === "object" ? arguments[0] : null;
    if (isEditableFocused()) return;
    const healed = forceResetStuckViewport();
    if (narrow() && ((window.scrollY || 0) > 0 || (window.scrollX || 0) > 0 || opts?.afterExternalReturn)) {
      try { window.scrollTo?.(0, 0); } catch {}
    }
    scheduleSetVH();
    if (healed || opts?.afterExternalReturn) {
      cancelMobileReturnHealTimers();
      mobileReturnHealTimer1 = setTimeout(() => {
        mobileReturnHealTimer1 = 0;
        if (!isEditableFocused()) { forceResetStuckViewport(); scheduleSetVH(); }
      }, 180);
      mobileReturnHealTimer2 = setTimeout(() => {
        mobileReturnHealTimer2 = 0;
        if (!isEditableFocused()) { forceResetStuckViewport(); scheduleSetVH(); }
      }, 450);
    }
  }
  function cancelKbBlurWatchdogs() {
    if (kbBlurCheckTimer) { clearTimeout(kbBlurCheckTimer); kbBlurCheckTimer = 0; }
    if (kbBlurResetTimer) { clearTimeout(kbBlurResetTimer); kbBlurResetTimer = 0; }
    if (kbBlurFollowupTimer) { clearTimeout(kbBlurFollowupTimer); kbBlurFollowupTimer = 0; }
  }
  document.addEventListener("focusin", (e) => {
    const t = e.target;
    if (!isKeyboardEditableEl(t)) return;
    lastBlurAt = 0;
    const hadStaleVV = staleVVUntilNextFocus;
    staleVVUntilNextFocus = false;
    const hadWideDismissGuard = !narrow() && !!kbBlurResetTimer;
    cancelKbBlurWatchdogs();
    cancelUnfocusedViewportHeal();
    cancelMobileReturnHealTimers();
    if (activeJump && t.id !== "super-search-input") {
      cancelActiveJump();
    }
    if (hadWideDismissGuard || hadStaleVV) scheduleSetVH();
    if (isInlineInputEl(t) || (t.id === "super-input" && replyTo?.entry)) {
      scheduleCommentKeyboardSettle();
    }
    if (!isKbFlipActive()) return;
    if (kbFlipDir > 0 || t !== kbFlipFocusedEl) clearKbFlip({ flushVH: true });
  }, true);
  document.addEventListener("focusout", (e) => {
    const t = e.target;
    if (!isKeyboardEditableEl(t)) return;
    lastBlurAt = performance.now();
    cancelCommentKeyboardSettle();
    cancelKbBlurWatchdogs();
    cancelUnfocusedViewportHeal();
    const runCheck = () => {
      kbBlurCheckTimer = 0;
      if (isEditableFocused()) return;
      if (narrow()) {
        try { window.scrollTo?.(0, 0); } catch {}
        scheduleSetVH();
      } else {
        scheduleSetVH();
      }
    };
    const runForceReset = () => {
      kbBlurResetTimer = 0;
      if (isEditableFocused()) return;
      forceResetStuckViewport();
      scheduleSetVH();
    };
    const runFollowupReset = () => {
      kbBlurFollowupTimer = 0;
      if (isEditableFocused()) return;
      forceResetStuckViewport();
    };
    kbBlurCheckTimer = setTimeout(runCheck, narrow() ? 120 : 160);
    kbBlurResetTimer = setTimeout(runForceReset, 380);
    kbBlurFollowupTimer = setTimeout(runFollowupReset, 750);
  }, true);
  // Heal silent iOS visualViewport restore on next tap.
  document.addEventListener("touchend", () => {
    if (isEditableFocused() || isKbFlipActive()) return;
    const v = window.visualViewport;
    if (narrow()) {
      const winH = (typeof innerHeight === "number" && innerHeight > 0) ? Math.round(innerHeight) : 0;
      const vvH = (v && typeof v.height === "number" && v.height > 0) ? Math.round(v.height) : 0;
      const zoomed = !!(v && typeof v.scale === "number" && v.scale > 1.02);
      if (zoomed) return;
      const fhNow = resolveNarrowFullHeight(winH, vvH, zoomed);
      const appHStr = $("#app")?.style?.height || "";
      const appHZero = appHStr !== "" && !(parseFloat(appHStr) > 0);
      if (fhNow > 0 && (
        appHZero || lastVH === "0px"
        || (lastVHNum > 0 && (
          (fhNow - lastVHNum > 24 && (!vvH || vvH >= fhNow - 24))
          || (fhNow - lastVHNum > 100 && (!kbBlurResetTimer || vvH >= fhNow - 100))
        ))
      )) {
        forceResetStuckViewport();
        scheduleSetVH();
      }
    } else if (lastKI > 40 || lastKT > 40) {
      const vvH = (v && typeof v.height === "number" && v.height > 0) ? Math.round(v.height) : 0;
      const fhNow = (typeof innerHeight === "number" && innerHeight > 0) ? Math.round(innerHeight) : 0;
      if (!vvH || (fhNow > 0 && vvH >= fhNow - 20)) {
        forceResetStuckViewport();
        scheduleSetVH();
      }
    }
  }, { passive: true });
  if (isIOSCriOS()) {
    let criTouchX = 0, criTouchY = 0, criGuard = false, criTapControl = false, criScroller = null;
    const findVerticalScroller = (node) => {
      let cur = node;
      while (cur && cur !== document.body && cur !== document.documentElement) {
        if (cur.scrollHeight > cur.clientHeight + 1) {
          const ov = typeof getComputedStyle === "function" ? getComputedStyle(cur).overflowY : "";
          if (ov === "auto" || ov === "scroll" || ov === "overlay") return cur;
        }
        cur = cur.parentElement;
      }
      return null;
    };
    document.addEventListener("touchstart", (e) => {
      criGuard = false;
      criTapControl = false;
      criScroller = null;
      if (!e.touches || e.touches.length !== 1) return;
      const t = e.target?.nodeType === 1 ? e.target : e.target?.parentElement;
      criTouchX = e.touches[0].clientX;
      criTouchY = e.touches[0].clientY;
      criTapControl = !!t?.closest?.('button, summary, a, label, [role="button"], [role="option"], [role="radio"]');
      if (t?.closest?.(".collie-top, .d-head, .composer, .side-head")) {
        criGuard = true;
        return;
      }
      criScroller = findVerticalScroller(t);
      if (criScroller && criScroller.scrollTop <= 0 && criScroller.scrollTop >= -0.5) criGuard = true;
    }, { passive: true });
    document.addEventListener("touchmove", (e) => {
      if (!criGuard || !e.touches || e.touches.length !== 1) return;
      if (e.cancelable === false) { criGuard = false; return; }
      if (criScroller && (criScroller.scrollTop > 0.5 || criScroller.scrollTop < -0.5)) { criGuard = false; return; }
      const dy = e.touches[0].clientY - criTouchY;
      const dx = e.touches[0].clientX - criTouchX;
      if (dy < -2) { criGuard = false; return; }
      if ((criTapControl ? dy >= 9 : dy > 4) && Math.abs(dy) >= Math.abs(dx) && e.cancelable) {
        e.preventDefault();
      }
    }, { passive: false });
    document.addEventListener("touchend", () => { criGuard = false; criTapControl = false; criScroller = null; }, { passive: true });
    document.addEventListener("touchcancel", () => { criGuard = false; criTapControl = false; criScroller = null; }, { passive: true });
  }
  function scheduleOrientationReconcile() {
    orientSettleUntil = performance.now() + 600;
    syncSideOverlayMode();
    scheduleSetVH();
    if (view === "collie") reanchorCollieOnViewportChange(true);
    if (orientSyncRAF && typeof cancelAnimationFrame === "function") cancelAnimationFrame(orientSyncRAF);
    if (orientSyncTimer1) clearTimeout(orientSyncTimer1);
    if (orientSyncTimer2) clearTimeout(orientSyncTimer2);
    const reconcile = () => {
      syncSideOverlayMode();
      scheduleSetVH();
    };
    if (typeof requestAnimationFrame === "function") {
      orientSyncRAF = requestAnimationFrame(() => { orientSyncRAF = 0; reconcile(); });
    }
    orientSyncTimer1 = setTimeout(() => { orientSyncTimer1 = 0; reconcile(); }, 180);
    orientSyncTimer2 = setTimeout(() => { orientSyncTimer2 = 0; reconcile(); }, 420);
  }
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) {
      if (isKbFlipActive()) clearKbFlip();
    } else {
      syncSideOverlayMode();
      syncDrawerScrimsForViewport({ force: true });
      reconcileMobileViewportAfterReturn({ afterExternalReturn: true });
      scheduleSetVH();
    }
  });
  window.visualViewport?.addEventListener("resize", scheduleSetVH);
  window.visualViewport?.addEventListener("scroll", scheduleSetVH);
  addEventListener("resize", scheduleSetVH);
  addEventListener("orientationchange", scheduleOrientationReconcile);
  addEventListener("pageshow", () => {
    syncSideOverlayMode();
    syncDrawerScrimsForViewport({ force: true });
    reconcileMobileViewportAfterReturn({ afterExternalReturn: true });
    scheduleSetVH();
  });
  addEventListener("focus", () => {
    if (!isEditableFocused()) reconcileMobileViewportAfterReturn({ afterExternalReturn: true });
  });
  setVH();

