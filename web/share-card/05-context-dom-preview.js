  /* ──────────────────────────────────────────────────────────────────────────
     4. Context Resolution (with-q | reply-only | multi)
     ────────────────────────────────────────────────────────────────────────── */
  function entryIdOf(e) {
    return String(e?.id || "").trim();
  }

  function normalizeTopicKey(raw) {
    if (typeof raw !== "string") return "";
    let s = raw.replace(/[\r\n\t]+/g, " ").replace(/[\u0000-\u001F\u007F-\u009F]/g, "");
    s = s.replace(/\s+/g, " ").trim();
    if (!s) return "";
    const chars = Array.from(s);
    if (chars.length > 64) s = chars.slice(0, 64).join("").trim();
    return s ? s.toLowerCase() : "";
  }

  function entryTopicKeyOf(e) {
    if (!e || typeof e !== "object") return "";
    return normalizeTopicKey(e.topic || e.topic_id || "");
  }

  function replyTargetIdOf(e) {
    if (!e || typeof e !== "object") return "";
    const candidates = [
      e.re && typeof e.re === "object" ? e.re.entry : (typeof e.re === "string" ? e.re : ""),
      e.reply_to && typeof e.reply_to === "object" ? e.reply_to.entry : e.reply_to,
      e.in_reply_to,
    ];
    for (const raw of candidates) {
      const id = String(raw || "").trim();
      if (id) return id;
    }
    return "";
  }

  function isNonHumanQuote(e) {
    const r = e?.re;
    if (!r || typeof r !== "object") return false;
    return !!(String(r.worker || "").trim() || String(r.kind || "").trim() === "trigger");
  }

  function formatHHMM(rawAt) {
    if (!rawAt) return "";
    const d = new Date(rawAt);
    if (Number.isNaN(d.getTime())) return "";
    const hh = String(d.getHours()).padStart(2, "0");
    const mm = String(d.getMinutes()).padStart(2, "0");
    return `${hh}:${mm}`;
  }

  function formatDateDot(rawAt) {
    if (!rawAt) return "";
    const d = new Date(rawAt);
    if (Number.isNaN(d.getTime())) return "";
    const yyyy = String(d.getFullYear());
    const mm = String(d.getMonth() + 1).padStart(2, "0");
    const dd = String(d.getDate()).padStart(2, "0");
    return `${yyyy}.${mm}.${dd}`;
  }

  function isShortExcerptModel(model) {
    if (!model || !Array.isArray(model.messages) || model.messages.length !== 1) return false;
    const m = model.messages[0];
    if (!m || m.role !== "collie") return false;
    if (!Array.isArray(m.blocks) || m.blocks.length === 0 || m.blocks.length > 2) return false;
    if (!m.blocks.every((b) => b.type === "paragraph" || b.type === "quote")) return false;
    let totalLineBreaks = 0;
    let charCount = 0;
    for (const b of m.blocks) {
      const plain = plainInlineText(b.text, !!model.sanitize);
      totalLineBreaks += plain.split("\n").length - 1;
      charCount += plain.replace(/\s+/g, "").length;
    }
    return charCount > 0 && charCount <= 140 && totalLineBreaks <= 3;
  }

  function snippetOf(entry) {
    const split = entry?.role === "user" ? stripUserAttachHeader(entry?.text || "") : null;
    const raw = split ? split.body : String(entry?.text || "");
    const clean = raw
      .replace(/```[\s\S]*?```/g, " [code] ")
      .replace(/<\/?(?:details|summary)(?:\s+[^>]*)?>/gi, " ")
      .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
      .replace(/[#>*`*_~]/g, "")
      .replace(/\s+/g, " ")
      .trim();
    if (!clean) {
      if (split && split.attachCount > 0) return formatUserAttachLabel(split);
      if (entry?.files?.length) return formatUserAttachLabel(classifyAttachPaths(entry.files));
      return "…";
    }
    return clean.length > 48 ? clean.slice(0, 48) + "…" : clean;
  }

  function resolveContextBundle(ctx) {
    const target = ctx?.target || null;
    if (!target) return null;
    const targetId = entryIdOf(target);
    const allEntries = Array.isArray(ctx?.entries)
      ? ctx.entries.filter((e) => e && (e.role === "user" || e.role === "collie") && entryIdOf(e))
      : [];
    const byId = new Map();
    for (const e of allEntries) byId.set(entryIdOf(e), e);
    if (targetId && !byId.has(targetId)) byId.set(targetId, target);

    const threadList = Array.isArray(ctx?.thread?.list)
      ? ctx.thread.list.filter((e) => e && (e.role === "user" || e.role === "collie") && entryIdOf(e))
      : [];
    for (const e of threadList) {
      const eid = entryIdOf(e);
      if (eid && !byId.has(eid)) byId.set(eid, e);
    }

    const pool = threadList.length >= 2 && threadList.some((e) => entryIdOf(e) === targetId)
      ? threadList
      : (allEntries.some((e) => entryIdOf(e) === targetId) ? allEntries : [target]);

    const tIdx = Math.max(0, pool.findIndex((e) => entryIdOf(e) === targetId));

    // Track explicit topics: direct entry topic > explicit thread topic > reply-backbound topic.
    // Never treat display-only thread.title or ctx.topic fallback snippets as explicit topics.
    const threadExplicitTopicKey = normalizeTopicKey(ctx?.thread?.topic || ctx?.thread?.topicKey || "");
    const threadIdSet = new Set(threadList.map(entryIdOf));
    const backboundTopicById = new Map();
    const recordBackbound = (list) => {
      for (const e of list) {
        if (!e || isNonHumanQuote(e)) continue;
        const tk = entryTopicKeyOf(e);
        if (!tk) continue;
        const pid = replyTargetIdOf(e);
        if (!pid || backboundTopicById.has(pid)) continue;
        const parent = byId.get(pid);
        if (parent && !entryTopicKeyOf(parent)) {
          backboundTopicById.set(pid, tk);
        }
      }
    };
    recordBackbound(allEntries);
    recordBackbound(threadList);

    const effectiveTopicKeyOf = (e) => {
      if (!e || typeof e !== "object") return "";
      const direct = entryTopicKeyOf(e);
      if (direct) return direct;
      const eid = entryIdOf(e);
      if (threadExplicitTopicKey && eid && threadIdSet.has(eid)) return threadExplicitTopicKey;
      if (eid && backboundTopicById.has(eid)) return backboundTopicById.get(eid);
      return "";
    };

    const resolveExplicitUserParent = (entry) => {
      if (!entry || isNonHumanQuote(entry)) return { found: null, explicitMissing: false };
      let cur = entry;
      const seen = new Set([entryIdOf(entry)]);
      for (let depth = 0; depth < 16; depth++) {
        if (!cur || isNonHumanQuote(cur)) return { found: null, explicitMissing: false };
        const pid = replyTargetIdOf(cur);
        if (!pid) return { found: null, explicitMissing: false };
        if (seen.has(pid)) return { found: null, explicitMissing: false };
        seen.add(pid);
        const parent = byId.get(pid);
        if (!parent) return { found: null, explicitMissing: true };
        if (parent.role === "user") return { found: parent, explicitMissing: false };
        cur = parent;
      }
      return { found: null, explicitMissing: false };
    };

    const targetTopicKey = effectiveTopicKeyOf(target);

    // Mode 1: with-q (3-level precise pairing: explicit reply_to -> same-topic backtrack -> untopic adjacent fallback)
    let withQIds = [targetId];
    if (target.role === "collie") {
      let qEntry = null;
      // Priority 1: explicit reply_to / re.entry targeting a human message (even across interleaved topics)
      const p1 = resolveExplicitUserParent(target);
      if (p1.found && entryIdOf(p1.found) !== targetId) {
        qEntry = p1.found;
      } else if (!p1.explicitMissing) {
        if (targetTopicKey) {
          // Priority 2: explicit topic on target — backtrack only within the exact same topic
          const findPrevSameTopicUser = (list) => {
            const idx = list.findIndex((e) => entryIdOf(e) === targetId);
            if (idx <= 0) return null;
            for (let i = idx - 1; i >= 0; i--) {
              if (list[i].role === "user" && effectiveTopicKeyOf(list[i]) === targetTopicKey) {
                return list[i];
              }
            }
            return null;
          };
          qEntry = findPrevSameTopicUser(pool);
          if (!qEntry && pool !== allEntries) {
            qEntry = findPrevSameTopicUser(allEntries);
          }
        } else {
          // Priority 3: untopic target — only pair with an immediately adjacent untopic user message;
          // never cross a Collie reply or grab a user message belonging to another topic.
          const prev = tIdx > 0 ? pool[tIdx - 1] : null;
          if (prev && prev.role === "user" && !effectiveTopicKeyOf(prev)) {
            qEntry = prev;
          }
        }
      }
      if (qEntry && entryIdOf(qEntry) !== targetId) {
        withQIds = [entryIdOf(qEntry), targetId];
      }
    } else {
      let aEntry = null;
      for (let i = tIdx + 1; i < pool.length; i++) {
        if (pool[i].role === "collie" && !isNonHumanQuote(pool[i]) && replyTargetIdOf(pool[i]) === targetId) {
          aEntry = pool[i];
          break;
        }
      }
      if (!aEntry) {
        if (targetTopicKey) {
          for (let i = tIdx + 1; i < pool.length; i++) {
            if (pool[i].role === "user" && effectiveTopicKeyOf(pool[i]) === targetTopicKey) break;
            if (pool[i].role === "collie" && effectiveTopicKeyOf(pool[i]) === targetTopicKey) {
              aEntry = pool[i];
              break;
            }
          }
        } else {
          const next = tIdx + 1 < pool.length ? pool[tIdx + 1] : null;
          if (next && next.role === "collie" && !effectiveTopicKeyOf(next) && !replyTargetIdOf(next)) {
            aEntry = next;
          }
        }
      }
      if (aEntry && entryIdOf(aEntry) !== targetId) {
        withQIds = [targetId, entryIdOf(aEntry)];
      }
    }

    // Candidate window around target for Multi-select (up to MAX_MULTI_CANDIDATES)
    let winStart = Math.max(0, tIdx - 4);
    let winEnd = Math.min(pool.length, winStart + MAX_MULTI_CANDIDATES);
    if (winEnd - winStart < MAX_MULTI_CANDIDATES) {
      winStart = Math.max(0, winEnd - MAX_MULTI_CANDIDATES);
    }
    const candidates = pool.slice(winStart, winEnd);
    // Make sure triggering question or linked reply from outside window is included in chronological order
    for (let wi = 0; wi < withQIds.length; wi++) {
      const wid = withQIds[wi];
      if (!candidates.some((e) => entryIdOf(e) === wid) && byId.has(wid)) {
        if (wi === 0 && wid !== targetId) candidates.unshift(byId.get(wid));
        else candidates.push(byId.get(wid));
      }
    }

    // Default multi selection: withQIds + up to 2 neighboring messages (follow-up or prior turn)
    const defaultMultiSet = new Set(withQIds);
    const candIdx = candidates.findIndex((e) => entryIdOf(e) === targetId);
    for (let i = candIdx + 1; i < candidates.length && defaultMultiSet.size < 4; i++) {
      defaultMultiSet.add(entryIdOf(candidates[i]));
    }
    for (let i = candIdx - 1; i >= 0 && defaultMultiSet.size < 4; i--) {
      defaultMultiSet.add(entryIdOf(candidates[i]));
    }
    const defaultMultiIds = candidates.map(entryIdOf).filter((id) => defaultMultiSet.has(id));

    const topicRaw = String(ctx?.topic || ctx?.thread?.title || target.topic || "").trim();
    const fallbackTopic = snippetOf(byId.get(withQIds[0]) || target);
    const topic = topicRaw || (fallbackTopic && fallbackTopic !== "…" ? fallbackTopic : tr("share.defaultTopic", "对话摘录"));

    return {
      target,
      targetId,
      byId,
      candidates,
      withQIds,
      replyOnlyIds: [targetId],
      defaultMultiIds,
      topic,
      assistantName: String(ctx?.assistantName || "Collie").trim() || "Collie",
    };
  }

  function buildRenderModel(bundle, opts) {
    if (!bundle) return null;
    const mode = opts.contextMode || "with-q";
    const widthMode = opts.widthMode === "wide" ? "wide" : "standard";
    const hideTime = !!(opts.hideTime ?? opts.hideUser);
    const selectionText = String(opts.selectionText || "").trim();
    const isSelectionExcerpt = !!(opts.selectionActive && selectionText && mode !== "multi");
    let ids;
    if (mode === "reply-only") {
      ids = bundle.replyOnlyIds;
    } else if (mode === "multi") {
      const picked = bundle.candidates
        .map(entryIdOf)
        .filter((id) => opts.multiSelectedIds && opts.multiSelectedIds.has(id));
      ids = picked.length ? picked : bundle.defaultMultiIds;
    } else {
      ids = (isSelectionExcerpt && bundle.target?.role === "user") ? bundle.replyOnlyIds : bundle.withQIds;
    }
    const messages = [];
    for (let idx = 0; idx < ids.length; idx++) {
      const e = bundle.byId.get(ids[idx]);
      if (!e) continue;
      const eid = entryIdOf(e) || `idx${idx}`;
      const useSelection = isSelectionExcerpt && eid === bundle.targetId;
      const renderEntry = useSelection ? { ...e, text: selectionText, files: [] } : e;
      const blockPrefix = useSelection ? `sel-${eid}` : `m${eid}`;
      messages.push({
        id: eid,
        role: e.role === "user" ? "user" : "collie",
        at: e.at || "",
        date: formatDateDot(e.at),
        time: formatHHMM(e.at),
        isExcerpt: useSelection,
        blocks: parseMessageBlocks(renderEntry, blockPrefix),
      });
    }
    if (!messages.length) return null;

    const shortMode = isShortExcerptModel({ messages, sanitize: !!opts.sanitize });
    const hasUser = messages.some((m) => m.role === "user");
    const hasCollie = messages.some((m) => m.role === "collie");
    const modeTag = isSelectionExcerpt
      ? ((hasUser && hasCollie)
        ? tr("share.modeQASelection", "问答 · 精选摘录")
        : tr("share.modeSelection", "精选摘录"))
      : ((hasUser && hasCollie)
        ? tr("share.modeQA", "问答")
        : tr("share.modeExcerpt", "摘录"));
    const firstDated = messages.find((m) => m.date || m.time) || null;
    const metaParts = [];
    if (!hideTime && firstDated) {
      if (firstDated.date) metaParts.push(firstDated.date);
      if (firstDated.time) metaParts.push(firstDated.time);
    }
    metaParts.push(modeTag);

    return {
      topic: bundle.topic,
      assistantName: bundle.assistantName,
      hideUser: hideTime,
      hideTime,
      widthMode,
      showEyebrow: !!opts.showEyebrow,
      sanitize: !!opts.sanitize,
      showStamp: !!opts.showStamp,
      contextMode: mode,
      isSelectionExcerpt,
      shortMode,
      hasUser,
      hasCollie,
      redactedIds: opts.redactedIds || new Set(),
      eyebrowMeta: metaParts.join(" · "),
      messages,
    };
  }

  /* ──────────────────────────────────────────────────────────────────────────
     5. Live WYSIWYG DOM Card Renderer (Click any block to redact)
     ────────────────────────────────────────────────────────────────────────── */
  function buildDomCardHtml(model, palOverride = null) {
    const pal = palOverride || resolvePalette();
    const rLabel = esc(tr("share.redactOverlay", "已打码 · 点击恢复"));
    const rTitle = esc(tr("share.redactClickTitle", "点击切换此段打码"));
    const rAttrs = (rid, allow = true) => {
      if (!allow || !rid) return "";
      const isR = model.redactedIds.has(rid);
      return ` class="sc-redactable${isR ? " is-redacted" : ""}" data-rid="${esc(rid)}" data-redact-label="${rLabel}" title="${rTitle}"`;
    };
    const rCls = (base, rid, allow = true) => {
      if (!allow || !rid) return ` class="${base}"`;
      const isR = model.redactedIds.has(rid);
      return ` class="${base} sc-redactable${isR ? " is-redacted" : ""}" data-rid="${esc(rid)}" data-redact-label="${rLabel}" title="${rTitle}"`;
    };

    const renderAiBlocksHtml = (blocks, allowRedact = true) => {
      let out = "";
      for (const b of blocks) {
        if (b.type === "hr") {
          out += `<hr class="sc-hr">`;
        } else if (b.type === "heading") {
          out += `<div${rCls(`sc-h sc-h-${b.level}`, b.rid, allowRedact)}>${renderInlineHtml(b.text, model.sanitize)}</div>`;
        } else if (b.type === "paragraph") {
          out += `<p${rCls("sc-p", b.rid, allowRedact)}>${renderInlineHtml(b.text, model.sanitize).replace(/\n/g, "<br>")}</p>`;
        } else if (b.type === "quote") {
          out += `<blockquote${rCls("sc-quote", b.rid, allowRedact)}>${renderInlineHtml(b.text, model.sanitize).replace(/\n/g, "<br>")}</blockquote>`;
        } else if (b.type === "callout") {
          const cKind = String(b.kind || "NOTE").toLowerCase();
          const headExtra = b.extra ? ` · ${renderInlineHtml(b.extra, model.sanitize)}` : "";
          const bodyPart = b.text ? `<div class="sc-callout-body">${renderInlineHtml(b.text, model.sanitize).replace(/\n/g, "<br>")}</div>` : "";
          out += `<div${rCls(`sc-callout is-${cKind}`, b.rid, allowRedact)}><div class="sc-callout-head">${esc(calloutLabel(b.kind))}${headExtra}</div>${bodyPart}</div>`;
        } else if (b.type === "details") {
          const sumText = b.summary || tr("common.expandDetails", "展开详情");
          const innerHtml = Array.isArray(b.blocks) && b.blocks.length
            ? `<div class="sc-details-body">${renderAiBlocksHtml(b.blocks, false)}</div>`
            : "";
          out += `<div${rCls("sc-details", b.rid, allowRedact)}><div class="sc-details-head"><span class="sc-details-chev" aria-hidden="true">${DETAILS_CHEV_SVG}</span><span class="sc-details-title">${renderInlineHtml(sumText, model.sanitize)}</span></div>${innerHtml}</div>`;
        } else if (b.type === "svg") {
          const prep = sanitizeAndThemeSvg(b.raw, pal, model.sanitize);
          if (prep) {
            const aria = prep.title ? ` aria-label="${esc(prep.title)}"` : ` aria-label="${esc(tr("rv.svgChart", "SVG 图表"))}"`;
            out += `<div${rCls(`sc-svg-card${prep.lightCanvas ? " is-light-canvas" : ""}`, b.rid, allowRedact)} role="img"${aria} style="--sc-svg-maxw:${Math.round(prep.vbW)}px">${prep.svgHtml}</div>`;
          } else {
            out += `<div${rCls("sc-chip-placeholder", b.rid, allowRedact)}>${esc(tr("rv.svgChart", "SVG 图表"))}</div>`;
          }
        } else if (b.type === "image") {
          const label = b.names.map((nm) => tr("share.imageChip", "图片 · {name}", { name: model.sanitize ? "•••" : nm })).join(" · ");
          out += `<div${rCls("sc-chip-placeholder", b.rid, allowRedact)}>${esc(label)}</div>`;
        } else if (b.type === "attach") {
          out += `<div${rCls("sc-chip-placeholder", b.rid, allowRedact)}>${esc(tr("share.attachChip", "附件 · {n} 个文件", { n: b.count }))}</div>`;
        } else if (b.type === "metrics") {
          const cols = b.items.length === 4 ? 4 : Math.min(3, Math.max(1, b.items.length));
          out += `<div${rCls("sc-metrics", b.rid, allowRedact)} data-cols="${cols}" style="--sc-mcols:${cols}"><div class="sc-metrics-grid">${b.items.map((it) => `
            <div class="sc-metric">
              <span class="sc-metric-label">${renderInlineHtml(it.label, model.sanitize)}</span>
              <span class="sc-metric-val">${renderInlineHtml(it.value, model.sanitize)}</span>
              ${it.delta ? `<span class="sc-metric-delta${it.tone ? " is-" + it.tone : ""}">${renderInlineHtml(it.delta, model.sanitize)}</span>` : ""}
            </div>`).join("")}</div></div>`;
        } else if (b.type === "steps") {
          out += `<ol class="sc-steps">${b.items.map((st) => {
            const icon = st.status === "done"
              ? STEP_DONE_SVG
              : (st.status === "error" ? STEP_ERR_SVG : `<span class="sc-step-dot" aria-hidden="true"></span>`);
            const notePart = st.note ? `：${renderInlineHtml(st.note, model.sanitize)}` : "";
            return `<li class="sc-step is-${esc(st.status)}"><span class="sc-step-node" aria-hidden="true">${icon}</span><div${rCls("sc-step-body", st.rid, allowRedact)}><span class="sc-step-title">${renderInlineHtml(st.title, model.sanitize)}</span>${notePart}</div></li>`;
          }).join("")}</ol>`;
        } else if (b.type === "list") {
          out += `<ul class="sc-list">${b.items.map((it) => (
            it.marker === "•"
              ? `<li class="sc-list-item"><span class="sc-list-marker is-sq" aria-hidden="true"></span><div${rAttrs(it.rid, allowRedact)}>${renderInlineHtml(it.text, model.sanitize)}</div></li>`
              : `<li class="sc-list-item"><span class="sc-list-marker" aria-hidden="true">${esc(it.marker)}</span><div${rAttrs(it.rid, allowRedact)}>${renderInlineHtml(it.text, model.sanitize)}</div></li>`
          )).join("")}</ul>`;
        } else if (b.type === "code") {
          const langDisplay = model.sanitize && isSensitiveInlineCode(b.lang) ? "code · •••" : b.lang;
          const hlLines = tokenizeCodeBlock(b.lines.map((ln) => ln.text), b.lang);
          out += `<div class="sc-code">
            <div class="sc-code-head"><span class="sc-code-lang">${esc(langDisplay)}</span></div>
            <div class="sc-code-body">${b.lines.map((ln, li) => `
              <div${rCls("sc-code-line", ln.rid, allowRedact)}><span class="sc-code-ln">${li + 1}</span><span class="sc-code-txt">${renderCodeLineHtml(ln.text, model.sanitize, hlLines[li])}</span></div>`).join("")}
              ${b.omittedLines > 0 ? `<div class="sc-code-more">${esc(tr("share.moreLines", "… 其余 {n} 行已省略", { n: b.omittedLines }))}</div>` : ""}
            </div>
          </div>`;
        } else if (b.type === "table") {
          const aligns = Array.isArray(b.aligns) ? b.aligns : [];
          const colAttrs = (ci) => {
            const a = aligns[ci];
            const cls = [];
            if (ci < b.headers.length - 1 && a === "right" && aligns[ci + 1] !== "right") cls.push("sc-col-gap-r");
            if (ci > 0 && aligns[ci - 1] === "right" && a !== "right") cls.push("sc-col-gap-l");
            const clsAttr = cls.length ? ` class="${cls.join(" ")}"` : "";
            const stAttr = (a === "center" || a === "right") ? ` style="text-align:${a}"` : "";
            return clsAttr + stAttr;
          };
          out += `<div class="sc-table-wrap"><table class="sc-table">
            <thead><tr>${b.headers.map((h, ci) => `<th${colAttrs(ci)}>${renderInlineHtml(h, model.sanitize)}</th>`).join("")}</tr></thead>
            <tbody>${b.rows.map((row) => `<tr${rAttrs(row.rid, allowRedact)}>${b.headers.map((_, ci) => `<td${colAttrs(ci)}>${renderInlineHtml(row.cells[ci] || "", model.sanitize)}</td>`).join("")}</tr>`).join("")}</tbody>
          </table></div>`;
        }
      }
      return out;
    };

    const shortMode = model.shortMode !== undefined ? !!model.shortMode : isShortExcerptModel(model);
    const hasUser = model.hasUser !== undefined ? !!model.hasUser : model.messages.some((m) => m.role === "user");
    const qSeal = tr("share.qSeal", "问");
    const aTag = tr("share.aTag", "答");
    const selBadge = tr("share.selBadge", "精选摘录");
    const bylineRole = model.isSelectionExcerpt ? selBadge : (hasUser ? aTag : "");

    let html = "";
    if (model.showEyebrow) {
      html += `<div class="sc-eyebrow">
        <span class="sc-topic">
          <span class="sc-topic-hash" aria-hidden="true">#</span>
          <span${rCls("sc-topic-txt", "topic")}>${renderInlineHtml(model.topic, model.sanitize)}</span>
        </span>
        ${model.eyebrowMeta ? `<span class="sc-eyebrow-meta">${esc(model.eyebrowMeta)}</span>` : ""}
      </div>`;
    }

    if (shortMode) {
      const m = model.messages[0];
      const pullHtml = m.blocks.map((b) => (
        `<p${rCls("sc-pullquote-txt", b.rid)}>${renderInlineHtml(b.text, model.sanitize).replace(/\n/g, "<br>")}</p>`
      )).join("");
      html += `<div class="sc-pullquote">
        <span class="sc-pullquote-bar" aria-hidden="true"></span>
        <div class="sc-pullquote-body">${pullHtml}</div>
        <div class="sc-pullquote-attr"><span class="sc-pullquote-dash" aria-hidden="true"></span><span>${esc(model.assistantName)}</span>${model.isSelectionExcerpt ? `<span class="sc-ai-dot" aria-hidden="true">·</span><span class="sc-ai-role">${esc(selBadge)}</span>` : ""}</div>
      </div>`;
    } else {
      html += `<div class="sc-turns">`;
      let prevRole = "";
      for (let mi = 0; mi < model.messages.length; mi++) {
        const m = model.messages[mi];
        if (mi > 0 && prevRole === "collie" && m.role === "user") {
          html += `<div class="sc-turn-sep" aria-hidden="true"></div>`;
        } else if (mi > 0 && prevRole === m.role) {
          const sepTime = model.hideTime ? "" : String(m.time || "").trim();
          if (sepTime) {
            html += `<div class="sc-msg-sep has-time" role="separator" aria-label="${esc(sepTime)}"><span class="sc-msg-sep-line" aria-hidden="true"></span><time class="sc-msg-sep-time"${m.at ? ` datetime="${esc(m.at)}"` : ""}>${esc(sepTime)}</time><span class="sc-msg-sep-line" aria-hidden="true"></span></div>`;
          } else {
            html += `<div class="sc-msg-sep" aria-hidden="true"><span class="sc-msg-sep-line"></span></div>`;
          }
        }
        if (m.role === "user") {
          const singleBlock = m.blocks.length === 1;
          const qBody = m.blocks.map((b) => {
            if (b.type === "attach") {
              const label = formatUserAttachLabel(b);
              return `<p${rCls("sc-q-p sc-q-attach", b.rid)}>${esc(label)}</p>`;
            }
            return `<p${rCls("sc-q-p", b.rid)}>${renderInlineHtml(b.text, model.sanitize).replace(/\n/g, "<br>")}</p>`;
          }).join("");
          html += `<div class="sc-turn-user${singleBlock ? " is-single" : ""}">
            <span class="sc-q-seal" aria-hidden="true">${esc(qSeal)}</span>
            <div class="sc-q-body">${qBody}</div>
          </div>`;
        } else {
          const showAiHead = prevRole !== "collie";
          const blocksHtml = renderAiBlocksHtml(m.blocks, true);
          html += `<div class="sc-turn-ai">
            ${showAiHead ? `<div class="sc-ai-head">
              <span class="sc-ai-who">
                <span class="sc-ai-avatar">${COLLIE_SVG_SM}</span>
                <span class="sc-ai-name">${esc(model.assistantName)}</span>
                ${bylineRole ? `<span class="sc-ai-dot" aria-hidden="true">·</span><span class="sc-ai-role">${esc(bylineRole)}</span>` : ""}
              </span>
            </div>` : ""}
            ${blocksHtml}
          </div>`;
        }
        prevRole = m.role;
      }
      html += `</div>`;
    }

    if (model.showStamp) {
      html += `<footer class="sc-colophon">
        <div class="sc-colophon-left">
          <span class="sc-colophon-emblem-wrap">
            <span class="sc-colophon-emblem">${COLLIE_SVG}</span>
            <span class="sc-colophon-paw" aria-hidden="true">${COLLIE_PAW_SVG}</span>
          </span>
          <span class="sc-colophon-copy">
            <span class="sc-colophon-title">${esc(tr("share.brandTitle", "Collie · 你的个人 Super Agent"))}</span>
            <span class="sc-colophon-sub">${esc(tr("share.brandSub", "开源 · 本地优先"))}</span>
          </span>
        </div>
        <div class="sc-colophon-right">
          <span class="sc-colophon-url-wrap">
            <span class="sc-colophon-url">${esc(REPO_DISPLAY)}</span>
            <span class="sc-colophon-hint">${esc(tr("share.brandUrlHint", "扫码查看开源项目"))}</span>
          </span>
          <span class="sc-qr-bezel"><span class="sc-qr-box">${qrToSvg(REPO_URL)}</span></span>
        </div>
      </footer>`;
    }
    return `<div class="sc-glass-card"><div class="sc-glass-pane">${html}</div></div>`;
  }

