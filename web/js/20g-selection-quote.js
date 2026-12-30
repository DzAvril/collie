  function initSelectionQuoteReply() {
    if (typeof document === "undefined" || typeof window === "undefined" || typeof document.addEventListener !== "function") return;
    const pop = $("#sel-quote-pop");
    const popBtn = $("#sel-quote-btn");
    const popShareBtn = $("#sel-share-btn");
    const mainBar = $("#sel-quote-bar");
    const mainBarText = $("#sel-quote-bar-text");
    const mainBarBtn = $("#sel-quote-bar-btn");
    const mainBarShareBtn = $("#sel-quote-bar-share");
    if (!pop && !mainBar) return;

    const popBtns = [popBtn, popShareBtn].filter(Boolean);
    const mainBarBtns = [mainBarBtn, mainBarShareBtn].filter(Boolean);
    const noFG = typeof HTMLElement === "undefined" || !("focusGroup" in HTMLElement.prototype);
    const isShareEl = (el) => !!(el && (el === popShareBtn || el === mainBarShareBtn));

    const SEL_EXCLUDE_SEL = [
      "input", "textarea", "select", "button", "[contenteditable]",
      ".xterm", "#screen", "#log",
      ".composer", ".topic-crumb", ".tsb-rename-err", ".topic-slice-status", ".super-search", "dialog",
      ".sel-quote-pop", ".sel-quote-bar",
      ".msg-acts", ".re", ".re-draft", ".src-badge", ".pin-ind",
      ".msg-workers", ".msg-report-workers", ".msg-artifacts", ".grounding-meta", ".grounding-btn",
      ".decision-wrap", ".reply-opts", ".reply-receipt", ".reply-receipt-wrap", ".reply-inline",
      ".inplace-receipts", ".mine-state-bar", ".mine-reply-row", ".silent-ack-slot",
      ".md-code-bar", ".md-code-fold-btn", ".md-float-acts", ".md-table-acts", ".rv-head", ".rv-foot", ".uf-toggle", ".ri-quote",
      ".att", ".thumbs", ".mine-media", ".mine-videos",
    ].join(", ");

    let activeTarget = null;
    let pendingTarget = null;
    let pendingTargetUntil = 0;
    let lastOutsidePressAt = 0;
    let lastAppliedAt = 0;
    let lastAppliedKey = "";
    let touchCollapseTimer = 0;
    let dismissedKey = "";
    let isPointerDown = false;
    let touchTimer = 0;
    let evalRAF = 0;
    const nowTs = () => (typeof performance !== "undefined" && typeof performance.now === "function" ? performance.now() : Date.now());
    const clearTouchCollapseTimer = () => {
      if (touchCollapseTimer) { clearTimeout(touchCollapseTimer); touchCollapseTimer = 0; }
    };
    const clearPendingTarget = () => {
      pendingTarget = null;
      pendingTargetUntil = 0;
    };
    const getLockedTarget = () => activeTarget || (pendingTarget && nowTs() <= pendingTargetUntil ? pendingTarget : resolveSelectionTarget());
    const captureSnap = (t) => {
      if (!t || t.shareSnapshot) return t?.shareSnapshot || null;
      let frag = null;
      try { frag = t.range?.cloneContents?.() || null; } catch {}
      return (t.shareSnapshot = { frag, rawText: String(t.rawText || t.excerpt || ""), anc: t.range?.commonAncestorContainer || null, start: t.range?.startContainer || null });
    };
    const lockPendingTarget = (ttlMs = 800, withSnap = false) => {
      const t = getLockedTarget();
      if (t) {
        if (withSnap) captureSnap(t);
        pendingTarget = t;
        pendingTargetUntil = nowTs() + ttlMs;
      }
      return t;
    };

    const isTouchMode = () => {
      if (typeof window.matchMedia !== "function") return false;
      if (window.matchMedia("(pointer: coarse)").matches) return true;
      return window.matchMedia("(hover: none)").matches && (!window.matchMedia("(pointer: none)").matches || (typeof navigator !== "undefined" && (navigator.maxTouchPoints || 0) > 0));
    };
    const setOpenState = (container, btns, open, roving = false) => {
      if (!container) return;
      const want = !!open;
      const wantAria = want ? "false" : "true";
      const curOpen = !!container.classList?.contains?.("is-open");
      const curAria = container.getAttribute?.("aria-hidden");
      const hasInert = "inert" in container;
      const inertMatch = !hasInert || !!container.inert === !want;
      let btnsOk = true;
      for (let i = 0; i < btns.length; i++) {
        const wantTab = !want ? "-1" : (roving && noFG ? (i ? "-1" : "0") : "0");
        if (btns[i]?.getAttribute?.("tabindex") !== wantTab) { btnsOk = false; break; }
      }
      if (curOpen === want && curAria === wantAria && inertMatch && btnsOk) return;
      if (curOpen !== want) container.classList?.toggle?.("is-open", want);
      if (curAria !== wantAria) container.setAttribute?.("aria-hidden", wantAria);
      if (hasInert && !!container.inert !== !want) container.inert = !want;
      btns.forEach((b, i) => {
        const wantTab = !want ? "-1" : (roving && noFG ? (i ? "-1" : "0") : "0");
        if (b?.getAttribute?.("tabindex") !== wantTab) b.setAttribute?.("tabindex", wantTab);
      });
    };
    const isAnyOpen = () => !!(pop?.classList?.contains("is-open") || mainBar?.classList?.contains("is-open"));
    const hideDesktopPop = () => setOpenState(pop, popBtns, false, true);
    const hideTouchBars = () => { setOpenState(mainBar, mainBarBtns, false); };
    const hideAll = () => { clearTouchCollapseTimer(); activeTarget = null; hideDesktopPop(); hideTouchBars(); };
    hideAll();

    if (pop && popBtns.length > 1 && noFG) {
      const setPopTab = (k) => popBtns.forEach((b, i) => b.setAttribute?.("tabindex", i === k ? "0" : "-1"));
      pop.addEventListener?.("focusin", (e) => {
        const i = pop.classList?.contains("is-open") ? popBtns.indexOf(e?.target) : -1;
        if (i >= 0) setPopTab(i);
      });
      pop.addEventListener?.("keydown", (e) => {
        const i = pop.classList?.contains("is-open") ? popBtns.indexOf(document.activeElement) : -1;
        if (i < 0) return;
        const d = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
        const n = d ? (i + (typeof getComputedStyle === "function" && getComputedStyle(pop)?.direction === "rtl" ? -d : d) + popBtns.length) % popBtns.length : (e.key === "Home" ? 0 : e.key === "End" ? popBtns.length - 1 : -1);
        if (n < 0) return;
        e.preventDefault?.();
        setPopTab(n);
        popBtns[n]?.focus?.({ preventScroll: true });
      });
    }

    const nodeToElement = (node) => {
      if (!node) return null;
      return node.nodeType === 1 ? node : (node.parentElement || null);
    };
    const effectiveRangeBoundaryNode = (range, isEnd) => {
      let node = isEnd ? range.endContainer : range.startContainer;
      const offset = isEnd ? range.endOffset : range.startOffset;
      if (!node) return null;
      if (!isEnd) {
        if (node.nodeType === 1 && offset < (node.childNodes?.length || 0)) {
          return node.childNodes[offset];
        }
        return node;
      }
      if (offset === 0) {
        let cur = node;
        while (cur && cur !== range.commonAncestorContainer) {
          if (cur.previousSibling) {
            cur = cur.previousSibling;
            while (cur.lastChild) cur = cur.lastChild;
            return cur;
          }
          cur = cur.parentNode;
        }
        return node;
      }
      if (node.nodeType === 1 && offset > 0 && offset <= (node.childNodes?.length || 0)) {
        let cur = node.childNodes[offset - 1];
        while (cur && cur.lastChild) cur = cur.lastChild;
        return cur || node;
      }
      return node;
    };
    const getSelectionRect = (range) => {
      const r = range.getBoundingClientRect?.();
      if (r && (r.width > 0 || r.height > 0)) return r;
      const rects = range.getClientRects?.();
      if (rects && rects.length) {
        for (let i = 0; i < rects.length; i++) {
          if (rects[i].width > 0 || rects[i].height > 0) return rects[i];
        }
      }
      return null;
    };
    const lookupEntryById = (entryId) => {
      if (!entryId) return null;
      if (typeof findChatEntryById === "function") {
        const hit = findChatEntryById(entryId);
        if (hit && hit.id) return hit;
      }
      if (typeof allKnownEntries === "function") {
        const all = allKnownEntries();
        for (let i = all.length - 1; i >= 0; i--) {
          if (all[i]?.id === entryId) return all[i];
        }
      }
      return null;
    };
    const resolveSelectionTarget = () => {
      if (typeof window.getSelection !== "function") return null;
      if (typeof isLoginVisible === "function" && isLoginVisible()) return null;
      if (superSearchOpen || document.querySelector?.("dialog[open]")) return null;
      const ae = document.activeElement;
      if (ae && (ae.tagName === "INPUT" || ae.tagName === "TEXTAREA")) {
        if (typeof ae.selectionStart === "number" && typeof ae.selectionEnd === "number" && ae.selectionStart !== ae.selectionEnd) {
          return null;
        }
      } else if (ae && ae.isContentEditable) {
        const curSel = window.getSelection();
        if (curSel?.anchorNode && ae.contains?.(curSel.anchorNode)) return null;
      }
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed || !sel.rangeCount) return null;
      const rawText = String(sel.toString() ?? "");
      const excerpt = cleanSelectionQuoteText(rawText);
      if (Array.from(excerpt).length < 2) return null;
      let range = null;
      try { range = sel.getRangeAt(0); } catch { return null; }
      if (!range) return null;
      const startEl = nodeToElement(effectiveRangeBoundaryNode(range, false));
      const endEl = nodeToElement(effectiveRangeBoundaryNode(range, true));
      if (!startEl || !endEl) return null;
      if (startEl.closest?.(SEL_EXCLUDE_SEL) || endEl.closest?.(SEL_EXCLUDE_SEL)) return null;
      if (range.startOffset > 0 && nodeToElement(range.startContainer)?.closest?.(SEL_EXCLUDE_SEL)) return null;
      if (range.endOffset > 0 && nodeToElement(range.endContainer)?.closest?.(SEL_EXCLUDE_SEL)) return null;

      let stableRange = range;
      try { if (typeof range.cloneRange === "function") stableRange = range.cloneRange(); } catch {}
      const buildTarget = (scope, entryId, scrollEl) => {
        const entry = lookupEntryById(entryId);
        if (!entry || !entry.id || (entry.role !== "user" && entry.role !== "collie")) return null;
        return {
          scope,
          entryId: entry.id,
          entry,
          excerpt,
          rawText,
          shareSnapshot: null,
          topic: typeof resolveQuoteEntryTopic === "function" ? resolveQuoteEntryTopic(entry) : "",
          range: stableRange,
          scrollEl,
          key: `${scope}|${entry.id}|${excerpt}`,
        };
      };

      // Main chat messages inside #super-thread (both total stream & in-place topic filter)
      const sMsg = startEl.closest?.("#super-thread .msg[data-id]");
      const eMsg = endEl.closest?.("#super-thread .msg[data-id]");
      if (sMsg || eMsg) {
        if (!sMsg || !eMsg || sMsg !== eMsg || sMsg.classList?.contains("is-media-only")) return null;
        if (view !== "collie" || $("#v-collie")?.hidden) return null;
        if (typeof isDesktopDrawerViewport === "function" && !isDesktopDrawerViewport()
          && !!(activeWorkerKey || $("#app")?.classList?.contains("has-file"))) return null;
        return buildTarget("main", String(sMsg.dataset?.id || "").trim(), sMsg.closest?.(".viewer.chatbg") || $("#v-collie .viewer.chatbg"));
      }

      return null;
    };

    const showForTarget = (target) => {
      if (!target) {
        hideAll();
        return;
      }
      if (dismissedKey && dismissedKey === target.key) {
        hideAll();
        return;
      }
      clearTouchCollapseTimer();
      clearPendingTarget();
      lastOutsidePressAt = 0;
      lastAppliedAt = 0;
      lastAppliedKey = "";
      activeTarget = target;
      if (isTouchMode()) {
        hideDesktopPop();
        if (mainBar) {
          if (mainBarText) mainBarText.textContent = formatExcerptQuotes(target.excerpt);
          setOpenState(mainBar, mainBarBtns, true);
        }
        return;
      }
      hideTouchBars();
      if (!pop) return;
      const rect = getSelectionRect(target.range);
      if (!rect) {
        hideAll();
        return;
      }
      const scRect = target.scrollEl?.getBoundingClientRect?.() || null;
      if (scRect && (rect.bottom < scRect.top + 2 || rect.top > scRect.bottom - 2)) {
        hideAll();
        return;
      }
      const vw = window.innerWidth || document.documentElement?.clientWidth || 1280;
      const vh = window.innerHeight || document.documentElement?.clientHeight || 800;
      const popW = pop.offsetWidth || 176;
      const popH = pop.offsetHeight || 36;
      const pad = 12;
      const gap = 8;
      const minTop = Math.max(pad, scRect ? Math.round(scRect.top) + 6 : pad);
      const maxTop = Math.max(pad, vh - popH - pad);
      let top = rect.top - popH - gap;
      let placement = "top";
      if (top < minTop) {
        top = rect.bottom + gap;
        placement = "bottom";
      }
      top = Math.max(pad, Math.min(top, maxTop));
      let left = rect.left + rect.width / 2 - popW / 2;
      left = Math.max(pad, Math.min(left, vw - popW - pad));
      pop.style.left = `${Math.round(left)}px`;
      pop.style.top = `${Math.round(top)}px`;
      if (pop.dataset) pop.dataset.placement = placement;
      setOpenState(pop, popBtns, true, true);
    };

    const evaluateNow = () => {
      const target = resolveSelectionTarget();
      if (!target) {
        if (dismissedKey) {
          const sel = window.getSelection?.();
          if (!sel || sel.isCollapsed) dismissedKey = "";
        }
        hideAll();
        return;
      }
      if (dismissedKey && dismissedKey !== target.key) dismissedKey = "";
      showForTarget(target);
    };
    const scheduleEval = () => {
      if (evalRAF && typeof cancelAnimationFrame === "function") cancelAnimationFrame(evalRAF);
      if (typeof requestAnimationFrame === "function") {
        evalRAF = requestAnimationFrame(() => {
          evalRAF = 0;
          evaluateNow();
        });
      } else {
        evaluateNow();
      }
    };

    const applySelectionAction = (target, opts = {}) => {
      const now = nowTs();
      const isShare = opts.action === "share";
      const t = target || getLockedTarget();
      const applyKey = t ? `${isShare ? "s" : "q"}|${t.key || ""}` : "";
      if (opts.dedupe && lastAppliedAt && now - lastAppliedAt < 450 && (!applyKey || !lastAppliedKey || applyKey === lastAppliedKey)) {
        return false;
      }
      const snap = isShare && t ? captureSnap(t) : null;
      clearTimeout(touchTimer);
      touchTimer = 0;
      clearTouchCollapseTimer();
      dismissedKey = "";
      clearPendingTarget();
      hideAll();
      try { window.getSelection?.()?.removeAllRanges?.(); } catch {}
      if (!t || !t.entry) return false;
      if (isShare) {
        if (!snap || (!snap.frag && !snap.rawText.trim())) return false;
        lastAppliedAt = now;
        lastAppliedKey = applyKey;
        openShareCardForEntry(t.entry.id, { selectionSnapshot: snap });
        return true;
      }
      lastAppliedAt = now;
      lastAppliedKey = applyKey;
      if (typeof canOpenInlineQuoteComment === "function" && canOpenInlineQuoteComment(t.entry)) {
        return openInlineQuoteComment(t.entry, t.excerpt, { topic: t.topic });
      }
      if (narrow() && openInlineDecisionId) {
        openInlineDecisionId = null;
        lastInlineFocusMeta = null;
        clearCollieInlineFocusHold();
        syncCollieInlineFocus({ forceClear: true });
      }
      if (replyTo?.mode === "supplement" && replyTo.entry !== t.entry.id) {
        const inp = $("#super-input");
        if (inp) {
          setInlineDraft(replyTo.entry, inp.value);
          inp.value = "";
          grow(inp);
        }
      }
      setReply(t.entry, { mode: "quote", excerptText: t.excerpt, topic: t.topic, focus: true });
      return true;
    };

    const bindActionBtn = (btn, opts = {}) => {
      if (!btn) return;
      const isShare = opts.action === "share";
      const ignoreBtnChild = (ev) => !!(opts.barOnly && ev?.target && (ev.target.tagName === "BUTTON" || ev.target.closest?.("button")));
      let lockedTarget = null;
      let touchStartPt = null;
      const capturePress = (ev) => {
        if (ignoreBtnChild(ev)) return;
        ev.preventDefault?.();
        ev.stopPropagation?.();
        clearTouchCollapseTimer();
        const t = lockPendingTarget(800, isShare);
        if (t) lockedTarget = t;
      };
      btn.addEventListener("touchstart", (ev) => {
        if (ignoreBtnChild(ev)) return;
        const pt = ev.touches?.[0] || ev.changedTouches?.[0] || null;
        touchStartPt = pt ? { x: pt.clientX, y: pt.clientY } : null;
        capturePress(ev);
      }, { passive: false });
      btn.addEventListener("touchend", (ev) => {
        if (ignoreBtnChild(ev)) return;
        ev.preventDefault?.();
        ev.stopPropagation?.();
        const endPt = ev.changedTouches?.[0] || ev.touches?.[0] || null;
        const startPt = touchStartPt;
        touchStartPt = null;
        if (startPt && endPt && Math.hypot(endPt.clientX - startPt.clientX, endPt.clientY - startPt.clientY) > 28) {
          lockedTarget = null;
          return;
        }
        const t = lockedTarget || getLockedTarget();
        lockedTarget = null;
        if (t) applySelectionAction(t, { action: opts.action, dedupe: true });
      }, { passive: false });
      btn.addEventListener("touchcancel", () => { touchStartPt = null; lockedTarget = null; }, { passive: true });
      btn.addEventListener("pointerdown", capturePress);
      btn.addEventListener("mousedown", capturePress);
      btn.addEventListener("click", (ev) => {
        if (ignoreBtnChild(ev)) return;
        ev.preventDefault?.();
        ev.stopPropagation?.();
        const t = lockedTarget || getLockedTarget();
        lockedTarget = null;
        applySelectionAction(t, { action: opts.action, dedupe: true });
      });
    };
    [...popBtns, ...mainBarBtns].forEach((b) => bindActionBtn(b, { action: isShareEl(b) ? "share" : "quote" }));
    bindActionBtn(mainBar, { barOnly: true });

    const onDocPressStart = (ev) => {
      if (ev.target?.closest?.(".sel-quote-pop, .sel-quote-bar")) {
        clearTouchCollapseTimer();
        lockPendingTarget(800, isShareEl(ev.target) || isShareEl(ev.target?.closest?.("button")));
        return;
      }
      lastOutsidePressAt = nowTs();
      clearPendingTarget();
      if (ev.type === "pointerdown") {
        isPointerDown = true;
        dismissedKey = "";
        if (!isTouchMode()) hideDesktopPop();
      }
    };
    document.addEventListener("touchstart", onDocPressStart, { capture: true, passive: true });
    document.addEventListener("pointerdown", onDocPressStart, { capture: true });
    document.addEventListener("pointerup", (ev) => {
      if (ev.target?.closest?.(".sel-quote-pop, .sel-quote-bar")) return;
      isPointerDown = false;
      if (!isTouchMode()) scheduleEval();
    }, { capture: true });
    document.addEventListener("pointercancel", () => {
      isPointerDown = false;
    }, { capture: true });
    document.addEventListener("mouseup", (ev) => {
      if (ev.target?.closest?.(".sel-quote-pop, .sel-quote-bar")) return;
      isPointerDown = false;
      if (!isTouchMode()) scheduleEval();
    }, { capture: true });
    document.addEventListener("keyup", (ev) => {
      if (!ev || ev.key === "Escape") return;
      const aeTag = document.activeElement?.tagName;
      if ((aeTag === "INPUT" || aeTag === "TEXTAREA") && !isAnyOpen() && !activeTarget && !pendingTarget) return;
      if (isTouchMode()) return;
      if (ev.key === "Shift" || ev.key.startsWith("Arrow") || ev.key === "Home" || ev.key === "End" || ((ev.metaKey || ev.ctrlKey) && String(ev.key).toLowerCase() === "a")) {
        scheduleEval();
      }
    });
    document.addEventListener("keydown", (ev) => {
      if (!ev || ev.key !== "Escape" || ev.isComposing || ev.keyCode === 229) return;
      if (!isAnyOpen()) return;
      dismissedKey = activeTarget?.key || pendingTarget?.key || "";
      clearPendingTarget();
      hideAll();
      ev.preventDefault();
    });
    document.addEventListener("selectionchange", () => {
      if (!isAnyOpen() && !activeTarget && !pendingTarget) {
        const aeTag = document.activeElement?.tagName;
        if (aeTag === "INPUT" || aeTag === "TEXTAREA") {
          if (touchTimer) { clearTimeout(touchTimer); touchTimer = 0; }
          if (evalRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(evalRAF); evalRAF = 0; }
          if (dismissedKey) dismissedKey = "";
          return;
        }
        const sel = window.getSelection?.();
        if (!sel || sel.isCollapsed) {
          if (touchTimer) { clearTimeout(touchTimer); touchTimer = 0; }
          if (evalRAF && typeof cancelAnimationFrame === "function") { cancelAnimationFrame(evalRAF); evalRAF = 0; }
          if (dismissedKey) dismissedKey = "";
          return;
        }
      }
      if (isTouchMode()) {
        clearTimeout(touchTimer);
        touchTimer = 0;
        const sel = window.getSelection?.();
        if (!sel || sel.isCollapsed) {
          dismissedKey = "";
          const now = nowTs();
          if (pendingTarget && now <= pendingTargetUntil) {
            activeTarget = null;
            return;
          }
          if (activeTarget && isAnyOpen() && (!lastOutsidePressAt || now - lastOutsidePressAt > 400)) {
            pendingTarget = activeTarget;
            pendingTargetUntil = now + 350;
            activeTarget = null;
            clearTouchCollapseTimer();
            touchCollapseTimer = setTimeout(() => {
              touchCollapseTimer = 0;
              if (!activeTarget) {
                clearPendingTarget();
                hideTouchBars();
              }
            }, 220);
            return;
          }
          clearTouchCollapseTimer();
          clearPendingTarget();
          hideTouchBars();
          activeTarget = null;
          return;
        }
        clearTouchCollapseTimer();
        touchTimer = setTimeout(() => {
          touchTimer = 0;
          evaluateNow();
        }, 110);
        return;
      }
      if (isPointerDown) return;
      scheduleEval();
    });
    document.addEventListener("scroll", () => {
      if (pop?.classList?.contains("is-open")) {
        hideDesktopPop();
        activeTarget = null;
      }
    }, { capture: true, passive: true });
    window.addEventListener("resize", () => {
      if (pop?.classList?.contains("is-open")) {
        hideDesktopPop();
        activeTarget = null;
      }
    }, { passive: true });
    window.addEventListener("hashchange", () => {
      clearPendingTarget();
      hideAll();
    });
  }

