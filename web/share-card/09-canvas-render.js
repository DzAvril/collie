  function renderShareCanvas(model, palOverride = null) {
    if (!model) return null;
    const pal = palOverride || resolvePalette();
    const g = pal.glass || buildGlassTheme(pal);
    const scratch = document.createElement("canvas");
    const mCtx = scratch.getContext("2d");
    const layout = layoutCardCanvas(mCtx, model, pal);

    const cv = document.createElement("canvas");
    cv.width = Math.round(layout.totalW * layout.scale);
    cv.height = Math.round(layout.totalH * layout.scale);
    const ctx = cv.getContext("2d");
    ctx.scale(layout.scale, layout.scale);

    const { cardW, cardH, padX, innerW, outerPadX, outerPadY, totalW, totalH, ops } = layout;
    const cardX = outerPadX;
    const cardY = outerPadY;
    const baseX = cardX + padX;

    // Layer 1: Compact 24px quiet low-chroma studio backdrop + card-hugging micro-glow pools
    drawGlassBackdrop(ctx, totalW, totalH, pal, { x: cardX, y: cardY, w: cardW, h: cardH });

    // Layer 2: v3 Thick-Bezel Liquid Glass Slab (13px dark / 9px melted-seam light) + Inner Frosted Reading Pane
    drawV3GlassCard(ctx, totalW, totalH, cardX, cardY, cardW, cardH, pal, layout.scale);

    const redacted = model.redactedIds;
    const pendingSvgTasks = [];
    const ruleStrong = pal.ruleStrong || pal.fg;
    const ruleMid = pal.ruleMid || pal.fg3;
    const hlPal = pal.hl || HL_PALETTES[pal.isDark ? "dark" : "light"];

    const clipToWidth = (str, maxW) => {
      if (measureTextWidth(ctx, str) <= maxW) return str;
      const chars = Array.from(str);
      let acc = "";
      for (const ch of chars) {
        if (measureTextWidth(ctx, acc + ch + "…") > maxW) break;
        acc += ch;
      }
      return (acc || chars[0] || "") + "…";
    };

    const paintOps = (opList) => {
      for (const op of opList) {
        const oy = Math.round(cardY + op.y);
        const x0 = Math.round(baseX + (op.xOff || 0));
        const blockW = Math.round(op.availW || innerW);

        if (op.kind === "masthead") {
          // Deduplicated header: clean `# Topic` on left + subtle frosted meta pill on right
          const headerH = 30;
          const topicCenterY = oy + headerH / 2 + 0.5;
          const metaStr = String(model.eyebrowMeta || "");
          let metaPillW = 0;

          if (metaStr) {
            ctx.font = `400 11px ${pal.monoFont}`;
            const metaW = measureTextWidth(ctx, metaStr);
            const metaPillH = 26;
            metaPillW = Math.ceil(metaW + 22);
            const metaPillX = x0 + innerW - metaPillW;
            const metaPillY = oy + (headerH - metaPillH) / 2;
            drawMetaPill(ctx, metaPillX, metaPillY, metaPillW, metaPillH, pal);
            ctx.font = `400 11px ${pal.monoFont}`;
            ctx.fillStyle = pal.fg2;
            ctx.textAlign = "center";
            ctx.textBaseline = "middle";
            ctx.fillText(metaStr, metaPillX + metaPillW / 2, metaPillY + metaPillH / 2 + 0.5);
          }

          ctx.textAlign = "left";
          ctx.textBaseline = "middle";
          ctx.font = `700 15.5px ${pal.monoFont}`;
          ctx.fillStyle = pal.fg3;
          ctx.fillText("#", x0, topicCenterY);
          const hashW = measureTextWidth(ctx, "#");

          const topicX = x0 + hashW + 7;
          const maxTopicW = Math.max(80, innerW - (hashW + 7) - (metaPillW ? metaPillW + 16 : 0));
          if (redacted.has("topic")) {
            drawRedactedBlockCanvas(ctx, topicX, oy + 5, Math.min(220, maxTopicW), 20, pal, 6);
          } else {
            ctx.font = `700 15.5px ${pal.bodyFont}`;
            ctx.fillStyle = pal.fg;
            const topicTokens = tokenizeInline(model.topic, model.sanitize);
            const safeTopic = topicTokens.map((t) => (t.kind === "masked" ? "[•••]" : t.text)).join("");
            ctx.fillText(clipToWidth(safeTopic, maxTopicW), topicX, topicCenterY);
          }
          ctx.textBaseline = "alphabetic";

          drawGlassDivider(ctx, x0, oy + headerH + 15, innerW, pal);
        } else if (op.kind === "pullquote") {
          fillRoundRect(ctx, x0, oy, 28, 2, 1, pal.paw || pal.accent);

          const textStartTop = oy + op.accentRuleH;
          for (const blk of op.blocks) {
            const by = Math.round(textStartTop + blk.offsetY);
            if (redacted.has(blk.rid)) {
              drawRedactedBlockCanvas(ctx, x0, by, op.measure, blk.h, pal, 6);
            } else {
              paintInlineLines(ctx, blk.lines, x0, by + 18, op.lh, op.fs, pal.fg, pal, false, 500);
            }
          }

          const attrY = Math.round(textStartTop + op.quoteTextH + 22);
          hRule(ctx, x0, attrY - 4, 14, 1, pal.fg3);
          ctx.textAlign = "left";
          ctx.textBaseline = "alphabetic";
          ctx.font = `600 12px ${pal.bodyFont}`;
          ctx.fillStyle = pal.fg2;
          ctx.fillText(model.assistantName, x0 + 21, attrY);
          if (model.isSelectionExcerpt) {
            const nameW = measureTextWidth(ctx, model.assistantName);
            ctx.font = `400 11px ${pal.monoFont}`;
            ctx.fillStyle = pal.fg3;
            ctx.fillText("·", Math.round(x0 + 21 + nameW + 7), attrY);
            ctx.font = `500 11px ${pal.bodyFont}`;
            ctx.fillText(tr("share.selBadge", "精选摘录"), Math.round(x0 + 21 + nameW + 17), attrY);
          }
        } else if (op.kind === "turn-sep") {
          drawGlassDivider(ctx, x0, oy, innerW, pal);
        } else if (op.kind === "msg-sep") {
          const inset = 10;
          if (op.time) {
            ctx.save();
            ctx.font = `400 11px ${pal.monoFont}`;
            const tw = measureTextWidth(ctx, op.time);
            const gap = 10;
            const segW = Math.max(16, Math.floor((innerW - inset * 2 - tw - gap * 2) / 2));
            ctx.globalAlpha = 0.78;
            drawGlassDivider(ctx, x0 + inset, oy, segW, pal);
            drawGlassDivider(ctx, x0 + innerW - inset - segW, oy, segW, pal);
            ctx.globalAlpha = 0.76;
            ctx.fillStyle = pal.fg3;
            ctx.textBaseline = "middle";
            ctx.textAlign = "center";
            ctx.fillText(op.time, Math.round(x0 + innerW / 2), oy);
            ctx.restore();
          } else {
            ctx.save();
            ctx.globalAlpha = 0.72;
            drawGlassDivider(ctx, x0 + inset, oy, innerW - inset * 2, pal);
            ctx.restore();
          }
        } else if (op.kind === "editorial-q") {
          // Frosted inset glass question well (radius 14px) with crisp outer hairline & subtle inner specular edges
          ctx.save();
          roundRectPath(ctx, x0, oy, innerW, op.h, 14);
          ctx.fillStyle = makeLinearGrad(ctx, x0, oy, x0, oy + op.h, [[0, g.qBgTop], [1, g.qBgBot]], g.qBgTop);
          ctx.fill();
          ctx.restore();

          ctx.save();
          roundRectPath(ctx, x0 + 0.45, oy + 0.45, innerW - 0.9, op.h - 0.9, 13.55);
          ctx.strokeStyle = g.qBorder;
          ctx.lineWidth = 0.95;
          ctx.stroke();
          ctx.restore();

          // Inner top & bottom refraction rim highlights
          ctx.save();
          ctx.beginPath();
          rectSubpath(ctx, x0 - 1, oy - 1, innerW + 2, 20);
          ctx.clip();
          roundRectPath(ctx, x0 + 1.1, oy + 1.1, innerW - 2.2, op.h - 2.2, 12.9);
          ctx.strokeStyle = makeLinearGrad(ctx, 0, oy + 1, 0, oy + 18, [[0, g.qInnerTop], [1, "rgba(255,255,255,0)"]], g.qInnerTop);
          ctx.lineWidth = 1.05;
          ctx.stroke();
          ctx.restore();

          ctx.save();
          ctx.beginPath();
          rectSubpath(ctx, x0 - 1, oy + op.h - 16, innerW + 2, 17);
          ctx.clip();
          roundRectPath(ctx, x0 + 1.1, oy + 1.1, innerW - 2.2, op.h - 2.2, 12.9);
          ctx.strokeStyle = makeLinearGrad(ctx, 0, oy + op.h - 1, 0, oy + op.h - 15, [[0, g.qInnerBot], [1, "rgba(255,255,255,0)"]], g.qInnerBot);
          ctx.lineWidth = 0.95;
          ctx.stroke();
          ctx.restore();

          // Micro-rounded `问` seal (22px, radius 7px)
          const boxSz = 22;
          const bx = x0 + EDITORIAL_Q_PAD_X;
          const by0 = oy + EDITORIAL_Q_PAD_Y + 1;
          fillRoundRect(ctx, bx, by0, boxSz, boxSz, 7, g.qSealBg);
          strokeRoundRect(ctx, bx, by0, boxSz, boxSz, 7, g.qSealBorder, 1);
          ctx.textAlign = "center";
          ctx.textBaseline = "middle";
          ctx.font = `700 11.5px ${pal.bodyFont}`;
          ctx.fillStyle = g.qSealFg;
          ctx.fillText(tr("share.qSeal", "问"), bx + boxSz / 2, by0 + boxSz / 2 + 0.5);
          ctx.textAlign = "left";
          ctx.textBaseline = "alphabetic";

          const tx = bx + op.badgeColW;
          for (const blk of op.blocks) {
            const by = Math.round(oy + EDITORIAL_Q_PAD_Y + blk.offsetY);
            if (redacted.has(blk.rid)) {
              drawRedactedBlockCanvas(ctx, tx, by, op.textW, blk.h, pal, 6);
            } else {
              paintInlineLines(ctx, blk.lines, tx, by + 17.5, op.lh, op.fs, pal.fg, pal, false, 400);
            }
          }
        } else if (op.kind === "broadsheet-byline") {
          // 26px frosted glass Collie avatar tile with top specular arc
          const sz = 26;
          fillRoundRect(ctx, x0, oy, sz, sz, 8.5, g.avatarBg);
          strokeRoundRect(ctx, x0, oy, sz, sz, 8.5, g.avatarBorder, 1);
          ctx.save();
          ctx.beginPath();
          rectSubpath(ctx, x0, oy, sz, 10);
          ctx.clip();
          roundRectPath(ctx, x0 + 1.1, oy + 1.1, sz - 2.2, sz - 2.2, 7.4);
          ctx.strokeStyle = makeLinearGrad(ctx, 0, oy + 1, 0, oy + 9, [[0, g.avatarTopSpec], [1, "rgba(255,255,255,0)"]], g.avatarTopSpec);
          ctx.lineWidth = 1;
          ctx.stroke();
          ctx.restore();
          drawCollieMarkCanvas(ctx, x0 + 3.5, oy + 3.5, 19, pal.fg, 3.0);

          const midY = oy + sz / 2 + 0.5;
          ctx.textAlign = "left";
          ctx.textBaseline = "middle";
          ctx.font = `700 14px ${pal.bodyFont}`;
          ctx.fillStyle = pal.fg;
          ctx.fillText(model.assistantName, x0 + sz + 10, midY);

          const bylineTag = op.bylineTag !== undefined ? op.bylineTag : (op.showAnswerTag ? tr("share.aTag", "答") : "");
          if (bylineTag) {
            const nameW = measureTextWidth(ctx, model.assistantName);
            ctx.font = `400 12px ${pal.monoFont}`;
            ctx.fillStyle = pal.fg3;
            ctx.fillText("·", Math.round(x0 + sz + 10 + nameW + 6), midY);
            ctx.font = `400 12px ${pal.bodyFont}`;
            ctx.fillText(bylineTag, Math.round(x0 + sz + 10 + nameW + 17), midY);
          }
          ctx.textBaseline = "alphabetic";
        } else if (op.kind === "hr") {
          drawGlassDivider(ctx, x0, oy, blockW, pal);
        } else if (op.kind === "heading") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 6);
          } else {
            paintInlineLines(ctx, op.lines, x0, oy + Math.round(op.fs * 0.92), op.lh, op.fs, pal.fg, pal, false, 700);
          }
        } else if (op.kind === "paragraph") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 6);
          } else {
            paintInlineLines(ctx, op.lines, x0, oy + 17.5, op.lh, op.fs || 14.5, pal.fg, pal, false, 400);
          }
        } else if (op.kind === "quote") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 11);
          } else {
            ctx.save();
            roundRectPath(ctx, x0, oy, blockW, op.h, 11);
            ctx.fillStyle = g.quoteBg;
            ctx.fill();
            ctx.clip();
            vRule(ctx, x0, oy, op.h, 3, ruleMid);
            ctx.restore();
            strokeRoundRect(ctx, x0, oy, blockW, op.h, 11, g.quoteBorder, 1);
            paintInlineLines(ctx, op.lines, x0 + 16, oy + 24, op.lh, op.fs || 13.5, pal.fg2, pal, false, 400, {
              codeBg: pal.isDark ? "rgba(255,255,255,0.09)" : "rgba(255,255,255,0.82)",
            });
          }
        } else if (op.kind === "callout") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 11);
          } else {
            const ck = String(op.calloutKind || "NOTE").toUpperCase();
            const cs = g.calloutStyles[ck] || g.calloutStyles.NOTE;
            const barColor = ck === "CAUTION" ? pal.danger
              : (ck === "TIP" ? pal.ok
                : (ck === "WARNING" ? pal.attn : pal.fg2));
            ctx.save();
            roundRectPath(ctx, x0, oy, blockW, op.h, 11);
            ctx.fillStyle = cs.bg;
            ctx.fill();
            ctx.clip();
            vRule(ctx, x0, oy, op.h, 3, barColor);
            ctx.restore();
            strokeRoundRect(ctx, x0, oy, blockW, op.h, 11, cs.border, 1);

            paintInlineLines(ctx, op.headLines, x0 + 16, oy + 24, op.headLh, 12, barColor, pal, false, 700, {
              codeBg: cs.codeBg,
              codeBorder: cs.codeBorder,
            });
            if (op.lines.length) {
              paintInlineLines(ctx, op.lines, x0 + 16, oy + 12 + op.headH + 19.5, op.lh, 13.5, pal.fg2, pal, false, 400, {
                codeBg: cs.codeBg,
                codeBorder: cs.codeBorder,
                codeFg: pal.fg,
              });
            }
          }
        } else if (op.kind === "details") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 6);
          } else {
            ctx.save();
            ctx.strokeStyle = pal.fg2;
            ctx.lineWidth = 1.6;
            ctx.lineCap = "round";
            ctx.lineJoin = "round";
            ctx.beginPath();
            ctx.moveTo(x0 + 3, oy + 8);
            ctx.lineTo(x0 + 6, oy + 12);
            ctx.lineTo(x0 + 10, oy + 8);
            ctx.stroke();
            ctx.restore();

            paintInlineLines(ctx, op.headLines, x0 + 18, oy + 14, op.headLh, 13.5, pal.fg, pal, false, 650);

            if (op.children && op.children.length) {
              vRule(ctx, x0 + 6, cardY + op.bodyY, Math.max(10, op.bodyH), 1, pal.line2);
              paintOps(op.children);
            }
          }
        } else if (op.kind === "svg") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, blockW, op.h, pal, 11);
          } else if (!op.prepared) {
            drawSvgFallbackCanvas(ctx, x0, oy, blockW, op.h, op.title, pal);
          } else {
            const bgColor = op.prepared.lightCanvas ? "#f4f4f2" : g.tableBg;
            fillRoundRect(ctx, x0, oy, blockW, op.h, 11, bgColor);
            strokeRoundRect(ctx, x0, oy, blockW, op.h, 11, g.tableBorder, 1);

            const dx = x0 + Math.round((blockW - op.drawW) / 2);
            const dy = oy + op.pad;
            const dataUrl = svgToDataUrl(op.prepared.toCanvasXml(op.drawW, op.drawH, layout.scale));
            const cachedImg = svgImageCache.get(dataUrl);
            if (cachedImg && typeof ctx.drawImage === "function") {
              try {
                ctx.drawImage(cachedImg, dx, dy, op.drawW, op.drawH);
              } catch {
                drawSvgFallbackCanvas(ctx, x0, oy, blockW, op.h, op.title, pal);
              }
            } else if (typeof Image === "function" && typeof ctx.drawImage === "function") {
              pendingSvgTasks.push(
                loadSafeSvgImage(dataUrl).then((img) => {
                  if (!img) {
                    drawSvgFallbackCanvas(ctx, x0, oy, blockW, op.h, op.title, pal);
                    return;
                  }
                  try {
                    ctx.drawImage(img, dx, dy, op.drawW, op.drawH);
                  } catch {
                    drawSvgFallbackCanvas(ctx, x0, oy, blockW, op.h, op.title, pal);
                  }
                })
              );
            } else {
              drawSvgFallbackCanvas(ctx, x0, oy, blockW, op.h, op.title, pal);
            }
          }
        } else if (op.kind === "chip") {
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy, Math.min(200, blockW), op.h, pal, 6);
          } else {
            ctx.font = `400 12px ${pal.bodyFont}`;
            const cw = Math.round(Math.min(blockW, measureTextWidth(ctx, op.label) + 22));
            fillRoundRect(ctx, x0, oy, cw, op.h, 7, g.quoteBg);
            strokeRoundRect(ctx, x0, oy, cw, op.h, 7, g.quoteBorder, 1);
            ctx.fillStyle = pal.fg2;
            ctx.textAlign = "left";
            ctx.textBaseline = "alphabetic";
            ctx.fillText(op.label, x0 + 11, oy + 18);
          }
        } else if (op.kind === "metrics") {
          drawGlassDivider(ctx, x0, oy, blockW, pal);
          if (redacted.has(op.rid)) {
            drawRedactedBlockCanvas(ctx, x0, oy + 10, blockW, Math.max(24, op.h - 18), pal, 6);
          } else {
            const colW = blockW / op.cols;
            ctx.textAlign = "left";
            ctx.textBaseline = "alphabetic";
            for (const row of op.rows) {
              const ry = Math.round(oy + row.offsetY);
              for (const cell of row.cells) {
                const cx = x0 + cell.xOff;
                if (cell.col > 0) {
                  vRule(ctx, x0 + cell.col * colW, ry + row.dividerTop, Math.max(12, row.dividerBottom - row.dividerTop), 1, g.dividerColor);
                }
                ctx.font = `500 ${METRIC_LABEL_FS}px ${pal.bodyFont}`;
                ctx.fillStyle = pal.fg3;
                for (let li = 0; li < cell.labelLines.length; li++) {
                  ctx.fillText(cell.labelLines[li], cx, Math.round(ry + cell.labelY + li * METRIC_LABEL_LH));
                }
                ctx.font = `700 ${cell.valueSize}px ${pal.bodyFont}`;
                ctx.fillStyle = pal.fg;
                for (let vi = 0; vi < cell.valueLines.length; vi++) {
                  ctx.fillText(cell.valueLines[vi], cx, Math.round(ry + cell.valueY + vi * cell.valueLineH));
                }
                if (cell.deltaLines.length > 0) {
                  ctx.font = `500 ${METRIC_DELTA_FS}px ${pal.bodyFont}`;
                  ctx.fillStyle = cell.tone === "pos"
                    ? pal.ok
                    : (cell.tone === "warn" ? pal.attn : (cell.tone === "neg" ? pal.danger : pal.fg3));
                  for (let di = 0; di < cell.deltaLines.length; di++) {
                    ctx.fillText(cell.deltaLines[di], cx, Math.round(ry + cell.deltaY + di * METRIC_DELTA_LH));
                  }
                }
              }
              if (row.sepY !== null) {
                drawGlassDivider(ctx, x0, oy + row.sepY, blockW, pal);
              }
            }
          }
          drawGlassDivider(ctx, x0, oy + op.h, blockW, pal);
        } else if (op.kind === "steps") {
          let sy = oy;
          op.steps.forEach((sl, idx) => {
            if (idx < op.steps.length - 1) {
              vRule(ctx, x0 + 7, sy + 18, Math.max(4, sl.h - 4), 1, pal.line2);
            }
            const nx = x0;
            const ny = sy + 3;
            if (sl.status === "done") {
              fillRoundRect(ctx, nx, ny, 14, 14, 7, ruleStrong);
              ctx.strokeStyle = pal.cardBg;
              ctx.lineWidth = 1.6;
              ctx.lineCap = "round";
              ctx.lineJoin = "round";
              ctx.beginPath();
              ctx.moveTo(nx + 3.5, ny + 7);
              ctx.lineTo(nx + 6, ny + 9.5);
              ctx.lineTo(nx + 10.5, ny + 4.5);
              ctx.stroke();
              ctx.lineWidth = 1;
            } else if (sl.status === "error") {
              fillRoundRect(ctx, nx, ny, 14, 14, 7, pal.danger);
              ctx.fillStyle = "#ffffff";
              ctx.font = `700 9.5px ${pal.bodyFont}`;
              ctx.textAlign = "center";
              ctx.textBaseline = "middle";
              ctx.fillText("!", nx + 7, ny + 7);
              ctx.textAlign = "left";
              ctx.textBaseline = "alphabetic";
            } else {
              fillRoundRect(ctx, nx, ny, 14, 14, 7, pal.cardBg);
              strokeRoundRect(ctx, nx, ny, 14, 14, 7, sl.status === "active" ? pal.attn : pal.line2, 1.5);
              if (sl.status === "active") {
                fillRoundRect(ctx, nx + 4, ny + 4, 6, 6, 3, pal.attn);
              }
            }
            if (redacted.has(sl.rid)) {
              drawRedactedBlockCanvas(ctx, x0 + 24, sy, blockW - 24, sl.h, pal, 6);
            } else {
              paintInlineLines(ctx, sl.lines, x0 + 24, sy + 15, 21, 13.5, pal.fg2, pal, false, 400, { boldColor: pal.fg });
            }
            sy += sl.h + 10;
          });
        } else if (op.kind === "list") {
          let ly = oy;
          for (const it of op.items) {
            if (it.marker === "•") {
              ctx.save();
              ctx.beginPath();
              ctx.arc(x0 + 6, ly + 12.5, 2.3, 0, Math.PI * 2);
              ctx.fillStyle = pal.paw || pal.fg3;
              ctx.globalAlpha = pal.isDark ? 0.88 : 0.82;
              ctx.fill();
              ctx.restore();
            } else if (it.marker === "☑" || it.marker === "☐") {
              const bx = x0 + 1;
              const by = ly + 6;
              if (it.marker === "☑") {
                fillRoundRect(ctx, bx, by, 10, 10, 3, ruleStrong);
                ctx.strokeStyle = pal.cardBg;
                ctx.lineWidth = 1.4;
                ctx.beginPath();
                ctx.moveTo(bx + 2, by + 5);
                ctx.lineTo(bx + 4.2, by + 7.2);
                ctx.lineTo(bx + 8, by + 2.8);
                ctx.stroke();
                ctx.lineWidth = 1;
              } else {
                strokeRoundRect(ctx, bx, by, 10, 10, 3, pal.line2, 1);
              }
            } else {
              ctx.font = `500 12px ${pal.monoFont}`;
              ctx.fillStyle = pal.fg3;
              ctx.textAlign = "right";
              ctx.textBaseline = "alphabetic";
              ctx.fillText(it.marker, x0 + 16, ly + 17.5);
              ctx.textAlign = "left";
            }
            if (redacted.has(it.rid)) {
              drawRedactedBlockCanvas(ctx, x0 + op.textIndent, ly, blockW - op.textIndent, it.h, pal, 6);
            } else {
              paintInlineLines(ctx, it.lines, x0 + op.textIndent, ly + 17.5, op.lh || 25.5, op.fs || 14.5, pal.fg, pal, false, 400);
            }
            ly += it.h + 8;
          }
        } else if (op.kind === "code") {
          // High-contrast frosted code card (radius 12px, 34px header, top specular rim, rounded language tag)
          ctx.save();
          roundRectPath(ctx, x0, oy, blockW, op.h, 12);
          ctx.fillStyle = g.codeBg;
          ctx.fill();
          ctx.clip();
          ctx.fillStyle = g.codeHead;
          ctx.fillRect(x0, oy, blockW, 34);
          hRule(ctx, x0, oy + 34, blockW, 1, g.codeHeadLine);
          ctx.restore();

          strokeRoundRect(ctx, x0, oy, blockW, op.h, 12, g.codeBorder, 1);
          ctx.save();
          ctx.beginPath();
          rectSubpath(ctx, x0, oy, blockW, 14);
          ctx.clip();
          roundRectPath(ctx, x0 + 1.1, oy + 1.1, blockW - 2.2, op.h - 2.2, 10.9);
          ctx.strokeStyle = makeLinearGrad(ctx, 0, oy + 1, 0, oy + 13, [[0, g.codeHeadSpec], [1, g.cardGlass.ringEnd || "rgba(255,255,255,0)"]], g.codeHeadSpec);
          ctx.lineWidth = 1;
          ctx.stroke();
          ctx.restore();

          // Rounded language tag pill (clamped strictly inside code header with ellipsis truncation)
          ctx.save();
          ctx.font = `700 10.5px ${pal.monoFont}`;
          const rawLang = String(op.lang || "code");
          const maxLangPillW = Math.max(0, blockW - 24);
          const maxLangTextW = Math.max(0, maxLangPillW - 14);
          const langLabel = maxLangTextW > 0 ? clipToWidth(rawLang, maxLangTextW) : "";
          const langW = langLabel ? measureTextWidth(ctx, langLabel) : 0;
          const langPillW = Math.min(maxLangPillW, Math.ceil(langW + 14));
          if (langPillW > 0 && langLabel) {
            const langPillH = 20;
            const langPillX = x0 + 12;
            const langPillY = oy + (34 - langPillH) / 2;
            fillRoundRect(ctx, langPillX, langPillY, langPillW, langPillH, 6, g.codeLangBg);
            strokeRoundRect(ctx, langPillX, langPillY, langPillW, langPillH, 6, g.codeLangBorder, 1);
            ctx.fillStyle = pal.fg2;
            ctx.textAlign = "center";
            ctx.textBaseline = "middle";
            ctx.fillText(langLabel, langPillX + langPillW / 2, langPillY + langPillH / 2 + 0.5);
          }
          ctx.restore();

          const codeFont = `400 12px ${pal.monoFont}`;
          ctx.textBaseline = "alphabetic";
          let cy = oy + 34 + 13 + 14;
          for (const wl of op.lines) {
            if (redacted.has(wl.rid)) {
              drawRedactedBlockCanvas(ctx, x0 + 12, cy - 13, blockW - 24, wl.h, pal, 5);
            } else {
              ctx.font = `400 11px ${pal.monoFont}`;
              ctx.fillStyle = pal.codeLn;
              ctx.textAlign = "right";
              ctx.fillText(String(wl.lnNum), x0 + 34, cy);
              ctx.textAlign = "left";
              ctx.font = codeFont;
              wl.subLines.forEach((sub, si) => {
                const subY = cy + si * 20.5;
                let tx = x0 + 46 + (sub.indentW || 0);
                for (const seg of sub.segs) {
                  if (seg.cls === "masked") {
                    fillRoundRect(ctx, tx, subY - 12, Math.max(26, seg.w + 4), 16, 3.5, pal.redactBg);
                    ctx.fillStyle = pal.redactFg;
                    ctx.fillText(seg.text, tx + 2, subY);
                    tx += Math.max(26, seg.w + 4);
                  } else {
                    ctx.fillStyle = (seg.cls && hlPal[seg.cls]) ? hlPal[seg.cls] : pal.codeFg;
                    ctx.fillText(seg.text, tx, subY);
                    tx += seg.w;
                  }
                }
              });
            }
            cy += wl.h;
          }
          if (op.omittedLines > 0) {
            ctx.font = `400 11px ${pal.monoFont}`;
            ctx.fillStyle = pal.fg3;
            ctx.textAlign = "left";
            ctx.fillText(tr("share.moreLines", "… 其余 {n} 行已省略", { n: op.omittedLines }), x0 + 14, cy + 2);
          }
        } else if (op.kind === "table") {
          const top = oy;
          ctx.save();
          roundRectPath(ctx, x0, top, blockW, op.h, 11);
          ctx.fillStyle = g.tableBg;
          ctx.fill();
          ctx.clip();
          ctx.fillStyle = g.tableHeadBg;
          ctx.fillRect(x0, top, blockW, op.headH);

          let colX = x0;
          op.headers.forEach((hLines, ci) => {
            const cw = op.colWidths[ci];
            const pad = op.colPads ? op.colPads[ci] : { left: 12, right: 12, total: 24 };
            paintInlineLines(ctx, hLines, colX + pad.left, top + 22, op.headLineH, op.fs || 12, pal.fg2, pal, false, 600, {
              codeBg: pal.isDark ? "rgba(255,255,255,0.09)" : "rgba(255,255,255,0.82)",
              align: op.aligns[ci],
              maxW: Math.max(24, cw - pad.total),
            });
            colX += cw;
          });

          hRule(ctx, x0, top + op.headH, blockW, 1, g.tableBorder);

          let ry = top + op.headH;
          op.rows.forEach((row, ri) => {
            if (ri > 0) hRule(ctx, x0, ry, blockW, 1, g.dividerColor);
            if (redacted.has(row.rid)) {
              drawRedactedBlockCanvas(ctx, x0 + 6, ry + 4, blockW - 12, row.h - 8, pal, 5);
            } else {
              let cx = x0;
              row.cells.forEach((cLines, ci) => {
                const cw = op.colWidths[ci];
                const pad = op.colPads ? op.colPads[ci] : { left: 12, right: 12, total: 24 };
                paintInlineLines(ctx, cLines, cx + pad.left, ry + 22, op.bodyLineH, op.fs || 12, pal.fg, pal, false, 400, {
                  align: op.aligns[ci],
                  maxW: Math.max(24, cw - pad.total),
                });
                cx += cw;
              });
            }
            ry += row.h;
          });
          ctx.restore();
          strokeRoundRect(ctx, x0, top, blockW, op.h, 11, g.tableBorder, 1);
        } else if (op.kind === "colophon") {
          // Layer 5: De-shelled unified footer (40px notched circular Collie emblem + bare 2-line copy | repo link + light-glass QR)
          drawGlassDivider(ctx, x0, oy, innerW, pal);

          const fy = oy + 17;
          const qrOuterSz = COLOPHON_QR_SIZE;
          const qrGap = 14;
          const qrX = x0 + innerW - qrOuterSz;
          const qrY = fy;
          const midY = fy + qrOuterSz / 2;
          const textRight = qrX - qrGap;

          // Right: Repo URL + scan hint + translucent light-glass-bezel QR
          drawGlassBezelQr(ctx, totalW, totalH, qrX, qrY, qrOuterSz, REPO_URL, pal, layout.scale);

          ctx.textBaseline = "alphabetic";
          ctx.textAlign = "right";
          ctx.font = `500 11.5px ${pal.monoFont}`;
          ctx.fillStyle = pal.fg2;
          const urlW = measureTextWidth(ctx, REPO_DISPLAY);
          ctx.fillText(REPO_DISPLAY, textRight, midY - 3.5);
          ctx.font = `400 11px ${pal.bodyFont}`;
          ctx.fillStyle = pal.fg3;
          const hintStr = tr("share.brandUrlHint", "扫码查看开源项目");
          const hintW = measureTextWidth(ctx, hintStr);
          ctx.fillText(hintStr, textRight, midY + 13.5);

          // Left: De-shelled 40px circular Collie emblem (even-odd notched around coat-harmonious paw) + 2-line brand copy
          const embSz = COLOPHON_EMBLEM_SIZE;
          const embX = x0;
          const embY = fy + (qrOuterSz - embSz) / 2;
          const embCx = embX + embSz / 2;
          const embCy = embY + embSz / 2;
          const pawCx = embX + 35.5;
          const pawCy = embY + 34.5;
          const pawNotchR = 8.4;

          const embClipPad = Math.max(24, Math.ceil(20 / Math.min(1, layout.scale || 1)));
          ctx.save();
          ctx.beginPath();
          rectSubpath(ctx, embX - embClipPad, embY - embClipPad, embSz + embClipPad * 2, embSz + embClipPad * 2);
          ctx.moveTo(pawCx + pawNotchR, pawCy);
          ctx.arc(pawCx, pawCy, pawNotchR, 0, Math.PI * 2);
          ctx.clip("evenodd");

          // Subtle grounding shadow rendered in physical pixel coordinates (scales 1:1 with layout.scale, zero double-fill inside translucent disc)
          drawExteriorShadows(
            ctx, totalW, totalH, embX, embY, embSz, embSz, embSz / 2,
            [{ oy: 2, blur: 7, color: g.emblem.shadow }],
            layout.scale
          );

          // Single-pass circular frosted emblem disc + outer hairline + directional inner specular rim
          ctx.beginPath();
          ctx.arc(embCx, embCy, embSz / 2, 0, Math.PI * 2);
          ctx.fillStyle = makeLinearGrad(ctx, embX, embY, embX + embSz, embY + embSz, [[0, g.emblem.bgTop], [1, g.emblem.bgBot]], g.emblem.bgTop);
          ctx.fill();
          ctx.strokeStyle = g.emblem.border;
          ctx.lineWidth = 1.0;
          ctx.stroke();

          ctx.beginPath();
          ctx.arc(embCx, embCy, embSz / 2 - 1.1, 0, Math.PI * 2);
          ctx.strokeStyle = makeLinearGrad(ctx, embX, embY, embX + embSz, embY + embSz, g.emblem.innerSpec, g.emblem.innerSpec[0][1]);
          ctx.lineWidth = 1.0;
          ctx.stroke();

          drawCollieMarkCanvas(ctx, embX + 6.5, embY + 6.5, 27, pal.fg, 2.75);
          ctx.restore(); // end paw notch clip

          // Coat-harmonious small paw seated cleanly in the notched lower-right corner (forest-green only on border-collie)
          drawColliePawCanvas(ctx, pawCx - 6.6, pawCy - 6.6, 13.2, pal.paw || pal.ok);

          // Bare two-line brand copy sitting directly on the frosted footer surface (zero capsule shell)
          const ftTextX = embX + embSz + 14;
          const maxCopyW = Math.max(96, textRight - Math.max(urlW, hintW) - 18 - ftTextX);
          const brandTitle = tr("share.brandTitle", "Collie · 你的个人 Super Agent");
          const brandSub = tr("share.brandSub", "开源 · 本地优先");
          let titleFs = 13.5;
          ctx.font = `700 ${titleFs}px ${pal.bodyFont}`;
          while (titleFs > 10.5 && measureTextWidth(ctx, brandTitle) > maxCopyW) {
            titleFs -= 0.5;
            ctx.font = `700 ${titleFs}px ${pal.bodyFont}`;
          }
          ctx.textAlign = "left";
          ctx.textBaseline = "alphabetic";
          ctx.fillStyle = pal.fg;
          ctx.fillText(clipToWidth(brandTitle, maxCopyW), ftTextX, midY - 3.5);
          ctx.font = `400 11.5px ${pal.bodyFont}`;
          ctx.fillStyle = pal.fg3;
          ctx.fillText(clipToWidth(brandSub, maxCopyW), ftTextX, midY + 13.5);
        }
      }
    };

    paintOps(ops);

    const ready = pendingSvgTasks.length ? Promise.all(pendingSvgTasks).then(() => undefined) : null;
    return { canvas: cv, width: cv.width, height: cv.height, scale: layout.scale, ready };
  }

  function dataUrlToBlob(dataUrl) {
    const parts = String(dataUrl || "").split(",");
    if (parts.length < 2) return null;
    const bin = atob(parts[1]);
    const buf = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) buf[i] = bin.charCodeAt(i);
    return new Blob([buf], { type: "image/png" });
  }

  function canvasToPngBlob(cv) {
    return new Promise((resolve, reject) => {
      if (!cv) { reject(new Error("no canvas")); return; }
      if (typeof cv.toBlob === "function") {
        cv.toBlob((blob) => {
          if (blob) { resolve(blob); return; }
          try {
            const fb = typeof cv.toDataURL === "function" ? dataUrlToBlob(cv.toDataURL("image/png")) : null;
            if (fb) resolve(fb);
            else reject(new Error("empty png blob"));
          } catch (err) { reject(err); }
        }, "image/png");
      } else if (typeof cv.toDataURL === "function") {
        try {
          const fb = dataUrlToBlob(cv.toDataURL("image/png"));
          if (fb) resolve(fb);
          else reject(new Error("empty png data url"));
        } catch (err) { reject(err); }
      } else {
        reject(new Error("canvas export unsupported"));
      }
    });
  }

