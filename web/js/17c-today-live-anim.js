  // ───────────────────────────── Today View Live Update Motion Engine
  // Compositor-only (transform / opacity) live transitions for active Today
  // updates: unified 4-phase pipeline, keyed DOM reuse (moveBefore fallback),
  // width-change fade guard (CLS === 0), continuous stream rail + jump handoff,
  // scroll-anchor compensation with touch/momentum guard, and strict cleanup.

  var TD_LIVE_FLIP_MS = 220, TD_LIVE_ENTER_MS = 230, TD_LIVE_FADE_MS = 200;
  var TD_LIVE_STREAM_DELAY_MS = 85, TD_LIVE_PULSE_MS = 820, TD_LIVE_MAX_FLIP = 16, TD_LIVE_NEEDS_TOP_BAND = 140;
  var _todayLiveArmedDate = "", _todayNeedsLiveArmed = false;
  var _todayNodeFp = typeof WeakMap === "function" ? new WeakMap() : null;
  var _todayLiveMotion = new Map(), _todayLivePulse = new Map();
  var _todayLiveTrackedSc = null, _todayTouchActive = false, _todayScrollBusyUntil = 0, _todayProgScrollAt = 0;

  function todayItemKey(sec, it) {
    if (!it || typeof it !== "object") return "";
    const s = (v) => String(v || "").trim();
    if (sec === "needs") return s(it.id);
    if (sec === "timers") return s(it.id) || (s(it.root_id) ? `${it.root_id}:${it.time || ""}` : `${s(it.title || it.topic)}:${s(it.time)}`);
    if (sec === "quiet") return s(it.id) || `${s(it.kind)}:${s(it.title || it.topic)}:${s(it.time)}`;
    return s(it.root_id) || s(it.topic) || s(it.latest_id) || s(it.title);
  }

  function todayItemFp(sec, it) {
    if (!it || typeof it !== "object") return "";
    if (sec === "needs") {
      const opts = Array.isArray(it.options) ? it.options.map((o) => `${o?.label || ""}=${o?.text || ""}`).join("\x1e") : "";
      const nu = typeof it.unread === "boolean" ? (it.unread ? "1" : "0") : "";
      return [it.kind || "", it.title || "", it.tag || "", it.summary || "", it.cue || "", it.busy ? "1" : "0", nu, opts].join("\x1f");
    }
    if (sec === "timers") return [it.time || "", it.title || "", it.topic || "", it.spec || "", it.root_id || ""].join("\x1f");
    if (sec === "quiet") return [it.time || "", it.kind || "", it.topic || "", resolveTodayQuietTitle(it), resolveTodayQuietReason(it), it.status || ""].join("\x1f");
    const uFlag = (typeof isTodayItemUnread === "function" ? isTodayItemUnread(it) : !!it.unread) ? "1" : "0";
    if (sec === "done") {
      const arts = Array.isArray(it.artifacts)
        ? it.artifacts.map((a) => `${a?.kind || ""}:${a?.path || a?.url || ""}:${a?.name || a?.title || ""}:${a?.ext || ""}`).join("\x1e")
        : "";
      return [uFlag, it.title || "", it.topic || "", resolveTodaySummary(it), it.time || "", it.latest_id || "", arts].join("\x1f");
    }
    return [it.status || "active", uFlag, it.title || "", it.topic || "", resolveTodaySummary(it), it.time || "", it.latest_id || "", String(it.error_kind || "").trim() ? "1" : "0"].join("\x1f");
  }

  function todayKeyedEntries(sec, items) {
    const seen = new Map();
    return (Array.isArray(items) ? items : []).map((item, i) => {
      const base = todayItemKey(sec, item) || `idx:${i}`, n = (seen.get(base) || 0) + 1;
      seen.set(base, n);
      return { key: n === 1 ? base : `${base}#${n}`, fp: todayItemFp(sec, item), item };
    });
  }

  function readTodayNodeKey(el) {
    return el ? String(el.dataset?.tdKey || el.dataset?.tdNeedId || el.getAttribute?.("data-td-key") || el.getAttribute?.("data-td-need-id") || "").trim() : "";
  }

  function setTodayNodeFp(el, key, fp) {
    if (!el) return;
    if (key && el.dataset && el.dataset.tdKey !== key) el.dataset.tdKey = key;
    if (_todayNodeFp) _todayNodeFp.set(el, fp);
  }

  function stampTodayListFps(sec, listEl, items) {
    if (!listEl?.children) return;
    const entries = todayKeyedEntries(sec, items);
    for (let i = 0, n = Math.min(listEl.children.length, entries.length); i < n; i++) setTodayNodeFp(listEl.children[i], entries[i].key, entries[i].fp);
  }

  function disarmTodayLive() { _todayLiveArmedDate = ""; _todayNeedsLiveArmed = false; }

  function clearTodayLiveTrack(map, el, isPulse) {
    if (!el) return;
    const rec = map.get(el);
    if (rec) {
      map.delete(el);
      if (rec.timer) clearTimeout(rec.timer);
      if (rec.onEnd && el.removeEventListener) { el.removeEventListener(rec.ev1, rec.onEnd); el.removeEventListener(rec.ev2, rec.onEnd); }
    }
    if (isPulse) { el.classList?.remove?.("td-live-upd"); return; }
    el.classList?.remove?.("td-live-flip", "td-live-in", "td-live-in-start", "td-live-fade", "td-live-stream");
    if (el.style) for (const p of ["transform", "opacity", "transition", "will-change", "--td-rail-h"]) el.style.removeProperty?.(p);
  }

  function armTodayLiveTrack(map, el, isPulse, expectProp, timeoutMs) {
    const ev1 = isPulse ? "animationend" : "transitionend", ev2 = isPulse ? "animationcancel" : "transitioncancel";
    const rec = { timer: 0, onEnd: null, ev1, ev2 };
    const finish = () => { if (map.get(el) === rec) clearTodayLiveTrack(map, el, isPulse); };
    rec.onEnd = (ev) => {
      if (map.get(el) !== rec || (ev && ev.target !== el)) return;
      if (!isPulse && expectProp && ev && ev.propertyName && ev.propertyName !== expectProp) return;
      finish();
    };
    map.set(el, rec);
    if (el.addEventListener) { el.addEventListener(ev1, rec.onEnd); el.addEventListener(ev2, rec.onEnd); }
    rec.timer = setTimeout(finish, timeoutMs);
  }

  function cancelAllTodayLiveAnims() {
    for (const el of [..._todayLiveMotion.keys()]) clearTodayLiveTrack(_todayLiveMotion, el, false);
    for (const el of [..._todayLivePulse.keys()]) clearTodayLiveTrack(_todayLivePulse, el, true);
  }

  function todayLivePulseTarget(sec, node) {
    if (!node) return null;
    if (sec === "recent") { for (const ch of node.children || []) if (ch?.classList?.contains?.("td-row")) return ch; }
    if (sec === "timers" && node.firstElementChild?.classList?.contains?.("td-timer-row")) return node.firstElementChild;
    return node;
  }

  function clearTodayNodeLiveAnims(sec, node) {
    if (!node) return;
    clearTodayLiveTrack(_todayLiveMotion, node, false);
    const tgt = todayLivePulseTarget(sec, node);
    if (tgt && tgt !== node) clearTodayLiveTrack(_todayLivePulse, tgt, true);
    clearTodayLiveTrack(_todayLivePulse, node, true);
  }

  function ensureTodayScrollTracker(sc) {
    if (!sc || sc === _todayLiveTrackedSc || typeof sc.addEventListener !== "function") return;
    _todayLiveTrackedSc = sc;
    const onEnd = () => { _todayTouchActive = false; _todayScrollBusyUntil = todayAnimNowMs() + 320; };
    sc.addEventListener("touchstart", () => { _todayTouchActive = true; _todayScrollBusyUntil = todayAnimNowMs() + 400; }, { passive: true });
    sc.addEventListener("touchend", onEnd, { passive: true });
    sc.addEventListener("touchcancel", onEnd, { passive: true });
    sc.addEventListener("wheel", () => { _todayScrollBusyUntil = todayAnimNowMs() + 260; }, { passive: true });
    sc.addEventListener("scroll", () => { const now = todayAnimNowMs(); if (now - _todayProgScrollAt >= 60) _todayScrollBusyUntil = now + 260; }, { passive: true });
    sc.addEventListener("scrollend", () => { if (!_todayTouchActive) _todayScrollBusyUntil = 0; }, { passive: true });
  }

  function isTodayUserScrolling() {
    return _todayTouchActive || todayAnimNowMs() < _todayScrollBusyUntil || (typeof scrollLock !== "undefined" && !!scrollLock);
  }

  function getTodayLiveViewport() {
    const sc = typeof todayScroller === "function" ? todayScroller() : (typeof viewScroller === "function" ? viewScroller("collie") : null);
    ensureTodayScrollTracker(sc);
    const sr = sc?.getBoundingClientRect?.();
    const top = sr && sr.height > 0 ? sr.top : 0;
    const bottom = sr && sr.height > 0 ? sr.bottom : (typeof window !== "undefined" ? (Number(window.innerHeight) || 900) : 900);
    return { sc, top, bottom, inVp: (r) => !!(r && r.height > 0 && r.bottom >= top - 48 && r.top <= bottom + 48) };
  }

  function isTodaySectionBulkChurn(prevCount, nextCount, keptCount, addedCount, changedCount) {
    if (nextCount === 0) return true;
    if (prevCount === 0) return nextCount > 2;
    if ((prevCount >= 2 && keptCount === 0) || addedCount >= 4) return true;
    if (prevCount >= 3 && (keptCount / prevCount) < 0.5) return true;
    // Require >= 3 mutated rows for ratio guard so narrow cap=3 (1 added + 1 updated = 2/3) still animates.
    return prevCount >= 3 && (addedCount + changedCount) >= 3 && ((addedCount + changedCount) / nextCount) > 0.6;
  }

  function analyzeTodaySectionDiff(sec, listEl, items) {
    const entries = todayKeyedEntries(sec, items);
    const oldByKey = new Map(), oldIdxByKey = new Map(), nextKeys = new Set();
    let prevCount = 0, keptCount = 0, addedCount = 0, changedCount = 0;
    for (const node of listEl?.children || []) {
      const k = readTodayNodeKey(node);
      if (k && !oldByKey.has(k)) { oldByKey.set(k, node); oldIdxByKey.set(k, prevCount++); }
    }
    for (const e of entries) {
      nextKeys.add(e.key);
      const prev = oldByKey.get(e.key);
      if (prev) {
        keptCount++;
        const oldFp = _todayNodeFp?.get(prev);
        if (oldFp !== undefined && oldFp !== e.fp) changedCount++;
      } else addedCount++;
    }
    const bulkSkip = isTodaySectionBulkChurn(prevCount, entries.length, keptCount, addedCount, changedCount);
    return { sec, listEl, entries, oldByKey, oldIdxByKey, nextKeys, prevCount, nextCount: entries.length, keptCount, addedCount, changedCount, bulkSkip };
  }

  function syncTodayNodeAttrs(dst, src) {
    if (!dst || !src) return;
    if (dst.className !== src.className) dst.className = src.className;
    if (src.attributes && dst.attributes && typeof src.attributes.length === "number") {
      const keep = new Set();
      for (const a of src.attributes) {
        if (!a || a.name === "class" || a.name === "style") continue;
        keep.add(a.name);
        if (dst.getAttribute?.(a.name) !== a.value) dst.setAttribute?.(a.name, a.value);
      }
      for (let i = dst.attributes.length - 1; i >= 0; i--) {
        const a = dst.attributes[i];
        if (a && a.name !== "class" && a.name !== "style" && !keep.has(a.name)) dst.removeAttribute?.(a.name);
      }
    } else if (src.dataset && dst.dataset) {
      for (const k of Object.keys(dst.dataset)) if (!(k in src.dataset)) delete dst.dataset[k];
      for (const k of Object.keys(src.dataset)) if (dst.dataset[k] !== src.dataset[k]) dst.dataset[k] = src.dataset[k];
    }
  }

  function patchTodayExistingNode(sec, dst, src) {
    syncTodayNodeAttrs(dst, src);
    if (sec === "recent") {
      const dDot = dst.children?.[0], dRow = dst.children?.[1], sDot = src.children?.[0], sRow = src.children?.[1];
      if (dDot?.classList?.contains?.("td-stream-node") && dRow?.classList?.contains?.("td-row") && sDot?.classList?.contains?.("td-stream-node") && sRow?.classList?.contains?.("td-row")) {
        syncTodayNodeAttrs(dRow, sRow);
        dRow.innerHTML = sRow.innerHTML;
        return;
      }
    } else if (sec === "timers" && dst.firstElementChild?.classList?.contains?.("td-timer-row") && src.firstElementChild?.classList?.contains?.("td-timer-row")) {
      syncTodayNodeAttrs(dst.firstElementChild, src.firstElementChild);
      dst.firstElementChild.innerHTML = src.firstElementChild.innerHTML;
      return;
    }
    dst.innerHTML = src.innerHTML;
  }

  function reconcileTodayLiveSection(sp) {
    const { sec, diff, renderRow, streamJumpKeys } = sp, { listEl, entries, oldByKey, nextKeys } = diff;
    const entered = [], updated = [], kept = [], desired = [];
    for (let i = listEl.children.length - 1; i >= 0; i--) {
      const ch = listEl.children[i], k = readTodayNodeKey(ch);
      if (!k || !nextKeys.has(k) || oldByKey.get(k) !== ch || streamJumpKeys?.has(k)) { clearTodayNodeLiveAnims(sec, ch); ch.remove?.(); }
    }
    for (const e of entries) {
      const isJump = !!streamJumpKeys?.has(e.key), cur = isJump ? null : oldByKey.get(e.key);
      if (cur) {
        const oldFp = _todayNodeFp?.get(cur);
        if (oldFp !== e.fp) {
          const fresh = parseTodayHtmlNodes(renderRow(e.item))[0];
          if (fresh) patchTodayExistingNode(sec, cur, fresh);
          if (oldFp !== undefined) { const t = todayLivePulseTarget(sec, cur); if (t) updated.push(t); }
        }
        setTodayNodeFp(cur, e.key, e.fp);
        kept.push({ node: cur, key: e.key, fp: e.fp });
        desired.push(cur);
      } else {
        const fresh = parseTodayHtmlNodes(renderRow(e.item))[0];
        if (!fresh) continue;
        setTodayNodeFp(fresh, e.key, e.fp);
        entered.push(fresh);
        if (isJump) {
          const oldFp = _todayNodeFp?.get(oldByKey.get(e.key));
          if (oldFp !== undefined && oldFp !== e.fp) { const t = todayLivePulseTarget(sec, fresh); if (t) updated.push(t); }
        }
        desired.push(fresh);
      }
    }
    for (let i = 0; i < desired.length; i++) {
      const node = desired[i], ref = listEl.children[i] || null;
      if (node === ref) continue;
      if (typeof listEl.moveBefore === "function" && node.parentNode === listEl) { try { listEl.moveBefore(node, ref); continue; } catch {} }
      listEl.insertBefore(node, ref);
    }
    return { kept, entered, updated };
  }

  function captureTodayLiveScrollAnchor(vp, blocks, stableRows, minScrollTop) {
    if (!vp.sc || isTodayUserScrolling() || !(Number(vp.sc.scrollTop) > minScrollTop)) return null;
    let best = null, bestTop = Infinity;
    const inspect = (el) => {
      const r = el && !el.hidden && el.isConnected ? el.getBoundingClientRect?.() : null;
      if (!r || !(r.height > 0) || r.bottom <= vp.top + 8 || r.top < vp.top - 40 || r.top > vp.bottom) return;
      if (r.top < bestTop) { bestTop = r.top; best = { el, beforeTop: r.top }; }
    };
    for (const blk of blocks) { const r = !blk.hidden && blk.getBoundingClientRect?.(); if (r && r.top >= vp.top - 16 && r.top <= vp.bottom && r.height > 0) inspect(blk); }
    if (!best) for (const row of stableRows) inspect(row);
    if (!best) for (const blk of blocks) inspect(blk);
    return best;
  }

  function commitTodayLiveAnimations(secFlips, rowFlips, fades, enters, pulses, streamRail) {
    if (!secFlips.length && !rowFlips.length && !fades.length && !enters.length && !pulses.length) return;
    const allFlips = secFlips.concat(rowFlips), pulseSet = new Set(pulses), fadeNodes = [];

    // Swap width-jumping nodes (:only-child 1<->2) with fresh clones before layout flush so CLS stays 0.
    for (const f of fades) {
      let target = f.node;
      if (typeof f.node.cloneNode === "function" && f.node.parentNode) {
        const clone = f.node.cloneNode(true);
        setTodayNodeFp(clone, f.key, f.fp);
        f.node.parentNode.insertBefore(clone, f.node);
        f.node.remove?.();
        const oldTgt = todayLivePulseTarget(f.sec, f.node);
        if (oldTgt && pulseSet.has(oldTgt)) { pulseSet.delete(oldTgt); const nt = todayLivePulseTarget(f.sec, clone); if (nt) pulseSet.add(nt); }
        target = clone;
      }
      fadeNodes.push(target);
    }
    if (streamRail) {
      clearTodayLiveTrack(_todayLiveMotion, streamRail.el, false);
      streamRail.el.style.setProperty?.("--td-rail-h", `${streamRail.height.toFixed(1)}px`);
      streamRail.el.classList?.add?.("td-live-stream");
    }
    for (const [el, dx, dy] of allFlips) {
      clearTodayLiveTrack(_todayLiveMotion, el, false);
      el.classList?.add?.("td-live-flip");
      el.style.transition = "none"; el.style.transform = `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0)`; el.style.willChange = "transform";
    }
    for (const el of fadeNodes) {
      clearTodayLiveTrack(_todayLiveMotion, el, false);
      el.classList?.add?.("td-live-fade");
      el.style.transition = "none"; el.style.opacity = "0.22"; el.style.willChange = "opacity";
    }
    for (const { el, delayed } of enters) {
      clearTodayLiveTrack(_todayLiveMotion, el, false);
      el.classList?.add?.("td-live-in-start");
      el.style.transition = "none"; el.style.opacity = "0"; el.style.transform = `translate3d(0, ${delayed ? -4 : -6}px, 0)`; el.style.willChange = "opacity, transform";
    }
    const finalPulses = [...pulseSet];
    for (const el of finalPulses) clearTodayLiveTrack(_todayLivePulse, el, true);

    void (todayPaneEl?.offsetHeight || document.body?.offsetHeight);

    const flipTrans = `transform ${TD_LIVE_FLIP_MS}ms ${TD_ANIM_EASE}`;
    for (const [el] of allFlips) { el.style.transition = flipTrans; el.style.transform = "translate3d(0, 0, 0)"; armTodayLiveTrack(_todayLiveMotion, el, false, "transform", TD_LIVE_FLIP_MS + 90); }
    for (const el of fadeNodes) { el.style.transition = `opacity ${TD_LIVE_FADE_MS}ms ease-out`; el.style.opacity = "1"; armTodayLiveTrack(_todayLiveMotion, el, false, "opacity", TD_LIVE_FADE_MS + 90); }
    for (const { el, delayed } of enters) {
      el.classList?.remove?.("td-live-in-start"); el.classList?.add?.("td-live-in");
      el.style.transition = delayed
        ? `opacity 180ms ease-out ${TD_LIVE_STREAM_DELAY_MS}ms, transform 200ms ${TD_ANIM_EASE} 65ms`
        : `opacity 200ms ease-out 25ms, transform ${TD_LIVE_ENTER_MS}ms ${TD_ANIM_EASE}`;
      el.style.opacity = "1"; el.style.transform = "translate3d(0, 0, 0)";
      armTodayLiveTrack(_todayLiveMotion, el, false, delayed ? "opacity" : "transform", (delayed ? TD_LIVE_STREAM_DELAY_MS + 180 : TD_LIVE_ENTER_MS + 25) + 95);
    }
    if (streamRail) armTodayLiveTrack(_todayLiveMotion, streamRail.el, false, "__timer__", TD_LIVE_STREAM_DELAY_MS + 200);
    for (const el of finalPulses) { el.classList?.add?.("td-live-upd"); armTodayLiveTrack(_todayLivePulse, el, true, "", TD_LIVE_PULSE_MS + 100); }
  }

  function runTodayLivePipeline(specs, opts = {}) {
    const midStep = new Set();
    for (const sp of specs) if (_todayAnimState[sp.sec]) { cancelTodayScrollAnim(); detachTodayListAnim(sp.sec, true); midStep.add(sp.sec); }
    if (opts.finalizeQuiet && _todayAnimState.quiet) { cancelTodayScrollAnim(); detachTodayListAnim("quiet", true); }

    let totalMutations = 0, bulkSecs = 0, needsShift = false;
    for (const sp of specs) {
      sp.wasSecHidden = !!sp.secEl.hidden;
      sp.canAnim = !midStep.has(sp.sec) && canAnimateTodayList(sp.listEl);
      sp.diff = analyzeTodaySectionDiff(sp.sec, sp.listEl, sp.visItems);
      totalMutations += sp.diff.addedCount + sp.diff.changedCount;
      if (sp.diff.bulkSkip && sp.diff.nextCount > 0) bulkSecs++;
      if (sp.sec === "needs" && (sp.wasSecHidden !== (sp.visItems.length === 0) || sp.diff.addedCount > 0)) needsShift = true;
    }
    if (totalMutations >= 8 || bulkSecs > 0) {
      cancelAllTodayLiveAnims();
      return false;
    }

    // Phase 1 (Reads): capture live visual rects BEFORE cancelling previous FLIPs.
    const vp = getTodayLiveViewport();
    const blocks = [todaySecNeeds, todaySecRecent, todaySecDone, todaySecTimers, todayQuietEl, todayPawFootEl].filter(Boolean);
    const beforeSecRects = new Map(), beforeRowRects = new Map(), stableRows = [];
    for (const blk of blocks) if (!blk.hidden && blk.getBoundingClientRect) beforeSecRects.set(blk, blk.getBoundingClientRect());
    for (const sp of specs) {
      sp.useLiveReconcile = sp.canAnim && !sp.diff.bulkSkip && sp.visItems.length > 0;
      if (!sp.useLiveReconcile) continue;
      if (sp.sec === "recent") {
        // Mark kept rows jumping ahead of earlier kept rows for clean fade-in handoff (no transparent text cross-over).
        const jumps = new Set(), keptOrd = [];
        for (const e of sp.diff.entries) if (sp.diff.oldByKey.has(e.key)) keptOrd.push({ k: e.key, o: sp.diff.oldIdxByKey.get(e.key) });
        for (let i = keptOrd.length - 1, minTail = Infinity; i >= 0; i--) {
          if (keptOrd[i].o > minTail) jumps.add(keptOrd[i].k);
          else minTail = keptOrd[i].o;
        }
        sp.streamJumpKeys = jumps;
      }
      const keptMeta = [];
      for (let j = 0; j < sp.diff.entries.length; j++) {
        const k = sp.diff.entries[j].key, node = sp.diff.oldByKey.get(k);
        if (!node || sp.streamJumpKeys?.has(k)) continue;
        if (node.getBoundingClientRect) beforeRowRects.set(node, node.getBoundingClientRect());
        keptMeta.push({ node, oldIdx: sp.diff.oldIdxByKey.get(k), newIdx: j });
      }
      for (let j = 0; j < keptMeta.length; j++) {
        const nextOld = j + 1 < keptMeta.length ? keptMeta[j + 1].oldIdx : Infinity;
        if (keptMeta[j].newIdx >= keptMeta[j].oldIdx && keptMeta[j].oldIdx < nextOld) stableRows.push(keptMeta[j].node);
      }
    }
    const scrollAnchor = captureTodayLiveScrollAnchor(vp, blocks, stableRows, needsShift ? TD_LIVE_NEEDS_TOP_BAND : 16);

    for (const blk of blocks) clearTodayLiveTrack(_todayLiveMotion, blk, false);
    for (const sp of specs) {
      clearTodayLiveTrack(_todayLiveMotion, sp.listEl, false);
      for (const node of sp.diff.oldByKey.values()) clearTodayLiveTrack(_todayLiveMotion, node, false);
    }

    // Phase 2 (Writes): reconcile DOM + chrome in one pass.
    opts.syncChrome?.();
    const results = [];
    for (const sp of specs) {
      if (sp.sec === "quiet") {
        if (!sp.allItems.length) { syncTodayQuiet([]); continue; }
        todayQuietEl.hidden = false; todayQuietBtn.setAttribute("aria-expanded", "true");
        setTodayChevBtn(todayQuietBtn, tx("today.quietToggle", "", { n: sp.allItems.length }));
        if (sp.useLiveReconcile) results.push({ sp, ...reconcileTodayLiveSection(sp) });
        else { sp.listEl.innerHTML = sp.visItems.map(sp.renderRow).join(""); stampTodayListFps("quiet", sp.listEl, sp.visItems); }
        syncTodayQuietMoreControls(sp.allItems, sp.visItems.length);
        continue;
      }
      const empty = sp.allItems.length === 0;
      sp.secEl.hidden = empty;
      if (sp.cntEl) { const c = formatTodayCount2(sp.allItems.length); if (sp.cntEl.textContent !== c) sp.cntEl.textContent = c; }
      if (empty) {
        for (let c = sp.listEl.children.length - 1; c >= 0; c--) clearTodayNodeLiveAnims(sp.sec, sp.listEl.children[c]);
        sp.listEl.innerHTML = "";
      } else if (sp.useLiveReconcile) {
        results.push({ sp, ...reconcileTodayLiveSection(sp) });
      } else {
        for (let c = sp.listEl.children.length - 1; c >= 0; c--) clearTodayNodeLiveAnims(sp.sec, sp.listEl.children[c]);
        sp.listEl.innerHTML = sp.visItems.map(sp.renderRow).join("");
        stampTodayListFps(sp.sec, sp.listEl, sp.visItems);
      }
      if (sp.moreBtn) {
        if (sp.hideMore) {
          sp.moreBtn.hidden = true;
          sp.moreBtn.setAttribute("aria-expanded", "false");
          sp.moreBtn.classList?.remove?.("has-unread");
          sp.moreBtn.innerHTML = "";
          if (sp.collapseBtn) {
            sp.collapseBtn.hidden = true;
            sp.collapseBtn.textContent = "";
          }
        } else {
          syncTodayMoreBtn(sp.moreBtn, sp.sec, sp.allItems.length, sp.collapseBtn, sp.hiddenUnread || 0);
        }
      }
    }
    opts.afterWrites?.();

    let scrollDelta = 0;
    if (scrollAnchor && vp.sc && !isTodayUserScrolling() && scrollAnchor.el?.isConnected && !scrollAnchor.el.hidden) {
      const d = scrollAnchor.el.getBoundingClientRect().top - scrollAnchor.beforeTop;
      if (Math.abs(d) >= 1) {
        const prevTop = Number(vp.sc.scrollTop) || 0, nextTop = Math.max(0, prevTop + d);
        scrollDelta = nextTop - prevTop;
        if (Math.abs(scrollDelta) >= 1) { _todayProgScrollAt = todayAnimNowMs(); vp.sc.scrollTop = nextTop; }
      }
    }

    // Phase 3 (Reads): unified viewport-relative FLIP, width-jump guard, enter & pulse plans.
    const vpAfter = getTodayLiveViewport(), secFlips = [], secDyMap = new Map();
    const clamp = (v, lim) => Math.max(-lim, Math.min(lim, v));
    for (const [blk, bRect] of beforeSecRects) {
      if (blk.hidden || !blk.isConnected) continue;
      const aRect = blk.getBoundingClientRect();
      if (bRect.top < vp.top - 4 && aRect.top < vpAfter.top - 4) continue;
      if (!vp.inVp(bRect) && !vpAfter.inVp(aRect)) continue;
      const rawDy = bRect.top - aRect.top;
      if ((scrollDelta !== 0 && Math.abs(rawDy - scrollDelta) < 2) || Math.abs(rawDy) < 1) continue;
      const dy = clamp(rawDy, 320);
      secDyMap.set(blk, dy);
      secFlips.push([blk, 0, dy]);
    }

    const rowFlips = [], fades = [], enters = [], pulses = [];
    let streamRail = null;
    for (const { sp, kept, entered, updated } of results) {
      const parentDy = secDyMap.get(sp.secEl) || 0;
      let secFlipsCnt = 0;
      for (const { node, key, fp } of kept) {
        if (secFlipsCnt >= TD_LIVE_MAX_FLIP) break;
        const bRect = beforeRowRects.get(node);
        if (!bRect) continue;
        const aRect = node.getBoundingClientRect();
        if (!vp.inVp(bRect) && !vpAfter.inVp(aRect)) continue;
        if (Math.abs(bRect.width - aRect.width) > 2) { fades.push({ node, sec: sp.sec, key, fp }); continue; }
        const rawDx = bRect.left - aRect.left, rawDy = (bRect.top - aRect.top) - parentDy;
        if (scrollDelta !== 0 && Math.abs(rawDy - scrollDelta) < 2 && Math.abs(rawDx) < 1) continue;
        if (Math.abs(rawDx) >= 1 || Math.abs(rawDy) >= 1) {
          rowFlips.push([node, clamp(rawDx, 480), clamp(rawDy, 320)]);
          secFlipsCnt++;
        }
      }
      const delayed = sp.sec === "recent" && secFlipsCnt > 0;
      if (sp.wasSecHidden && !sp.secEl.hidden) {
        if (vpAfter.inVp(sp.secEl.getBoundingClientRect())) enters.push({ el: sp.secEl, delayed: false });
      } else {
        for (const el of entered) if (vpAfter.inVp(el.getBoundingClientRect())) enters.push({ el, delayed });
      }
      for (const el of updated) if (vpAfter.inVp(el.getBoundingClientRect())) pulses.push(el);
      if (sp.sec === "recent" && (secFlipsCnt > 0 || entered.length > 0) && sp.listEl.children.length >= 2) {
        const fR = sp.listEl.firstElementChild?.getBoundingClientRect?.(), lR = sp.listEl.lastElementChild?.getBoundingClientRect?.();
        if (fR && lR && lR.top > fR.top) streamRail = { el: sp.listEl, height: lR.top - fR.top };
      }
    }

    commitTodayLiveAnimations(secFlips, rowFlips, fades, enters, pulses, streamRail);
    return true;
  }

  function applyTodayLiveNeedsUpdate(items) {
    if (!todaySecNeeds || !todayListNeeds || !canAnimateTodayList(todayListNeeds)) return false;
    const arr = Array.isArray(items) ? items : [];
    return runTodayLivePipeline([{ sec: "needs", secEl: todaySecNeeds, listEl: todayListNeeds, cntEl: todayCntNeeds, allItems: arr, visItems: arr, renderRow: renderTodayNeedCard }]);
  }

  function applyTodayLiveSectionsUpdate(data, needsState) {
    normalizeTodayUnreadFilter(data);
    const unreadCount = countTodayUnread(data);
    const unreadFiltered = _todayUnreadOnly && unreadCount > 0;
    const quiet = unreadFiltered ? [] : (Array.isArray(data.quiet) ? data.quiet : []);
    const quietExpanded = !unreadFiltered && !!_todayExpanded.quiet && !!todayQuietList && !todayQuietList.hidden;
    const quietShown = _todayQuietShown > 0 ? Math.min(quiet.length, _todayQuietShown) : Math.min(quiet.length, TODAY_STEP_SIZE);
    const specs = [];
    if (!unreadFiltered && needsState?.changed && todaySecNeeds && todayListNeeds) {
      specs.push({ sec: "needs", secEl: todaySecNeeds, listEl: todayListNeeds, cntEl: todayCntNeeds, allItems: needsState.items, visItems: needsState.items, renderRow: renderTodayNeedCard });
    } else if (unreadFiltered && todaySecNeeds && todayListNeeds && !todaySecNeeds.hidden) {
      specs.push({ sec: "needs", secEl: todaySecNeeds, listEl: todayListNeeds, cntEl: todayCntNeeds, allItems: [], visItems: [], renderRow: renderTodayNeedCard });
    }
    const rv = resolveTodayRecentView(data.recent);
    if (todaySecRecent && todayListRecent) {
      specs.push({ sec: "recent", secEl: todaySecRecent, listEl: todayListRecent, cntEl: todayCntRecent, moreBtn: todayMoreRecent, collapseBtn: todayCollapseRecent, allItems: rv.unreadFiltered ? rv.vis : rv.all, visItems: rv.vis, hideMore: rv.filtered, hiddenUnread: rv.hiddenUnread, renderRow: renderTodayRecentRow });
    }
    const dv = resolveTodayDoneView(data.done);
    if (todaySecDone && todayListDone) {
      specs.push({ sec: "done", secEl: todaySecDone, listEl: todayListDone, cntEl: todayCntDone, moreBtn: todayMoreDone, collapseBtn: todayCollapseDone, allItems: dv.filtered ? dv.vis : dv.ordered, visItems: dv.vis, hideMore: dv.filtered, hiddenUnread: dv.hiddenUnread, renderRow: renderTodayDoneCard });
    }
    if (todaySecTimers && todayListTimers) {
      const allTimers = unreadFiltered ? [] : (Array.isArray(data.remaining_timers) ? data.remaining_timers : []);
      specs.push({ sec: "timers", secEl: todaySecTimers, listEl: todayListTimers, cntEl: todayCntTimers, moreBtn: todayMoreTimers, collapseBtn: todayCollapseTimers, allItems: allTimers, visItems: allTimers.slice(0, todayVisibleCount("timers", allTimers.length)), hideMore: unreadFiltered, renderRow: renderTodayTimerRow });
    }
    if (quietExpanded && todayQuietEl && todayQuietList) {
      specs.push({ sec: "quiet", secEl: todayQuietEl, listEl: todayQuietList, allItems: quiet, visItems: quiet.slice(0, quietShown), renderRow: renderTodayQuietRow });
    }
    return runTodayLivePipeline(specs, {
      finalizeQuiet: !quietExpanded,
      syncChrome: () => {
        if (!unreadFiltered && needsState?.changed) { _todayNeedsSig = needsState.sig; _todayNeedsLiveArmed = true; }
        syncTodayHeaderNav(data.date, !!data.is_today, data.prev_date, data.next_date);
        syncTodayUnreadBar(unreadCount, unreadFiltered);
        syncTodayRecentAttnFilter(rv.unreadFiltered ? 0 : rv.attn.length, rv.attnFiltered);
        syncTodaySummaryChrome(data, !unreadFiltered && needsState ? needsState.count : 0);
      },
      afterWrites: () => { if (!quietExpanded) syncTodayQuiet(quiet); },
    });
  }
