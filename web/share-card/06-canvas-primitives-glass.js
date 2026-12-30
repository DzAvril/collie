  /* ──────────────────────────────────────────────────────────────────────────
     6. Pure Frontend Canvas 2D Engine (v3 Thick-Bezel Liquid Glass HD Card)
     ────────────────────────────────────────────────────────────────────────── */
  const CARD_WIDTH_PRESETS = {
    standard: { width: 760, padX: 42 }, // innerW = 676px (dark: 13+29, light: 9+33)
    wide: { width: 920, padX: 42 },     // innerW = 836px (dark: 13+29, light: 9+33)
  };
  const OUTER_PAD_X = 24;
  const OUTER_PAD_Y = 24;
  const CARD_R = CARD_R_DARK;
  const BROADSHEET_W = CARD_WIDTH_PRESETS.standard.width;
  const BROADSHEET_PAD_X = CARD_WIDTH_PRESETS.standard.padX;
  const BROADSHEET_INNER_W = BROADSHEET_W - BROADSHEET_PAD_X * 2;
  const EDITORIAL_Q_PAD_X = 16;
  const EDITORIAL_Q_PAD_Y = 13;
  const EDITORIAL_Q_BADGE_COL = 30;
  const EDITORIAL_Q_LINE_H = 24;
  const EDITORIAL_Q_BLOCK_GAP = 8;
  const COLOPHON_QR_SIZE = 54;
  const COLOPHON_EMBLEM_SIZE = 40;

  function pickSafeExportScale(totalW, totalH) {
    const w = Math.max(1, Number(totalW) || 1);
    const h = Math.max(1, Number(totalH) || 1);
    const fits = (s) => s > 0 && Math.round(w * s) * Math.round(h * s) <= SAFARI_MAX_CANVAS_AREA;
    for (const s of [3, 2, 1]) {
      if (fits(s)) return s;
    }
    let s = Math.floor(Math.sqrt(SAFARI_MAX_CANVAS_AREA / (w * h)) * 100) / 100;
    while (s > 0.05 && !fits(s)) {
      s = Math.floor((s - 0.01) * 100) / 100;
    }
    if (fits(s)) return s;
    return Math.max(0.01, Math.sqrt(SAFARI_MAX_CANVAS_AREA / (w * h)) * 0.99);
  }

  function hRule(ctx, x, y, w, thickness, color) {
    const t = Math.max(1, Math.round(Number(thickness) || 1));
    ctx.fillStyle = color;
    ctx.fillRect(Math.round(x), Math.round(y), Math.round(w), t);
  }

  function vRule(ctx, x, y, h, thickness, color) {
    const t = Math.max(1, Math.round(Number(thickness) || 1));
    ctx.fillStyle = color;
    ctx.fillRect(Math.round(x), Math.round(y), t, Math.round(h));
  }

  function frameRect(ctx, x, y, w, h, thickness, color) {
    const t = Math.max(1, Math.round(Number(thickness) || 1));
    const rx = Math.round(x);
    const ry = Math.round(y);
    const rw = Math.round(w);
    const rh = Math.round(h);
    hRule(ctx, rx, ry, rw, t, color);
    hRule(ctx, rx, ry + rh - t, rw, t, color);
    vRule(ctx, rx, ry, rh, t, color);
    vRule(ctx, rx + rw - t, ry, rh, t, color);
  }

  function roundRectPath(ctx, x, y, w, h, r) {
    let tl, tr, br, bl;
    if (Array.isArray(r)) {
      tl = Math.max(0, Number(r[0]) || 0);
      tr = Math.max(0, Number(r[1] ?? r[0]) || 0);
      br = Math.max(0, Number(r[2] ?? r[0]) || 0);
      bl = Math.max(0, Number(r[3] ?? r[1] ?? r[0]) || 0);
    } else {
      tl = tr = br = bl = Math.max(0, Number(r) || 0);
    }
    const f = Math.min(
      1,
      tl + tr > 0 ? w / (tl + tr) : 1,
      bl + br > 0 ? w / (bl + br) : 1,
      tl + bl > 0 ? h / (tl + bl) : 1,
      tr + br > 0 ? h / (tr + br) : 1,
    );
    tl *= f;
    tr *= f;
    br *= f;
    bl *= f;
    ctx.beginPath();
    ctx.moveTo(x + tl, y);
    if (typeof ctx.arcTo === "function") {
      ctx.arcTo(x + w, y, x + w, y + h, tr);
      ctx.arcTo(x + w, y + h, x, y + h, br);
      ctx.arcTo(x, y + h, x, y, bl);
      ctx.arcTo(x, y, x + w, y, tl);
    } else if (typeof ctx.quadraticCurveTo === "function") {
      ctx.lineTo(x + w - tr, y);
      ctx.quadraticCurveTo(x + w, y, x + w, y + tr);
      ctx.lineTo(x + w, y + h - br);
      ctx.quadraticCurveTo(x + w, y + h, x + w - br, y + h);
      ctx.lineTo(x + bl, y + h);
      ctx.quadraticCurveTo(x, y + h, x, y + h - bl);
      ctx.lineTo(x, y + tl);
      ctx.quadraticCurveTo(x, y, x + tl, y);
    } else {
      ctx.lineTo(x + w, y);
      ctx.lineTo(x + w, y + h);
      ctx.lineTo(x, y + h);
    }
    ctx.closePath();
  }

  function fillRoundRect(ctx, x, y, w, h, r, fill) {
    roundRectPath(ctx, Math.round(x), Math.round(y), Math.round(w), Math.round(h), r);
    ctx.fillStyle = fill;
    ctx.fill();
  }

  function strokeRoundRect(ctx, x, y, w, h, r, stroke, lineW = 1) {
    const lw = Math.max(1, Number(lineW) || 1);
    const inset = lw / 2;
    const rx = Math.round(x) + inset;
    const ry = Math.round(y) + inset;
    const rw = Math.max(1, Math.round(w) - lw);
    const rh = Math.max(1, Math.round(h) - lw);
    const rr = Array.isArray(r)
      ? r.map((v) => Math.max(0, (Number(v) || 0) - inset))
      : Math.max(0, (Number(r) || 0) - inset);
    roundRectPath(ctx, rx, ry, rw, rh, rr);
    ctx.strokeStyle = stroke;
    ctx.lineWidth = lw;
    ctx.stroke();
  }

  function drawCollieMarkCanvas(ctx, x, y, size, color, strokeW = 2.7) {
    ctx.save();
    ctx.translate(x, y);
    const s = size / 64;
    ctx.scale(s, s);
    ctx.strokeStyle = color;
    ctx.fillStyle = color;
    ctx.lineWidth = strokeW;
    ctx.lineCap = "round";
    ctx.lineJoin = "round";
    if (typeof Path2D === "function") {
      for (const d of COLLIE_MARK_PATHS) ctx.stroke(new Path2D(d));
    } else {
      ctx.beginPath();
      ctx.moveTo(10, 32);
      ctx.lineTo(28, 24);
      ctx.lineTo(38, 10);
      ctx.lineTo(46, 22);
      ctx.lineTo(52, 42);
      ctx.stroke();
    }
    const eyeR = strokeW >= 2.9 ? 1.8 : 1.65;
    const noseR = strokeW >= 2.9 ? 2.1 : 1.95;
    ctx.beginPath(); ctx.arc(30.6, 26.2, eyeR, 0, Math.PI * 2); ctx.fill();
    ctx.beginPath(); ctx.arc(10, 31.6, noseR, 0, Math.PI * 2); ctx.fill();
    ctx.restore();
  }

  function drawColliePawCanvas(ctx, x, y, size, color) {
    ctx.save();
    ctx.translate(x, y);
    const s = size / 24;
    ctx.scale(s, s);
    ctx.fillStyle = color;
    if (typeof ctx.rotate === "function") {
      ctx.translate(12, 12);
      ctx.rotate((-16 * Math.PI) / 180);
      ctx.translate(-12, -12);
    }
    for (const [cx, cy, rx, ry, deg] of COLLIE_PAW_TOES) {
      ctx.beginPath();
      if (typeof ctx.ellipse === "function") {
        ctx.ellipse(cx, cy, rx, ry, (deg * Math.PI) / 180, 0, Math.PI * 2);
      } else {
        ctx.arc(cx, cy, (rx + ry) / 2, 0, Math.PI * 2);
      }
      ctx.fill();
    }
    if (typeof Path2D === "function") {
      ctx.fill(new Path2D(COLLIE_PAW_PAD_PATH));
    } else {
      ctx.beginPath();
      ctx.moveTo(12, 11.5);
      if (typeof ctx.bezierCurveTo === "function") {
        ctx.bezierCurveTo(14.6, 11.5, 17.3, 13.9, 17.6, 16.6);
        ctx.bezierCurveTo(17.85, 18.7, 16.35, 20.2, 14.2, 20.2);
        ctx.lineTo(9.8, 20.2);
        ctx.bezierCurveTo(7.65, 20.2, 6.15, 18.7, 6.4, 16.6);
        ctx.bezierCurveTo(6.7, 13.9, 9.4, 11.5, 12, 11.5);
      } else {
        ctx.arc(12, 16, 4.6, 0, Math.PI * 2);
      }
      ctx.closePath();
      ctx.fill();
    }
    ctx.restore();
  }

  function makeLinearGrad(ctx, x0, y0, x1, y1, stops, fallback = "transparent") {
    if (typeof ctx.createLinearGradient !== "function") return fallback || (stops[0] && stops[0][1]) || "transparent";
    const g = ctx.createLinearGradient(x0, y0, x1, y1);
    for (const [pos, col] of stops) g.addColorStop(pos, col);
    return g;
  }

  function makeRadialGrad(ctx, x0, y0, r0, x1, y1, r1, stops, fallback = "transparent") {
    if (typeof ctx.createRadialGradient !== "function") return fallback || (stops[0] && stops[0][1]) || "transparent";
    const g = ctx.createRadialGradient(x0, y0, r0, x1, y1, r1);
    for (const [pos, col] of stops) g.addColorStop(pos, col);
    return g;
  }

  function appendRoundRectSubpath(ctx, x, y, w, h, r) {
    const rw = Math.max(0, Number(w) || 0);
    const rh = Math.max(0, Number(h) || 0);
    const rr = Math.max(0, Math.min(Number(r) || 0, rw / 2, rh / 2));
    ctx.moveTo(x + rr, y);
    if (typeof ctx.arcTo === "function") {
      ctx.arcTo(x + rw, y, x + rw, y + rh, rr);
      ctx.arcTo(x + rw, y + rh, x, y + rh, rr);
      ctx.arcTo(x, y + rh, x, y, rr);
      ctx.arcTo(x, y, x + rw, y, rr);
    } else if (typeof ctx.quadraticCurveTo === "function") {
      ctx.lineTo(x + rw - rr, y);
      ctx.quadraticCurveTo(x + rw, y, x + rw, y + rr);
      ctx.lineTo(x + rw, y + rh - rr);
      ctx.quadraticCurveTo(x + rw, y + rh, x + rw - rr, y + rh);
      ctx.lineTo(x + rr, y + rh);
      ctx.quadraticCurveTo(x, y + rh, x, y + rh - rr);
      ctx.lineTo(x, y + rr);
      ctx.quadraticCurveTo(x, y, x + rr, y);
    } else {
      ctx.lineTo(x + rw, y);
      ctx.lineTo(x + rw, y + rh);
      ctx.lineTo(x, y + rh);
    }
    ctx.closePath();
  }

  function rectSubpath(ctx, x, y, w, h) {
    if (typeof ctx.rect === "function") {
      ctx.rect(x, y, w, h);
    } else {
      ctx.moveTo(x, y);
      ctx.lineTo(x + w, y);
      ctx.lineTo(x + w, y + h);
      ctx.lineTo(x, y + h);
      ctx.closePath();
    }
  }

  // Exterior-only whisper shadow rendered in physical pixel coordinates so shadowBlur/shadowOffsetY
  // scale 1:1 with layout.scale across 3x / 2x / 1x Safari step-downs with zero AA seam bleed.
  function drawExteriorShadows(ctx, totalW, totalH, x, y, w, h, r, shadows, scale = 1) {
    if (!Array.isArray(shadows) || !shadows.length) return;
    const sc = Math.max(0.01, Number(scale) || 1);
    const usePhys = typeof ctx.setTransform === "function";
    const k = usePhys ? sc : 1;
    const tw = totalW * k;
    const th = totalH * k;
    const sx = x * k;
    const sy = y * k;
    const sw = w * k;
    const shH = h * k;
    const sr = Math.min(r * k, sw / 2, shH / 2);
    const inset = usePhys ? Math.min(1.5, sw * 0.04, shH * 0.04) : 0;

    for (const sh of shadows) {
      ctx.save();
      if (usePhys) ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.beginPath();
      rectSubpath(ctx, 0, 0, tw, th);
      appendRoundRectSubpath(ctx, sx, sy, sw, shH, sr);
      ctx.clip("evenodd");

      ctx.shadowColor = sh.color;
      ctx.shadowBlur = sh.blur * sc;
      ctx.shadowOffsetX = (sh.ox || 0) * sc;
      ctx.shadowOffsetY = (sh.oy || 0) * sc;
      roundRectPath(ctx, sx + inset, sy + inset, sw - inset * 2, shH - inset * 2, Math.max(0, sr - inset));
      ctx.fillStyle = "rgba(0, 0, 0, 1)";
      ctx.fill();
      ctx.restore();
    }
  }

  /**
   * Pure Canvas 2D v3 Continuous-Meniscus Thick-Bezel Liquid Glass Card Engine:
   *   - Dark mode: 13px smoked-crystal optical bezel (R29 -> R16 concentric) with gleaming TL shoulder,
   *     4-corner coat-derived dispersion, smooth 22-step Fresnel meniscus, and restrained bright inner hairline.
   *   - Light mode: 9px slimmed crystal bezel (R25 -> R16 concentric) with continuous inward luminance melt
   *     into the frosted reading pane and zero dark inner groove (no acrylic-case double-border look).
   */
  function drawV3GlassCard(ctx, totalW, totalH, cardX, cardY, cardW, cardH, pal, scale = 1) {
    const g = pal.glass || buildGlassTheme(pal);
    const bg = g.bezelGlass;
    const isDark = !!pal.isDark;
    const bezel = g.bezel || (isDark ? BEZEL_DARK : BEZEL_LIGHT);
    const cardR = g.cardR || (isDark ? CARD_R_DARK : CARD_R_LIGHT);
    const innerR = g.innerR || INNER_R;
    const inX = cardX + bezel;
    const inY = cardY + bezel;
    const inW = cardW - bezel * 2;
    const inH = cardH - bezel * 2;

    // 1. Compact grounding exterior shadows (physical-pixel even-odd clipped)
    drawExteriorShadows(ctx, totalW, totalH, cardX, cardY, cardW, cardH, cardR, bg.shadows, scale);

    // 1b. Subtle glass-transmitted caustic light hugging just outside bottom-right edge
    ctx.save();
    ctx.beginPath();
    rectSubpath(ctx, 0, 0, totalW, totalH);
    appendRoundRectSubpath(ctx, cardX, cardY, cardW, cardH, cardR);
    ctx.clip("evenodd");
    ctx.save();
    ctx.translate(cardX + cardW * 0.72, cardY + cardH + 2);
    ctx.scale(1, 0.24);
    ctx.fillStyle = makeRadialGrad(ctx, 0, 0, 0, 0, 0, cardW * 0.30, bg.outerCausticStops, "transparent");
    ctx.fillRect(-cardW * 0.32, -cardW * 0.32, cardW * 0.64, cardW * 0.64);
    ctx.restore();
    ctx.restore();

    // 2. THICK CONTINUOUS-MENISCUS LIQUID GLASS BEZEL (strictly clipped to outer-minus-inner annulus)
    ctx.save();
    ctx.beginPath();
    appendRoundRectSubpath(ctx, cardX, cardY, cardW, cardH, cardR);
    appendRoundRectSubpath(ctx, inX, inY, inW, inH, innerR);
    ctx.clip("evenodd");

    // 2a. Clear translucent optical glass base
    ctx.fillStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, bg.baseGrad, bg.baseGrad[0][1]);
    ctx.fillRect(cardX, cardY, cardW, cardH);

    // 2b. Amplified coat-derived internal optical dispersion inside the curved edge
    for (const c of bg.bezelCaustics) {
      const cx = cardX + cardW * c.cxCard;
      const cy = cardY + cardH * c.cyCard;
      const rx = Math.max(1, cardW * c.rxFactor);
      const ry = Math.max(1, cardH * c.ryFactor);
      ctx.save();
      ctx.translate(cx, cy);
      ctx.scale(1, ry / rx);
      ctx.fillStyle = makeRadialGrad(ctx, 0, 0, 0, 0, 0, rx, c.stops, "transparent");
      ctx.fillRect(-rx, -rx, rx * 2, rx * 2);
      ctx.restore();
    }

    // 2c. Continuous smooth Fresnel optical meniscus (zero discrete rail seams)
    const steps = isDark ? 22 : 18;
    const span = Math.max(1, bezel - 1.1);
    const stepW = span / steps;
    for (let i = 0; i < steps; i++) {
      const t = (i + 0.5) / steps; // 0 = outer curved rim, 1 = inner frosted pane
      const d = 0.75 + t * span;
      const lw = stepW * 1.65;

      roundRectPath(ctx, cardX + d, cardY + d, cardW - d * 2, cardH - d * 2, Math.max(0, cardR - d));
      ctx.lineWidth = lw;

      if (!isDark) {
        // Light mode 9px crystal rim: gleaming outer shoulder, delicate cool-glass body, smooth inward melt into frosted pane
        const crown = Math.exp(-Math.pow((t - 0.12) / 0.19, 2));
        const midPhase = Math.max(0, Math.min(1, (t - 0.14) / 0.62));
        const dome = Math.pow(Math.sin(Math.PI * midPhase), 1.8);
        const meltRaw = Math.max(0, Math.min(1, (t - 0.48) / 0.52));
        const melt = meltRaw * meltRaw * (3 - 2 * meltRaw);

        if (dome > 0.02) {
          ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, [
            [0.0, rgbaStr(bg.domeLightRgb, 0.032 * dome)],
            [0.48, rgbaStr(bg.domeRgb, 0.052 * dome)],
            [1.0, rgbaStr(bg.domeWarmRgb, 0.042 * dome)],
          ], rgbaStr(bg.domeRgb, 0.04 * dome));
          ctx.stroke();
        }
        if (crown > 0.02) {
          ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, [
            [0.0, rgbaStr([255, 255, 255], Math.min(0.82, crown * 0.58))],
            [0.28, rgbaStr([248, 252, 255], Math.min(0.50, crown * 0.32))],
            [0.54, rgbaStr([244, 249, 255], Math.min(0.28, crown * 0.15))],
            [0.82, rgbaStr([252, 250, 247], Math.min(0.42, crown * 0.24))],
            [1.0, rgbaStr([255, 255, 255], Math.min(0.62, crown * 0.40))],
          ], rgbaStr([255, 255, 255], crown * 0.35));
          ctx.stroke();
        }
        if (melt > 0.015) {
          ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, [
            [0.0, rgbaStr([255, 255, 255], 0.78 * melt)],
            [0.50, rgbaStr(bg.cardTintRgb, 0.82 * melt)],
            [1.0, rgbaStr(bg.cardTintRgb, 0.76 * melt)],
          ], rgbaStr(bg.cardTintRgb, 0.78 * melt));
          ctx.stroke();
        }
      } else {
        // Dark mode 13px smoked-crystal rim (verbatim v3 optical balance)
        const crown = Math.exp(-Math.pow((t - 0.10) / 0.17, 2));
        const midPhase = Math.max(0, Math.min(1, (t - 0.16) / 0.76));
        const dome = Math.pow(Math.sin(Math.PI * midPhase), 1.7);
        const innerLift = Math.exp(-Math.pow((t - 0.90) / 0.19, 2));

        if (dome > 0.02) {
          ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, [
            [0.0, rgbaStr(bg.domeLightRgb, 0.12 * dome)],
            [0.48, rgbaStr(bg.domeRgb, 0.22 * dome)],
            [1.0, rgbaStr(bg.domeWarmRgb, 0.16 * dome)],
          ], rgbaStr(bg.domeRgb, 0.18 * dome));
          ctx.stroke();
        }
        const hi = crown * 0.32 + innerLift * 0.10;
        if (hi > 0.01) {
          ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, [
            [0.0, rgbaStr(bg.specRgb, Math.min(0.50, crown * 0.36 + innerLift * 0.10))],
            [0.24, rgbaStr(bg.specSoftRgb, Math.min(0.28, crown * 0.18 + innerLift * 0.055))],
            [0.52, rgbaStr(bg.specMidRgb, Math.min(0.14, crown * 0.065 + innerLift * 0.038))],
            [0.80, rgbaStr(bg.specMidRgb, Math.min(0.18, crown * 0.105 + innerLift * 0.052))],
            [1.0, rgbaStr(bg.specTailRgb, Math.min(0.32, crown * 0.21 + innerLift * 0.082))],
          ], rgbaStr(bg.specSoftRgb, hi * 0.5));
          ctx.stroke();
        }
      }
    }

    // 2d. Razor-crisp directional outer specular ridge
    roundRectPath(ctx, cardX + 1.2, cardY + 1.2, cardW - 2.4, cardH - 2.4, Math.max(0, cardR - 1.2));
    ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, bg.outerRidgeGrad, bg.outerRidgeGrad[0][1]);
    ctx.lineWidth = 1.35;
    ctx.stroke();

    // 2e. Silky curved-corner liquid glass specular arcs
    const drawCornerGlint = (cx, cy, spec) => {
      ctx.save();
      roundRectPath(ctx, cardX + spec.d, cardY + spec.d, cardW - spec.d * 2, cardH - spec.d * 2, Math.max(0, cardR - spec.d));
      ctx.strokeStyle = makeRadialGrad(ctx, cx, cy, 0, cx, cy, spec.radius, [
        [0.0, rgbaStr(spec.rgb0, spec.a0)],
        [0.36, rgbaStr(spec.rgb1, spec.a1)],
        [0.74, rgbaStr(spec.rgb1, spec.a1 * 0.22)],
        [1.0, rgbaStr(spec.rgb1, 0)],
      ], rgbaStr(spec.rgb0, spec.a0));
      ctx.lineWidth = spec.lw;
      ctx.stroke();
      ctx.restore();
    };
    const cg = bg.cornerGlints;
    drawCornerGlint(cardX + 12, cardY + 12, cg.tlCore);
    drawCornerGlint(cardX + (isDark ? 20 : 16), cardY + (isDark ? 20 : 16), cg.tlBloom);
    drawCornerGlint(cardX + cardW - 12, cardY + cardH - 12, cg.brCore);
    drawCornerGlint(cardX + cardW - (isDark ? 20 : 16), cardY + cardH - (isDark ? 20 : 16), cg.brBloom);
    drawCornerGlint(cardX + cardW - 12, cardY + 12, cg.trGraze);
    drawCornerGlint(cardX + 12, cardY + cardH - 12, cg.blGraze);

    ctx.restore(); // end glass bezel annulus clip

    // 2f. Outer TIR glass boundary cut-line
    ctx.save();
    roundRectPath(ctx, cardX + 0.45, cardY + 0.45, cardW - 0.9, cardH - 0.9, Math.max(0, cardR - 0.45));
    ctx.strokeStyle = makeLinearGrad(ctx, cardX, cardY, cardX + cardW, cardY + cardH, bg.outerCutGrad, bg.outerCutGrad[0][1]);
    ctx.lineWidth = isDark ? 0.9 : 0.85;
    ctx.stroke();
    ctx.restore();

    // 3. INNER FROSTED READING PANE (R16 concentric inside liquid glass bezel)
    ctx.save();
    roundRectPath(ctx, inX, inY, inW, inH, innerR);
    ctx.fillStyle = makeLinearGrad(ctx, inX, inY, inX + inW * 0.45, inY + inH, bg.paneGrad, pal.cardBg);
    ctx.fill();
    ctx.clip();

    // Smooth inward optical depth feather along top, left & bottom edges
    const fTop = isDark ? 24 : 22;
    ctx.fillStyle = makeLinearGrad(ctx, inX, inY, inX, inY + fTop, bg.paneFeathers.top, "transparent");
    ctx.fillRect(inX, inY, inW, fTop);

    const fLeft = isDark ? 20 : 18;
    ctx.fillStyle = makeLinearGrad(ctx, inX, inY, inX + fLeft, inY, bg.paneFeathers.left, "transparent");
    ctx.fillRect(inX, inY, fLeft, inH);

    const fBot = isDark ? 18 : 16;
    ctx.fillStyle = makeLinearGrad(ctx, inX, inY + inH, inX, inY + inH - fBot, bg.paneFeathers.bottom, "transparent");
    ctx.fillRect(inX, inY + inH - fBot, inW, fBot);
    ctx.restore();

    // 4. INNER SEAM: Dark keeps restrained optical hairline; Light uses multi-pass Gaussian melt (zero inner box line!)
    ctx.save();
    if (bg.innerRecessStroke) {
      roundRectPath(ctx, inX - 0.35, inY - 0.35, inW + 0.7, inH + 0.7, innerR + 0.35);
      ctx.strokeStyle = bg.innerRecessStroke;
      ctx.lineWidth = 0.7;
      ctx.stroke();
    }
    if (Array.isArray(bg.innerFeatherPasses) && bg.innerFeatherPasses.length) {
      const meltRgb = bg.cardTintRgb || [255, 255, 255];
      for (const pass of bg.innerFeatherPasses) {
        roundRectPath(ctx, inX, inY, inW, inH, innerR);
        ctx.strokeStyle = rgbaStr(meltRgb, pass.alpha);
        ctx.lineWidth = pass.lw;
        ctx.stroke();
      }
    } else if (bg.innerFeatherGrad && bg.innerFeatherWidth > 0) {
      roundRectPath(ctx, inX, inY, inW, inH, innerR);
      ctx.strokeStyle = makeLinearGrad(ctx, inX, inY, inX + inW, inY + inH, bg.innerFeatherGrad, bg.innerFeatherGrad[0][1]);
      ctx.lineWidth = bg.innerFeatherWidth;
      ctx.stroke();
    }
    if (bg.innerHairlineGrad && bg.innerHairlineWidth > 0) {
      roundRectPath(ctx, inX + 0.45, inY + 0.45, inW - 0.9, inH - 0.9, Math.max(0, innerR - 0.45));
      ctx.strokeStyle = makeLinearGrad(ctx, inX, inY, inX + inW, inY + inH, bg.innerHairlineGrad, bg.innerHairlineGrad[0][1]);
      ctx.lineWidth = bg.innerHairlineWidth;
      ctx.stroke();
    }
    ctx.restore();
  }

  function drawMetaPill(ctx, x, y, w, h, pal) {
    const g = pal.glass || buildGlassTheme(pal);
    const mp = g.metaPill;
    const r = h / 2;
    ctx.save();
    roundRectPath(ctx, x, y, w, h, r);
    ctx.fillStyle = makeLinearGrad(ctx, x, y, x, y + h, [[0, mp.bgTop], [1, mp.bgBot]], mp.bgTop);
    ctx.fill();
    ctx.restore();

    strokeRoundRect(ctx, x, y, w, h, r, mp.border, 0.95);

    ctx.save();
    ctx.beginPath();
    rectSubpath(ctx, x, y, w, h * 0.5);
    ctx.clip();
    roundRectPath(ctx, x + 1, y + 1, w - 2, h - 2, Math.max(0, r - 1));
    ctx.strokeStyle = makeLinearGrad(ctx, 0, y + 1, 0, y + h * 0.5, [[0, mp.topSpec], [1, "rgba(255, 255, 255, 0)"]], mp.topSpec);
    ctx.lineWidth = 0.9;
    ctx.stroke();
    ctx.restore();
  }

  /**
   * Retained reusable surface primitive for lightweight frosted glass elements.
   */
  function drawLiquidGlassSurface(ctx, totalW, totalH, x, y, w, h, r, spec, opts = {}) {
    if (!spec) return;
    const rr = Math.min(r, w / 2, h / 2);
    const scale = opts.scale || 1;
    const ringEnd = spec.ringEnd || "rgba(255, 255, 255, 0)";

    if (spec.shadows && spec.shadows.length) {
      drawExteriorShadows(ctx, totalW, totalH, x, y, w, h, rr, spec.shadows, scale);
    }

    ctx.save();
    roundRectPath(ctx, x, y, w, h, rr);
    ctx.fillStyle = makeLinearGrad(ctx, x, y, x, y + h, spec.fill, spec.fill[0]?.[1]);
    ctx.fill();
    ctx.restore();

    if (spec.border) {
      strokeRoundRect(ctx, x, y, w, h, rr, spec.border, 0.95);
    } else if (spec.outerContourTop) {
      ctx.save();
      roundRectPath(ctx, x + 0.45, y + 0.45, w - 0.9, h - 0.9, Math.max(0, rr - 0.45));
      ctx.strokeStyle = makeLinearGrad(ctx, x, y, x, y + h, [
        [0.0, spec.outerContourTop],
        [1.0, spec.outerContourBot || spec.outerContourTop],
      ], spec.outerContourTop);
      ctx.lineWidth = 0.95;
      ctx.stroke();
      ctx.restore();
    }

    if (spec.innerSpec) {
      ctx.save();
      roundRectPath(ctx, x + 1.0, y + 1.0, w - 2.0, h - 2.0, Math.max(0, rr - 1.0));
      ctx.strokeStyle = makeLinearGrad(ctx, x, y, x + w, y + h, spec.innerSpec, spec.innerSpec[0]?.[1] || ringEnd);
      ctx.lineWidth = opts.ringWidth || 0.95;
      ctx.stroke();
      ctx.restore();
    }
  }

  function drawGlassBackdrop(ctx, totalW, totalH, pal, cardBox = null) {
    const g = pal.glass || buildGlassTheme(pal);
    const cx0 = cardBox ? cardBox.x : OUTER_PAD_X;
    const cy0 = cardBox ? cardBox.y : OUTER_PAD_Y;
    const cw = cardBox ? cardBox.w : Math.max(1, totalW - OUTER_PAD_X * 2);
    const ch = cardBox ? cardBox.h : Math.max(1, totalH - OUTER_PAD_Y * 2);

    ctx.fillStyle = makeLinearGrad(ctx, 0, 0, totalW, totalH, g.backdropStops, pal.stageBg || pal.cardBg);
    ctx.fillRect(0, 0, totalW, totalH);

    // Tight card-hugging ambient micro-glow pools feeding the liquid glass edge refraction
    for (const orb of g.orbs) {
      const ox = cx0 + cw * orb.cxCard;
      const oy = cy0 + ch * orb.cyCard;
      const rx = Math.max(1, cw * orb.rxFactor);
      const ry = Math.max(1, ch * orb.ryFactor);
      ctx.save();
      ctx.translate(ox, oy);
      ctx.scale(1, ry / rx);
      ctx.fillStyle = makeRadialGrad(ctx, 0, 0, 0, 0, 0, rx, orb.stops, "transparent");
      ctx.fillRect(-rx, -rx, rx * 2, rx * 2);
      ctx.restore();
    }

    // Soft daylight top-left ambient lift hugging just outside TL edge in light mode
    if (!pal.isDark && g.daylightLift) {
      ctx.save();
      ctx.translate(cx0 + cw * 0.20, cy0 + 2);
      ctx.scale(1, 0.34);
      ctx.fillStyle = makeRadialGrad(ctx, 0, 0, 0, 0, 0, cw * 0.29, g.daylightLift.stops, "transparent");
      ctx.fillRect(-cw * 0.31, -cw * 0.31, cw * 0.62, cw * 0.62);
      ctx.restore();
    }
  }

  function drawGlassDivider(ctx, x, y, w, pal) {
    const g = pal.glass;
    const rx = Math.round(x);
    const ry = Math.round(y);
    const rw = Math.round(w);
    if (!g) {
      hRule(ctx, rx, ry, rw, 1, pal.line);
      return;
    }
    ctx.fillStyle = makeLinearGrad(ctx, rx, ry, rx + rw, ry, [
      [0.0, "rgba(0, 0, 0, 0)"],
      [0.03, g.dividerColor],
      [0.97, g.dividerColor],
      [1.0, "rgba(0, 0, 0, 0)"],
    ], g.dividerColor);
    ctx.fillRect(rx, ry, rw, 1);
    if (!pal.isDark && g.dividerSheen) {
      ctx.fillStyle = makeLinearGrad(ctx, rx, ry + 1, rx + rw, ry + 1, [
        [0.0, "rgba(255, 255, 255, 0)"],
        [0.05, g.dividerSheen],
        [0.95, g.dividerSheen],
        [1.0, "rgba(255, 255, 255, 0)"],
      ], g.dividerSheen);
      ctx.fillRect(rx, ry + 1, rw, 1);
    }
  }

  // Scannable QR pad with intact quiet zone nestled inside a lightweight translucent liquid-glass bezel.
  function drawGlassBezelQr(ctx, totalW, totalH, x, y, outerSize, url, pal, scale = 3) {
    const g = pal.glass || buildGlassTheme(pal);
    const ox = Math.round(x);
    const oy = Math.round(y);
    const sz = Math.round(outerSize);
    const outerR = 12;
    const pxScale = Math.max(0.01, Number(scale) || 3);

    drawExteriorShadows(ctx, totalW, totalH, ox, oy, sz, sz, outerR, g.qrGlass.shadows, pxScale);

    ctx.save();
    roundRectPath(ctx, ox, oy, sz, sz, outerR);
    ctx.fillStyle = makeLinearGrad(ctx, ox, oy, ox + sz, oy + sz, g.qrGlass.fill, g.qrGlass.fill[0][1]);
    ctx.fill();
    ctx.restore();

    strokeRoundRect(ctx, ox, oy, sz, sz, outerR, g.qrGlass.border, 0.95);

    ctx.save();
    roundRectPath(ctx, ox + 1.0, oy + 1.0, sz - 2.0, sz - 2.0, outerR - 1.0);
    ctx.strokeStyle = makeLinearGrad(ctx, ox, oy, ox + sz, oy + sz, g.qrGlass.innerSpec, g.qrGlass.innerSpec[0][1]);
    ctx.lineWidth = 0.95;
    ctx.stroke();
    ctx.restore();

    const bezel = 3.5;
    const px = Math.round((ox + bezel) * pxScale) / pxScale;
    const py = Math.round((oy + bezel) * pxScale) / pxScale;
    const padSz = Math.round((sz - bezel * 2) * pxScale) / pxScale;
    const padR = 8.5;

    ctx.save();
    roundRectPath(ctx, px, py, padSz, padSz, padR);
    ctx.fillStyle = g.qrPadBg || pal.qrBg || (pal.isDark ? "#dfe5ee" : "#ffffff");
    ctx.fill();
    roundRectPath(ctx, px + 0.4, py + 0.4, padSz - 0.8, padSz - 0.8, Math.max(0, padR - 0.4));
    ctx.strokeStyle = g.qrInnerBorder || pal.qrBorder;
    ctx.lineWidth = 0.8;
    ctx.stroke();

    const m = buildQrMatrix(url);
    const N = m.length;
    const quiet = 2;
    const totalMods = N + quiet * 2;
    const inner = Math.max(1, padSz - 4);
    const modDevPx = Math.max(1, Math.floor((inner * pxScale) / totalMods));
    const modLogical = modDevPx / pxScale;
    const qrSpan = modLogical * N;
    const qx = Math.round((px + (padSz - qrSpan) / 2) * pxScale) / pxScale;
    const qy = Math.round((py + (padSz - qrSpan) / 2) * pxScale) / pxScale;

    ctx.fillStyle = pal.qrFg || "#0f1219";
    for (let r = 0; r < N; r++) {
      let c = 0;
      while (c < N) {
        if (!m[r][c]) { c++; continue; }
        let run = 1;
        while (c + run < N && m[r][c + run]) run++;
        ctx.fillRect(qx + c * modLogical, qy + r * modLogical, run * modLogical, modLogical);
        c += run;
      }
    }
    ctx.restore();
  }

  function drawQrCanvas(ctx, x, y, size, url, pal, scale = 3) {
    drawGlassBezelQr(ctx, Math.round(x + size + 16), Math.round(y + size + 16), x, y, size, url, pal, scale);
  }

  function drawRedactedBlockCanvas(ctx, x, y, w, h, pal, radius = 6) {
    ctx.save();
    const rx = Math.round(x);
    const ry = Math.round(y);
    const rw = Math.round(w);
    const rh = Math.round(h);
    if (radius && ((Array.isArray(radius) && radius.some((v) => v > 0)) || Number(radius) > 0)) {
      roundRectPath(ctx, rx, ry, rw, rh, radius);
      ctx.fillStyle = pal.redactBg;
      ctx.fill();
      ctx.clip();
    } else {
      ctx.beginPath();
      ctx.moveTo(rx, ry);
      ctx.lineTo(rx + rw, ry);
      ctx.lineTo(rx + rw, ry + rh);
      ctx.lineTo(rx, ry + rh);
      ctx.closePath();
      ctx.fillStyle = pal.redactBg;
      ctx.fill();
      ctx.clip();
    }
    ctx.strokeStyle = pal.fg3;
    ctx.globalAlpha = 0.16;
    ctx.lineWidth = 1.5;
    for (let dx = -rh; dx < rw + rh; dx += 10) {
      ctx.beginPath();
      ctx.moveTo(rx + dx, ry);
      ctx.lineTo(rx + dx + rh, ry + rh);
      ctx.stroke();
    }
    ctx.restore();
    if (rw >= 72 && rh >= 16) {
      ctx.save();
      ctx.fillStyle = pal.redactFg;
      ctx.font = `500 10.5px ${pal.monoFont}`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      const lbl = rw >= 170 ? tr("share.redactCanvas", "REDACTED · 已隐私打码") : "REDACTED";
      ctx.fillText(lbl, Math.round(rx + rw / 2), Math.round(ry + rh / 2));
      ctx.restore();
    }
  }

