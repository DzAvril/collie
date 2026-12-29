  // ───────────────────────────── Mobile Back-Only Edge Right-Swipe Gestures (<=760px)
  // Strictly reserved for Back navigation on Dog Page/subpages, Topic view, and Secondary views.
  // Guards: >=22px iOS system edge clearance, horizontal scrollables, text selection, inputs/sliders.
  var _mobSheetEdgeWired = false;
  var _mobTopicEdgeWired = false;
  var _mobViewEdgeWired = false;
  var _cancelMobSheetEdgeSwipe = null;
  var _cancelMobTopicEdgeSwipe = null;
  var _cancelMobViewEdgeSwipe = null;

  // ── 3) Single Reusable Back-Only Edge Right-Swipe Helper ──
  function hasHorizScrollableAncestor(startEl, stopEl) {
    let el = startEl;
    while (el && el !== stopEl && el !== document.body && el !== document.documentElement) {
      const tag = String(el.tagName || "").toUpperCase();
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || el.isContentEditable) return true;
      if (el.getAttribute?.("role") === "slider" || el.dataset?.noEdgeSwipe === "1") return true;
      if ((el.scrollWidth || 0) > (el.clientWidth || 0) + 4) {
        const cs = typeof getComputedStyle === "function" ? getComputedStyle(el) : null;
        const ox = cs?.overflowX || "";
        if (ox === "auto" || ox === "scroll" || ox === "overlay" || tag === "PRE" || tag === "TABLE") return true;
      }
      el = el.parentElement;
    }
    return false;
  }

  function hasActiveTextSelection() {
    try {
      const sel = window.getSelection?.();
      return !!(sel && !sel.isCollapsed && String(sel.toString() || "").trim().length > 0);
    } catch { return false; }
  }

  function createEdgeSwipe(cfg) {
    const targetEl = cfg?.el;
    if (!targetEl) return () => {};
    // Strictly clear iOS Safari's 0..20px system edge-back zone.
    const minX = Number(cfg.minX) || 22;
    const maxX = Number(cfg.maxX) || 0; // 0 = entire content width past minX
    const VEL_STALE_MS = 110;
    let phase = "idle"; // "idle" | "armed" | "dragging" | "rejected"
    let startX = 0, startY = 0, startT = 0, lastX = 0, prevX = 0, prevT = 0, lastMoveT = 0, smoothVx = 0, stageW = 390;
    let ctx = null, winBound = false;

    const resetVel = () => { prevX = prevT = lastMoveT = smoothVx = 0; };
    const unbindWin = () => {
      if (!winBound) return;
      winBound = false;
      window.removeEventListener?.("blur", abort);
      document.removeEventListener?.("visibilitychange", onVis);
    };
    const bindWin = () => {
      if (winBound) return;
      winBound = true;
      window.addEventListener?.("blur", abort);
      document.addEventListener?.("visibilitychange", onVis);
    };
    const abort = () => {
      if (phase === "idle") return;
      const wasDragging = phase === "dragging";
      unbindWin();
      phase = "idle";
      resetVel();
      const c = ctx;
      ctx = null;
      if (wasDragging && typeof cfg.onCancel === "function") cfg.onCancel(c);
    };
    const onVis = () => { if (document.hidden) abort(); };

    targetEl.addEventListener("touchstart", (e) => {
      if (phase !== "idle") abort();
      if (!narrow() || !e.touches || e.touches.length !== 1) return;
      if (hasActiveTextSelection()) return;
      const t = e.touches[0];
      if (t.clientX < minX) return;
      if (maxX > 0 && t.clientX > maxX) return;
      if (hasHorizScrollableAncestor(e.target, targetEl)) return;
      ctx = typeof cfg.canStart === "function" ? cfg.canStart(e, t) : true;
      if (!ctx) return;
      startX = lastX = prevX = t.clientX;
      startY = t.clientY;
      startT = prevT = lastMoveT = performance.now();
      smoothVx = 0;
      stageW = Math.max(240, targetEl.clientWidth || window.innerWidth || 390);
      phase = "armed";
      bindWin();
    }, { passive: true });

    targetEl.addEventListener("touchmove", (e) => {
      if (phase !== "armed" && phase !== "dragging") return;
      if (!e.touches || e.touches.length !== 1 || (typeof cfg.isStillValid === "function" && !cfg.isStillValid(ctx))) {
        abort();
        return;
      }
      if (e.cancelable === false) {
        if (phase === "dragging") abort();
        else { unbindWin(); phase = "rejected"; resetVel(); ctx = null; }
        return;
      }
      const t = e.touches[0];
      const dx = t.clientX - startX;
      const dy = t.clientY - startY;
      const now = performance.now();
      if (phase === "armed") {
        if (dx < -4 || (Math.abs(dy) > 8 && Math.abs(dy) >= Math.abs(dx))) {
          unbindWin();
          phase = "rejected";
          resetVel();
          ctx = null;
          return;
        }
        if (dx < 10 || dx <= Math.abs(dy) * 1.25) return;
        phase = "dragging";
        prevX = startX;
        prevT = startT;
        lastMoveT = now;
        smoothVx = 0;
        if (typeof cfg.onDragStart === "function") cfg.onDragStart(ctx, stageW);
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
      if (typeof cfg.onMove === "function") cfg.onMove(ctx, clamped, progress, stageW);
    }, { passive: false });

    const finish = (cancelled) => {
      if (phase !== "dragging") {
        unbindWin();
        phase = "idle";
        resetVel();
        ctx = null;
        return;
      }
      unbindWin();
      const dx = Math.max(0, lastX - startX);
      const now = performance.now();
      const vx = (now - lastMoveT) > VEL_STALE_MS ? 0 : Math.max(0, smoothVx);
      const shouldCommit = !cancelled && (dx >= stageW * 0.28 || (dx >= 44 && vx >= 0.45));
      const c = ctx;
      phase = "idle";
      resetVel();
      ctx = null;
      if (shouldCommit && typeof cfg.onCommit === "function") {
        const rem = Math.max(0, stageW - dx);
        const dur = Math.max(110, Math.min(240, Math.round(rem / Math.max(vx, 0.9))));
        cfg.onCommit(c, { x: dx, vw: stageW, dur });
      } else if (typeof cfg.onCancel === "function") {
        cfg.onCancel(c);
      }
    };
    targetEl.addEventListener("touchend", () => finish(false), { passive: true });
    targetEl.addEventListener("touchcancel", () => finish(true), { passive: true });
    return abort;
  }

  function wireMobSheetEdgeSwipe() {
    if (_mobSheetEdgeWired) return;
    const sideEl = $(".side");
    if (!sideEl) return;
    _mobSheetEdgeWired = true;
    const clearPanes = (c) => {
      if (!c) return;
      for (const p of [c.topPane, c.underPane]) {
        if (!p) continue;
        p.classList?.remove?.("is-edge-dragging", "is-dragging");
        if (p.style) { p.style.transform = ""; p.style.opacity = ""; }
      }
    };
    _cancelMobSheetEdgeSwipe = createEdgeSwipe({
      el: sideEl,
      minX: 22,
      canStart: () => {
        if (!isMobileBottomSheetActive()) return null;
        const depth = mobSheetDepth();
        if (depth > 0) {
          const top = mobSheetTopPage();
          const topPane = top === "collie" ? $("#mob-sheet-ctrl") : $("#mob-sheet-sub2");
          const underName = _mobSheetStack[_mobSheetStack.length - 2] || "root";
          const underPane = underName === "collie" ? $("#mob-sheet-ctrl") : $("#mob-sheet-pane-root");
          return topPane && underPane ? { mode: "subpage", topPane, underPane } : null;
        }
        return { mode: "root", topPane: sideEl, underPane: $(".main") };
      },
      isStillValid: () => isMobileBottomSheetActive(),
      onDragStart: (c) => {
        c.topPane?.classList?.add?.(c.mode === "root" ? "is-dragging" : "is-edge-dragging");
        if (c.mode === "subpage") c.underPane?.classList?.add?.("is-edge-dragging");
      },
      onMove: (c, dx, progress) => {
        if (c.topPane?.style) c.topPane.style.transform = `translate3d(${dx}px, 0, 0)`;
        if (c.mode === "subpage" && c.underPane?.style) {
          c.underPane.style.transform = `translate3d(${(-26 * (1 - progress)).toFixed(2)}%, 0, 0)`;
          c.underPane.style.opacity = String((0.72 + 0.28 * progress).toFixed(3));
        }
      },
      onCancel: (c) => clearPanes(c),
      onCommit: (c) => {
        clearPanes(c);
        popTopMobileOverlay();
      },
    });
  }

  function wireMobTopicEdgeSwipe() {
    if (_mobTopicEdgeWired) return;
    const sc = $("#v-collie > .viewer.chatbg");
    if (!sc) return;
    _mobTopicEdgeWired = true;
    const cleanup = (c) => {
      $("#v-collie")?.classList?.remove?.("is-edge-swiping");
      sc.classList?.remove?.("is-mn-layer-over");
      if (!c) return;
      if (c.threadEl) {
        c.threadEl.classList?.remove?.("is-edge-dragging");
        if (c.threadEl.style) c.threadEl.style.transform = "";
      }
      if (c.underToday && c.todayEl) {
        c.todayEl.classList?.remove?.("is-edge-dragging");
        if (c.todayEl.style) { c.todayEl.style.transform = ""; c.todayEl.style.opacity = ""; }
        if (typeof todayViewActive === "undefined" || !todayViewActive) c.todayEl.hidden = true;
      }
    };
    _cancelMobTopicEdgeSwipe = createEdgeSwipe({
      el: sc,
      minX: 22,
      canStart: () => {
        if (view !== "collie" || mobDrawerOpen) return null;
        if (typeof canMobileTopicEdgeSwipe !== "function" || !canMobileTopicEdgeSwipe()) return null;
        const threadEl = $("#super-thread");
        if (!threadEl) return null;
        const underToday = typeof _topicFilterOrigin !== "undefined" && _topicFilterOrigin === "today";
        const todayEl = underToday ? $("#today-pane") : null;
        return { threadEl, todayEl, underToday: !!(underToday && todayEl) };
      },
      isStillValid: () => view === "collie" && !mobDrawerOpen && (typeof canMobileTopicEdgeSwipe === "function" && canMobileTopicEdgeSwipe()),
      onDragStart: (c) => {
        $("#v-collie")?.classList?.add?.("is-edge-swiping");
        c.threadEl.classList?.add?.("is-edge-dragging");
        if (c.underToday && c.todayEl) {
          sc.classList?.add?.("is-mn-layer-over");
          c.todayEl.hidden = false;
          c.todayEl.classList?.add?.("is-edge-dragging");
        }
      },
      onMove: (c, dx, progress) => {
        if (c.threadEl.style) c.threadEl.style.transform = `translate3d(${dx}px, 0, 0)`;
        if (c.underToday && c.todayEl?.style) {
          c.todayEl.style.transform = `translate3d(${(-24 * (1 - progress)).toFixed(2)}%, 0, 0)`;
          c.todayEl.style.opacity = String((0.72 + 0.28 * progress).toFixed(3));
        }
      },
      onCancel: (c) => cleanup(c),
      onCommit: (c, swipeFrom) => {
        cleanup(c);
        if (typeof exitMobileTopicStage === "function") exitMobileTopicStage({ swipeFrom });
      },
    });
  }

  function wireMobViewEdgeSwipe() {
    if (_mobViewEdgeWired) return;
    const mainEl = $(".main");
    if (!mainEl) return;
    _mobViewEdgeWired = true;
    const cleanup = (c) => {
      if (!c?.viewEl) return;
      c.viewEl.classList?.remove?.("is-edge-dragging");
      if (c.viewEl.style) c.viewEl.style.transform = "";
    };
    _cancelMobViewEdgeSwipe = createEdgeSwipe({
      el: mainEl,
      minX: 22,
      canStart: () => {
        if (!narrow() || mobDrawerOpen || !view || view === "collie" || view === "file") return null;
        if (document.querySelector?.("dialog[open]")) return null;
        const viewEl = mobViewElementOf(view);
        if (!viewEl || viewEl.hidden) return null;
        return { viewEl, startView: view };
      },
      isStillValid: (c) => narrow() && !mobDrawerOpen && view === c?.startView,
      onDragStart: (c) => {
        c.viewEl.classList?.add?.("is-edge-dragging");
      },
      onMove: (c, dx) => {
        if (c.viewEl.style) c.viewEl.style.transform = `translate3d(${dx}px, 0, 0)`;
      },
      onCancel: (c) => cleanup(c),
      onCommit: (c, swipeFrom) => {
        cleanup(c);
        queueMobileRouteAnim("pop", { swipeFrom, toMobDrawer: !!history.state?.collieFromMobPage });
        if (typeof goBack === "function") goBack();
      },
    });
  }
