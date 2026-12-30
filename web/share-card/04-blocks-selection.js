  const DETAILS_OPEN_ATTR = `(?:\\s+open(?:\\s*=\\s*(?:"(?:open)?"|'(?:open)?'|open)?)?)?`;
  const DETAILS_INLINE_RE = new RegExp(`^\\s*<details(${DETAILS_OPEN_ATTR})\\s*>\\s*(?:<summary>([\\s\\S]*?)<\\/summary>)?\\s*([\\s\\S]*?)<\\/details>\\s*$`, "i");
  const DETAILS_OPEN_RE = new RegExp(`^\\s*<details(${DETAILS_OPEN_ATTR})\\s*>(?:\\s*<summary>([\\s\\S]*?)<\\/summary>(?:\\s*(.*))?)?\\s*$`, "i");
  const DETAILS_CLOSE_RE = /^\s*<\/details>\s*$/i;
  const SUMMARY_LINE_RE = /^\s*<summary>([\s\S]*?)<\/summary>\s*$/i;
  const SUMMARY_OPEN_RE = /^\s*<summary>([\s\S]*)$/i;
  const SUMMARY_CLOSE_RE = /^([\s\S]*?)<\/summary>\s*(.*)$/i;

  function parseMarkdownBlocks(rawSrc, msgPrefix, depth = 0) {
    const src = String(rawSrc || "").replace(/\r\n?/g, "\n");
    const lines = src.split("\n");
    const blocks = [];
    let bi = 0;
    let i = 0;

    while (i < lines.length) {
      const line = lines[i];
      if (!line.trim()) { i++; continue; }

      // Fenced block (metrics, steps, svg, code)
      const fm = line.match(/^( {0,3})(`{3,}|~{3,})(.*)$/);
      if (fm) {
        const fenceChar = fm[2][0];
        const fenceLen = fm[2].length;
        const info = (fm[3] || "").trim();
        const closeRe = new RegExp(`^ {0,3}${fenceChar}{${fenceLen},}\\s*$`);
        const codeLines = [];
        i++;
        while (i < lines.length && !closeRe.test(lines[i])) {
          codeLines.push(lines[i]);
          i++;
        }
        if (i < lines.length) i++;
        const rawCode = codeLines.join("\n");
        const tag = info.split(/[\s{:]/)[0].toLowerCase().replace(/^language-/, "");
        const rid = `${msgPrefix}-b${bi++}`;
        if (tag === "metrics" && rawCode.trim()) {
          const items = parseMetricsBlock(rawCode);
          if (items) {
            blocks.push({ type: "metrics", rid, items });
            continue;
          }
        }
        if (tag === "steps" && rawCode.trim()) {
          const items = parseStepsBlock(rawCode);
          if (items) {
            blocks.push({
              type: "steps",
              rid,
              items: items.map((st, si) => ({
                rid: `${rid}-st${si}`,
                status: st.status,
                title: st.title,
                note: st.note,
              })),
            });
            continue;
          }
        }
        if (tag === "svg" && /<svg[\s>]/i.test(rawCode)) {
          blocks.push({ type: "svg", rid, raw: rawCode.trim() });
          continue;
        }
        const capped = codeLines.slice(0, MAX_CODE_LINES);
        blocks.push({
          type: "code",
          rid,
          lang: info || "code",
          lines: capped.map((ln, li) => ({ rid: `${rid}-ln${li}`, text: ln })),
          omittedLines: Math.max(0, codeLines.length - capped.length),
        });
        continue;
      }

      // Collapsible <details><summary>...</summary>...</details> block (single-line or multi-line)
      if (depth < 2) {
        const inlineDet = line.match(DETAILS_INLINE_RE);
        if (inlineDet) {
          const rid = `${msgPrefix}-b${bi++}`;
          const summary = (inlineDet[2] || "").trim().replace(/^#{1,6}\s+/, "");
          const innerBody = (inlineDet[3] || "").trim();
          const innerBlocks = innerBody ? parseMarkdownBlocks(innerBody, `${rid}-d`, depth + 1) : [];
          blocks.push({ type: "details", rid, open: !!inlineDet[1], summary, blocks: innerBlocks });
          i++;
          continue;
        }
        const openDet = line.match(DETAILS_OPEN_RE);
        if (openDet && !(openDet[3] || "").toLowerCase().includes("</details>")) {
          let nest = 1;
          let closeIdx = -1;
          let inFenceChar = "";
          let inFenceLen = 0;
          for (let j = i + 1; j < lines.length; j++) {
            const scan = lines[j];
            if (inFenceChar) {
              if (new RegExp(`^ {0,3}${inFenceChar}{${inFenceLen},}\\s*$`).test(scan)) {
                inFenceChar = "";
                inFenceLen = 0;
              }
              continue;
            }
            const subF = scan.match(/^( {0,3})(`{3,}|~{3,})/);
            if (subF) {
              inFenceChar = subF[2][0];
              inFenceLen = subF[2].length;
              continue;
            }
            if (DETAILS_INLINE_RE.test(scan)) continue;
            if (DETAILS_OPEN_RE.test(scan)) nest++;
            else if (DETAILS_CLOSE_RE.test(scan)) {
              nest--;
              if (nest === 0) { closeIdx = j; break; }
            }
          }
          if (closeIdx > i) {
            const rid = `${msgPrefix}-b${bi++}`;
            const innerLines = lines.slice(i + 1, closeIdx);
            let summary = "";
            let bodyLines = innerLines;
            if (openDet[2] !== undefined) {
              summary = openDet[2].trim().replace(/^#{1,6}\s+/, "");
              const lead = (openDet[3] || "").trim();
              if (lead) bodyLines = [lead, ...innerLines];
            } else {
              let startIdx = 0;
              while (startIdx < innerLines.length && !innerLines[startIdx].trim()) startIdx++;
              if (startIdx < innerLines.length) {
                const sm = innerLines[startIdx].match(SUMMARY_LINE_RE);
                if (sm) {
                  summary = (sm[1] || "").trim().replace(/^#{1,6}\s+/, "");
                  startIdx++;
                } else {
                  const sOpen = innerLines[startIdx].match(SUMMARY_OPEN_RE);
                  if (sOpen) {
                    const sParts = [sOpen[1]];
                    let k = startIdx + 1;
                    let closed = false;
                    while (k < innerLines.length) {
                      const sClose = innerLines[k].match(SUMMARY_CLOSE_RE);
                      if (sClose) {
                        if (sClose[1]) sParts.push(sClose[1]);
                        summary = sParts.join(" ").trim().replace(/^#{1,6}\s+/, "");
                        const trail = (sClose[2] || "").trim();
                        bodyLines = trail ? [trail, ...innerLines.slice(k + 1)] : innerLines.slice(k + 1);
                        closed = true;
                        break;
                      }
                      sParts.push(innerLines[k]);
                      k++;
                    }
                    if (closed) startIdx = -1;
                  }
                }
              }
              if (startIdx >= 0) bodyLines = innerLines.slice(startIdx);
            }
            const bodySrc = bodyLines.join("\n").trim();
            const innerBlocks = bodySrc ? parseMarkdownBlocks(bodySrc, `${rid}-d`, depth + 1) : [];
            blocks.push({ type: "details", rid, open: !!openDet[1], summary, blocks: innerBlocks });
            i = closeIdx + 1;
            continue;
          }
        }
      }

      // Horizontal rule
      if (/^\s*(?:[-*_]\s*){3,}$/.test(line)) {
        blocks.push({ type: "hr" });
        i++;
        continue;
      }

      // Heading (# to ######)
      const hm = line.match(/^\s*(#{1,6})\s+(.+?)\s*#*$/);
      if (hm) {
        blocks.push({ type: "heading", rid: `${msgPrefix}-b${bi++}`, level: Math.min(4, hm[1].length), text: hm[2].trim() });
        i++;
        continue;
      }

      // Standalone [image:...] run
      if (/^\s*(?:\[image:[^\]]+\]\s*)+$/.test(line)) {
        const names = [];
        const imgRe = /\[image:([^\]]+)\]/g;
        let im;
        while ((im = imgRe.exec(line)) !== null) {
          names.push(im[1].split("/").pop() || tr("share.imageLabel", "图片"));
        }
        blocks.push({ type: "image", rid: `${msgPrefix}-b${bi++}`, names });
        i++;
        continue;
      }

      // GFM Pipe Table
      if (line.includes("|") && i + 1 < lines.length && isTableSepLine(lines[i + 1])) {
        const rid = `${msgPrefix}-b${bi++}`;
        const headers = parseTableRowCells(line);
        const aligns = parseTableAligns(lines[i + 1], headers.length);
        i += 2;
        const rows = [];
        let ri = 0;
        while (i < lines.length && lines[i].trim() && lines[i].includes("|")) {
          rows.push({ rid: `${rid}-tr${ri++}`, cells: parseTableRowCells(lines[i]) });
          i++;
        }
        blocks.push({ type: "table", rid, headers, aligns: normalizeTableAligns(aligns, rows), rows });
        continue;
      }

      // Blockquote or GFM Callout (> [!NOTE|TIP|IMPORTANT|WARNING|CAUTION])
      if (/^\s*>\s?/.test(line)) {
        const qLines = [];
        while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
          qLines.push(lines[i].replace(/^\s*>\s?/, ""));
          i++;
        }
        const firstLine = (qLines[0] || "").trim();
        const cm = firstLine.match(/^\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\](?:\s+(.*))?$/i);
        if (cm) {
          const kind = cm[1].toUpperCase();
          const extra = (cm[2] || "").trim();
          const bodyText = qLines.slice(1).join("\n").trim();
          blocks.push({
            type: "callout",
            rid: `${msgPrefix}-b${bi++}`,
            kind,
            extra: bodyText ? extra : "",
            text: bodyText || extra,
          });
        } else {
          blocks.push({ type: "quote", rid: `${msgPrefix}-b${bi++}`, text: qLines.join("\n").trim() });
        }
        continue;
      }

      // Lists (unordered / task / ordered)
      const ulM = line.match(/^\s*[-*•]\s+(.+)$/);
      const olM = line.match(/^\s*(\d+)[.)]\s+(.+)$/);
      if (ulM || olM) {
        const ordered = !!olM;
        const rid = `${msgPrefix}-b${bi++}`;
        const items = [];
        let ii = 0;
        while (i < lines.length) {
          const cur = lines[i];
          const mItem = ordered ? cur.match(/^\s*(\d+)[.)]\s+(.+)$/) : cur.match(/^\s*[-*•]\s+(.+)$/);
          if (!mItem) break;
          let marker = ordered ? `${mItem[1]}.` : "•";
          let itemText = (ordered ? mItem[2] : mItem[1]).trim();
          if (!ordered) {
            const tm = itemText.match(/^\[([xX ])\]\s+(.+)$/);
            if (tm) {
              marker = (tm[1] === "x" || tm[1] === "X") ? "☑" : "☐";
              itemText = tm[2].trim();
            }
          }
          items.push({
            rid: `${rid}-li${ii++}`,
            marker,
            text: itemText,
          });
          i++;
        }
        blocks.push({ type: "list", rid, ordered, items });
        continue;
      }

      // Paragraph (accumulate consecutive plain lines until blank line or block start)
      const pLines = [line.trim()];
      i++;
      while (i < lines.length) {
        const nxt = lines[i];
        if (!nxt.trim()) break;
        if (/^( {0,3})(`{3,}|~{3,})/.test(nxt)
          || (depth < 2 && (DETAILS_INLINE_RE.test(nxt) || DETAILS_OPEN_RE.test(nxt)))
          || /^\s*#{1,6}\s+/.test(nxt)
          || /^\s*(?:[-*_]\s*){3,}$/.test(nxt)
          || /^\s*>\s?/.test(nxt)
          || /^\s*(?:[-*•]|\d+[.)])\s+/.test(nxt)
          || (nxt.includes("|") && i + 1 < lines.length && isTableSepLine(lines[i + 1]))) {
          break;
        }
        pLines.push(nxt.trim());
        i++;
      }
      blocks.push({ type: "paragraph", rid: `${msgPrefix}-b${bi++}`, text: pLines.join("\n") });
    }
    return blocks;
  }

  function parseMessageBlocks(entry, msgPrefix) {
    const role = entry?.role === "user" ? "user" : "collie";
    const fileCount = Array.isArray(entry?.files) ? entry.files.length : 0;

    if (role === "user") {
      const split = stripUserAttachHeader(entry?.text || "");
      const body = split.body.trim();
      const entryFiles = Array.isArray(entry?.files) ? entry.files : [];
      const entryCounts = classifyAttachPaths(entryFiles);
      const imageCount = Math.max(split.imageCount, entryCounts.imageCount);
      const nonImgCount = Math.max(split.fileCount, entryCounts.fileCount);
      const totalAttach = Math.max(split.attachCount, fileCount, imageCount + nonImgCount);
      const blocks = [];
      if (body) {
        const paras = body.split(/\n{2,}/).map((p) => p.trim()).filter(Boolean);
        paras.forEach((p, idx) => {
          blocks.push({ type: "paragraph", rid: `${msgPrefix}-p${idx}`, text: p });
        });
      }
      if (totalAttach > 0) {
        blocks.push({ type: "attach", rid: `${msgPrefix}-att`, count: totalAttach, imageCount, fileCount: nonImgCount });
      }
      if (!blocks.length) {
        blocks.push({ type: "paragraph", rid: `${msgPrefix}-p0`, text: "…" });
      }
      return blocks;
    }

    const blocks = parseMarkdownBlocks(entry?.text || "", msgPrefix, 0);
    if (fileCount > 0) {
      blocks.push({ type: "attach", rid: `${msgPrefix}-att`, count: fileCount });
    }
    if (!blocks.length) {
      blocks.push({ type: "paragraph", rid: `${msgPrefix}-b0`, text: "…" });
    }
    return blocks;
  }

  /* ──────────────────────────────────────────────────────────────────────────
     3b. Selection DOM -> Markdown Serializer (lazy-loaded with share-card.js)
         Accepts either a live Range or a lightweight snapshot captured before
         WebKit collapses selection on touch press:
           { frag, rawText, preLang, listTag, olStart, isTaskList, preWrap,
             inStrong, inEm, inDel, inCode, inBlockquote }
     ────────────────────────────────────────────────────────────────────────── */
  const SEL_SHARE_MAX_CHARS = 12000;
  const SEL_SHARE_STRIP_SEL = [
    "button", "script", "style", "noscript", "[hidden]", ".katex-mathml",
    ".md-code-bar", ".md-code-fold-btn", ".md-float-acts", ".md-table-acts", ".md-task-box",
    ".msg-acts", ".msg-suggest-row", ".re", ".re-draft", ".src-badge", ".pin-ind",
    ".msg-workers", ".msg-artifacts", ".grounding-meta", ".grounding-btn", ".td-grounding-btn",
    ".decision-wrap", ".reply-opts", ".reply-receipt", ".reply-receipt-wrap", ".reply-inline",
    ".inplace-receipts", ".mine-state-bar", ".mine-reply-row", ".silent-ack-slot",
    ".td-node-top", ".td-node-acts", ".td-branch-ref", ".td-branch-break", ".td-rail", ".td-older", ".td-page-status",
    ".rv-head", ".rv-foot", ".uf-toggle", ".ri-quote",
    ".att", ".thumbs", ".mine-media", ".mine-videos",
  ].join(", ");

  function normalizeSelectionShareFallback(raw) {
    const s = String(raw ?? "")
      .replace(/\r\n?/g, "\n")
      .replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\u007F]+/g, "")
      .split("\n")
      .map((ln) => ln.replace(/[ \t]+$/g, ""))
      .join("\n")
      .replace(/\n{3,}/g, "\n\n")
      .trim();
    if (!s) return "";
    return s.length > SEL_SHARE_MAX_CHARS ? s.slice(0, SEL_SHARE_MAX_CHARS - 1).trimEnd() + "…" : s;
  }

  function wrapSelectionInlineMark(text, marker) {
    const raw = String(text ?? "");
    if (!raw.trim()) return raw;
    const lead = (raw.match(/^\s*/) || [""])[0];
    const trail = (raw.match(/\s*$/) || [""])[0];
    const core = raw.slice(lead.length, raw.length - trail.length);
    if (!core) return raw;
    if (core.includes("\n")) {
      return lead + core.split("\n").map((ln) => (ln.trim() ? `${marker}${ln.trim()}${marker}` : "")).join("\n") + trail;
    }
    return `${lead}${marker}${core}${marker}${trail}`;
  }

  function wrapSelectionInlineCode(text) {
    const raw = String(text ?? "");
    if (!raw.trim()) return raw;
    const lead = (raw.match(/^\s*/) || [""])[0];
    const trail = (raw.match(/\s*$/) || [""])[0];
    const core = raw.slice(lead.length, raw.length - trail.length);
    if (!core) return raw;
    const ticks = core.match(/`+/g);
    const maxRun = ticks ? ticks.reduce((m, t) => Math.max(m, t.length), 0) : 0;
    const fence = "`".repeat(maxRun + 1);
    const pad = (core.startsWith("`") || core.endsWith("`")) ? " " : "";
    return `${lead}${fence}${pad}${core}${pad}${fence}${trail}`;
  }

  function fenceSelectionCodeBlock(code, lang = "") {
    const clean = String(code ?? "").replace(/\r\n?/g, "\n").replace(/\n+$/g, "");
    if (!clean.trim()) return "";
    const runs = clean.match(/`{3,}/g);
    const maxRun = runs ? runs.reduce((m, r) => Math.max(m, r.length), 2) : 2;
    const fence = "`".repeat(Math.max(3, maxRun + 1));
    const safeLang = String(lang || "").trim().replace(/[^A-Za-z0-9_+.#-]/g, "").slice(0, 24);
    return `${fence}${safeLang}\n${clean}\n${fence}`;
  }

  function extractCodeNodeText(node) {
    if (!node) return "";
    if (node.nodeType === 3) return String(node.nodeValue ?? "");
    if (node.nodeType === 1) {
      if (node.hidden || node.matches?.(".md-code-bar, .md-code-fold-btn, button, script, style, [hidden]")) return "";
      if (node.tagName === "BR") return "\n";
    }
    const children = Array.from(node.childNodes || []);
    if (!children.length) return String(node.textContent ?? "");
    let out = "";
    let prevDiff = false;
    for (const ch of children) {
      const isDiffLine = ch.nodeType === 1 && !!ch.classList?.contains?.("diff-line");
      if (isDiffLine && prevDiff && out && !out.endsWith("\n")) out += "\n";
      const piece = extractCodeNodeText(ch);
      if (piece) {
        out += piece;
        prevDiff = isDiffLine;
      }
    }
    return out;
  }

  function snapshotFromRange(source, fallbackText = "") {
    const rawText = String((source && source.rawText) || fallbackText || "");
    if (!source) return { frag: null, rawText };
    let frag = source.frag || null;
    if (!frag && typeof source.cloneContents === "function") {
      try { frag = source.cloneContents(); } catch { return { frag: null, rawText }; }
    }
    if (!frag) return { frag: null, rawText };
    const toEl = (n) => (!n ? null : (n.nodeType === 1 ? n : (n.parentElement || null)));
    const ancEl = toEl(source.anc !== undefined ? source.anc : source.commonAncestorContainer);
    const startEl = toEl(source.start !== undefined ? source.start : source.startContainer);
    const ancPre = ancEl?.closest?.("pre") || null;
    const codeEl = ancPre ? (ancEl?.closest?.("code") || ancPre.querySelector?.("code") || null) : null;
    const ancList = ancEl?.closest?.("ol, ul") || null;
    let olStart = 1;
    if (ancList && ancList.tagName === "OL") {
      const startAttr = parseInt(ancList.getAttribute?.("start") || "1", 10);
      olStart = Number.isFinite(startAttr) && startAttr > 0 ? startAttr : 1;
      const startLi = startEl?.closest?.("li") || null;
      if (startLi && startLi.parentElement === ancList) {
        let idx = 0;
        for (const ch of Array.from(ancList.children || [])) {
          if (ch === startLi) break;
          if (ch.tagName === "LI") idx++;
        }
        olStart += idx;
      }
    }
    return {
      frag,
      rawText,
      inPre: !!ancPre,
      preLang: codeEl?.getAttribute?.("data-lang") || codeEl?.dataset?.lang || "",
      listTag: ancList?.tagName || "",
      olStart,
      isTaskList: !!ancList?.classList?.contains?.("md-task-list"),
      preWrap: !!ancEl?.closest?.(".mine-text, .td-user-text, .msg.user"),
      inCode: !ancPre && !!ancEl?.closest?.("code, kbd"),
      inStrong: !!ancEl?.closest?.("strong, b"),
      inEm: !!ancEl?.closest?.("em, i"),
      inDel: !!ancEl?.closest?.("del, s"),
      inBlockquote: !!ancEl?.closest?.("blockquote"),
    };
  }

  function extractSelectionMarkdown(source, fallbackText = "") {
    if (!source) return normalizeSelectionShareFallback(fallbackText);
    const snap = (typeof source.cloneContents === "function" || source.anc !== undefined)
      ? snapshotFromRange(source, fallbackText)
      : source;
    const fb = snap.rawText || fallbackText;
    const frag = snap.frag || null;
    if (!frag) return normalizeSelectionShareFallback(fb);

    if (snap.inPre) {
      const fenced = fenceSelectionCodeBlock(extractCodeNodeText(frag), snap.preLang || "");
      return fenced || normalizeSelectionShareFallback(fb);
    }

    const preservePreWrap = !!snap.preWrap;
    let bareOlStart = Number.isFinite(snap.olStart) && snap.olStart > 0 ? snap.olStart : 1;

    const isExcludedEl = (el) => {
      if (!el || el.nodeType !== 1) return false;
      if (el.hidden) return true;
      if (typeof el.matches === "function") {
        try { if (el.matches(SEL_SHARE_STRIP_SEL)) return true; } catch {}
      }
      return false;
    };

    const serializeChildren = (parent, ctx) => {
      let out = "";
      for (const ch of Array.from(parent.childNodes || [])) {
        out += serializeNode(ch, ctx);
      }
      return out;
    };

    const serializeListItems = (nodes, ordered, startNum, isTaskList, ctx) => {
      const lines = [];
      let num = startNum;
      for (const node of nodes) {
        if (!node || node.nodeType !== 1 || node.tagName !== "LI" || isExcludedEl(node)) continue;
        if (node.classList?.contains?.("md-step")) {
          const titleEl = node.querySelector?.(".md-step-title");
          const noteEl = node.querySelector?.(".md-step-note");
          const title = titleEl ? serializeChildren(titleEl, { ...ctx, inlineOnly: true }).trim() : "";
          const note = noteEl ? serializeChildren(noteEl, { ...ctx, inlineOnly: true }).trim() : "";
          const body = title
            ? `**${title}**${note ? `：${note}` : ""}`
            : serializeChildren(node, ctx).trim();
          if (body) lines.push(`${num++}. ${body.replace(/\n+/g, " ")}`);
          continue;
        }
        const nestedLists = [];
        let lead = "";
        for (const ch of Array.from(node.childNodes || [])) {
          if (ch.nodeType === 1 && (ch.tagName === "UL" || ch.tagName === "OL")) {
            nestedLists.push(ch);
          } else {
            lead += serializeNode(ch, { ...ctx, inListItem: true });
          }
        }
        lead = lead.replace(/\n{2,}/g, "\n").trim();
        if (lead) {
          const isTask = isTaskList || node.classList?.contains?.("md-task-item");
          const prefix = isTask
            ? (node.classList?.contains?.("is-done") ? "- [x] " : "- [ ] ")
            : (ordered ? `${num++}. ` : "- ");
          lines.push(`${prefix}${lead.replace(/\n+/g, " ")}`);
        }
        for (const sub of nestedLists) {
          const subMd = serializeNode(sub, ctx).trim();
          if (subMd) lines.push(subMd);
        }
      }
      return lines.join("\n");
    };

    const serializeTable = (tableEl, ctx) => {
      const rows = Array.from(tableEl.querySelectorAll?.("tr") || []).filter((tr) => !isExcludedEl(tr));
      if (!rows.length) return "";
      const parsed = rows.map((tr) => {
        const cells = Array.from(tr.children || []).filter((c) => c.tagName === "TH" || c.tagName === "TD");
        return {
          isHead: !!(tr.parentElement?.tagName === "THEAD" || (cells.length > 0 && cells.every((c) => c.tagName === "TH"))),
          cells: cells.map((c) => serializeChildren(c, { ...ctx, inlineOnly: true }).replace(/\s*\n\s*/g, " ").replace(/\|/g, "\\|").trim()),
        };
      }).filter((r) => r.cells.length > 0 && r.cells.some(Boolean));
      if (!parsed.length) return "";
      const maxCols = parsed.reduce((m, r) => Math.max(m, r.cells.length), 0);
      if (parsed[0].isHead && maxCols >= 2) {
        const padRow = (arr) => {
          const copy = arr.slice(0, maxCols);
          while (copy.length < maxCols) copy.push("");
          return `| ${copy.join(" | ")} |`;
        };
        const out = [
          padRow(parsed[0].cells),
          `| ${new Array(maxCols).fill("---").join(" | ")} |`,
        ];
        for (let i = 1; i < parsed.length; i++) out.push(padRow(parsed[i].cells));
        return out.join("\n");
      }
      return parsed.map((r) => `- ${r.cells.filter(Boolean).join(" · ")}`).join("\n");
    };

    const serializeNode = (node, ctx) => {
      if (!node) return "";
      if (node.nodeType === 3) {
        const raw = String(node.nodeValue ?? "");
        if (!raw) return "";
        if (ctx.preWrap) return raw.replace(/\r\n?/g, "\n");
        return raw.replace(/[\r\n\t]+/g, " ").replace(/ {2,}/g, " ");
      }
      if (node.nodeType === 11) return serializeChildren(node, ctx);
      if (node.nodeType !== 1) return "";
      if (isExcludedEl(node)) return "";

      const tag = String(node.tagName || "").toUpperCase();
      if (tag === "SVG") return "";
      if (tag === "BR") return "\n";
      if (tag === "HR") return ctx.inlineOnly ? " " : "\n\n---\n\n";

      if (tag === "STRONG" || tag === "B") return wrapSelectionInlineMark(serializeChildren(node, ctx), "**");
      if (tag === "EM" || tag === "I") return wrapSelectionInlineMark(serializeChildren(node, ctx), "*");
      if (tag === "DEL" || tag === "S") return wrapSelectionInlineMark(serializeChildren(node, ctx), "~~");
      if (tag === "CODE" || tag === "KBD") return wrapSelectionInlineCode(node.textContent || "");
      if (tag === "A") {
        const inner = serializeChildren(node, ctx).trim();
        if (!inner) return "";
        const href = String(node.getAttribute?.("href") || "").trim();
        if (/^https?:\/\//i.test(href) && href !== inner && !inner.includes("](")) {
          return `[${inner}](${href})`;
        }
        return inner;
      }
      if (node.classList?.contains?.("md-code") || tag === "PRE") {
        const codeEl = tag === "PRE"
          ? (node.querySelector?.("code") || node)
          : (node.querySelector?.("pre code") || node.querySelector?.("pre") || node);
        const lang = codeEl?.getAttribute?.("data-lang")
          || codeEl?.dataset?.lang
          || node.querySelector?.(".md-code-lang")?.textContent?.trim()
          || "";
        const fenced = fenceSelectionCodeBlock(extractCodeNodeText(codeEl), lang);
        return fenced ? `\n\n${fenced}\n\n` : "";
      }
      if (node.classList?.contains?.("md-callout")) {
        const kind = String(node.getAttribute?.("data-callout") || node.dataset?.callout || "NOTE").toUpperCase();
        const bodyEl = node.querySelector?.(".md-callout-body");
        const body = (bodyEl ? serializeChildren(bodyEl, ctx) : serializeChildren(node, ctx)).trim();
        if (!body) return "";
        const quoted = body.split("\n").map((ln) => (ln.trim() ? `> ${ln}` : ">")).join("\n");
        return `\n\n> [!${kind}]\n${quoted}\n\n`;
      }
      if (node.classList?.contains?.("md-table-card") || node.classList?.contains?.("md-table") || tag === "TABLE") {
        const tbl = tag === "TABLE" ? node : node.querySelector?.("table");
        if (!tbl) return serializeChildren(node, ctx);
        const tblMd = serializeTable(tbl, ctx);
        return tblMd ? `\n\n${tblMd}\n\n` : "";
      }
      if (node.classList?.contains?.("md-metrics")) {
        const items = Array.from(node.querySelectorAll?.(".md-metric") || []).map((m) => {
          const lbl = m.querySelector?.(".md-metric-label")?.textContent?.trim() || "";
          const val = m.querySelector?.(".md-metric-val")?.textContent?.trim() || "";
          const dlt = m.querySelector?.(".md-metric-delta")?.textContent?.trim() || "";
          if (!lbl && !val) return "";
          return `- ${lbl ? `**${lbl}**：` : ""}${val}${dlt ? ` (${dlt})` : ""}`;
        }).filter(Boolean);
        return items.length ? `\n\n${items.join("\n")}\n\n` : "";
      }
      if (tag === "BLOCKQUOTE") {
        const inner = serializeChildren(node, ctx).trim();
        if (!inner) return "";
        const quoted = inner.split("\n").map((ln) => (ln.trim() ? `> ${ln}` : ">")).join("\n");
        return `\n\n${quoted}\n\n`;
      }
      if (/^H[1-6]$/.test(tag)) {
        const level = Math.min(4, parseInt(tag.slice(1), 10) || 2);
        const inner = serializeChildren(node, { ...ctx, inlineOnly: true }).trim();
        return inner ? `\n\n${"#".repeat(level)} ${inner}\n\n` : "";
      }
      if (tag === "P") {
        const inner = serializeChildren(node, ctx).trim();
        return inner ? (ctx.inListItem ? `${inner}\n` : `\n\n${inner}\n\n`) : "";
      }
      if (tag === "UL" || tag === "OL") {
        const ordered = tag === "OL";
        const startAttr = ordered ? parseInt(node.getAttribute?.("start") || "1", 10) : 1;
        const startNum = Number.isFinite(startAttr) && startAttr > 0 ? startAttr : 1;
        const isTask = !!node.classList?.contains?.("md-task-list");
        const listMd = serializeListItems(Array.from(node.children || []), ordered, startNum, isTask, ctx);
        return listMd ? `\n\n${listMd}\n\n` : "";
      }
      if (tag === "LI") {
        const ordered = snap.listTag === "OL";
        const isTask = !!(snap.isTaskList || node.classList?.contains?.("md-task-item"));
        const one = serializeListItems([node], ordered, bareOlStart++, isTask, ctx);
        return one ? `${one}\n` : "";
      }
      if (tag === "DETAILS") {
        const sumEl = node.querySelector?.("summary");
        const bodyEl = node.querySelector?.(".md-fold-body");
        const sum = sumEl ? serializeChildren(sumEl, { ...ctx, inlineOnly: true }).trim() : "";
        const body = bodyEl ? serializeChildren(bodyEl, ctx).trim() : "";
        if (sum && body) return `\n\n<details>\n<summary>${sum}</summary>\n\n${body}\n</details>\n\n`;
        return body ? `\n\n${body}\n\n` : (sum ? `\n\n${sum}\n\n` : "");
      }
      if (tag === "DIV" || tag === "SECTION" || tag === "ARTICLE") {
        const inner = serializeChildren(node, ctx);
        if (!inner.trim()) return "";
        return ctx.inlineOnly ? inner : `${inner}\n`;
      }
      return serializeChildren(node, ctx);
    };

    let mdOut = "";
    const topChildren = Array.from(frag.childNodes || []);
    const hasBareLi = topChildren.some((n) => n.nodeType === 1 && n.tagName === "LI");
    if (hasBareLi) {
      const ordered = snap.listTag === "OL";
      const isTask = !!snap.isTaskList;
      let liBuf = [];
      const flushLi = () => {
        if (!liBuf.length) return;
        const listMd = serializeListItems(liBuf, ordered, bareOlStart, isTask, { preWrap: preservePreWrap });
        bareOlStart += liBuf.length;
        liBuf = [];
        if (listMd) mdOut += `\n\n${listMd}\n\n`;
      };
      for (const ch of topChildren) {
        if (ch.nodeType === 1 && ch.tagName === "LI") liBuf.push(ch);
        else {
          flushLi();
          mdOut += serializeNode(ch, { preWrap: preservePreWrap });
        }
      }
      flushLi();
    } else {
      mdOut = serializeNode(frag, { preWrap: preservePreWrap });
    }

    if (snap.inCode && !mdOut.trim().startsWith("`")) {
      mdOut = wrapSelectionInlineCode(mdOut.trim());
    } else {
      if (snap.inStrong && !/^\*\*[\s\S]*\*\*$/.test(mdOut.trim())) {
        mdOut = wrapSelectionInlineMark(mdOut.trim(), "**");
      }
      if (snap.inEm && !/^\*[^*][\s\S]*\*$/.test(mdOut.trim())) {
        mdOut = wrapSelectionInlineMark(mdOut.trim(), "*");
      }
      if (snap.inDel && !/^~~[\s\S]*~~$/.test(mdOut.trim())) {
        mdOut = wrapSelectionInlineMark(mdOut.trim(), "~~");
      }
    }
    if (snap.inBlockquote && !/^\s*>/.test(mdOut.trim())) {
      const inner = mdOut.trim();
      if (inner) mdOut = inner.split("\n").map((ln) => (ln.trim() ? `> ${ln}` : ">")).join("\n");
    }

    const lines = String(mdOut || "").replace(/\r\n?/g, "\n").split("\n");
    const cleaned = [];
    let inFence = false;
    for (const ln of lines) {
      if (/^`{3,}/.test(ln.trim())) {
        inFence = !inFence;
        cleaned.push(ln.trimEnd());
        continue;
      }
      cleaned.push(inFence ? ln : ln.replace(/[ \t]+$/g, ""));
    }
    const result = cleaned.join("\n").replace(/\n{3,}/g, "\n\n").trim();
    if (!result) return normalizeSelectionShareFallback(fb);
    return result.length > SEL_SHARE_MAX_CHARS ? result.slice(0, SEL_SHARE_MAX_CHARS - 1).trimEnd() + "…" : result;
  }

