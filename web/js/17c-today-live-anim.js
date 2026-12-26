  // ───────────────────────────── Today View Live Update Motion Engine
  // Restrained, compositor-only (transform / opacity) live update animations for
  // real-time SSE / timer / pending updates on the active Today view:
  //   - Keyed minimal-move DOM reconciliation (moveBefore with insertBefore fallback)
  //   - Pure-GPU viewport-scoped FLIP (rows + ancestor-deduplicated sibling sections)
  //   - Soft fade + slight slide entry for newly inserted items with scroll-anchor lock
  //   - Single-breath theme-token ::after glow for in-place content/status updates
  //   - Strict skip guards (initial paint, date switch, view/tab return, +10 step,
  //     bulk churn, prefers-reduced-motion, hidden tab) + 100% inline-style cleanup.

  var TD_LIVE_FLIP_MS = 220;
  var TD_LIVE_ENTER_MS = 230;
  var TD_LIVE_ENTER_OPACITY_MS = 200;
  var TD_LIVE_ENTER_DELAY_MS = 25;
  var TD_LIVE_PULSE_MS = 820;
  var TD_LIVE_MAX_FLIP_PER_SEC = 16;
  var TD_LIVE_MAX_DX = 480;
  var TD_LIVE_MAX_DY = 320;
  var TD_LIVE_VP_PAD = 48;
  var TD_LIVE_BULK_PAGE_MUTATIONS = 8;

  var _todayLiveArmedDate = "";
  var _todayNeedsLiveArmed = false;
  var _todayNodeFp = typeof WeakMap === "function" ? new WeakMap() : null;
  var _todayLiveMotion = new Map();
  var _todayLivePulse = new Map();

  function todayItemKey(sec, item) {
    if (!item || typeof item !== "object") return "";
    if (sec === "needs") return String(item.id || "").trim();
    if (sec === "timers") {
      return String(item.id || "").trim()
        || (String(item.root_id || "").trim() ? `${item.root_id}:${item.time || ""}` : "")
        || `${String(item.title || item.topic || "").trim()}:${String(item.time || "").trim()}`;
    }
    if (sec === "quiet") {
      return String(item.id || "").trim()
        || `${String(item.kind || "").trim()}:${String(item.title || item.topic || "").trim()}:${String(item.time || "").trim()}`;
    }
    // recent / done
    return String(item.root_id || "").trim()
      || String(item.topic || "").trim()
      || String(item.latest_id || "").trim()
      || String(item.title || "").trim();
  }

  function todayItemFp(sec, item) {
    if (!item || typeof item !== "object") return "";
    if (sec === "needs") {
      const opts = Array.isArray(item.options) ? item.options.map((o) => String(o?.label || "")).join("\x1e") : "";
      return [item.kind || "", item.title || "", item.tag || "", item.summary || "", item.cue || "", item.busy ? "1" : "0", opts].join("\x1f");
    }
    if (sec === "timers") {
      return [item.time || "", item.title || item.topic || "", item.spec || "", item.topic || "", item.root_id || ""].join("\x1f");
    }
    if (sec === "quiet") {
      return [item.time || "", resolveTodayQuietTitle(item), resolveTodayQuietReason(item), item.status || ""].join("\x1f");
    }
    if (sec === "done") {
      const arts = Array.isArray(item.artifacts)
        ? item.artifacts.map((a) => `${a?.kind || ""}:${a?.path || a?.url || ""}:${a?.name || a?.title || ""}`).join("\x1e")
        : "";
      return [item.title || item.topic || "", resolveTodaySummary(item), item.time || "", item.latest_id || "", arts].join("\x1f");
    }
    // recent
    const errKind = String(item.error_kind || "").trim();
    return [item.status || "active", item.title || item.topic || "", resolveTodaySummary(item), item.time || "", item.latest_id || "", errKind ? "1" : "0"].join("\x1f");
  }

  function todayUniqueItemEntries(sec, items) {
    const arr = Array.isArray(items) ? items : [];
    const seen = new Map();
    const out = new Array(arr.length);
    for (let i = 0; i < arr.length; i++) {
      const item = arr[i];
      const base = todayItemKey(sec, item) || `idx:${i}`;
      const n = (seen.get(base) || 0) + 1;
      seen.set(base, n);
      const key = n === 1 ? base : `${base}#${n}`;
      out[i] = { key, fp: todayItemFp(sec, item), item };
    }
    return out;
  }

  function readTodayNodeKey(node) {
    if (!node) return "";
    return String(node.dataset?.tdKey || node.dataset?.tdNeedId || node.getAttribute?.("data-td-key") || node.getAttribute?.("data-td-need-id") || "").trim();
  }

  function setTodayNodeFp(node, key, fp) {
    if (!node) return;
    if (key && node.dataset && node.dataset.tdKey !== key) {
      node.dataset.tdKey = key;
    }
    if (_todayNodeFp) _todayNodeFp.set(node, fp);
  }

  function stampTodayListFps(sec, listEl, items) {
    if (!listEl?.children) return;
    const entries = todayUniqueItemEntries(sec, items);
    const n = Math.min(listEl.children.length, entries.length);
    for (let i = 0; i < n; i++) {
      setTodayNodeFp(listEl.children[i], entries[i].key, entries[i].fp);
    }
  }

  function disarmTodayLive() {
    _todayLiveArmedDate = "";
    _todayNeedsLiveArmed = false;
  }

  function clearTodayLiveMotionEl(el) {
    if (!el) return;
    const rec = _todayLiveMotion.get(el);
    if (rec) {
      _todayLiveMotion.delete(el);
      if (rec.timer) clearTimeout(rec.timer);
      if (rec.onEnd && typeof el.removeEventListener === "function") {
        el.removeEventListener("transitionend", rec.onEnd);
        el.removeEventListener("transitioncancel", rec.onEnd);
      }
    }
    el.classList?.remove?.("td-live-flip", "td-live-in", "td-live-in-start");
    if (el.style) {
      el.style.removeProperty?.("transform");
      el.style.removeProperty?.("opacity");
      el.style.removeProperty?.("transition");
      el.style.removeProperty?.("will-change");
    }
  }

  function clearTodayLivePulseEl(el) {
    if (!el) return;
    const rec = _todayLivePulse.get(el);
    if (rec) {
      _todayLivePulse.delete(el);
      if (rec.timer) clearTimeout(rec.timer);
      if (rec.onEnd && typeof el.removeEventListener === "function") {
        el.removeEventListener("animationend", rec.onEnd);
        el.removeEventListener("animationcancel", rec.onEnd);
      }
    }
    el.classList?.remove?.("td-live-upd");
  }

  function cancelAllTodayLiveAnims() {
    for (const el of [..._todayLiveMotion.keys()]) clearTodayLiveMotionEl(el);
    for (const el of [..._todayLivePulse.keys()]) clearTodayLivePulseEl(el);
  }

  function todayLivePulseTarget(sec, node) {
    if (!node) return null;
    if (sec === "recent") {
      const kids = node.children || [];
      for (let i = 0; i < kids.length; i++) {
        if (kids[i]?.classList?.contains?.("td-row")) return kids[i];
      }
    } else if (sec === "timers") {
      const first = node.firstElementChild;
      if (first?.classList?.contains?.("td-timer-row")) return first;
    }
    return node;
  }

  function clearTodayNodeLiveAnims(sec, node) {
    if (!node) return;
    clearTodayLiveMotionEl(node);
    const target = todayLivePulseTarget(sec, node);
    if (target && target !== node) clearTodayLivePulseEl(target);
    clearTodayLivePulseEl(node);
  }

  function getTodayLiveViewport() {
    const sc = typeof viewScroller === "function" ? viewScroller("collie") : null;
    const scRect = sc && typeof sc.getBoundingClientRect === "function" ? sc.getBoundingClientRect() : null;
    const winH = typeof window !== "undefined" ? (Number(window.innerHeight) || 900) : 900;
    const top = scRect && scRect.height > 0 ? scRect.top : 0;
    const bottom = scRect && scRect.height > 0 ? scRect.bottom : winH;
    return { sc, scRect, top, bottom, padTop: top - TD_LIVE_VP_PAD, padBottom: bottom + TD_LIVE_VP_PAD };
  }

  function isTodayRectInViewport(rect, vp) {
    if (!rect || !(rect.height > 0)) return false;
    return rect.bottom >= vp.padTop && rect.top <= vp.padBottom;
  }

  function isTodaySectionBulkChurn(prevCount, nextCount, keptCount, addedCount, changedCount) {
    if (nextCount === 0) return true;
    if (prevCount === 0) return nextCount > 2;
    if (prevCount >= 2 && keptCount === 0) return true;
    if (addedCount >= 4) return true;
    if (prevCount >= 3 && (keptCount / prevCount) < 0.5) return true;
    if (prevCount >= 3 && ((addedCount + changedCount) / nextCount) > 0.6) return true;
    return false;
  }

  function analyzeTodaySectionDiff(sec, listEl, items) {
    const entries = todayUniqueItemEntries(sec, items);
    const existing = Array.from(listEl?.children || []);
    const oldByKey = new Map();
    const oldIdxByKey = new Map();
    const oldNodes = [];
    for (let i = 0; i < existing.length; i++) {
      const node = existing[i];
      const key = readTodayNodeKey(node);
      if (key && !oldByKey.has(key)) {
        oldByKey.set(key, node);
        oldIdxByKey.set(key, oldNodes.length);
        oldNodes.push(node);
      }
    }
    const prevCount = oldNodes.length;
    const nextCount = entries.length;
    let keptCount = 0;
    let addedCount = 0;
    let changedCount = 0;
    const nextKeys = new Set();
    const newIdxByKey = new Map();
    for (let i = 0; i < entries.length; i++) {
      const e = entries[i];
      nextKeys.add(e.key);
      newIdxByKey.set(e.key, i);
      const prevNode = oldByKey.get(e.key);
      if (prevNode) {
        keptCount++;
        const oldFp = _todayNodeFp ? _todayNodeFp.get(prevNode) : undefined;
        if (oldFp !== undefined && oldFp !== e.fp) changedCount++;
      } else {
        addedCount++;
      }
    }
    const bulkSkip = isTodaySectionBulkChurn(prevCount, nextCount, keptCount, addedCount, changedCount);
    return {
      sec,
      listEl,
      entries,
      oldByKey,
      oldIdxByKey,
      newIdxByKey,
      nextKeys,
      prevCount,
      nextCount,
      keptCount,
      addedCount,
      changedCount,
      bulkSkip,
    };
  }

  function syncTodayNodeAttrs(dst, src) {
    if (!dst || !src) return;
    if (dst.className !== src.className) dst.className = src.className;
    if (src.attributes && dst.attributes && typeof src.attributes.length === "number") {
      const keep = new Set();
      for (let i = 0; i < src.attributes.length; i++) {
        const a = src.attributes[i];
        if (!a || a.name === "class" || a.name === "style") continue;
        keep.add(a.name);
        if (dst.getAttribute?.(a.name) !== a.value) dst.setAttribute?.(a.name, a.value);
      }
      for (let i = dst.attributes.length - 1; i >= 0; i--) {
        const a = dst.attributes[i];
        if (!a || a.name === "class" || a.name === "style" || keep.has(a.name)) continue;
        dst.removeAttribute?.(a.name);
      }
    } else if (src.dataset && dst.dataset) {
      for (const k of Object.keys(dst.dataset)) {
        if (!Object.prototype.hasOwnProperty.call(src.dataset, k)) delete dst.dataset[k];
      }
      for (const k of Object.keys(src.dataset)) {
        if (dst.dataset[k] !== src.dataset[k]) dst.dataset[k] = src.dataset[k];
      }
    }
  }

  function patchTodayExistingNode(sec, existingNode, freshNode) {
    if (!existingNode || !freshNode) return;
    syncTodayNodeAttrs(existingNode, freshNode);
    if (sec === "recent") {
      const oldKids = existingNode.children || [];
      const newKids = freshNode.children || [];
      const oldDot = oldKids[0];
      const oldRow = oldKids[1];
      const newDot = newKids[0];
      const newRow = newKids[1];
      if (oldDot?.classList?.contains?.("td-stream-node") && oldRow?.classList?.contains?.("td-row")
        && newDot?.classList?.contains?.("td-stream-node") && newRow?.classList?.contains?.("td-row")) {
        syncTodayNodeAttrs(oldRow, newRow);
        oldRow.innerHTML = newRow.innerHTML;
        return;
      }
    } else if (sec === "timers") {
      const oldBtn = existingNode.firstElementChild;
      const newBtn = freshNode.firstElementChild;
      if (oldBtn?.classList?.contains?.("td-timer-row") && newBtn?.classList?.contains?.("td-timer-row")) {
        syncTodayNodeAttrs(oldBtn, newBtn);
        oldBtn.innerHTML = newBtn.innerHTML;
        return;
      }
    }
    existingNode.innerHTML = freshNode.innerHTML;
  }

  function moveTodayNode(parent, node, ref) {
    if (!parent || !node || node === ref) return;
    if (typeof parent.moveBefore === "function" && node.parentNode === parent) {
      try {
        parent.moveBefore(node, ref || null);
        return;
      } catch {}
    }
    parent.insertBefore(node, ref || null);
  }

  function reconcileTodayLiveSection(diff, renderRow) {
    const { sec, listEl, entries, oldByKey, nextKeys } = diff;
    const entered = [];
    const updated = [];
    const kept = [];

    // 1. Remove stale children not present in the new visible set.
    for (let i = listEl.children.length - 1; i >= 0; i--) {
      const ch = listEl.children[i];
      const k = readTodayNodeKey(ch);
      if (!k || !nextKeys.has(k) || oldByKey.get(k) !== ch) {
        clearTodayNodeLiveAnims(sec, ch);
        ch.remove?.();
      }
    }

    // 2. Build desired ordered node list, patching only changed nodes and parsing only new/changed items.
    const desired = new Array(entries.length);
    for (let i = 0; i < entries.length; i++) {
      const e = entries[i];
      const existingNode = oldByKey.get(e.key);
      if (existingNode) {
        const oldFp = _todayNodeFp ? _todayNodeFp.get(existingNode) : undefined;
        if (oldFp !== e.fp) {
          const parsed = parseTodayHtmlNodes(renderRow(e.item));
          const fresh = parsed[0];
          if (fresh) patchTodayExistingNode(sec, existingNode, fresh);
          if (oldFp !== undefined) {
            const pulseTarget = todayLivePulseTarget(sec, existingNode);
            if (pulseTarget) updated.push(pulseTarget);
          }
        }
        setTodayNodeFp(existingNode, e.key, e.fp);
        kept.push(existingNode);
        desired[i] = existingNode;
      } else {
        const parsed = parseTodayHtmlNodes(renderRow(e.item));
        const fresh = parsed[0];
        if (!fresh) continue;
        setTodayNodeFp(fresh, e.key, e.fp);
        entered.push(fresh);
        desired[i] = fresh;
      }
    }

    // 3. Apply minimal DOM moves so untouched siblings keep identity and focus.
    const validDesired = desired.filter(Boolean);
    for (let i = 0; i < validDesired.length; i++) {
      const node = validDesired[i];
      const cur = listEl.children[i] || null;
      if (node !== cur) moveTodayNode(listEl, node, cur);
    }
    return { kept, entered, updated };
  }

  function getTodayLiveSectionBlocks(includeNeeds = true) {
    const list = includeNeeds
      ? [todaySecNeeds, todaySecRecent, todaySecDone, todaySecTimers, todayQuietEl, todayPawFootEl]
      : [todaySecRecent, todaySecDone, todaySecTimers, todayQuietEl, todayPawFootEl];
    return list.filter(Boolean);
  }

  function collectStableAnchorRows(diff, out) {
    if (!diff || !diff.entries) return;
    // Collect kept rows that did not jump forward in order (safe scroll anchors).
    const keptOldIdxs = [];
    const keptNodes = [];
    for (let i = 0; i < diff.entries.length; i++) {
      const k = diff.entries[i].key;
      const node = diff.oldByKey.get(k);
      if (!node) continue;
      keptOldIdxs.push(diff.oldIdxByKey.get(k));
      keptNodes.push({ node, oldIdx: diff.oldIdxByKey.get(k), newIdx: i });
    }
    for (let i = 0; i < keptNodes.length; i++) {
      const cur = keptNodes[i];
      const nextOld = i + 1 < keptOldIdxs.length ? keptOldIdxs[i + 1] : Infinity;
      if (cur.newIdx >= cur.oldIdx && cur.oldIdx < nextOld) {
        out.push(cur.node);
      }
    }
  }

  function captureTodayLiveScrollAnchor(vp, stableRows, includeNeeds = true) {
    const sc = vp.sc;
    if (!sc || !(Number(sc.scrollTop) > 16)) return null;
    // Prefer a visible section block first (sections never reorder relative to each other),
    // falling back to a non-jumping kept row when scrolled deep inside an expanded section.
    let best = null;
    let bestTop = Infinity;
    const inspect = (el) => {
      if (!el || el.hidden || !el.isConnected || typeof el.getBoundingClientRect !== "function") return;
      const r = el.getBoundingClientRect();
      if (!(r.height > 0)) return;
      if (r.bottom <= vp.top + 8) return;
      if (r.top < vp.top - 40 || r.top > vp.bottom) return;
      if (r.top < bestTop) {
        bestTop = r.top;
        best = { el, beforeTop: r.top };
      }
    };
    const blocks = getTodayLiveSectionBlocks(includeNeeds);
    for (let i = 0; i < blocks.length; i++) {
      const blk = blocks[i];
      if (!blk.hidden && typeof blk.getBoundingClientRect === "function") {
        const r = blk.getBoundingClientRect();
        if (r.top >= vp.top - 16 && r.top <= vp.bottom && r.height > 0) inspect(blk);
      }
    }
    if (!best && Array.isArray(stableRows)) {
      for (let i = 0; i < stableRows.length; i++) inspect(stableRows[i]);
    }
    if (!best) {
      for (let i = 0; i < blocks.length; i++) inspect(blocks[i]);
    }
    return best;
  }

  function compensateTodayLiveScrollAnchor(vp, anchor) {
    if (!anchor || !vp.sc || !anchor.el?.isConnected || anchor.el.hidden) return 0;
    const afterTop = anchor.el.getBoundingClientRect().top;
    const delta = afterTop - anchor.beforeTop;
    if (Math.abs(delta) < 1) return 0;
    const nextScroll = Math.max(0, (Number(vp.sc.scrollTop) || 0) + delta);
    vp.sc.scrollTop = nextScroll;
    return delta;
  }

  function armTodayLiveMotionCleanup(el, expectProp, timeoutMs) {
    const rec = { timer: 0, onEnd: null };
    const finish = () => {
      if (_todayLiveMotion.get(el) !== rec) return;
      clearTodayLiveMotionEl(el);
    };
    const onEnd = (ev) => {
      if (_todayLiveMotion.get(el) !== rec) return;
      if (ev && ev.target !== el) return;
      if (ev && ev.propertyName && ev.propertyName !== expectProp) return;
      finish();
    };
    rec.onEnd = onEnd;
    _todayLiveMotion.set(el, rec);
    if (typeof el.addEventListener === "function") {
      el.addEventListener("transitionend", onEnd);
      el.addEventListener("transitioncancel", onEnd);
    }
    rec.timer = setTimeout(finish, timeoutMs);
  }

  function armTodayLivePulseCleanup(el) {
    const rec = { timer: 0, onEnd: null };
    const finish = () => {
      if (_todayLivePulse.get(el) !== rec) return;
      clearTodayLivePulseEl(el);
    };
    const onEnd = (ev) => {
      if (_todayLivePulse.get(el) !== rec) return;
      if (ev && ev.target !== el) return;
      finish();
    };
    rec.onEnd = onEnd;
    _todayLivePulse.set(el, rec);
    if (typeof el.addEventListener === "function") {
      el.addEventListener("animationend", onEnd);
      el.addEventListener("animationcancel", onEnd);
    }
    rec.timer = setTimeout(finish, TD_LIVE_PULSE_MS + 100);
  }

  function commitTodayLiveAnimations(secFlipPlan, rowFlipPlan, enterPlan, pulsePlan) {
    if (!secFlipPlan.length && !rowFlipPlan.length && !enterPlan.length && !pulsePlan.length) return;
    const allFlips = secFlipPlan.concat(rowFlipPlan);

    // 1. Set initial visual transform / opacity synchronously (zero transition).
    for (let i = 0; i < allFlips.length; i++) {
      const [el, dx, dy] = allFlips[i];
      clearTodayLiveMotionEl(el);
      el.classList?.add?.("td-live-flip");
      el.style.transition = "none";
      el.style.transform = `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0)`;
      el.style.willChange = "transform";
    }
    for (let i = 0; i < enterPlan.length; i++) {
      const el = enterPlan[i];
      clearTodayLiveMotionEl(el);
      el.classList?.add?.("td-live-in-start");
      el.style.transition = "none";
      el.style.opacity = "0";
      el.style.transform = "translate3d(0, -6px, 0)";
      el.style.willChange = "opacity, transform";
    }
    for (let i = 0; i < pulsePlan.length; i++) {
      clearTodayLivePulseEl(pulsePlan[i]);
    }

    // 2. One single forced layout flush for the entire frame.
    void (todayPaneEl?.offsetHeight || document.body?.offsetHeight);

    // 3. Commit final compositor transitions + cleanup hooks.
    const flipTrans = `transform ${TD_LIVE_FLIP_MS}ms ${TD_ANIM_EASE}`;
    for (let i = 0; i < allFlips.length; i++) {
      const [el] = allFlips[i];
      el.style.transition = flipTrans;
      el.style.transform = "translate3d(0, 0, 0)";
      armTodayLiveMotionCleanup(el, "transform", TD_LIVE_FLIP_MS + 90);
    }
    const enterTrans = `opacity ${TD_LIVE_ENTER_OPACITY_MS}ms ease-out ${TD_LIVE_ENTER_DELAY_MS}ms, transform ${TD_LIVE_ENTER_MS}ms ${TD_ANIM_EASE}`;
    for (let i = 0; i < enterPlan.length; i++) {
      const el = enterPlan[i];
      el.classList?.remove?.("td-live-in-start");
      el.classList?.add?.("td-live-in");
      el.style.transition = enterTrans;
      el.style.opacity = "1";
      el.style.transform = "translate3d(0, 0, 0)";
      armTodayLiveMotionCleanup(el, "transform", TD_LIVE_ENTER_MS + TD_LIVE_ENTER_DELAY_MS + 95);
    }
    for (let i = 0; i < pulsePlan.length; i++) {
      const el = pulsePlan[i];
      el.classList?.add?.("td-live-upd");
      armTodayLivePulseCleanup(el);
    }
  }

  function syncTodaySummaryChrome(data, needsCount) {
    if (!data) return;
    const isToday = !!data.is_today;
    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];

    if (todayDateSubEl) {
      const nextSub = formatTodayStatusSubHtml(data, recent, done, timers, needsCount);
      if (todayDateSubEl.innerHTML !== nextSub) todayDateSubEl.innerHTML = nextSub;
    }

    const allEmpty = needsCount === 0 && recent.length === 0 && done.length === 0 && timers.length === 0;
    if (todayCopyBtn) todayCopyBtn.hidden = (recent.length === 0 && done.length === 0 && timers.length === 0);
    if (allEmpty && todayCopyTip) todayCopyTip.textContent = "";
    if (todayEmptyEl) {
      todayEmptyEl.hidden = !allEmpty;
      if (allEmpty) {
        const subLine = `<p class="td-empty-sub">${esc(tx(isToday ? "today.emptySubToday" : "today.emptySubPast"))}</p>`;
        const actBtn = isToday && data.prev_date
          ? `<button type="button" class="td-empty-act" data-td-go-date="${esc(data.prev_date)}">${esc(tx("today.viewYesterday"))} ›</button>`
          : (!isToday
            ? `<button type="button" class="td-empty-act" data-td-go-date="${esc(_todayServerTodayYMD || TODAY_LIVE_KEY)}">${esc(tx("today.backToday"))} ›</button>`
            : "");
        const nextEmptyHtml = `<span class="td-empty-paw" aria-hidden="true">${ICON_TD_PAW}</span><p class="td-empty-txt">${esc(tx(isToday ? "today.emptyToday" : "today.emptyPast"))}</p>${subLine}${actBtn}`;
        if (todayEmptyEl.innerHTML !== nextEmptyHtml) todayEmptyEl.innerHTML = nextEmptyHtml;
      } else if (todayEmptyEl.innerHTML !== "") {
        todayEmptyEl.innerHTML = "";
      }
    }

    const showPaw = needsCount === 0 && !!data.stats?.wrapped_up && done.length > 0;
    if (todayPawFootEl) {
      todayPawFootEl.hidden = !showPaw;
      if (showPaw) {
        const msg = esc(tx(isToday ? "today.pawWrapped" : "today.pawWrappedPast", "", { n: done.length }))
          .replace(String(done.length), `<strong>${done.length}</strong>`);
        const nextPawHtml = `${ICON_TD_PAW}<span>${msg}</span>`;
        if (todayPawFootEl.innerHTML !== nextPawHtml) todayPawFootEl.innerHTML = nextPawHtml;
      } else if (todayPawFootEl.innerHTML !== "") {
        todayPawFootEl.innerHTML = "";
      }
    }
  }

  function applyTodayLiveNeedsClear() {
    if (!todaySecNeeds || !todayListNeeds || todaySecNeeds.hidden) return false;
    if (!canAnimateTodayList(todayListNeeds)) return false;
    const vp = getTodayLiveViewport();
    const blocks = getTodayLiveSectionBlocks();
    const beforeSecRects = new Map();
    for (let i = 0; i < blocks.length; i++) {
      const blk = blocks[i];
      if (blk !== todaySecNeeds && !blk.hidden && typeof blk.getBoundingClientRect === "function") {
        beforeSecRects.set(blk, blk.getBoundingClientRect());
      }
    }
    const scrollAnchor = captureTodayLiveScrollAnchor(vp, null);
    for (let i = 0; i < blocks.length; i++) clearTodayLiveMotionEl(blocks[i]);
    for (let c = todayListNeeds.children.length - 1; c >= 0; c--) {
      clearTodayNodeLiveAnims("needs", todayListNeeds.children[c]);
    }
    todaySecNeeds.hidden = true;
    todayListNeeds.innerHTML = "";
    if (todayCntNeeds) todayCntNeeds.textContent = "";
    compensateTodayLiveScrollAnchor(vp, scrollAnchor);

    const vpAfter = getTodayLiveViewport();
    const secFlipPlan = [];
    for (const [blk, bRect] of beforeSecRects.entries()) {
      if (blk.hidden || !blk.isConnected) continue;
      const aRect = blk.getBoundingClientRect();
      if (!isTodayRectInViewport(bRect, vp) && !isTodayRectInViewport(aRect, vpAfter)) continue;
      const rawDy = bRect.top - aRect.top;
      if (Math.abs(rawDy) >= 1) {
        secFlipPlan.push([blk, 0, Math.max(-TD_LIVE_MAX_DY, Math.min(TD_LIVE_MAX_DY, rawDy))]);
      }
    }
    commitTodayLiveAnimations(secFlipPlan, [], [], []);
    return true;
  }

  function applyTodayLiveNeedsUpdate(items) {
    if (!todaySecNeeds || !todayListNeeds) return false;
    if (!canAnimateTodayList(todayListNeeds)) return false;
    const wasSecHidden = !!todaySecNeeds.hidden;
    const diff = analyzeTodaySectionDiff("needs", todayListNeeds, items);
    if (diff.bulkSkip) return false;

    const vp = getTodayLiveViewport();
    const blocks = getTodayLiveSectionBlocks(true);
    const beforeSecRects = new Map();
    const beforeRowRects = new Map();
    const stableAnchorRows = [];

    // Phase 1 (Reads): capture current visual geometry BEFORE clearing previous FLIPs.
    for (let i = 0; i < blocks.length; i++) {
      const blk = blocks[i];
      if (!blk.hidden && typeof blk.getBoundingClientRect === "function") {
        beforeSecRects.set(blk, blk.getBoundingClientRect());
      }
    }
    for (const [k, node] of diff.oldByKey.entries()) {
      if (diff.nextKeys.has(k) && typeof node.getBoundingClientRect === "function") {
        beforeRowRects.set(node, node.getBoundingClientRect());
      }
    }
    collectStableAnchorRows(diff, stableAnchorRows);
    const scrollAnchor = captureTodayLiveScrollAnchor(vp, stableAnchorRows, true);

    // Clear in-flight live motion on participating blocks & rows so resting rects measure cleanly.
    for (let i = 0; i < blocks.length; i++) clearTodayLiveMotionEl(blocks[i]);
    for (const node of diff.oldByKey.values()) clearTodayLiveMotionEl(node);

    // Phase 2 (Writes): reconcile needs list + section visibility.
    todaySecNeeds.hidden = false;
    if (todayCntNeeds) todayCntNeeds.textContent = formatTodayCount2(items.length);
    const { kept, entered, updated } = reconcileTodayLiveSection(diff, renderTodayNeedCard);

    compensateTodayLiveScrollAnchor(vp, scrollAnchor);

    // Phase 3 (Reads): measure resting rects and build FLIP / enter / pulse plans.
    const vpAfter = getTodayLiveViewport();
    const secFlipPlan = [];
    const secDyMap = new Map();
    for (const [blk, bRect] of beforeSecRects.entries()) {
      if (blk.hidden || !blk.isConnected) continue;
      const aRect = blk.getBoundingClientRect();
      if (!isTodayRectInViewport(bRect, vp) && !isTodayRectInViewport(aRect, vpAfter)) continue;
      const rawDy = bRect.top - aRect.top;
      if (Math.abs(rawDy) >= 1) {
        const dy = Math.max(-TD_LIVE_MAX_DY, Math.min(TD_LIVE_MAX_DY, rawDy));
        secDyMap.set(blk, dy);
        secFlipPlan.push([blk, 0, dy]);
      }
    }

    const rowFlipPlan = [];
    const parentSecDy = secDyMap.get(todaySecNeeds) || 0;
    for (let i = 0; i < kept.length && rowFlipPlan.length < TD_LIVE_MAX_FLIP_PER_SEC; i++) {
      const node = kept[i];
      const bRect = beforeRowRects.get(node);
      if (!bRect) continue;
      const aRect = node.getBoundingClientRect();
      if (!isTodayRectInViewport(bRect, vp) && !isTodayRectInViewport(aRect, vpAfter)) continue;
      const rawDx = bRect.left - aRect.left;
      const rawDy = (bRect.top - aRect.top) - parentSecDy;
      if (Math.abs(rawDx) >= 1 || Math.abs(rawDy) >= 1) {
        const dx = Math.max(-TD_LIVE_MAX_DX, Math.min(TD_LIVE_MAX_DX, rawDx));
        const dy = Math.max(-TD_LIVE_MAX_DY, Math.min(TD_LIVE_MAX_DY, rawDy));
        rowFlipPlan.push([node, dx, dy]);
      }
    }

    const enterPlan = [];
    if (wasSecHidden) {
      if (isTodayRectInViewport(todaySecNeeds.getBoundingClientRect(), vpAfter)) enterPlan.push(todaySecNeeds);
    } else {
      for (let i = 0; i < entered.length; i++) {
        if (isTodayRectInViewport(entered[i].getBoundingClientRect(), vpAfter)) enterPlan.push(entered[i]);
      }
    }
    const pulsePlan = [];
    for (let i = 0; i < updated.length; i++) {
      if (isTodayRectInViewport(updated[i].getBoundingClientRect(), vpAfter)) pulsePlan.push(updated[i]);
    }

    // Phase 4 (Writes): commit pure-GPU animations.
    commitTodayLiveAnimations(secFlipPlan, rowFlipPlan, enterPlan, pulsePlan);
    return true;
  }

  function applyTodayLiveSectionsUpdate(data, needsCount) {
    const recent = Array.isArray(data.recent) ? data.recent : [];
    const done = Array.isArray(data.done) ? data.done : [];
    const timers = Array.isArray(data.remaining_timers) ? data.remaining_timers : [];
    const quiet = Array.isArray(data.quiet) ? data.quiet : [];

    const visRecent = recent.slice(0, todayVisibleCount("recent", recent.length));
    const visDone = done.slice(0, todayVisibleCount("done", done.length));
    const visTimers = timers.slice(0, todayVisibleCount("timers", timers.length));
    const quietExpanded = !!_todayExpanded.quiet && !!todayQuietList && !todayQuietList.hidden;
    const quietShown = _todayQuietShown > 0
      ? Math.min(quiet.length, _todayQuietShown)
      : Math.min(quiet.length, TODAY_STEP_SIZE);
    const visQuiet = quietExpanded ? quiet.slice(0, quietShown) : [];

    const specs = [];
    if (todaySecRecent && todayListRecent) {
      specs.push({
        sec: "recent", secEl: todaySecRecent, listEl: todayListRecent, cntEl: todayCntRecent,
        moreBtn: todayMoreRecent, collapseBtn: todayCollapseRecent,
        allItems: recent, visItems: visRecent, renderRow: renderTodayRecentRow,
      });
    }
    if (todaySecDone && todayListDone) {
      specs.push({
        sec: "done", secEl: todaySecDone, listEl: todayListDone, cntEl: todayCntDone,
        moreBtn: todayMoreDone, collapseBtn: todayCollapseDone,
        allItems: done, visItems: visDone, renderRow: renderTodayDoneCard,
      });
    }
    if (todaySecTimers && todayListTimers) {
      specs.push({
        sec: "timers", secEl: todaySecTimers, listEl: todayListTimers, cntEl: todayCntTimers,
        moreBtn: todayMoreTimers, collapseBtn: todayCollapseTimers,
        allItems: timers, visItems: visTimers, renderRow: renderTodayTimerRow,
      });
    }
    if (quietExpanded && todayQuietEl && todayQuietList) {
      specs.push({
        sec: "quiet", secEl: todayQuietEl, listEl: todayQuietList, cntEl: null,
        moreBtn: null, collapseBtn: null,
        allItems: quiet, visItems: visQuiet, renderRow: renderTodayQuietRow,
      });
    }

    // 0. Coordinate with any in-flight +10 expand/collapse animation: finalize it cleanly
    //    and skip live animation on that section for this tick so they never fight.
    const midStepSecs = new Set();
    for (let i = 0; i < specs.length; i++) {
      const sec = specs[i].sec;
      if (_todayAnimState[sec]) {
        cancelTodayScrollAnim();
        detachTodayListAnim(sec, true);
        midStepSecs.add(sec);
      }
    }
    // Also clean up any in-flight quiet expand/collapse if quiet isn't in specs.
    if (!quietExpanded && _todayAnimState.quiet) {
      cancelTodayScrollAnim();
      detachTodayListAnim("quiet", true);
    }

    // Analyze diffs & evaluate per-section + page-level bulk-change skip guards.
    let totalPageMutations = 0;
    let bulkSectionCount = 0;
    let activeSectionCount = 0;
    for (let i = 0; i < specs.length; i++) {
      const sp = specs[i];
      sp.wasSecHidden = !!sp.secEl.hidden;
      sp.canAnim = !midStepSecs.has(sp.sec) && canAnimateTodayList(sp.listEl);
      sp.diff = analyzeTodaySectionDiff(sp.sec, sp.listEl, sp.visItems);
      if (sp.diff.prevCount > 0 || sp.diff.nextCount > 0) activeSectionCount++;
      totalPageMutations += sp.diff.addedCount + sp.diff.changedCount;
      if (sp.diff.bulkSkip && sp.diff.nextCount > 0) bulkSectionCount++;
    }
    const pageBulkSkip = totalPageMutations >= TD_LIVE_BULK_PAGE_MUTATIONS
      || (activeSectionCount >= 2 && bulkSectionCount > activeSectionCount / 2);

    if (pageBulkSkip) {
      cancelAllTodayLiveAnims();
      return false;
    }

    // Phase 1 (Reads): capture current visual geometry BEFORE clearing previous FLIPs.
    // Exclude #td-sec-needs from blocks here because it sits above all other sections
    // and manages its own live animations in applyTodayLiveNeedsUpdate.
    const vp = getTodayLiveViewport();
    const blocks = getTodayLiveSectionBlocks(false);
    const beforeSecRects = new Map();
    const beforeRowRects = new Map();
    const stableAnchorRows = [];

    for (let i = 0; i < blocks.length; i++) {
      const blk = blocks[i];
      if (!blk.hidden && typeof blk.getBoundingClientRect === "function") {
        beforeSecRects.set(blk, blk.getBoundingClientRect());
      }
    }
    for (let i = 0; i < specs.length; i++) {
      const sp = specs[i];
      sp.useLiveReconcile = sp.canAnim && !sp.diff.bulkSkip && sp.visItems.length > 0;
      if (!sp.useLiveReconcile) continue;
      for (const [k, node] of sp.diff.oldByKey.entries()) {
        if (sp.diff.nextKeys.has(k) && typeof node.getBoundingClientRect === "function") {
          beforeRowRects.set(node, node.getBoundingClientRect());
        }
      }
      collectStableAnchorRows(sp.diff, stableAnchorRows);
    }
    const scrollAnchor = captureTodayLiveScrollAnchor(vp, stableAnchorRows, false);

    // Clear in-flight live motion on participating blocks & rows before DOM writes.
    for (let i = 0; i < blocks.length; i++) clearTodayLiveMotionEl(blocks[i]);
    for (let i = 0; i < specs.length; i++) {
      for (const node of specs[i].diff.oldByKey.values()) clearTodayLiveMotionEl(node);
    }

    // Phase 2 (Writes): update chrome + reconcile sections.
    syncTodayHeaderNav(data.date, !!data.is_today, data.prev_date, data.next_date);
    syncTodaySummaryChrome(data, needsCount);

    const results = [];
    for (let i = 0; i < specs.length; i++) {
      const sp = specs[i];
      if (sp.sec === "quiet") {
        if (quiet.length === 0) {
          syncTodayQuiet([]);
          continue;
        }
        todayQuietEl.hidden = false;
        todayQuietBtn.setAttribute("aria-expanded", "true");
        setTodayChevBtn(todayQuietBtn, tx("today.quietToggle", "", { n: quiet.length }));
        if (sp.useLiveReconcile) {
          const r = reconcileTodayLiveSection(sp.diff, sp.renderRow);
          results.push({ sp, ...r });
        } else {
          sp.listEl.innerHTML = sp.visItems.map(sp.renderRow).join("");
          stampTodayListFps("quiet", sp.listEl, sp.visItems);
        }
        syncTodayQuietMoreControls(quiet, sp.visItems.length);
        continue;
      }

      const empty = sp.allItems.length === 0;
      sp.secEl.hidden = empty;
      if (sp.cntEl) {
        const nextCnt = formatTodayCount2(sp.allItems.length);
        if (sp.cntEl.textContent !== nextCnt) sp.cntEl.textContent = nextCnt;
      }
      if (empty) {
        for (let c = sp.listEl.children.length - 1; c >= 0; c--) clearTodayNodeLiveAnims(sp.sec, sp.listEl.children[c]);
        sp.listEl.innerHTML = "";
      } else if (sp.useLiveReconcile) {
        const r = reconcileTodayLiveSection(sp.diff, sp.renderRow);
        results.push({ sp, ...r });
      } else {
        for (let c = sp.listEl.children.length - 1; c >= 0; c--) clearTodayNodeLiveAnims(sp.sec, sp.listEl.children[c]);
        sp.listEl.innerHTML = sp.visItems.map(sp.renderRow).join("");
        stampTodayListFps(sp.sec, sp.listEl, sp.visItems);
      }
      syncTodayMoreBtn(sp.moreBtn, sp.sec, sp.allItems.length, sp.collapseBtn);
    }
    if (!quietExpanded) syncTodayQuiet(quiet);

    // Compensate scroll position when content above the scrolled viewport changed height.
    compensateTodayLiveScrollAnchor(vp, scrollAnchor);

    // Phase 3 (Reads): measure post-write resting geometry with zero interleaved writes.
    const vpAfter = getTodayLiveViewport();
    const secFlipPlan = [];
    const secDyMap = new Map();
    for (const [blk, bRect] of beforeSecRects.entries()) {
      if (blk.hidden || !blk.isConnected) continue;
      const aRect = blk.getBoundingClientRect();
      if (!isTodayRectInViewport(bRect, vp) && !isTodayRectInViewport(aRect, vpAfter)) continue;
      const rawDy = bRect.top - aRect.top;
      if (Math.abs(rawDy) >= 1) {
        const dy = Math.max(-TD_LIVE_MAX_DY, Math.min(TD_LIVE_MAX_DY, rawDy));
        secDyMap.set(blk, dy);
        secFlipPlan.push([blk, 0, dy]);
      }
    }

    const rowFlipPlan = [];
    const enterPlan = [];
    const pulsePlan = [];

    for (let i = 0; i < results.length; i++) {
      const { sp, kept, entered, updated } = results[i];
      const parentSecDy = secDyMap.get(sp.secEl) || 0;

      let secFlips = 0;
      for (let j = 0; j < kept.length && secFlips < TD_LIVE_MAX_FLIP_PER_SEC; j++) {
        const node = kept[j];
        const bRect = beforeRowRects.get(node);
        if (!bRect) continue;
        const aRect = node.getBoundingClientRect();
        if (!isTodayRectInViewport(bRect, vp) && !isTodayRectInViewport(aRect, vpAfter)) continue;
        const rawDx = bRect.left - aRect.left;
        const rawDy = (bRect.top - aRect.top) - parentSecDy;
        if (Math.abs(rawDx) >= 1 || Math.abs(rawDy) >= 1) {
          const dx = Math.max(-TD_LIVE_MAX_DX, Math.min(TD_LIVE_MAX_DX, rawDx));
          const dy = Math.max(-TD_LIVE_MAX_DY, Math.min(TD_LIVE_MAX_DY, rawDy));
          rowFlipPlan.push([node, dx, dy]);
          secFlips++;
        }
      }

      if (sp.wasSecHidden && !sp.secEl.hidden) {
        if (isTodayRectInViewport(sp.secEl.getBoundingClientRect(), vpAfter)) {
          enterPlan.push(sp.secEl);
        }
      } else {
        for (let j = 0; j < entered.length; j++) {
          if (isTodayRectInViewport(entered[j].getBoundingClientRect(), vpAfter)) {
            enterPlan.push(entered[j]);
          }
        }
      }

      for (let j = 0; j < updated.length; j++) {
        if (isTodayRectInViewport(updated[j].getBoundingClientRect(), vpAfter)) {
          pulsePlan.push(updated[j]);
        }
      }
    }

    // Phase 4 (Writes): single batch reflow + pure-GPU FLIP, enter, and glow animations.
    commitTodayLiveAnimations(secFlipPlan, rowFlipPlan, enterPlan, pulsePlan);
    return true;
  }
