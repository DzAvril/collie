  function measureTextWidth(ctx, str) {
    const m = ctx.measureText(str);
    return m && typeof m.width === "number" ? m.width : str.length * 7;
  }

  // Word/punctuation-boundary code line wrapper that preserves syntax highlight spans.
  // Never slices identifiers like `syscall.SIGTERM` or `http.ErrServerClosed` mid-word,
  // and never leaves leading orphaned commas/closers on continuation lines.
  const CODE_SUBSPLIT_RE = /[^([{\/,;.:=<>|&+\-*]+|[( [{\/,;.:=<>|&+\-*]+/g;

  function wrapCodeTokenLine(ctx, tokens, maxW, font) {
    ctx.font = font;
    const safeMaxW = Math.max(48, Number(maxW) || 48);
    const expanded = [];
    for (const t of Array.isArray(tokens) ? tokens : []) {
      const txt = String(t?.text ?? "").replace(/\t/g, "    ");
      if (!txt) continue;
      expanded.push({ text: txt, cls: t.cls || "" });
    }
    if (!expanded.length) return [{ indentW: 0, segs: [] }];

    // Compute leading whitespace indentation for clean continuation alignment
    let leadSpaces = 0;
    for (const t of expanded) {
      const m = t.text.match(/^ +/);
      if (m) leadSpaces += m[0].length;
      if (t.text.trim().length > 0) break;
    }
    const contSpaces = Math.min(leadSpaces + 2, 6);
    const rawContIndentW = contSpaces > 0 ? measureTextWidth(ctx, " ".repeat(contSpaces)) : 0;
    const contIndentW = Math.min(rawContIndentW, Math.floor(safeMaxW * 0.2));

    // Break token stream into alternating space runs and non-space chunks (preserving cls)
    const items = [];
    let curChunk = null;
    const flushChunk = () => {
      if (curChunk && curChunk.pieces.length) {
        items.push(curChunk);
      }
      curChunk = null;
    };
    for (const tok of expanded) {
      if (tok.cls === "masked") {
        if (!curChunk) curChunk = { type: "chunk", pieces: [], w: 0 };
        const w = measureTextWidth(ctx, tok.text);
        curChunk.pieces.push({ text: tok.text, cls: "masked", w });
        curChunk.w += w;
        continue;
      }
      const parts = tok.text.match(/ +|[^ ]+/g) || [];
      for (const part of parts) {
        const pw = measureTextWidth(ctx, part);
        if (part[0] === " ") {
          flushChunk();
          items.push({ type: "space", text: part, cls: tok.cls, w: pw });
        } else {
          if (!curChunk) curChunk = { type: "chunk", pieces: [], w: 0 };
          curChunk.pieces.push({ text: part, cls: tok.cls, w: pw });
          curChunk.w += pw;
        }
      }
    }
    flushChunk();

    const lines = [{ indentW: 0, segs: [], curW: 0 }];
    const startContLine = () => {
      lines.push({ indentW: contIndentW, segs: [], curW: contIndentW });
    };
    const pushSeg = (text, cls, w) => {
      if (!text) return;
      const ln = lines[lines.length - 1];
      const prev = ln.segs.length ? ln.segs[ln.segs.length - 1] : null;
      if (prev && prev.cls === cls && cls !== "masked") {
        prev.text += text;
        prev.w += w;
      } else {
        ln.segs.push({ text, cls, w });
      }
      ln.curW += w;
    };

    const emitCharSplitPiece = (pc) => {
      let acc = "";
      let accW = 0;
      for (const ch of Array.from(pc.text)) {
        const cw = measureTextWidth(ctx, ch);
        const ln = lines[lines.length - 1];
        if (ln.curW + accW + cw > safeMaxW && (acc.length > 0 || ln.segs.length > 0)) {
          if (acc) pushSeg(acc, pc.cls, accW);
          startContLine();
          acc = ch;
          accW = cw;
        } else {
          acc += ch;
          accW += cw;
        }
      }
      if (acc) pushSeg(acc, pc.cls, accW);
    };

    const emitOverlongChunk = (chunk) => {
      // Flatten chunk into code sub-atoms split cleanly after punctuation delimiters like ( [ { , ; . / :
      const atoms = [];
      for (const pc of chunk.pieces) {
        if (pc.cls === "masked") {
          atoms.push(pc);
          continue;
        }
        const subs = pc.text.match(/[A-Za-z0-9_$]+|[([{\/,:;.=<>|&+\-*]+|[^A-Za-z0-9_$()[\]{}\/,:;.=<>|&+\-*]+/g) || [pc.text];
        for (const s of subs) {
          atoms.push({ text: s, cls: pc.cls, w: measureTextWidth(ctx, s) });
        }
      }
      // Attach trailing closers/commas/semicolons to previous atom so they never orphan at line start
      const groups = [];
      for (const at of atoms) {
        if (groups.length > 0 && /^[)\]},;:]+$/.test(at.text)) {
          const g = groups[groups.length - 1];
          g.pieces.push(at);
          g.w += at.w;
        } else {
          groups.push({ pieces: [at], w: at.w });
        }
      }
      for (const g of groups) {
        const ln = lines[lines.length - 1];
        const avail = safeMaxW - ln.curW;
        if (g.w <= avail) {
          for (const pc of g.pieces) pushSeg(pc.text, pc.cls, pc.w);
          continue;
        }
        if (ln.segs.length > 0 && g.w <= safeMaxW - contIndentW) {
          startContLine();
          for (const pc of g.pieces) pushSeg(pc.text, pc.cls, pc.w);
          continue;
        }
        if (ln.segs.length > 0) startContLine();
        for (const pc of g.pieces) {
          const curLn = lines[lines.length - 1];
          if (curLn.curW + pc.w <= safeMaxW) {
            pushSeg(pc.text, pc.cls, pc.w);
          } else if (curLn.segs.length > 0 && pc.w <= safeMaxW - contIndentW) {
            startContLine();
            pushSeg(pc.text, pc.cls, pc.w);
          } else {
            emitCharSplitPiece(pc);
          }
        }
      }
    };

    let pendingSpace = null;
    let emittedAny = false;
    for (const it of items) {
      if (it.type === "space") {
        if (!emittedAny) {
          pushSeg(it.text, it.cls, it.w);
        } else {
          pendingSpace = it;
        }
        continue;
      }
      emittedAny = true;
      const ln = lines[lines.length - 1];
      const spW = pendingSpace ? pendingSpace.w : 0;
      if (ln.curW + spW + it.w <= safeMaxW) {
        if (pendingSpace) {
          pushSeg(pendingSpace.text, pendingSpace.cls, pendingSpace.w);
          pendingSpace = null;
        }
        for (const pc of it.pieces) pushSeg(pc.text, pc.cls, pc.w);
        continue;
      }
      pendingSpace = null;
      if (ln.segs.length > 0 && it.w <= safeMaxW - contIndentW) {
        startContLine();
        for (const pc of it.pieces) pushSeg(pc.text, pc.cls, pc.w);
        continue;
      }
      emitOverlongChunk(it);
    }

    return lines.map((l) => ({ indentW: l.indentW, segs: l.segs }));
  }

  // Kinsoku line-break punctuation sets (CJK + Latin)
  const KINSOKU_NO_START_RE = /^[）)\]】》」』〕〉｝〗”’、。，：；！？·・…—～％‰℃℉°,.:;!?%]$/;
  const KINSOKU_NO_END_RE = /^[（(\[【《「『〔〈｛〖“‘¥￥$]$/;
  // Atomic Latin / numeric / unit / ratio / range runs + spaces + individual Unicode codepoints
  const PROSE_RUN_RE = /[ \t]+|[+\-−~±≈≤≥]\d+(?:[._:/\-–~+×*,]\d+)*(?:[A-Za-z%‰℃℉°×+]+)?|[A-Za-z0-9]+(?:[._:/\-–~+×*,'’][A-Za-z0-9]+)*[%‰℃℉°×+]*|[\s\S]/gu;

  function segmentProseRuns(text) {
    const s = String(text ?? "");
    if (!s) return [];
    return s.match(PROSE_RUN_RE) || [];
  }

  // Adaptive metrics-card typography & line-wrapping constants
  const METRIC_COL_PAD = 14;
  const METRIC_LABEL_FS = 11;
  const METRIC_LABEL_LH = 15;
  const METRIC_DELTA_FS = 11.5;
  const METRIC_DELTA_LH = 16;
  const METRIC_VAL_SINGLE_SIZES = [24, 22, 20, 18, 16, 15];
  const METRIC_ROW_GAP = 14;
  const METRIC_CJK_CHAR_RE = /^[\u4e00-\u9fff]$/;
  const METRIC_LATIN_UNIT_RE = /^[A-Za-z%‰℃℉°µμΩ]{1,5}$/;
  const METRIC_NUM_PREFIX_RE = /^(?:[+\-−~±≈≤≥$¥￥€£])?\d/;
  const METRIC_SEP_TOKEN_RE = /^[/／|·•]$/;
  const METRIC_OVERLONG_SUB_RE = /[^/\-_–~.,]+[/\-_–~.,]*|[/\-_–~.,]+/g;

  function wrapMetricLines(ctx, text, maxW, font, opts = null) {
    const safeMaxW = Math.max(24, Number(maxW) || 24);
    const bindUnits = !!opts?.bindUnits;
    const bindSlashes = !!opts?.bindSlashes;
    ctx.font = font;

    const pushOverlongToken = (lines, curLine, rawTok) => {
      const emitChars = (str, line) => {
        let cur = line;
        for (const ch of Array.from(str)) {
          const cand = cur + ch;
          if (cur.length > 0 && measureTextWidth(ctx, cand) > safeMaxW) {
            lines.push(cur.replace(/[ \t]+$/, ""));
            cur = (ch === " " || ch === "\t") ? "" : ch;
          } else {
            cur = cand;
          }
        }
        return cur;
      };

      const subs = String(rawTok).match(METRIC_OVERLONG_SUB_RE);
      if (subs && subs.length > 1) {
        let cur = curLine;
        for (const sub of subs) {
          const cand = cur + sub;
          if (measureTextWidth(ctx, cand) <= safeMaxW) {
            cur = cand;
            continue;
          }
          if (cur.length > 0) {
            lines.push(cur.replace(/[ \t]+$/, ""));
            cur = "";
          }
          if (measureTextWidth(ctx, sub) <= safeMaxW) {
            cur = sub;
          } else {
            cur = emitChars(sub, "");
          }
        }
        return cur;
      }
      return emitChars(rawTok, curLine);
    };

    const out = [];
    for (const rawPara of String(text ?? "").split("\n")) {
      const para = rawPara.replace(/[ \t]+$/, "");
      if (!para) {
        out.push("");
        continue;
      }
      if (measureTextWidth(ctx, para) <= safeMaxW) {
        out.push(para);
        continue;
      }

      const runs = segmentProseRuns(para);
      const items = [];
      let ri = 0;
      while (ri < runs.length) {
        const r = runs[ri];
        if (/^[ \t]+$/.test(r)) {
          if (items.length > 0 && items[items.length - 1].type === "cluster"
            && ri + 1 < runs.length && !/^[ \t]+$/.test(runs[ri + 1]) && KINSOKU_NO_START_RE.test(runs[ri + 1])) {
            let tail = r;
            ri++;
            while (ri < runs.length && !/^[ \t]+$/.test(runs[ri]) && KINSOKU_NO_START_RE.test(runs[ri])) {
              tail += runs[ri];
              ri++;
            }
            items[items.length - 1].text += tail;
            continue;
          }
          items.push({ type: "space", text: r });
          ri++;
          continue;
        }
        if (KINSOKU_NO_START_RE.test(r) && items.length > 0 && items[items.length - 1].type === "cluster") {
          items[items.length - 1].text += r;
          ri++;
          continue;
        }
        let chunk = r;
        ri++;
        if (KINSOKU_NO_END_RE.test(r)) {
          while (ri < runs.length && !/^[ \t]+$/.test(runs[ri]) && KINSOKU_NO_END_RE.test(runs[ri])) {
            chunk += runs[ri];
            ri++;
          }
          if (ri < runs.length && !/^[ \t]+$/.test(runs[ri])) {
            chunk += runs[ri];
            ri++;
          }
        }
        while (ri < runs.length && !/^[ \t]+$/.test(runs[ri]) && KINSOKU_NO_START_RE.test(runs[ri])) {
          chunk += runs[ri];
          ri++;
        }
        items.push({ type: "cluster", text: chunk });
      }

      const grouped = [];
      let gi = 0;
      while (gi < items.length) {
        const it = items[gi];
        if (it.type !== "cluster") {
          grouped.push(it);
          gi++;
          continue;
        }
        let textAcc = it.text;
        gi++;
        if (bindUnits && METRIC_NUM_PREFIX_RE.test(textAcc)) {
          let look = gi;
          let sp = "";
          if (look < items.length && items[look].type === "space") {
            sp = items[look].text;
            look++;
          }
          if (look < items.length && items[look].type === "cluster") {
            const firstUnit = items[look].text;
            if (METRIC_CJK_CHAR_RE.test(firstUnit)) {
              let cjkEnd = look;
              let unitTxt = "";
              while (cjkEnd < items.length && items[cjkEnd].type === "cluster" && METRIC_CJK_CHAR_RE.test(items[cjkEnd].text)) {
                unitTxt += items[cjkEnd].text;
                cjkEnd++;
              }
              const cjkCount = cjkEnd - look;
              if (cjkCount >= 1 && cjkCount <= 3) {
                const cand = textAcc + sp + unitTxt;
                if (measureTextWidth(ctx, cand) <= safeMaxW) {
                  textAcc = cand;
                  gi = cjkEnd;
                }
              }
            } else if (sp && METRIC_LATIN_UNIT_RE.test(firstUnit)) {
              const cand = textAcc + sp + firstUnit;
              if (measureTextWidth(ctx, cand) <= safeMaxW) {
                textAcc = cand;
                gi = look + 1;
              }
            }
          }
        }
        if (bindSlashes) {
          let look = gi;
          let sp = "";
          if (look < items.length && items[look].type === "space") {
            sp = items[look].text;
            look++;
          }
          if (look < items.length && items[look].type === "cluster" && METRIC_SEP_TOKEN_RE.test(items[look].text)) {
            const cand = textAcc + sp + items[look].text;
            if (measureTextWidth(ctx, cand) <= safeMaxW) {
              textAcc = cand;
              gi = look + 1;
            }
          }
        }
        grouped.push({ type: "cluster", text: textAcc });
      }

      const paraLines = [];
      let cur = "";
      let pendingSpace = "";
      for (const it of grouped) {
        if (it.type === "space") {
          if (cur.length > 0) pendingSpace = it.text;
          continue;
        }
        const tok = it.text;
        const tokW = measureTextWidth(ctx, tok);
        if (tokW <= safeMaxW) {
          const cand = cur.length > 0 ? (cur + pendingSpace + tok) : tok;
          if (cur.length > 0 && measureTextWidth(ctx, cand) > safeMaxW) {
            paraLines.push(cur.replace(/[ \t]+$/, ""));
            cur = tok;
          } else {
            cur = cand;
          }
          pendingSpace = "";
          continue;
        }
        pendingSpace = "";
        if (cur.length > 0) {
          paraLines.push(cur.replace(/[ \t]+$/, ""));
          cur = "";
        }
        cur = pushOverlongToken(paraLines, "", tok);
      }
      if (cur.length > 0) paraLines.push(cur.replace(/[ \t]+$/, ""));
      for (const pl of paraLines) out.push(pl);
    }
    return out.length ? out : [""];
  }

  function layoutMetricsBlockCanvas(mCtx, b, availW, indentX, y, model, pal) {
    const cols = b.items.length === 4 ? (availW >= BROADSHEET_INNER_W ? 4 : 2) : Math.min(3, Math.max(1, b.items.length));
    const colW = availW / cols;
    const labelFont = `500 ${METRIC_LABEL_FS}px ${pal.bodyFont}`;
    const deltaFont = `500 ${METRIC_DELTA_FS}px ${pal.bodyFont}`;
    const numRows = Math.ceil(b.items.length / cols);
    const rows = [];
    const flatItems = [];
    let curRowY = 14;

    for (let r = 0; r < numRows; r++) {
      const rowCells = [];
      for (let col = 0; col < cols; col++) {
        const idx = r * cols + col;
        if (idx >= b.items.length) break;
        const it = b.items[idx];
        const padLeft = col > 0 ? METRIC_COL_PAD : 0;
        const padRight = col < cols - 1 ? METRIC_COL_PAD : 0;
        const cellMaxW = Math.max(48, colW - padLeft - padRight);
        const xOff = col * colW + padLeft;

        const label = plainInlineText(it.label, model.sanitize);
        const value = plainInlineText(it.value, model.sanitize);
        const delta = it.delta ? plainInlineText(it.delta, model.sanitize) : "";

        const labelLines = wrapMetricLines(mCtx, label, cellMaxW, labelFont);
        let valueSize = 0;
        let valueLines = null;
        if (!value.includes("\n")) {
          for (const fs of METRIC_VAL_SINGLE_SIZES) {
            mCtx.font = `700 ${fs}px ${pal.bodyFont}`;
            if (measureTextWidth(mCtx, value) <= cellMaxW) {
              valueSize = fs;
              valueLines = [value];
              break;
            }
          }
        }
        if (!valueLines) {
          valueSize = cellMaxW < 110 ? 15 : 16;
          valueLines = wrapMetricLines(mCtx, value, cellMaxW, `700 ${valueSize}px ${pal.bodyFont}`, {
            bindUnits: true,
            bindSlashes: true,
          });
        }
        const valueLineH = Math.round(valueSize * 1.24);
        const deltaLines = delta ? wrapMetricLines(mCtx, delta, cellMaxW, deltaFont) : [];

        rowCells.push({
          col,
          xOff,
          cellMaxW,
          padLeft,
          padRight,
          label,
          value,
          delta,
          tone: it.tone,
          labelLines,
          valueSize,
          valueLineH,
          valueLines,
          deltaLines,
          labelY: 13,
          valueY: 43,
          deltaY: 0,
          contentBottom: 0,
        });
      }

      const uniformLabelLines = rowCells.length > 0 && rowCells.every((c) => c.labelLines.length === rowCells[0].labelLines.length);
      const rowMaxSingleValFs = rowCells.reduce(
        (mx, c) => (c.valueLines.length === 1 && c.valueSize > mx ? c.valueSize : mx),
        0
      );

      for (const c of rowCells) {
        c.labelY = 13;
        const labelBottomY = 16 + (c.labelLines.length - 1) * METRIC_LABEL_LH;
        const valTopY = labelBottomY + 8;
        const valAscent = Math.round(c.valueSize * 0.80);
        const alignDrop = (uniformLabelLines && c.valueLines.length === 1 && rowMaxSingleValFs > c.valueSize)
          ? Math.round((rowMaxSingleValFs - c.valueSize) * 0.65)
          : 0;
        c.valueY = valTopY + valAscent + alignDrop;
        const valDescent = Math.ceil(c.valueSize * 0.24);
        const valueBottomY = c.valueY + (c.valueLines.length - 1) * c.valueLineH + valDescent;
        if (c.deltaLines.length > 0) {
          c.deltaY = valueBottomY + 14;
          c.contentBottom = c.deltaY + (c.deltaLines.length - 1) * METRIC_DELTA_LH + 5;
        } else {
          c.deltaY = 0;
          c.contentBottom = valueBottomY + 5;
        }
        flatItems.push(c);
      }

      const rowContentH = Math.max(66, ...rowCells.map((c) => c.contentBottom));
      const rowH = rowContentH + 8;
      const offsetY = curRowY;
      curRowY += rowH;
      let sepY = null;
      if (r < numRows - 1) {
        sepY = curRowY + Math.floor(METRIC_ROW_GAP / 2);
        curRowY += METRIC_ROW_GAP;
      }
      rows.push({
        index: r,
        offsetY,
        h: rowH,
        dividerTop: 2,
        dividerBottom: rowH - 12,
        sepY,
        cells: rowCells,
      });
    }

    const totalH = curRowY;
    return {
      kind: "metrics",
      rid: b.rid,
      xOff: indentX,
      availW,
      y,
      cols,
      colW,
      rows,
      items: flatItems,
      h: totalH,
    };
  }

  function inlineFontFor(tok, fontSize, pal, baseWeight = 400) {
    const kind = tok.kind;
    const isBold = kind === "bold" || !!tok.bold;
    const isItalic = kind === "italic" || !!tok.italic;
    if (kind === "code") return `${isItalic ? "italic " : ""}${isBold ? 600 : 400} ${Math.max(10.5, fontSize - 1.5)}px ${pal.monoFont}`;
    if (kind === "masked") return `500 ${Math.max(9.5, fontSize - 2.5)}px ${pal.monoFont}`;
    const w = isBold ? 650 : baseWeight;
    return `${isItalic ? "italic " : ""}${w} ${fontSize}px ${pal.bodyFont}`;
  }

  function inlineCodePadX(fontSize) {
    return fontSize <= 12 ? 9 : 11;
  }

  function measureInlineNaturalMetrics(ctx, tokens, fontSize, pal, baseWeight = 400) {
    const padX = inlineCodePadX(fontSize);
    let maxLineW = 0;
    let curLineW = 0;
    let maxAtomW = 0;
    let curClusterW = 0;
    let bindNext = false;

    const flushCluster = () => {
      if (curClusterW > maxAtomW) maxAtomW = curClusterW;
      curClusterW = 0;
      bindNext = false;
    };

    for (const tok of tokens) {
      const font = inlineFontFor(tok, fontSize, pal, baseWeight);
      ctx.font = font;
      if (tok.kind === "masked") {
        const w = Math.max(fontSize <= 12 ? 26 : 30, measureTextWidth(ctx, "•••") + (fontSize <= 12 ? 10 : 12));
        curLineW += w;
        if (bindNext) { curClusterW += w; bindNext = false; }
        else { flushCluster(); curClusterW = w; }
        continue;
      }
      if (tok.kind === "code") {
        const w = measureTextWidth(ctx, tok.text) + padX;
        curLineW += w;
        if (bindNext) { curClusterW += w; bindNext = false; }
        else { flushCluster(); curClusterW = w; }
        continue;
      }
      const parts = String(tok.text ?? "").split("\n");
      for (let pi = 0; pi < parts.length; pi++) {
        if (pi > 0) {
          flushCluster();
          if (curLineW > maxLineW) maxLineW = curLineW;
          curLineW = 0;
        }
        const runs = segmentProseRuns(parts[pi]);
        for (const r of runs) {
          const rw = measureTextWidth(ctx, r);
          curLineW += rw;
          if (/^[ \t]+$/.test(r)) {
            flushCluster();
            continue;
          }
          if (KINSOKU_NO_START_RE.test(r)) {
            curClusterW += rw;
          } else if (KINSOKU_NO_END_RE.test(r)) {
            if (!bindNext) flushCluster();
            curClusterW += rw;
            bindNext = true;
          } else if (bindNext) {
            curClusterW += rw;
            bindNext = false;
          } else {
            flushCluster();
            curClusterW = rw;
          }
        }
      }
    }
    flushCluster();
    if (curLineW > maxLineW) maxLineW = curLineW;
    return { naturalW: maxLineW, maxAtomW };
  }

  function computeTableColPads(colCount, aligns) {
    const al = Array.isArray(aligns) ? aligns : [];
    const pads = [];
    for (let ci = 0; ci < colCount; ci++) {
      const left = (ci > 0 && al[ci - 1] === "right" && al[ci] !== "right") ? 18 : 12;
      const right = (ci < colCount - 1 && al[ci] === "right" && al[ci + 1] !== "right") ? 18 : 12;
      pads.push({ left, right, total: left + right });
    }
    return pads;
  }

  function computeTableColWidths(ctx, headers, rows, innerW, pal, sanitize, aligns = null) {
    const colCount = Math.max(1, headers.length);
    if (colCount === 1) return [innerW];
    const colPads = computeTableColPads(colCount, aligns);
    const minFloor = Math.min(54, Math.floor(innerW / colCount));
    const prefW = new Array(colCount).fill(minFloor);
    const minW = new Array(colCount).fill(minFloor);
    const atomCap = Math.max(minFloor, Math.floor(innerW * 0.44));

    for (let ci = 0; ci < colCount; ci++) {
      const padX = colPads[ci].total;
      const hToks = tokenizeInline(headers[ci] || "", sanitize);
      const hm = measureInlineNaturalMetrics(ctx, hToks, 12, pal, 650);
      let maxNat = hm.naturalW;
      let maxAtom = Math.min(hm.naturalW, hm.maxAtomW);
      for (const row of rows) {
        const cToks = tokenizeInline(row.cells[ci] || "", sanitize);
        const cm = measureInlineNaturalMetrics(ctx, cToks, 12, pal, 400);
        if (cm.naturalW > maxNat) maxNat = cm.naturalW;
        if (cm.maxAtomW > maxAtom) maxAtom = cm.maxAtomW;
      }
      prefW[ci] = Math.max(minFloor, Math.ceil(maxNat + padX));
      minW[ci] = Math.max(minFloor, Math.min(atomCap, Math.ceil(maxAtom + padX)));
    }

    const sumPref = prefW.reduce((a, b) => a + b, 0);
    let widths;
    if (sumPref <= innerW) {
      const extra = innerW - sumPref;
      widths = prefW.map((w) => w + (sumPref > 0 ? extra * (0.65 * (w / sumPref) + 0.35 / colCount) : extra / colCount));
    } else {
      const sumMin = minW.reduce((a, b) => a + b, 0);
      if (sumMin >= innerW) {
        widths = minW.map((w) => (innerW * w) / sumMin);
      } else {
        const rem = innerW - sumMin;
        const weights = prefW.map((w, ci) => Math.pow(Math.max(0, w - minW[ci]), 0.85));
        const sumWeights = weights.reduce((a, b) => a + b, 0);
        widths = minW.map((mw, ci) => mw + (sumWeights > 0 ? rem * (weights[ci] / sumWeights) : rem / colCount));
      }
    }

    const rounded = widths.map((w) => Math.max(36, Math.round(w)));
    const diff = innerW - rounded.reduce((a, b) => a + b, 0);
    rounded[rounded.length - 1] = Math.max(36, rounded[rounded.length - 1] + diff);
    return rounded;
  }

