  // ───────────────────────────── rich rendering transient UI state & interactions
  const SUPPORTS_UNTIL_FOUND = typeof HTMLElement === "undefined" || ("onbeforematch" in HTMLElement.prototype);
  const richUiState = new Map(); // "${entryId}|${kind}|${blockIdx}" -> state (boolean | number)
  const RICH_UI_STATE_MAX = 1000;
  function setRichUiState(key, val) {
    if (!key) return;
    if (richUiState.has(key)) richUiState.delete(key);
    else if (richUiState.size >= RICH_UI_STATE_MAX) {
      const oldest = richUiState.keys().next().value;
      if (oldest !== undefined) richUiState.delete(oldest);
    }
    richUiState.set(key, val);
  }
  function getRichHostId(el) {
    const msg = el?.closest?.(".msg[data-id]");
    if (msg?.dataset?.id) return msg.dataset.id;
    const fv = el?.closest?.("#fv-code-src, #rv-code-src");
    if (fv?.id) return fv.id;
    return "";
  }
  function getRichBlockKey(el, kind, selector) {
    if (!el) return "";
    if (el._richKey) return el._richKey;
    const host = el.closest?.(".msg[data-id], #fv-code-src, #rv-code-src");
    if (!host) return "";
    const id = getRichHostId(el);
    if (!id) return "";
    const list = host.querySelectorAll?.(selector) || [];
    let idx = -1;
    for (let i = 0; i < list.length; i++) {
      if (list[i] === el) { idx = i; break; }
    }
    if (idx < 0) return "";
    const k = `${id}|${kind}|${idx}`;
    el._richKey = k;
    return k;
  }
  function setCodeBlockExpanded(block, expanded, persist = true) {
    if (!block) return;
    const pre = block.querySelector?.("pre");
    const savedScrollLeft = pre ? pre.scrollLeft : 0;
    const tail = block.querySelector?.(".code-tail");
    const btn = block.querySelector?.("[data-code-fold]");
    const lbl = btn?.querySelector?.("[data-fold-label]");
    const isHeightFold = block.dataset?.heightFold === "1" || block.getAttribute?.("data-height-fold") === "1";
    const total = Number(block.dataset?.totalLines) || 0;
    const head = Number(block.dataset?.headLines) || 14;
    const remain = Math.max(0, total - head);
    block.classList?.toggle("is-collapsed", !expanded);
    btn?.setAttribute?.("aria-expanded", String(!!expanded));
    clearTimeout(block._foldAnimTimer);
    block._foldAnimTimer = 0;
    if (persist && expanded) {
      const reduced = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
      if (!reduced) {
        block.classList?.add("is-just-expanded");
        block._foldAnimTimer = setTimeout(() => {
          block._foldAnimTimer = 0;
          block.classList?.remove("is-just-expanded");
        }, 180);
      }
    } else {
      block.classList?.remove("is-just-expanded");
    }
    if (tail) {
      if (expanded) {
        tail.removeAttribute?.("hidden");
        tail.hidden = false;
      } else if (SUPPORTS_UNTIL_FOUND) {
        tail.setAttribute?.("hidden", "until-found");
      } else {
        tail.setAttribute?.("hidden", "");
        tail.hidden = true;
      }
    }
    if (lbl) {
      lbl.textContent = expanded
        ? tx("md.collapseCode", "收起代码")
        : (isHeightFold
          ? tx("md.expandCodeAll", "展开全部")
          : tx("md.expandCode", "展开剩余 {n} 行", { n: remain }));
    }
    if (pre && savedScrollLeft) pre.scrollLeft = savedScrollLeft;
    if (persist) {
      const k = getRichBlockKey(block, "code", ".md-code[data-foldable]");
      if (k) setRichUiState(k, !!expanded);
    }
  }
  function extractCodeBlockText(block) {
    if (!block) return "";
    const code = block.querySelector?.("pre code");
    if (!code) return "";
    if (block.classList?.contains("is-diff")) {
      const lines = code.querySelectorAll?.(".diff-line") || [];
      if (lines.length) return [...lines].map((n) => n.textContent || "").join("\n");
    }
    const headPart = code.querySelector?.(".code-head-part");
    const tailPart = code.querySelector?.(".code-tail");
    if (headPart && tailPart) {
      return (headPart.textContent || "") + "\n" + (tailPart.textContent || "");
    }
    return code.textContent || "";
  }
  function flashMiniBtnDone(btn, doneLabel) {
    if (!btn) return;
    clearTimeout(btn._doneTimer);
    const lbl = btn.querySelector?.(".md-copy-lbl");
    if (lbl) {
      if (btn._origLabel === undefined) btn._origLabel = lbl.textContent;
      lbl.textContent = doneLabel;
    } else {
      if (btn._origLabel === undefined) btn._origLabel = btn.textContent;
      btn.textContent = doneLabel;
    }
    btn.classList?.add("is-done");
    const copyHost = btn.closest?.(".md-code, .md-table-card");
    copyHost?.classList?.add("is-copy-done");
    btn._doneTimer = setTimeout(() => {
      if (lbl) lbl.textContent = btn._origLabel ?? "";
      else btn.textContent = btn._origLabel ?? "";
      btn.classList?.remove("is-done");
      copyHost?.classList?.remove("is-copy-done");
    }, 1500);
  }
  function extractTableCellText(cell, brSep = " ") {
    if (!cell) return "";
    if (cell.querySelector?.("br") && cell.childNodes?.length) {
      let raw = "";
      const walk = (node) => {
        if (!node) return;
        if (node.nodeType === 3) { raw += node.nodeValue || ""; return; }
        if (node.nodeType === 1) {
          if ((node.tagName || "").toUpperCase() === "BR") { raw += brSep; return; }
          for (const ch of node.childNodes || []) walk(ch);
        }
      };
      for (const ch of cell.childNodes) walk(ch);
      return raw.trim().replace(/[ \t]+/g, " ");
    }
    return (cell.textContent || "").trim().replace(/\s+/g, " ");
  }
  function extractTableRows(table, mode = "tsv") {
    if (!table) return { rows: [], aligns: [] };
    const brSep = mode === "md" ? "<br>" : " ";
    const trs = [...(table.querySelectorAll?.("tr") || [])];
    const aligns = [];
    const rows = trs.map((tr, ri) => {
      const cells = [...(tr.children || [])];
      return cells.map((c, ci) => {
        if (ri === 0) {
          const al = c.style?.textAlign || "";
          aligns[ci] = al === "center" ? ":---:" : al === "right" ? "---:" : "---";
        }
        return extractTableCellText(c, brSep);
      });
    });
    return { rows, aligns };
  }
  function isMobileWrappedTable(card) {
    const w = vpWidth();
    if (w <= 0 || w > 760) return false;
    if (w <= 520 && card?.classList?.contains?.("has-status-stack")) return true;
    const cols = Number(card?.getAttribute?.("data-cols") || card?.dataset?.cols || 0);
    return cols >= 1 && cols <= 3;
  }
  function isWrappedCodeBlock(block) {
    return !block?.classList?.contains("is-nowrap");
  }
  function syncTablesBatch(cards) {
    if (!cards || !cards.length) return;
    // Strict 2-phase read-then-write prevents O(N) forced synchronous layout thrashing.
    const measured = [];
    for (const card of cards) {
      if (!card || card.isConnected === false) continue;
      const vp = card.querySelector?.("[data-table-vp]");
      const sc = card.querySelector?.(".md-table");
      if (!vp || !sc) continue;
      if (isMobileWrappedTable(card)) {
        measured.push({ vp, scrollable: false, canL: false, canR: false, colW: 0 });
        continue;
      }
      const sw = sc.scrollWidth || 0;
      const cw = sc.clientWidth || 0;
      if (cw > 0) sc._roLastW = Math.round(cw);
      const sl = sc.scrollLeft || 0;
      const maxScroll = sw - cw;
      const scrollable = maxScroll > 2;
      let colW = 0;
      if (scrollable) {
        const firstCell = sc.querySelector?.("thead th:first-child, tbody th:first-child");
        colW = firstCell?.offsetWidth || 0;
      }
      measured.push({ vp, scrollable, canL: scrollable && sl > 4, canR: scrollable && sl < maxScroll - 4, colW });
    }
    for (const m of measured) {
      m.vp.classList?.toggle("is-scrollable", m.scrollable);
      if (m.scrollable && m.colW > 0) {
        m.vp.style?.setProperty?.("--sticky-col-w", m.colW + "px");
      } else if (!m.scrollable) {
        m.vp.style?.removeProperty?.("--sticky-col-w");
      }
      m.vp.classList?.toggle("can-scroll-l", m.canL);
      m.vp.classList?.toggle("can-scroll-r", m.canR);
    }
    reconcileActiveThreadScrollPins();
  }
  function syncTableCard(card) {
    if (card) syncTablesBatch([card]);
  }
  const boundTableScrolls = new WeakSet();
  const observedTableScrolls = new WeakSet();
  let tableRO = null;
  let _tablePending = new Set();
  let _tableBatchRAF = 0;
  function scheduleTableSync(cards) {
    if (!cards || !cards.length) return;
    for (const c of cards) if (c) _tablePending.add(c);
    if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
    if (_tableBatchRAF) return;
    const flush = () => {
      _tableBatchRAF = 0;
      if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
      const batch = [..._tablePending];
      _tablePending.clear();
      syncTablesBatch(batch);
    };
    if (typeof requestAnimationFrame === "function") {
      _tableBatchRAF = requestAnimationFrame(flush);
    } else {
      flush();
    }
  }
  function observeTableResize(sc) {
    if (!sc || typeof ResizeObserver !== "function") return;
    if (!tableRO) {
      tableRO = new ResizeObserver((entries) => {
        const cards = [];
        for (const entry of entries) {
          const el = entry.target;
          const w = Math.round(entry.contentRect?.width ?? el?.clientWidth ?? 0);
          if (w <= 0) continue;
          if (el._roLastW === w) continue;
          el._roLastW = w;
          const card = el.closest?.("[data-table-card]");
          if (card) cards.push(card);
        }
        if (cards.length) scheduleTableSync(cards);
      });
    }
    try { tableRO.observe(sc); } catch {}
  }
  function tableContentSig(card, sc, tbl) {
    const tbody = tbl?.tBodies?.[0] || tbl?.querySelector?.("tbody") || null;
    const thead = tbl?.tHead || tbl?.querySelector?.("thead") || null;
    const colsAttr = card.getAttribute?.("data-cols") ?? card.dataset?.cols ?? "";
    const aria = sc.getAttribute?.("aria-label") || "";
    const rowCount = tbody
      ? (tbody.childElementCount ?? tbody.children?.length ?? -1)
      : (tbl?.childElementCount ?? tbl?.children?.length ?? -1);
    const headCols = thead?.firstElementChild?.childElementCount ?? thead?.firstElementChild?.children?.length ?? -1;
    return `${colsAttr}|${aria}|${rowCount}|${headCols}`;
  }
  function hydrateTables(root, opts = null) {
    if (!root || typeof root.querySelectorAll !== "function") return;
    const cards = [];
    if (root.hasAttribute?.("data-table-card") || root.dataset?.tableCard !== undefined) cards.push(root);
    for (const c of root.querySelectorAll("[data-table-card]")) cards.push(c);
    if (!cards.length) return;
    const forceSync = !!opts?.forceSync;
    const toSync = [];
    for (const card of cards) {
      const sc = card.querySelector?.(".md-table");
      if (!sc) continue;
      const mobileWrapped = isMobileWrappedTable(card);
      let newlyBound = false;
      if (!boundTableScrolls.has(sc)) {
        boundTableScrolls.add(sc);
        newlyBound = true;
        sc.addEventListener?.("scroll", () => {
          const vp = card.querySelector?.("[data-table-vp]");
          vp?.classList?.add("is-scroll-ready");
          syncTableCard(card);
          const k = getRichBlockKey(card, "table", "[data-table-card]");
          if (k) setRichUiState(k, sc.scrollLeft || 0);
        }, { passive: true });
      }
      if (!card._richHydrated) {
        card._richHydrated = true;
        newlyBound = true;
        const k = getRichBlockKey(card, "table", "[data-table-card]");
        const saved = k ? richUiState.get(k) : 0;
        if (typeof saved === "number" && saved > 0) sc.scrollLeft = saved;
      }
      if (mobileWrapped) {
        sc._richTableSynced = false;
        continue;
      }
      if (!observedTableScrolls.has(sc)) {
        observedTableScrolls.add(sc);
        observeTableResize(sc);
        newlyBound = true;
      }
      const tbl = sc.querySelector?.("table") || null;
      const contentSig = tableContentSig(card, sc, tbl);
      const contentChanged = !sc._richTableSynced
        || sc._richSyncTable !== tbl
        || sc._richSyncSig !== contentSig
        || sc._richSyncRawHtml !== card._rawOuterHtml;
      if (newlyBound || contentChanged || forceSync) {
        sc._richTableSynced = true;
        sc._richSyncTable = tbl;
        sc._richSyncSig = contentSig;
        sc._richSyncRawHtml = card._rawOuterHtml;
        toSync.push(card);
      }
    }
    if (toSync.length) scheduleTableSync(toSync);
  }
  function syncCodeBlocksBatch(blocks) {
    if (!blocks || !blocks.length) return;
    const measured = [];
    for (const block of blocks) {
      if (!block || block.isConnected === false) continue;
      if (isWrappedCodeBlock(block)) {
        measured.push({ block, scrollable: false, canL: false, canR: false });
        continue;
      }
      const pre = block.querySelector?.(".md-code-body pre");
      if (!pre) continue;
      const preCw = pre.clientWidth || 0;
      if (preCw > 0) pre._roLastW = Math.round(preCw);
      const maxScroll = (pre.scrollWidth || 0) - preCw;
      const scrollable = maxScroll > 2;
      const sl = pre.scrollLeft || 0;
      measured.push({ block, scrollable, canL: scrollable && sl > 4, canR: scrollable && sl < maxScroll - 4 });
    }
    for (const m of measured) {
      m.block.classList?.toggle("is-scrollable", m.scrollable);
      m.block.classList?.toggle("can-scroll-l", m.canL);
      m.block.classList?.toggle("can-scroll-r", m.canR);
    }
    reconcileActiveThreadScrollPins();
  }
  function syncCodeBlockScroll(block) {
    if (block) syncCodeBlocksBatch([block]);
  }
  const boundCodeScrolls = new WeakSet();
  let codeRO = null;
  let _codePending = new Set();
  let _codeBatchRAF = 0;
  function scheduleCodeSync(blocks) {
    if (!blocks || !blocks.length) return;
    for (const b of blocks) if (b) _codePending.add(b);
    if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
    if (_codeBatchRAF) return;
    const flush = () => {
      _codeBatchRAF = 0;
      if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
      const batch = [..._codePending];
      _codePending.clear();
      syncCodeBlocksBatch(batch);
    };
    if (typeof requestAnimationFrame === "function") {
      _codeBatchRAF = requestAnimationFrame(flush);
    } else {
      flush();
    }
  }
  function observeCodeResize(pre) {
    if (!pre || typeof ResizeObserver !== "function") return;
    if (!codeRO) {
      codeRO = new ResizeObserver((entries) => {
        const blocks = [];
        for (const entry of entries) {
          const el = entry.target;
          const w = Math.round(entry.contentRect?.width ?? el?.clientWidth ?? 0);
          if (w <= 0) continue;
          if (el._roLastW === w) continue;
          el._roLastW = w;
          const block = el.closest?.("[data-code-block]");
          if (block) blocks.push(block);
        }
        if (blocks.length) scheduleCodeSync(blocks);
      });
    }
    try { codeRO.observe(pre); } catch {}
  }
  function codeBlockContentSig(block, pre, code) {
    const total = block.getAttribute?.("data-total-lines") ?? block.dataset?.totalLines ?? "";
    const openFence = block.getAttribute?.("data-stream-open-fence") || "";
    const collapsed = block.classList?.contains?.("is-collapsed") ? "1" : "0";
    const host = code || pre;
    const childCount = host?.childNodes?.length ?? -1;
    const lc = host?.lastChild || null;
    const lastLen = lc
      ? (typeof lc.length === "number" ? lc.length : (typeof lc.nodeValue === "string" ? lc.nodeValue.length : -1))
      : (childCount <= 0 && typeof host?.textContent === "string" ? host.textContent.length : -1);
    return `${total}|${openFence}|${collapsed}|${childCount}|${lastLen}`;
  }
  const CODE_FOLD_HEIGHT_THRESHOLD = 280;
  const CODE_FOLD_HEIGHT_CHEV = `<svg class="ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M6 9l6 6 6-6"/></svg>`;
  const observedCodeHeights = new WeakSet();
  let codeHeightRO = null;
  let _codeHeightPending = new Set();
  let _codeHeightBatchRAF = 0;
  function ensureHeightFoldButton(block, expanded) {
    let btn = block.querySelector?.("[data-code-fold]");
    if (!btn) {
      btn = document.createElement("button");
      btn.type = "button";
      btn.className = "md-code-fold-btn";
      btn.setAttribute("data-code-fold", "");
      btn.setAttribute("data-height-fold-btn", "1");
      btn.innerHTML = `${CODE_FOLD_HEIGHT_CHEV}<span data-fold-label></span>`;
      const host = block.querySelector?.(".md-code-surface") || block;
      host.appendChild(btn);
    }
    btn.setAttribute?.("aria-expanded", String(!!expanded));
    const lbl = btn.querySelector?.("[data-fold-label]");
    if (lbl) {
      lbl.textContent = expanded
        ? tx("md.collapseCode", "收起代码")
        : tx("md.expandCodeAll", "展开全部");
    }
    return btn;
  }
  function syncCodeHeightFolds(blocks, opts = null) {
    if (!blocks || !blocks.length) return;
    // Strict 2-phase read-then-write prevents O(N) forced reflow across code blocks.
    const measured = Array.isArray(opts?.preMeasured) ? opts.preMeasured : [];
    if (!opts?.preMeasured) {
      for (const block of blocks) {
        if (!block || block.isConnected === false) continue;
        if (block.hasAttribute?.("data-stream-open-fence")) continue;
        const body = block.querySelector?.(".md-code-body");
        if (!body) continue;
        const bodyH = body.scrollHeight || 0;
        const cw = body.clientWidth || 0;
        measured.push({ block, body, bodyH, cw });
      }
    }
    if (!measured.length) return;
    // Pre-snapshot fold flags before mutating classes/attributes/buttons.
    const plan = [];
    for (const m of measured) {
      const { block, body, bodyH, cw } = m;
      const isHeightOnly = block.getAttribute?.("data-height-fold") === "1" || block.dataset?.heightFold === "1";
      const isLineFolded = !isHeightOnly && block.hasAttribute?.("data-foldable");
      const overHeight = bodyH > CODE_FOLD_HEIGHT_THRESHOLD;
      const hadHeightFold = !!block.classList?.contains("is-height-fold");
      plan.push({ block, body, cw, isHeightOnly, isLineFolded, overHeight, hadHeightFold });
    }
    let changed = false;
    for (const p of plan) {
      const { block, body, cw, isHeightOnly, isLineFolded, overHeight, hadHeightFold } = p;
      _codeHeightPending.delete(block);
      if (body && cw > 0) body._hroLastW = Math.round(cw);
      if (isLineFolded) {
        if (overHeight && !hadHeightFold) {
          block.classList?.add("is-height-fold");
          changed = true;
        } else if (!overHeight && hadHeightFold) {
          block.classList?.remove("is-height-fold");
          changed = true;
        }
        continue;
      }
      if (overHeight) {
        if (!isHeightOnly) {
          block.setAttribute?.("data-foldable", "1");
          block.setAttribute?.("data-height-fold", "1");
          block.classList?.add("is-height-fold");
          const k = getRichBlockKey(block, "code", ".md-code[data-foldable]");
          const userExpanded = !!(k && richUiState.get(k));
          block.classList?.toggle("is-collapsed", !userExpanded);
          ensureHeightFoldButton(block, userExpanded);
          changed = true;
        }
      } else if (isHeightOnly) {
        clearTimeout(block._foldAnimTimer);
        block._foldAnimTimer = 0;
        block.classList?.remove("is-height-fold", "is-collapsed", "is-just-expanded");
        block.removeAttribute?.("data-height-fold");
        block.removeAttribute?.("data-foldable");
        const dynBtn = block.querySelector?.("[data-height-fold-btn]");
        dynBtn?.remove?.();
        changed = true;
      }
    }
    if (changed && !opts?.skipScrollPin) reconcileActiveThreadScrollPins();
    return changed;
  }
  function syncVisibleRichLayoutInSuperThread(box, scroller, preferTail = false, onlyNodes = null) {
    const kids = box?.children;
    if (!kids?.length || !scroller) return;
    let rows = [];
    if (Array.isArray(onlyNodes)) {
      const src = preferTail && onlyNodes.length > 8 ? onlyNodes.slice(-8) : onlyNodes;
      const scWPre = !preferTail ? (scroller._colliePreW || Math.round(scroller.clientWidth || 0)) : 0;
      for (const el of src) {
        if (!el || el.nodeType !== 1 || el.isConnected === false) continue;
        if (scWPre > 0 && el._collieRichHydrated && el._collieRichSyncW === scWPre && !el.classList?.contains?.("is-theme-settle")) continue;
        rows.push(el);
      }
    } else if (preferTail) {
      for (let i = Math.max(0, kids.length - 8); i < kids.length; i++) if (kids[i]?.nodeType === 1) rows.push(kids[i]);
    } else {
      if (!(scroller.clientHeight > 0)) return;
      const sr = scroller.getBoundingClientRect?.();
      if (sr) for (let i = kids.length - 1; i >= 0 && rows.length < 12; i--) {
        const el = kids[i], r = el?.nodeType === 1 && !el.classList?.contains?.("is-layout-parked") && el.getBoundingClientRect?.();
        if (r && r.height > 0 && r.bottom >= sr.top - 160 && r.top <= sr.bottom + 160) rows.push(el);
      }
    }
    if (!rows.length) return;
    const cbs = [], gals = [];
    for (const row of rows) {
      if (!row.querySelectorAll) continue;
      for (const cb of row.querySelectorAll("[data-code-block]")) if (!cb.hasAttribute?.("data-stream-open-fence")) cbs.push(cb);
      for (const g of row.querySelectorAll('[data-justified="1"]')) gals.push(g);
    }
    if (!cbs.length && !gals.length) {
      const scW0 = scroller._colliePreW || Math.round(scroller.clientWidth || 0);
      if (scW0 > 0) for (const row of rows) row._collieRichSyncW = scW0;
      return;
    }
    if (!(scroller.clientHeight > 0)) return;
    const scW = scroller._colliePreW || Math.round(scroller.clientWidth || 0);
    if (scW > 0) for (const row of rows) row._collieRichSyncW = scW;
    // Single read pass across both code blocks and galleries before any DOM writes.
    const measuredCodes = [];
    for (const block of cbs) {
      if (!block || block.isConnected === false) continue;
      if (block.hasAttribute?.("data-stream-open-fence")) continue;
      const body = block.querySelector?.(".md-code-body");
      if (!body) continue;
      measuredCodes.push({ block, body, bodyH: body.scrollHeight || 0, cw: body.clientWidth || 0 });
    }
    const vw = typeof vpWidth === "function" ? vpWidth() : (typeof window !== "undefined" ? (window.innerWidth || 0) : 0);
    const galPlans = [];
    for (const g of gals) {
      if (!g.isConnected || g.hidden || g.closest?.(".is-layout-parked")) continue;
      const info = galleryHostAndTiles(g), w = info.host?.clientWidth || 0;
      if (!(w > 120) || info.tiles.length < 2) continue;
      if (!info.isMine && w >= 200 && w <= 740) { cachedCollieGalleryW = Math.round(w); cachedCollieGalleryVW = vw; }
      const pw = Number(g.dataset?.galW || 0);
      if (pw > 0 && Math.abs(w - pw) < 12 && !info.tiles.some((t) => t.hasAttribute?.("data-ar-pending") && thumbDims.has(t.dataset?.img || t.dataset?.imgUrl || ""))) continue;
      galPlans.push({ g, w });
    }
    let changed = false;
    if (measuredCodes.length && syncCodeHeightFolds(cbs, { skipScrollPin: true, preMeasured: measuredCodes })) changed = true;
    for (const p of galPlans) {
      relayoutJustifiedGallery(p.g, p.w);
      pendingGalleryRelayout.delete(p.g);
      changed = true;
    }
    return changed;
  }
  function scheduleCodeHeightSync(blocks) {
    if (!blocks || !blocks.length) return;
    for (const b of blocks) if (b) _codeHeightPending.add(b);
    if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
    if (_codeHeightBatchRAF) return;
    const flush = () => {
      _codeHeightBatchRAF = 0;
      if (isLayoutGliding() || isAnyMobileSheetAnimating()) return;
      const batch = [..._codeHeightPending];
      _codeHeightPending.clear();
      syncCodeHeightFolds(batch);
    };
    if (typeof requestAnimationFrame === "function") {
      _codeHeightBatchRAF = requestAnimationFrame(flush);
    } else {
      flush();
    }
  }
  function observeCodeHeightResize(block, body) {
    if (!block || !body || observedCodeHeights.has(body) || typeof ResizeObserver !== "function") return;
    observedCodeHeights.add(body);
    if (!codeHeightRO) {
      codeHeightRO = new ResizeObserver((entries) => {
        const blocks = [];
        for (const entry of entries) {
          const el = entry.target;
          const w = Math.round(entry.contentRect?.width ?? el?.clientWidth ?? 0);
          if (w <= 0) continue;
          if (el._hroLastW === w) continue;
          el._hroLastW = w;
          const b = el.closest?.("[data-code-block]");
          if (b) blocks.push(b);
        }
        if (blocks.length) scheduleCodeHeightSync(blocks);
      });
    }
    try { codeHeightRO.observe(body); } catch {}
  }
  function hydrateCodeBlocks(root, opts = null) {
    if (!root || typeof root.querySelectorAll !== "function") return;
    const blocks = [];
    if (root.hasAttribute?.("data-code-block") || root.dataset?.codeBlock !== undefined) blocks.push(root);
    for (const b of root.querySelectorAll("[data-code-block]")) blocks.push(b);
    if (!blocks.length) return;
    const forceSync = !!opts?.forceSync;
    const toSync = [];
    for (const block of blocks) {
      if (block.hasAttribute?.("data-foldable") && !block._richHydrated) {
        block._richHydrated = true;
        const k = getRichBlockKey(block, "code", ".md-code[data-foldable]");
        if (k && richUiState.has(k)) {
          setCodeBlockExpanded(block, !!richUiState.get(k), false);
        } else if (!SUPPORTS_UNTIL_FOUND && block.classList?.contains("is-collapsed")) {
          const tail = block.querySelector?.(".code-tail");
          if (tail) { tail.setAttribute?.("hidden", ""); tail.hidden = true; }
        }
      }
      if (!block.hasAttribute?.("data-stream-open-fence")) {
        const body = block.querySelector?.(".md-code-body");
        if (body) observeCodeHeightResize(block, body);
      }
      const wrapped = isWrappedCodeBlock(block);
      const pre = block.querySelector?.(".md-code-body pre");
      if (wrapped) {
        block.classList?.remove("is-scrollable", "can-scroll-l", "can-scroll-r");
        if (pre) pre._richCodeSynced = false;
      } else if (pre) {
        let newlyBound = false;
        if (!boundCodeScrolls.has(pre)) {
          boundCodeScrolls.add(pre);
          newlyBound = true;
          pre.addEventListener?.("scroll", () => {
            block.classList?.add("is-scroll-ready");
            syncCodeBlockScroll(block);
          }, { passive: true });
          observeCodeResize(pre);
        }
        const code = pre.querySelector?.("code") || null;
        const contentSig = codeBlockContentSig(block, pre, code);
        const contentChanged = !pre._richCodeSynced
          || pre._richSyncCode !== code
          || pre._richSyncSig !== contentSig
          || pre._richSyncRawHtml !== block._rawOuterHtml;
        if (newlyBound || contentChanged || forceSync) {
          pre._richCodeSynced = true;
          pre._richSyncCode = code;
          pre._richSyncSig = contentSig;
          pre._richSyncRawHtml = block._rawOuterHtml;
          toSync.push(block);
        }
      }
    }
    if (toSync.length) scheduleCodeSync(toSync);
  }
  function hydrateDetails(root) {
    if (!root || typeof root.querySelectorAll !== "function") return;
    const dets = [];
    if (root.tagName === "DETAILS" && root.classList?.contains?.("md-fold")) dets.push(root);
    for (const d of root.querySelectorAll("details.md-fold")) dets.push(d);
    for (const det of dets) {
      if (det._richHydrated) continue;
      det._richHydrated = true;
      const k = getRichBlockKey(det, "details", "details.md-fold");
      if (k && richUiState.has(k)) {
        setDetailsOpenProgrammatic(det, !!richUiState.get(k));
      }
    }
  }
  function hydrateRichContent(root, opts = null) {
    if (!root || root.nodeType !== 1) return;
    observeThumbs(root);
    observeVideos(root);
    hydrateCodeBlocks(root, opts);
    hydrateDetails(root);
    hydrateTables(root, opts);
    hydratePendingMath(root);
    observeRichVisuals(root);
    if (!opts?.skipScrollPin) reconcileThreadScrollPinFor(root);
  }
  function hydrateRichNodes(container, nodes) {
    const seen = new Set();
    for (const node of nodes) {
      if (!node || node.nodeType !== 1 || node.isConnected === false || seen.has(node)) continue;
      seen.add(node);
      hydrateRichContent(node, { skipScrollPin: true });
    }
    reconcileThreadScrollPinFor(container);
  }
  function closeRichFloatActs(except = null) {
    if (typeof document === "undefined" || typeof document.querySelectorAll !== "function") return;
    for (const el of document.querySelectorAll(".md-table-card.is-acts-open, .md-code.is-acts-open")) {
      if (el !== except) {
        el.classList.remove("is-acts-open");
        const act = document.activeElement;
        if (act && el.contains?.(act) && typeof act.blur === "function") act.blur();
      }
    }
  }
  document.addEventListener("keydown", (ev) => {
    if (ev.key === "Escape") closeRichFloatActs();
  });
  document.addEventListener("click", async (ev) => {
    const foldBtn = ev.target?.closest?.("[data-code-fold]");
    if (foldBtn) {
      ev.preventDefault();
      const block = foldBtn.closest?.(".md-code[data-foldable]");
      if (block) {
        withCollieStreamScrollAnchor(block, () => {
          setCodeBlockExpanded(block, block.classList.contains("is-collapsed"), true);
        });
      }
      return;
    }
    const copyCodeBtn = ev.target?.closest?.("[data-copy-code]");
    if (copyCodeBtn) {
      ev.preventDefault();
      if (ev.detail > 0) copyCodeBtn.blur?.();
      const block = copyCodeBtn.closest?.("[data-code-block]");
      const txt = extractCodeBlockText(block);
      const ok = await copyText(txt);
      if (ok) {
        flashMiniBtnDone(copyCodeBtn, tx("common.copiedCheck"));
        toast(tx("md.copiedCodeToast"));
      } else {
        toast(tx("common.copyFailed"), "attn");
      }
      return;
    }
    const copyTblBtn = ev.target?.closest?.("[data-copy-table]");
    if (copyTblBtn) {
      ev.preventDefault();
      if (ev.detail > 0) copyTblBtn.blur?.();
      const mode = copyTblBtn.dataset?.copyTable || "tsv";
      const card = copyTblBtn.closest?.("[data-table-card]");
      const table = card?.querySelector?.("table");
      const { rows, aligns } = extractTableRows(table, mode);
      if (!rows.length) return;
      let payload = "";
      if (mode === "md") {
        const [head, ...body] = rows;
        const escCell = (c) => c.replace(/\|/g, "\\|");
        const sep = head.map((_, i) => aligns[i] || "---");
        payload = [head.map(escCell), sep, ...body.map((r) => r.map(escCell))]
          .map((r) => "| " + r.join(" | ") + " |")
          .join("\n");
      } else {
        payload = rows.map((r) => r.map((c) => c.replace(/\t/g, " ")).join("\t")).join("\n");
      }
      const ok = await copyText(payload);
      if (ok) {
        flashMiniBtnDone(copyTblBtn, mode === "tsv" ? tx("md.copiedTsvBtn") : tx("common.copiedCheck"));
        toast(mode === "tsv" ? tx("md.copiedTsvToast") : tx("md.copiedMdToast"));
      } else {
        toast(tx("common.copyFailed"), "attn");
      }
      return;
    }
    // Touch/mobile tap on headerless table toggles its floating micro-actions; tapping outside dismisses.
    const floatHost = ev.target?.closest?.(".md-table-card");
    const vp = getViewportSnap();
    const isTouchLike = vp.hoverNone || vp.pointerCoarse;
    if (floatHost && isTouchLike) {
      if (!hasNonEmptySelection() && !ev.target?.closest?.("a, button")) {
        const nextOpen = !floatHost.classList.contains("is-acts-open");
        closeRichFloatActs(nextOpen ? floatHost : null);
        floatHost.classList.toggle("is-acts-open", nextOpen);
      }
      return;
    }
    if (!floatHost) closeRichFloatActs();
  });
  document.addEventListener("beforematch", (ev) => {
    const block = ev.target?.closest?.(".md-code[data-foldable]");
    if (block && block.classList?.contains("is-collapsed")) {
      withCollieStreamScrollAnchor(block, () => {
        setCodeBlockExpanded(block, true, true);
      });
    }
  });
  document.addEventListener("toggle", (ev) => {
    const det = ev.target;
    if (!det || det.tagName !== "DETAILS") return;
    if (det.classList?.contains("reply-receipt")) {
      if (det.open) observeThumbs(det);
      return;
    }
    if (!det.classList?.contains("md-fold")) return;
    const wasProgrammatic = consumeProgrammaticToggle(det);
    const k = getRichBlockKey(det, "details", "details.md-fold");
    if (k) setRichUiState(k, !!det.open);
    if (det.closest?.("#super-thread")) compensateCollieAsyncAnchor(det);
    if (det.open) {
      hydrateRichContent(det, { forceSync: true });
      if (!wasProgrammatic && !activeJump) {
        const threadEl = det.closest?.(".thread");
        if (threadEl) scrollExpandedFoldIntoView(threadEl, det, det.querySelector?.("summary") || det);
      }
    }
  }, { capture: true });

