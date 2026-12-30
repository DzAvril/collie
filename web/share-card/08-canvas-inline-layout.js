  function layoutInlineTokens(ctx, tokens, maxW, fontSize, pal, baseWeight = 400) {
    const safeMaxW = Math.max(24, Number(maxW) || 24);
    const padX = inlineCodePadX(fontSize);
    const lines = [[]];
    let curW = 0;

    const pushNewLine = () => {
      lines.push([]);
      curW = 0;
    };

    const canMergeSeg = (a, b) => a && b
      && a.kind !== "code" && a.kind !== "masked"
      && b.kind !== "code" && b.kind !== "masked"
      && a.kind === b.kind
      && !!a.bold === !!b.bold
      && !!a.italic === !!b.italic
      && !!a.strike === !!b.strike
      && !!a.link === !!b.link;

    const appendPiece = (pc) => {
      const line = lines[lines.length - 1];
      if (pc.kind === "masked") {
        line.push({ kind: "masked", text: "•••", w: pc.w });
        curW += pc.w;
        return;
      }
      if (pc.kind === "code") {
        line.push({ kind: "code", text: pc.text, w: pc.w, ...pc.flags });
        curW += pc.w;
        return;
      }
      const prev = line.length ? line[line.length - 1] : null;
      const cand = { kind: pc.kind, text: pc.text, w: pc.w, ...pc.flags };
      if (canMergeSeg(prev, cand)) {
        prev.text += pc.text;
        ctx.font = pc.font;
        const nextW = measureTextWidth(ctx, prev.text);
        curW += nextW - prev.w;
        prev.w = nextW;
      } else {
        line.push(cand);
        curW += pc.w;
      }
    };

    // Split token stream into explicit '\n'-delimited paragraph lines of atomic pieces
    const paraPieceLines = [[]];
    for (const tok of tokens) {
      const font = inlineFontFor(tok, fontSize, pal, baseWeight);
      ctx.font = font;
      if (tok.kind === "masked") {
        const w = Math.max(fontSize <= 12 ? 26 : 30, measureTextWidth(ctx, "•••") + (fontSize <= 12 ? 10 : 12));
        paraPieceLines[paraPieceLines.length - 1].push({
          isSpace: false, kind: "masked", text: "•••", w, flags: {}, font, noStart: false, noEnd: false,
        });
        continue;
      }
      if (tok.kind === "code") {
        const flags = { bold: !!tok.bold, italic: !!tok.italic, strike: !!tok.strike, link: !!tok.link };
        const w = measureTextWidth(ctx, tok.text) + padX;
        paraPieceLines[paraPieceLines.length - 1].push({
          isSpace: false, kind: "code", text: tok.text, w, flags, font, noStart: false, noEnd: false,
        });
        continue;
      }
      const flags = {
        bold: tok.kind === "bold" || !!tok.bold,
        italic: tok.kind === "italic" || !!tok.italic,
        strike: !!tok.strike,
        link: !!tok.link,
      };
      const parts = String(tok.text ?? "").split("\n");
      for (let pi = 0; pi < parts.length; pi++) {
        if (pi > 0) paraPieceLines.push([]);
        const target = paraPieceLines[paraPieceLines.length - 1];
        for (const run of segmentProseRuns(parts[pi])) {
          const isSpace = /^[ \t]+$/.test(run);
          const rw = measureTextWidth(ctx, run);
          target.push({
            isSpace,
            kind: tok.kind,
            text: run,
            w: rw,
            flags,
            font,
            noStart: !isSpace && KINSOKU_NO_START_RE.test(run),
            noEnd: !isSpace && KINSOKU_NO_END_RE.test(run),
          });
        }
      }
    }

    const splitOverlongSubtokens = (str) => {
      const subs = String(str || "").match(/[^/\-_–~]+[/\-_–~]*|[/\-_–~]+/g);
      return subs && subs.length > 1 ? subs : null;
    };

    const emitForceBrokenCode = (pc, reserveTailW = 0) => {
      ctx.font = pc.font;
      const emitCharChunk = (rawStr, tailReserve) => {
        const chars = Array.from(rawStr);
        let chunk = "";
        for (let ci = 0; ci < chars.length; ci++) {
          const ch = chars[ci];
          const nxt = chunk + ch;
          const nxtW = measureTextWidth(ctx, nxt) + padX;
          if (curW + nxtW > safeMaxW && (chunk.length > 0 || curW > 0)) {
            if (chunk.length > 0) {
              appendPiece({ ...pc, text: chunk, w: measureTextWidth(ctx, chunk) + padX });
            }
            pushNewLine();
            chunk = ch;
          } else {
            chunk = nxt;
          }
        }
        if (chunk.length > 0) {
          const cw = measureTextWidth(ctx, chunk) + padX;
          if (tailReserve > 0 && curW + cw + tailReserve > safeMaxW) {
            const chunkChars = Array.from(chunk);
            if (chunkChars.length >= 2) {
              const head = chunkChars.slice(0, -1).join("");
              const tail = chunkChars[chunkChars.length - 1];
              appendPiece({ ...pc, text: head, w: measureTextWidth(ctx, head) + padX });
              pushNewLine();
              appendPiece({ ...pc, text: tail, w: measureTextWidth(ctx, tail) + padX });
              return;
            }
          }
          appendPiece({ ...pc, text: chunk, w: cw });
        }
      };

      const subs = splitOverlongSubtokens(pc.text);
      if (subs) {
        let acc = "";
        for (let si = 0; si < subs.length; si++) {
          const isLast = si === subs.length - 1;
          const sub = subs[si];
          const cand = acc + sub;
          const candW = measureTextWidth(ctx, cand) + padX;
          const needW = candW + (isLast ? reserveTailW : 0);
          if (curW + needW <= safeMaxW) {
            acc = cand;
            continue;
          }
          if (acc) {
            appendPiece({ ...pc, text: acc, w: measureTextWidth(ctx, acc) + padX });
            acc = "";
            pushNewLine();
          } else if (curW > 0) {
            pushNewLine();
          }
          const subW = measureTextWidth(ctx, sub) + padX;
          if (subW + (isLast ? reserveTailW : 0) <= safeMaxW) {
            acc = sub;
          } else {
            emitCharChunk(sub, isLast ? reserveTailW : 0);
          }
        }
        if (acc) {
          appendPiece({ ...pc, text: acc, w: measureTextWidth(ctx, acc) + padX });
        }
        return;
      }
      emitCharChunk(pc.text, reserveTailW);
    };

    const emitForceBrokenText = (pc, reserveTailW = 0) => {
      ctx.font = pc.font;
      const emitCharChunk = (rawStr, tailReserve) => {
        const chars = Array.from(rawStr);
        let chunk = "";
        for (let ci = 0; ci < chars.length; ci++) {
          const ch = chars[ci];
          const nxt = chunk + ch;
          const nxtW = measureTextWidth(ctx, nxt);
          if (curW + nxtW > safeMaxW && (chunk.length > 0 || curW > 0)) {
            if (chunk.length > 0) {
              appendPiece({ ...pc, text: chunk, w: measureTextWidth(ctx, chunk) });
            }
            pushNewLine();
            chunk = ch;
          } else {
            chunk = nxt;
          }
        }
        if (chunk.length > 0) {
          const cw = measureTextWidth(ctx, chunk);
          if (tailReserve > 0 && curW + cw + tailReserve > safeMaxW) {
            const chunkChars = Array.from(chunk);
            if (chunkChars.length >= 2) {
              let cut = chunkChars.length - 1;
              while (cut > 1 && KINSOKU_NO_START_RE.test(chunkChars[cut])) cut--;
              const head = chunkChars.slice(0, cut).join("");
              const tail = chunkChars.slice(cut).join("");
              appendPiece({ ...pc, text: head, w: measureTextWidth(ctx, head) });
              pushNewLine();
              appendPiece({ ...pc, text: tail, w: measureTextWidth(ctx, tail) });
              return;
            }
          }
          appendPiece({ ...pc, text: chunk, w: cw });
        }
      };

      const subs = splitOverlongSubtokens(pc.text);
      if (subs) {
        let acc = "";
        for (let si = 0; si < subs.length; si++) {
          const isLast = si === subs.length - 1;
          const sub = subs[si];
          const cand = acc + sub;
          const candW = measureTextWidth(ctx, cand);
          const needW = candW + (isLast ? reserveTailW : 0);
          if (curW + needW <= safeMaxW) {
            acc = cand;
            continue;
          }
          if (acc) {
            appendPiece({ ...pc, text: acc, w: measureTextWidth(ctx, acc) });
            acc = "";
            pushNewLine();
          } else if (curW > 0) {
            pushNewLine();
          }
          const subW = measureTextWidth(ctx, sub);
          if (subW + (isLast ? reserveTailW : 0) <= safeMaxW) {
            acc = sub;
          } else {
            emitCharChunk(sub, isLast ? reserveTailW : 0);
          }
        }
        if (acc) {
          appendPiece({ ...pc, text: acc, w: measureTextWidth(ctx, acc) });
        }
        return;
      }
      emitCharChunk(pc.text, reserveTailW);
    };

    for (let pli = 0; pli < paraPieceLines.length; pli++) {
      if (pli > 0) pushNewLine();
      const pieces = paraPieceLines[pli];
      if (!pieces.length) continue;

      // Group pieces into Kinsoku clusters (opening brackets bind forward, closing/trailing punctuation binds backward across token & optional-space boundaries)
      const items = [];
      let idx = 0;
      while (idx < pieces.length) {
        const p = pieces[idx];
        if (p.isSpace) {
          if (items.length > 0 && items[items.length - 1].type === "cluster"
            && idx + 1 < pieces.length && !pieces[idx + 1].isSpace && pieces[idx + 1].noStart) {
            const prev = items[items.length - 1];
            prev.pieces.push(p);
            prev.w += p.w;
            idx++;
            while (idx < pieces.length && !pieces[idx].isSpace && pieces[idx].noStart) {
              prev.pieces.push(pieces[idx]);
              prev.w += pieces[idx].w;
              idx++;
            }
            continue;
          }
          items.push({ type: "space", piece: p, w: p.w });
          idx++;
          continue;
        }
        if (p.noStart && items.length > 0 && items[items.length - 1].type === "cluster") {
          const prev = items[items.length - 1];
          prev.pieces.push(p);
          prev.w += p.w;
          idx++;
          continue;
        }
        const cluster = { type: "cluster", pieces: [p], w: p.w };
        idx++;
        if (p.noEnd) {
          while (idx < pieces.length && !pieces[idx].isSpace && pieces[idx].noEnd) {
            cluster.pieces.push(pieces[idx]);
            cluster.w += pieces[idx].w;
            idx++;
          }
          if (idx < pieces.length && !pieces[idx].isSpace) {
            cluster.pieces.push(pieces[idx]);
            cluster.w += pieces[idx].w;
            idx++;
          }
        }
        while (idx < pieces.length && !pieces[idx].isSpace && pieces[idx].noStart) {
          cluster.pieces.push(pieces[idx]);
          cluster.w += pieces[idx].w;
          idx++;
        }
        items.push(cluster);
      }

      let pendingSpace = null;
      let emittedInPara = false;
      for (const item of items) {
        if (item.type === "space") {
          if (!emittedInPara && curW === 0) {
            appendPiece(item.piece);
          } else if (curW > 0) {
            pendingSpace = item.piece;
          }
          continue;
        }
        emittedInPara = true;
        const spW = pendingSpace ? pendingSpace.w : 0;
        if (item.w <= safeMaxW) {
          if (curW > 0 && curW + spW + item.w > safeMaxW) {
            pushNewLine();
            pendingSpace = null;
          }
          if (pendingSpace) {
            appendPiece(pendingSpace);
            pendingSpace = null;
          }
          for (const pc of item.pieces) appendPiece(pc);
          continue;
        }

        // Single cluster exceeds entire line width: start cleanly on a new line and force-break safely without stranding noStart punctuation
        pendingSpace = null;
        if (curW > 0) pushNewLine();

        let tailStart = item.pieces.length;
        while (tailStart > 0 && item.pieces[tailStart - 1].noStart) tailStart--;
        let tailNoStartW = 0;
        for (let t = tailStart; t < item.pieces.length; t++) tailNoStartW += item.pieces[t].w;
        const reserveTail = tailNoStartW > 0 && tailNoStartW < safeMaxW * 0.5 ? tailNoStartW : 0;

        for (let k = 0; k < item.pieces.length; k++) {
          const pc = item.pieces[k];
          const isBeforeTail = reserveTail > 0 && k === tailStart - 1;
          const tailExtra = isBeforeTail ? reserveTail : 0;
          if (pc.kind === "masked") {
            if (curW > 0 && curW + pc.w > safeMaxW) pushNewLine();
            appendPiece(pc);
          } else if (pc.kind === "code") {
            if (curW + pc.w + tailExtra <= safeMaxW) {
              appendPiece(pc);
            } else if (curW > 0 && pc.w + tailExtra <= safeMaxW) {
              pushNewLine();
              appendPiece(pc);
            } else {
              emitForceBrokenCode(pc, tailExtra);
            }
          } else if (pc.noStart) {
            if (curW > 0 && curW + pc.w > safeMaxW) pushNewLine();
            appendPiece(pc);
          } else {
            if (curW + pc.w + tailExtra <= safeMaxW) {
              appendPiece(pc);
            } else if (curW > 0 && pc.w + tailExtra <= safeMaxW) {
              pushNewLine();
              appendPiece(pc);
            } else {
              emitForceBrokenText(pc, tailExtra);
            }
          }
        }
      }
    }
    return lines;
  }

  function layoutInlineLines(ctx, rawText, maxW, fontSize, pal, sanitize, baseWeight = 400) {
    return layoutInlineTokens(ctx, tokenizeInline(rawText, sanitize), maxW, fontSize, pal, baseWeight);
  }

  function paintInlineLines(ctx, lines, x, y, lineH, fontSize, color, pal, onDarkBubble = false, baseWeight = 400, opts = null) {
    ctx.textAlign = "left";
    ctx.textBaseline = "alphabetic";
    const padX = inlineCodePadX(fontSize);
    const codeHalfPad = padX / 2;
    const g = pal.glass;
    const codeFill = opts?.codeBg || (onDarkBubble ? "rgba(255,255,255,0.15)" : (g?.codePillBg || pal.codePillBg || pal.bg2));
    const codeBorder = opts?.codeBorder || (onDarkBubble ? "rgba(255,255,255,0.20)" : (g?.codePillBorder || pal.codePillBorder || pal.line2));
    const codeFg = opts?.codeFg || (onDarkBubble ? color : (g?.codePillFg || pal.codePillFg || color));
    const codeRadius = opts?.codeRadius ?? g?.codePillRadius ?? pal.codePillRadius ?? 5.5;
    const boldColor = opts?.boldColor || color;
    const align = opts?.align || "left";
    const boxW = Number(opts?.maxW || 0);

    for (let li = 0; li < lines.length; li++) {
      let cx = x;
      if (boxW > 0 && (align === "right" || align === "center")) {
        const lw = lines[li].reduce((acc, s) => acc + s.w, 0);
        if (lw < boxW) {
          cx += align === "right" ? (boxW - lw) : (boxW - lw) / 2;
        }
      }
      const ly = Math.round(y + li * lineH);
      for (const seg of lines[li]) {
        if (seg.kind === "masked") {
          const pillH = Math.round(fontSize * 1.24);
          const py = ly - Math.round(fontSize * 0.94);
          ctx.save();
          fillRoundRect(ctx, cx + 1, py, seg.w - 2, pillH, 4, onDarkBubble ? "rgba(255,255,255,0.18)" : pal.redactBg);
          ctx.fillStyle = onDarkBubble ? "rgba(255,255,255,0.85)" : pal.redactFg;
          ctx.font = `500 ${Math.max(9.5, fontSize - 2.5)}px ${pal.monoFont}`;
          ctx.textAlign = "center";
          ctx.textBaseline = "middle";
          ctx.fillText("•••", Math.round(cx + seg.w / 2), Math.round(py + pillH / 2));
          ctx.restore();
          cx += seg.w;
        } else if (seg.kind === "code") {
          const pillH = Math.round(fontSize * 1.28);
          const py = ly - Math.round(fontSize * 0.90);
          ctx.save();
          if (codeRadius > 0) {
            fillRoundRect(ctx, cx + 1, py, seg.w - 2, pillH, codeRadius, codeFill);
            strokeRoundRect(ctx, cx + 1, py, seg.w - 2, pillH, codeRadius, codeBorder, 1);
          } else {
            ctx.fillStyle = codeFill;
            ctx.fillRect(Math.round(cx + 1), Math.round(py), Math.round(seg.w - 2), pillH);
            frameRect(ctx, cx + 1, py, seg.w - 2, pillH, 1, codeBorder);
          }
          ctx.fillStyle = codeFg;
          ctx.font = `${seg.italic ? "italic " : ""}${seg.bold ? 600 : 400} ${Math.max(10.5, fontSize - 1.5)}px ${pal.monoFont}`;
          ctx.textAlign = "left";
          ctx.textBaseline = "alphabetic";
          ctx.fillText(seg.text, cx + codeHalfPad, ly);
          if (seg.strike) {
            ctx.strokeStyle = codeFg;
            ctx.globalAlpha = 0.65;
            ctx.lineWidth = 1;
            const sy = Math.round(ly - fontSize * 0.34);
            ctx.beginPath();
            ctx.moveTo(cx + 4, sy);
            ctx.lineTo(cx + seg.w - 4, sy);
            ctx.stroke();
          }
          ctx.restore();
          cx += seg.w;
        } else {
          const isBold = seg.kind === "bold" || !!seg.bold;
          const isItalic = seg.kind === "italic" || !!seg.italic;
          const w = isBold ? 650 : baseWeight;
          ctx.fillStyle = isBold ? boldColor : color;
          ctx.font = `${isItalic ? "italic " : ""}${w} ${fontSize}px ${pal.bodyFont}`;
          ctx.fillText(seg.text, cx, ly);
          if (seg.link) {
            ctx.save();
            ctx.strokeStyle = onDarkBubble ? color : pal.line2;
            ctx.globalAlpha = onDarkBubble ? 0.55 : 1;
            ctx.lineWidth = 1;
            ctx.beginPath();
            ctx.moveTo(cx, ly + 2);
            ctx.lineTo(cx + seg.w, ly + 2);
            ctx.stroke();
            ctx.restore();
          }
          if (seg.strike) {
            ctx.save();
            ctx.strokeStyle = isBold ? boldColor : color;
            ctx.globalAlpha = 0.6;
            ctx.lineWidth = 1;
            const sy = Math.round(ly - fontSize * 0.34);
            ctx.beginPath();
            ctx.moveTo(cx, sy);
            ctx.lineTo(cx + seg.w, sy);
            ctx.stroke();
            ctx.restore();
          }
          cx += seg.w;
        }
      }
    }
  }

  const SVG_IMG_CACHE_MAX = 32;
  const svgImageCache = new Map();

  function probeSvgImageClean(img) {
    try {
      const probe = document.createElement("canvas");
      probe.width = 2;
      probe.height = 2;
      const pCtx = probe.getContext?.("2d");
      if (!pCtx || typeof pCtx.drawImage !== "function") return true;
      pCtx.drawImage(img, 0, 0, 2, 2);
      if (typeof probe.toDataURL === "function") {
        probe.toDataURL("image/png");
      } else if (typeof pCtx.getImageData === "function") {
        pCtx.getImageData(0, 0, 1, 1);
      }
      return true;
    } catch {
      return false;
    }
  }

  function loadSafeSvgImage(dataUrl, timeoutMs = 2500) {
    const cached = svgImageCache.get(dataUrl);
    if (cached) return Promise.resolve(cached);
    if (typeof Image !== "function") return Promise.resolve(null);
    return new Promise((resolve) => {
      let settled = false;
      const img = new Image();
      const finish = (val) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        img.onload = null;
        img.onerror = null;
        resolve(val);
      };
      const timer = setTimeout(() => finish(null), timeoutMs);
      img.onload = () => {
        const nw = Number(img.naturalWidth ?? img.width ?? 0);
        const nh = Number(img.naturalHeight ?? img.height ?? 0);
        if (nw <= 0 || nh <= 0 || !probeSvgImageClean(img)) {
          finish(null);
          return;
        }
        if (svgImageCache.size >= SVG_IMG_CACHE_MAX) {
          const oldest = svgImageCache.keys().next().value;
          if (oldest !== undefined) svgImageCache.delete(oldest);
        }
        svgImageCache.set(dataUrl, img);
        finish(img);
      };
      img.onerror = () => finish(null);
      try {
        img.src = dataUrl;
      } catch {
        finish(null);
      }
    });
  }

  function drawSvgFallbackCanvas(ctx, x, y, w, h, title, pal) {
    ctx.save();
    fillRoundRect(ctx, x, y, w, h, 8, pal.bg2);
    strokeRoundRect(ctx, x, y, w, h, 8, pal.line, 1);

    const cx = Math.round(x + w / 2);
    const cy = Math.round(y + h / 2);
    ctx.strokeStyle = pal.fg3;
    ctx.lineWidth = 1.4;
    frameRect(ctx, cx - 14, cy - 20, 28, 20, 1, pal.fg3);
    ctx.beginPath();
    ctx.moveTo(cx - 9, cy - 5);
    ctx.lineTo(cx - 3, cy - 11);
    ctx.lineTo(cx + 2, cy - 7);
    ctx.lineTo(cx + 9, cy - 15);
    ctx.stroke();

    ctx.fillStyle = pal.fg2;
    ctx.font = `500 11.5px ${pal.bodyFont}`;
    ctx.textAlign = "center";
    ctx.textBaseline = "alphabetic";
    const lbl = title ? `${tr("rv.svgChart", "SVG 图表")} · ${title}` : tr("rv.svgChart", "SVG 图表");
    const clipped = lbl.length > 42 ? lbl.slice(0, 42) + "…" : lbl;
    ctx.fillText(clipped, cx, cy + 16);
    ctx.restore();
  }

  function layoutAiBlocksCanvas(mCtx, blocks, startY, availW, indentX, model, pal) {
    const ops = [];
    let y = startY;
    const bodyFs = 14.5;
    const bodyLh = 25.5;

    for (let bi = 0; bi < blocks.length; bi++) {
      const b = blocks[bi];
      const nextType = blocks[bi + 1]?.type;

      if (b.type === "hr") {
        ops.push({ kind: "hr", xOff: indentX, availW, y: y + 8 });
        y += 18;
      } else if (b.type === "heading") {
        if (bi > 0) y += (b.level === 1 ? 14 : (b.level === 2 ? 12 : 10));
        const fs = b.level === 1 ? 20 : (b.level === 2 ? 17.5 : (b.level === 3 ? 15.5 : 14.5));
        const lh = Math.round(fs * 1.38);
        const lines = layoutInlineLines(mCtx, b.text, availW, fs, pal, model.sanitize, 700);
        const h = lines.length * lh;
        ops.push({ kind: "heading", rid: b.rid, level: b.level, xOff: indentX, availW, y, fs, lh, h, lines });
        y += h + 10;
      } else if (b.type === "paragraph") {
        const lines = layoutInlineLines(mCtx, b.text, availW, bodyFs, pal, model.sanitize, 400);
        const h = lines.length * bodyLh;
        ops.push({ kind: "paragraph", rid: b.rid, xOff: indentX, availW, y, fs: bodyFs, lh: bodyLh, h, lines });
        y += h + (nextType === "metrics" ? 12 : 14);
      } else if (b.type === "quote") {
        const qFs = 13.5;
        const qLh = 22;
        const lines = layoutInlineLines(mCtx, b.text, Math.max(40, availW - 32), qFs, pal, model.sanitize, 400);
        const h = lines.length * qLh + 24;
        ops.push({ kind: "quote", rid: b.rid, xOff: indentX, availW, y, fs: qFs, lh: qLh, h, lines });
        y += h + 14;
      } else if (b.type === "callout") {
        const headLh = 19;
        const lh = 22;
        const headTxt = b.extra ? `${calloutLabel(b.kind)} · ${plainInlineText(b.extra, model.sanitize)}` : calloutLabel(b.kind);
        const headLines = layoutInlineLines(mCtx, headTxt, Math.max(40, availW - 36), 12, pal, false, 700);
        const headH = Math.max(headLh, headLines.length * headLh);
        const lines = b.text ? layoutInlineLines(mCtx, b.text, Math.max(40, availW - 36), 13.5, pal, model.sanitize, 400) : [];
        const h = 12 + headH + (lines.length ? 4 + lines.length * lh + 12 : 12);
        ops.push({ kind: "callout", rid: b.rid, xOff: indentX, availW, y, calloutKind: b.kind, headTxt, headLines, headLh, headH, lh, h, lines });
        y += h + 16;
      } else if (b.type === "details") {
        const sumText = b.summary || tr("common.expandDetails", "展开详情");
        const headLh = 20;
        const headLines = layoutInlineLines(mCtx, sumText, Math.max(40, availW - 20), 13.5, pal, model.sanitize, 650);
        const headH = Math.max(20, headLines.length * headLh);
        const bodyTop = y + headH + 8;
        const hasChildren = Array.isArray(b.blocks) && b.blocks.length > 0;
        let childOps = [];
        let bodyH = 0;
        if (hasChildren) {
          const childLayout = layoutAiBlocksCanvas(mCtx, b.blocks, bodyTop + 2, Math.max(80, availW - 18), indentX + 18, model, pal);
          childOps = childLayout.ops;
          bodyH = Math.max(12, childLayout.endY - bodyTop - 10);
        }
        const totalH = headH + (hasChildren ? bodyH + 10 : 4);
        ops.push({
          kind: "details",
          rid: b.rid,
          xOff: indentX,
          availW,
          y,
          headLh,
          headH,
          headLines,
          bodyY: bodyTop,
          bodyH,
          children: childOps,
          h: totalH,
        });
        y += totalH + 14;
      } else if (b.type === "svg") {
        const prep = sanitizeAndThemeSvg(b.raw, pal, model.sanitize);
        const pad = 12;
        const maxDrawW = Math.max(80, availW - pad * 2);
        let drawW = Math.min(maxDrawW, 360);
        let drawH = 88;
        if (prep) {
          const ratio = Math.min(1, maxDrawW / prep.vbW, 420 / prep.vbH);
          drawW = Math.max(48, Math.round(prep.vbW * ratio));
          drawH = Math.max(48, Math.round(prep.vbH * ratio));
        }
        const boxH = drawH + pad * 2;
        ops.push({
          kind: "svg",
          rid: b.rid,
          xOff: indentX,
          availW,
          y,
          pad,
          drawW,
          drawH,
          h: boxH,
          prepared: prep,
          title: prep?.title || "",
        });
        y += boxH + 16;
      } else if (b.type === "image" || b.type === "attach") {
        const label = b.type === "image"
          ? b.names.map((nm) => tr("share.imageChip", "图片 · {name}", { name: model.sanitize ? "•••" : nm })).join(" · ")
          : tr("share.attachChip", "附件 · {n} 个文件", { n: b.count });
        ops.push({ kind: "chip", rid: b.rid, xOff: indentX, availW, y, label, h: 28 });
        y += 36;
      } else if (b.type === "metrics") {
        const mOp = layoutMetricsBlockCanvas(mCtx, b, availW, indentX, y, model, pal);
        ops.push(mOp);
        y += mOp.h + 16;
      } else if (b.type === "steps") {
        const stepLayouts = b.items.map((st) => {
          const titleTokens = tokenizeInline(st.title, model.sanitize, { bold: true, italic: false, strike: false, link: false });
          const stepTokens = st.note
            ? [...titleTokens, { kind: "text", text: "：" }, ...tokenizeInline(st.note, model.sanitize)]
            : titleTokens;
          const lines = layoutInlineTokens(mCtx, stepTokens, Math.max(40, availW - 26), 13.5, pal, 400);
          const bh = Math.max(22, lines.length * 21);
          return { rid: st.rid, status: st.status, lines, h: bh };
        });
        let totalH = 0;
        for (let si = 0; si < stepLayouts.length; si++) {
          totalH += stepLayouts[si].h + (si < stepLayouts.length - 1 ? 10 : 0);
        }
        ops.push({ kind: "steps", xOff: indentX, availW, y, steps: stepLayouts, h: totalH });
        y += totalH + 14;
      } else if (b.type === "list") {
        const textIndent = b.ordered ? 24 : 20;
        const listItems = b.items.map((it) => {
          const lines = layoutInlineLines(mCtx, it.text, Math.max(40, availW - textIndent), bodyFs, pal, model.sanitize, 400);
          const ih = Math.max(bodyLh, lines.length * bodyLh);
          return { rid: it.rid, marker: it.marker, lines, h: ih };
        });
        let totalH = 0;
        for (let li = 0; li < listItems.length; li++) {
          totalH += listItems[li].h + (li < listItems.length - 1 ? 8 : 0);
        }
        ops.push({ kind: "list", ordered: !!b.ordered, textIndent, xOff: indentX, availW, y, fs: bodyFs, lh: bodyLh, items: listItems, h: totalH });
        y += totalH + 17;
      } else if (b.type === "code") {
        const codeFont = `400 12px ${pal.monoFont}`;
        const codeMaxW = Math.max(60, availW - 56);
        const hlLines = tokenizeCodeBlock(b.lines.map((ln) => ln.text), b.lang);
        const wrappedLines = b.lines.map((ln, idx) => {
          const safeToks = sanitizeCodeTokens(ln.text, hlLines[idx], model.sanitize, "[•••]");
          const sub = wrapCodeTokenLine(mCtx, safeToks, codeMaxW, codeFont);
          return { rid: ln.rid, lnNum: idx + 1, subLines: sub, h: Math.max(20.5, sub.length * 20.5) };
        });
        let bodyH = 13;
        for (const wl of wrappedLines) bodyH += wl.h;
        if (b.omittedLines > 0) bodyH += 22;
        const boxH = 34 + bodyH + 13;
        ops.push({
          kind: "code",
          rid: b.rid,
          xOff: indentX,
          availW,
          y,
          lang: model.sanitize && isSensitiveInlineCode(b.lang) ? "code · •••" : b.lang,
          lines: wrappedLines,
          omittedLines: b.omittedLines,
          h: boxH,
        });
        y += boxH + 16;
      } else if (b.type === "table") {
        const fs = 12;
        const aligns = Array.isArray(b.aligns) ? b.aligns : b.headers.map(() => "left");
        const colPads = computeTableColPads(b.headers.length, aligns);
        const colWidths = computeTableColWidths(mCtx, b.headers, b.rows, availW, pal, model.sanitize, aligns);
        const headLineH = 18;
        const bodyLineH = 19;
        const headWrapped = b.headers.map((h, ci) => (
          layoutInlineLines(mCtx, h || "", Math.max(24, colWidths[ci] - colPads[ci].total), fs, pal, model.sanitize, 600)
        ));
        const maxHeadLines = Math.max(1, ...headWrapped.map((c) => c.length));
        const headH = Math.max(34, maxHeadLines * headLineH + 14);
        const bodyRows = b.rows.map((row) => {
          const cellWrapped = b.headers.map((_, ci) => (
            layoutInlineLines(mCtx, row.cells[ci] || "", Math.max(24, colWidths[ci] - colPads[ci].total), fs, pal, model.sanitize, 400)
          ));
          const maxLines = Math.max(1, ...cellWrapped.map((c) => c.length));
          return { rid: row.rid, cells: cellWrapped, h: Math.max(34, maxLines * bodyLineH + 14) };
        });
        let totalH = headH;
        for (const r of bodyRows) totalH += r.h;
        ops.push({
          kind: "table",
          rid: b.rid,
          xOff: indentX,
          availW,
          y,
          fs,
          headers: headWrapped,
          colWidths,
          colPads,
          aligns,
          headLineH,
          bodyLineH,
          headH,
          rows: bodyRows,
          h: totalH,
        });
        y += totalH + 16;
      }
    }
    return { ops, endY: y };
  }

  function layoutCardCanvas(mCtx, model, pal) {
    const preset = CARD_WIDTH_PRESETS[model.widthMode === "wide" ? "wide" : "standard"];
    const bm = getBezelMetrics(!!pal.isDark);
    const cardW = preset.width;
    const padX = bm.bezel + bm.contentPadX;
    const innerW = cardW - padX * 2;
    const outerPadX = OUTER_PAD_X;
    const outerPadY = OUTER_PAD_Y;
    const shortMode = model.shortMode !== undefined ? !!model.shortMode : isShortExcerptModel(model);
    const hasUser = model.hasUser !== undefined ? !!model.hasUser : model.messages.some((m) => m.role === "user");
    const ops = [];
    let y = bm.bezel + bm.contentPadTop;

    if (model.showEyebrow) {
      ops.push({ kind: "masthead", y });
      y += shortMode ? 52 : 63;
    }

    if (shortMode) {
      const m = model.messages[0];
      const fs = 20.5;
      const lh = 36;
      const quoteMeasure = Math.round(innerW * 0.84);
      const laidBlocks = [];
      let quoteTextH = 0;
      for (let bi = 0; bi < m.blocks.length; bi++) {
        const b = m.blocks[bi];
        const lines = layoutInlineLines(mCtx, b.text, quoteMeasure, fs, pal, model.sanitize, 500);
        const h = Math.max(lh, lines.length * lh);
        laidBlocks.push({ rid: b.rid, lines, h, offsetY: quoteTextH });
        quoteTextH += h + (bi < m.blocks.length - 1 ? 16 : 0);
      }
      let topBreath = model.showEyebrow ? 52 : 44;
      let botBreath = model.showStamp ? 56 : 48;
      const accentRuleH = 22;
      const bylineH = 30;
      const footerReserve = (model.showStamp ? 78 : 0) + 24;
      const naturalH = y + topBreath + accentRuleH + quoteTextH + bylineH + botBreath + footerReserve;
      const minShortH = model.showEyebrow && model.showStamp ? 420 : 340;
      if (naturalH < minShortH) {
        const extra = minShortH - naturalH;
        const addTop = Math.floor(extra * 0.46);
        topBreath += addTop;
        botBreath += extra - addTop;
      }
      ops.push({
        kind: "pullquote",
        y: y + topBreath,
        blocks: laidBlocks,
        fs,
        lh,
        quoteTextH,
        accentRuleH,
        bylineH,
        measure: quoteMeasure,
      });
      y += topBreath + accentRuleH + quoteTextH + bylineH + botBreath;
    } else {
      let prevRole = "";
      for (let mi = 0; mi < model.messages.length; mi++) {
        const m = model.messages[mi];
        if (mi > 0 && prevRole === "collie" && m.role === "user") {
          ops.push({ kind: "turn-sep", y: y + 2 });
          y += 18;
        } else if (mi > 0 && prevRole === m.role) {
          const sepTime = model.hideTime ? "" : String(m.time || "").trim();
          if (m.role === "collie") y += 12;
          ops.push({ kind: "msg-sep", y: y + (sepTime ? 8 : 4), time: sepTime });
          y += sepTime ? 26 : 18;
        }

        if (m.role === "user") {
          const badgeColW = EDITORIAL_Q_BADGE_COL;
          const textW = innerW - EDITORIAL_Q_PAD_X * 2 - badgeColW;
          const fs = 14.5;
          const lh = EDITORIAL_Q_LINE_H;
          const laidBlocks = [];
          let totalTextH = 0;
          for (let bi = 0; bi < m.blocks.length; bi++) {
            const b = m.blocks[bi];
            const txt = b.type === "attach" ? formatUserAttachLabel(b) : b.text;
            const lines = layoutInlineLines(mCtx, txt, textW, fs, pal, model.sanitize, 400);
            const h = Math.max(lh, lines.length * lh);
            laidBlocks.push({ rid: b.rid, lines, h, offsetY: totalTextH });
            totalTextH += h + (bi < m.blocks.length - 1 ? EDITORIAL_Q_BLOCK_GAP : 0);
          }
          const contentH = Math.max(24, totalTextH);
          const blockH = contentH + EDITORIAL_Q_PAD_Y * 2;
          ops.push({
            kind: "editorial-q",
            y,
            badgeColW,
            textW,
            fs,
            lh,
            blocks: laidBlocks,
            contentH,
            h: blockH,
          });
          y += blockH + 22;
        } else {
          if (prevRole !== "collie") {
            const bylineTag = model.isSelectionExcerpt
              ? tr("share.selBadge", "精选摘录")
              : (hasUser ? tr("share.aTag", "答") : "");
            ops.push({ kind: "broadsheet-byline", y, showAnswerTag: hasUser, bylineTag });
            y += 39;
          }
          const laid = layoutAiBlocksCanvas(mCtx, m.blocks, y, innerW, 0, model, pal);
          for (const subOp of laid.ops) ops.push(subOp);
          y = laid.endY + 4;
        }
        prevRole = m.role;
      }
      y += 2;
    }

    if (model.showStamp) {
      ops.push({ kind: "colophon", y });
      y += 71;
    }

    const cardH = Math.ceil(y + bm.contentPadBot + bm.bezel);
    const totalW = cardW + outerPadX * 2;
    const totalH = cardH + outerPadY * 2;
    const scale = pickSafeExportScale(totalW, totalH);
    return {
      cardW, cardH, padX, innerW,
      outerPad: outerPadX, outerPadX, outerPadY,
      bezel: bm.bezel, cardR: bm.cardR, innerR: bm.innerR, contentPadX: bm.contentPadX,
      totalW, totalH, scale, shortMode, ops,
    };
  }

