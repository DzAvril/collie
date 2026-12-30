  /* ──────────────────────────────────────────────────────────────────────────
     2. 6 Coats × Light / Dark Collie-Native Palettes (SSOT: 00-tokens-layout.css)
        COAT_CSS_TOKENS and HL_PALETTES mirror web/css/00-tokens-layout.css 1:1
        (guarded by TestShareCardPaletteSingleSourceOfTruthWithTokensCSS);
        derived canvas surfaces & muted ink floors meet WCAG AA >= 4.5:1.
     ────────────────────────────────────────────────────────────────────────── */
  const HL_PALETTES = {
    light: {
      c: "#6e6e68", k: "#b4234e", fn: "#6639ba", ty: "#0550ae",
      s: "#116329", n: "#953800", pr: "#0a588a", m: "#8a4b08",
      add: "#116329", del: "#b42318",
    },
    dark: {
      c: "#7f7f7a", k: "#df7b89", fn: "#bea1ee", ty: "#7fb4e6",
      s: "#84c78d", n: "#dfa05c", pr: "#96bde6", m: "#d4b062",
      add: "#7ac789", del: "#e38c85",
    },
  };

  const COAT_CSS_TOKENS = {
    "border-collie": {
      light: {
        bg: "#ffffff", bg2: "#f7f7f6", bg3: "#efefed", line: "#e9e9e6", line2: "#dcdcd8",
        fg: "#111111", fg2: "#55554f", fg3: "#8e8e88", accent: "#111111", onAccent: "#ffffff",
        ok: "#15803d", attn: "#9e4908", danger: "#b42318", semOkDot: "#1f7a4d",
        codeBg: "#f6f6f5", codeHead: "#efeff2", codeFg: "#1f2328", codeLn: "#9b9b94",
      },
      dark: {
        bg: "#111113", bg2: "#151518", bg3: "#1b1b1f", line: "#26262b", line2: "#34343b",
        fg: "#ededeb", fg2: "#a8a8a3", fg3: "#858580", accent: "#dcdcd9", onAccent: "#111113",
        ok: "#58c285", attn: "#e0a258", danger: "#e38c85", semOkDot: "#5ec48c",
        codeBg: "#161619", codeHead: "#1e1e23", codeFg: "#e0e0da", codeLn: "#6a6a66",
      },
    },
    shiba: {
      light: {
        bg: "#faf4e8", bg2: "#f2e9d8", bg3: "#e9dec9", line: "#e4d8c3", line2: "#d0bf9f",
        fg: "#281f17", fg2: "#5c4d3e", fg3: "#705f4f", accent: "#9e441f", onAccent: "#fffbf7",
        ok: "#2f6b48", attn: "#a44127", danger: "#b42318",
        codeBg: "#efe6d4", codeHead: "#e6dac4", codeFg: "#382a1f", codeLn: "#857462",
      },
      dark: {
        bg: "#1c1713", bg2: "#241e19", bg3: "#2c251f", line: "#332b24", line2: "#463b31",
        fg: "#f1e9dc", fg2: "#b9ab9b", fg3: "#988a7a", accent: "#d88354", onAccent: "#1b130e",
        ok: "#6eb588", attn: "#e0886b", danger: "#e38c85",
        codeBg: "#201a15", codeHead: "#29221c", codeFg: "#e9dfce", codeLn: "#7b6e60",
      },
    },
    husky: {
      light: {
        bg: "#f4f7fa", bg2: "#ebf0f6", bg3: "#e2e9f2", line: "#dce4ee", line2: "#c3d0df",
        fg: "#151e29", fg2: "#475567", fg3: "#5a6a7e", accent: "#335982", onAccent: "#f9fbfe",
        ok: "#256a57", attn: "#9e4908", danger: "#b42318",
        codeBg: "#ebf0f6", codeHead: "#e1e8f1", codeFg: "#1f2e40", codeLn: "#748499",
      },
      dark: {
        bg: "#11161d", bg2: "#171e28", bg3: "#1e2734", line: "#242e3c", line2: "#344356",
        fg: "#eaf0f7", fg2: "#a4b3c4", fg3: "#8596aa", accent: "#7ba6d4", onAccent: "#0f151d",
        ok: "#63b49c", attn: "#e0a258", danger: "#e38c85",
        codeBg: "#151b24", codeHead: "#1c2430", codeFg: "#dce6f2", codeLn: "#6a7b8f",
      },
    },
    "russian-blue": {
      light: {
        bg: "#f3f6f6", bg2: "#e9efef", bg3: "#e0e8e8", line: "#d9e2e2", line2: "#c1cfcf",
        fg: "#15201f", fg2: "#465756", fg3: "#586b6a", accent: "#31615c", onAccent: "#f8fcfb",
        ok: "#286b50", attn: "#9e4908", danger: "#b42318",
        codeBg: "#e9efef", codeHead: "#dfe7e7", codeFg: "#1e302e", codeLn: "#728584",
      },
      dark: {
        bg: "#111616", bg2: "#181f1f", bg3: "#1f2828", line: "#253030", line2: "#364646",
        fg: "#e9f1f1", fg2: "#a2b4b3", fg3: "#849897", accent: "#79b0a9", onAccent: "#0f1616",
        ok: "#66b593", attn: "#e0a258", danger: "#e38c85",
        codeBg: "#151c1c", codeHead: "#1c2525", codeFg: "#dae8e7", codeLn: "#697d7c",
      },
    },
    ragdoll: {
      light: {
        bg: "#f8f7fb", bg2: "#efedf5", bg3: "#e7e4f0", line: "#e3dfee", line2: "#cfc9df",
        fg: "#1c1926", fg2: "#514c63", fg3: "#66607a", accent: "#58507d", onAccent: "#fcfbfe",
        ok: "#286b5b", attn: "#9e4908", danger: "#b42318",
        codeBg: "#eeebf5", codeHead: "#e4e0ef", codeFg: "#2b263b", codeLn: "#7d7792",
      },
      dark: {
        bg: "#14131b", bg2: "#1c1a25", bg3: "#242130", line: "#2a2737", line2: "#3c384e",
        fg: "#efecf6", fg2: "#ada7c0", fg3: "#8e88a4", accent: "#a399ce", onAccent: "#14121c",
        ok: "#65b6a2", attn: "#e0a258", danger: "#e38c85",
        codeBg: "#191722", codeHead: "#221f2d", codeFg: "#e2ddf0", codeLn: "#736d89",
      },
    },
    "black-cat": {
      light: {
        bg: "#f7f7f8", bg2: "#eeeef0", bg3: "#e5e5e8", line: "#e1e1e5", line2: "#ccccd2",
        fg: "#121215", fg2: "#4a4a52", fg3: "#62626c", accent: "#8f6008", onAccent: "#fffdf8",
        ok: "#25694b", attn: "#8f6008", danger: "#b42318",
        codeBg: "#ececf0", codeHead: "#e2e2e7", codeFg: "#202026", codeLn: "#787884",
      },
      dark: {
        bg: "#0d0d0f", bg2: "#151518", bg3: "#1c1c21", line: "#232329", line2: "#36363f",
        fg: "#f3f3f1", fg2: "#afafb5", fg3: "#8f8f97", accent: "#dda642", onAccent: "#100d07",
        ok: "#64b58d", attn: "#dda642", danger: "#e38c85",
        codeBg: "#121216", codeHead: "#1b1b20", codeFg: "#e6e6e2", codeLn: "#71717a",
      },
    },
  };

  const FONT_STACKS = {
    sans: '-apple-system, BlinkMacSystemFont, "Inter", "PingFang SC", "Noto Sans CJK SC", "Hiragino Sans GB", "Segoe UI", sans-serif',
    serif: 'ui-serif, Georgia, "Songti SC", "STSong", "Noto Serif CJK SC", "Source Han Serif SC", serif',
    mono: '"SF Mono", "JetBrains Mono", "Noto Sans Mono", ui-monospace, Menlo, Consolas, monospace',
  };

  function getActiveAppearance(themeOverride = "") {
    const root = typeof document !== "undefined" ? document.documentElement : null;
    const rawTheme = root?.dataset?.theme || "";
    const globalDark = rawTheme === "dark"
      || (rawTheme !== "light" && typeof matchMedia === "function" && !!matchMedia("(prefers-color-scheme: dark)")?.matches);
    const globalTheme = globalDark ? "dark" : "light";
    const ov = (themeOverride === "light" || themeOverride === "dark") ? themeOverride : "";
    const theme = ov || globalTheme;
    const isDark = theme === "dark";
    const rawCoat = root?.dataset?.coat || "border-collie";
    const coat = Object.prototype.hasOwnProperty.call(PALETTE_PRESETS, rawCoat) ? rawCoat : "border-collie";
    const rawFont = root?.dataset?.font || "sans";
    const fontKey = Object.prototype.hasOwnProperty.call(FONT_STACKS, rawFont) ? rawFont : "sans";
    return { theme, isDark, globalTheme, isThemeOverridden: !!ov && ov !== globalTheme, coat, fontKey };
  }

  function parseHexRgb(hex, fb = [16, 28, 50]) {
    const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(String(hex || "").trim());
    return m ? [parseInt(m[1], 16), parseInt(m[2], 16), parseInt(m[3], 16)] : fb;
  }
  const rgbaStr = (rgb, a) => `rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, ${Math.max(0, Math.min(1, Number(a) || 0)).toFixed(4).replace(/\.?0+$/, (m) => (m.startsWith(".") ? "" : m))})`;
  const mixRgb = (a, b, t) => [
    Math.round(a[0] + (b[0] - a[0]) * t),
    Math.round(a[1] + (b[1] - a[1]) * t),
    Math.round(a[2] + (b[2] - a[2]) * t),
  ];

  // v3 Thick-Bezel Liquid Glass optical geometry:
  // Dark keeps the rich 13px optical bezel (R29 -> R16 concentric);
  // Light slims the bezel to 9px (R25 -> R16 concentric) with an inward-melted seam
  // so the translucent glass rim flows seamlessly into the frosted reading surface.
  const BEZEL_LIGHT = 9;
  const BEZEL_DARK = 13;
  const CARD_R_LIGHT = 25; // exact concentric: 25 - 9 = 16
  const CARD_R_DARK = 29;  // exact concentric: 29 - 13 = 16
  const INNER_R = 16;

  function getBezelMetrics(isDark) {
    if (isDark) {
      return {
        bezel: BEZEL_DARK,
        cardR: CARD_R_DARK,
        innerR: INNER_R,
        contentPadX: 29,   // 13 + 29 = 42px from card outer edge
        contentPadTop: 22, // 13 + 22 = 35px
        contentPadBot: 20, // 13 + 20 = 33px
      };
    }
    return {
      bezel: BEZEL_LIGHT,
      cardR: CARD_R_LIGHT,
      innerR: INNER_R,
      contentPadX: 33,     // 9 + 33 = 42px from card outer edge (zero reflow on light/dark toggle)
      contentPadTop: 26,   // 9 + 26 = 35px
      contentPadBot: 24,   // 9 + 24 = 33px
    };
  }

  // Coat-derived low-chroma architectural studio seeds for v3 Thick-Bezel Liquid Glass across all 6 coats × light/dark.
  // Only border-collie retains classic Collie forest-mint refraction & paw; the other 5 coats strictly derive
  // zero-green harmonious studio tones and bezel dispersion from their own coat color families.
  const COAT_ATMOSPHERE = {
    "border-collie": {
      light: {
        stops: ["#e1e5eb", "#e7e9ee", "#eae9e6"],
        orbs: [[136, 178, 224], [104, 184, 152], [218, 200, 180], [148, 178, 214]],
        bezelOrbs: [[174, 212, 254], [126, 214, 178], [234, 216, 196], [172, 208, 248]],
        ink: [22, 40, 68],
        domeRgb: [96, 128, 168],
        cardTint: [253, 254, 255],
        cardBot: [251, 252, 254],
        qTint: [241, 245, 251],
        qBot: [236, 241, 248],
        pillTint: [244, 247, 252],
        pillBot: [236, 241, 248],
        codePillTint: [235, 240, 248],
        codeTint: [243, 246, 250],
        codeHeadTint: [233, 238, 246],
        halo: "#f7f9fc",
        qrPadBg: "#ffffff",
      },
      dark: {
        stops: ["#07090e", "#0b0e15", "#080a0f"],
        orbs: [[74, 128, 210], [44, 142, 104], [74, 108, 170], [60, 90, 142]],
        bezelOrbs: [[170, 216, 255], [92, 214, 164], [156, 198, 250], [116, 166, 232]],
        bezelGlaze: [[162, 202, 252], [80, 112, 156], [48, 66, 96], [74, 104, 146], [146, 188, 240]],
        cardBase: [19, 23, 33],
        cardMid: [14, 17, 25],
        cardBot: [17, 21, 30],
        coreShade: [10, 13, 20],
        codeTint: [10, 13, 20],
        codeHeadTint: [20, 25, 36],
        spec: [248, 252, 255],
        specSoft: [215, 232, 255],
        qrPadBg: "#dfe5ee",
        halo: "#131722",
      },
    },
    shiba: {
      light: {
        stops: ["#e8e3da", "#ede9e1", "#ebe4da"],
        orbs: [[222, 180, 128], [218, 178, 138], [208, 172, 144], [210, 188, 158]],
        bezelOrbs: [[242, 204, 156], [238, 202, 164], [232, 198, 170], [232, 210, 182]],
        ink: [42, 31, 22],
        domeRgb: [156, 132, 108],
        cardTint: [255, 252, 247],
        cardBot: [253, 249, 242],
        qTint: [247, 240, 229],
        qBot: [242, 234, 221],
        pillTint: [249, 243, 233],
        pillBot: [242, 235, 222],
        codePillTint: [242, 234, 220],
        codeTint: [247, 241, 231],
        codeHeadTint: [238, 230, 216],
        halo: "#faf6ef",
        qrPadBg: "#fcf9f1",
      },
      dark: {
        stops: ["#0c0907", "#120e0b", "#0a0806"],
        orbs: [[162, 106, 56], [146, 96, 58], [118, 76, 50], [104, 76, 54]],
        bezelOrbs: [[244, 196, 146], [224, 166, 118], [218, 174, 136], [192, 148, 110]],
        bezelGlaze: [[230, 188, 148], [134, 100, 74], [82, 60, 44], [122, 92, 68], [214, 176, 140]],
        cardBase: [28, 22, 18],
        cardMid: [21, 17, 13],
        cardBot: [25, 20, 16],
        coreShade: [16, 13, 10],
        codeTint: [16, 13, 10],
        codeHeadTint: [29, 23, 18],
        spec: [255, 249, 240],
        specSoft: [244, 230, 212],
        qrPadBg: "#ebe5da",
        halo: "#1c1712",
      },
    },
    husky: {
      light: {
        stops: ["#dfe5ec", "#e6eaf0", "#e9ecf1"],
        orbs: [[126, 172, 228], [154, 186, 224], [176, 192, 214], [144, 176, 214]],
        bezelOrbs: [[164, 206, 254], [186, 214, 248], [204, 216, 234], [174, 204, 242]],
        ink: [20, 34, 54],
        domeRgb: [98, 130, 170],
        cardTint: [251, 253, 255],
        cardBot: [248, 251, 254],
        qTint: [237, 243, 250],
        qBot: [231, 238, 248],
        pillTint: [241, 246, 252],
        pillBot: [233, 240, 249],
        codePillTint: [232, 239, 248],
        codeTint: [240, 245, 251],
        codeHeadTint: [229, 237, 247],
        halo: "#f4f7fb",
        qrPadBg: "#fafcff",
      },
      dark: {
        stops: ["#06090f", "#0b1019", "#070a11"],
        orbs: [[68, 122, 202], [82, 116, 166], [56, 86, 138], [50, 78, 124]],
        bezelOrbs: [[166, 214, 255], [146, 188, 240], [140, 182, 236], [118, 164, 224]],
        bezelGlaze: [[158, 200, 252], [78, 112, 160], [46, 68, 100], [72, 104, 150], [142, 186, 242]],
        cardBase: [18, 24, 36],
        cardMid: [13, 18, 27],
        cardBot: [16, 22, 32],
        coreShade: [10, 14, 22],
        codeTint: [10, 14, 22],
        codeHeadTint: [19, 26, 39],
        spec: [246, 251, 255],
        specSoft: [214, 232, 254],
        qrPadBg: "#dfe6ef",
        halo: "#121824",
      },
    },
    "russian-blue": {
      light: {
        stops: ["#e0e6e7", "#e6ebeb", "#eaecec"],
        orbs: [[134, 174, 184], [156, 186, 196], [176, 190, 196], [146, 178, 188]],
        bezelOrbs: [[168, 208, 218], [186, 216, 226], [204, 218, 224], [176, 210, 220]],
        ink: [20, 36, 37],
        domeRgb: [102, 134, 140],
        cardTint: [251, 254, 254],
        cardBot: [248, 252, 252],
        qTint: [236, 244, 244],
        qBot: [230, 239, 240],
        pillTint: [240, 247, 247],
        pillBot: [232, 241, 242],
        codePillTint: [231, 240, 240],
        codeTint: [239, 246, 246],
        codeHeadTint: [228, 238, 238],
        halo: "#f4f8f8",
        qrPadBg: "#f9fcfc",
      },
      dark: {
        stops: ["#060a0b", "#0b1112", "#070b0c"],
        orbs: [[54, 112, 126], [64, 102, 118], [50, 84, 98], [44, 76, 90]],
        bezelOrbs: [[146, 204, 218], [136, 186, 204], [132, 180, 198], [112, 164, 184]],
        bezelGlaze: [[150, 202, 216], [76, 112, 124], [46, 68, 76], [70, 104, 116], [138, 188, 204]],
        cardBase: [17, 25, 26],
        cardMid: [13, 19, 20],
        cardBot: [15, 23, 24],
        coreShade: [10, 15, 16],
        codeTint: [10, 15, 16],
        codeHeadTint: [18, 27, 28],
        spec: [245, 252, 253],
        specSoft: [212, 234, 238],
        qrPadBg: "#dee8e8",
        halo: "#121b1c",
      },
    },
    ragdoll: {
      light: {
        stops: ["#e5e2ec", "#eae8f0", "#eee9ec"],
        orbs: [[170, 156, 218], [164, 184, 222], [214, 184, 198], [176, 170, 218]],
        bezelOrbs: [[202, 190, 246], [194, 212, 246], [236, 208, 222], [206, 200, 244]],
        ink: [30, 26, 46],
        domeRgb: [128, 120, 162],
        cardTint: [253, 252, 255],
        cardBot: [251, 250, 254],
        qTint: [243, 240, 250],
        qBot: [238, 234, 247],
        pillTint: [246, 244, 252],
        pillBot: [240, 236, 248],
        codePillTint: [239, 235, 248],
        codeTint: [245, 243, 251],
        codeHeadTint: [236, 232, 246],
        halo: "#f7f5fb",
        qrPadBg: "#fcfbfe",
      },
      dark: {
        stops: ["#08070f", "#0e0c18", "#090810"],
        orbs: [[108, 92, 176], [82, 102, 160], [118, 82, 124], [76, 72, 134]],
        bezelOrbs: [[198, 184, 252], [164, 188, 242], [210, 174, 218], [168, 162, 232]],
        bezelGlaze: [[190, 178, 244], [98, 90, 144], [60, 54, 90], [92, 84, 134], [178, 168, 232]],
        cardBase: [23, 21, 34],
        cardMid: [17, 15, 26],
        cardBot: [20, 18, 30],
        coreShade: [13, 12, 20],
        codeTint: [13, 12, 20],
        codeHeadTint: [24, 22, 36],
        spec: [250, 248, 255],
        specSoft: [226, 220, 248],
        qrPadBg: "#e5e2ee",
        halo: "#181624",
      },
    },
    "black-cat": {
      light: {
        stops: ["#e2e3e8", "#e8e8ec", "#ece9e2"],
        orbs: [[158, 166, 184], [216, 186, 136], [206, 186, 152], [164, 170, 188]],
        bezelOrbs: [[190, 198, 218], [238, 212, 166], [228, 210, 178], [194, 200, 218]],
        ink: [22, 22, 30],
        domeRgb: [122, 124, 138],
        cardTint: [253, 253, 254],
        cardBot: [251, 251, 253],
        qTint: [242, 242, 247],
        qBot: [237, 237, 243],
        pillTint: [245, 245, 249],
        pillBot: [238, 238, 244],
        codePillTint: [237, 237, 243],
        codeTint: [244, 244, 248],
        codeHeadTint: [235, 235, 241],
        halo: "#f6f6f9",
        qrPadBg: "#fcfcfd",
      },
      dark: {
        stops: ["#050507", "#09090d", "#060608"],
        orbs: [[158, 122, 58], [94, 102, 130], [104, 88, 60], [66, 70, 90]],
        bezelOrbs: [[240, 204, 136], [168, 178, 212], [208, 186, 144], [144, 150, 180]],
        bezelGlaze: [[214, 198, 166], [96, 94, 108], [56, 56, 68], [88, 86, 98], [198, 186, 160]],
        cardBase: [19, 19, 25],
        cardMid: [14, 14, 19],
        cardBot: [17, 17, 22],
        coreShade: [10, 10, 14],
        codeTint: [10, 10, 14],
        codeHeadTint: [20, 20, 27],
        spec: [250, 249, 246],
        specSoft: [228, 226, 220],
        qrPadBg: "#e6e6e4",
        halo: "#15151b",
      },
    },
  };

  function rgbToHex(rgb) {
    return "#" + rgb.map((v) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, "0")).join("");
  }
  function hexLuminance(hex) {
    const rgb = parseHexRgb(hex, [0, 0, 0]);
    const ch = rgb.map((c) => {
      const v = c / 255;
      return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
  }
  function hexContrast(a, b) {
    const l1 = hexLuminance(a), l2 = hexLuminance(b);
    return (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05);
  }
  // Keep CSS token verbatim when it already satisfies minRatio against bgHex;
  // otherwise mix minimally toward targetHex so exported static PNGs stay WCAG AA >= 4.5:1.
  function ensureContrastHex(hex, bgHex, targetHex, minRatio = 4.6) {
    if (hexContrast(hex, bgHex) >= minRatio) return hex;
    const base = parseHexRgb(hex), target = parseHexRgb(targetHex);
    let lo = 0, hi = 1, best = targetHex;
    for (let i = 0; i < 12; i++) {
      const mid = (lo + hi) / 2;
      const cand = rgbToHex(mixRgb(base, target, mid));
      if (hexContrast(cand, bgHex) >= minRatio) { best = cand; hi = mid; }
      else lo = mid;
    }
    return best;
  }

  const PALETTE_PRESETS = Object.fromEntries(
    Object.entries(COAT_CSS_TOKENS).map(([coat, pair]) => [
      coat,
      Object.fromEntries(
        ["light", "dark"].map((mode) => {
          const t = pair[mode];
          const isDark = mode === "dark";
          const atm = COAT_ATMOSPHERE[coat]?.[mode];
          const fg3 = ensureContrastHex(ensureContrastHex(t.fg3, t.bg2, t.fg, 4.6), t.bg, t.fg, 4.6);
          const codeLn = ensureContrastHex(t.codeLn, t.codeBg, t.codeFg, 4.6);
          const redactFg = ensureContrastHex(t.fg2, t.bg3, t.fg, 4.6);
          return [mode, {
            bg: t.bg, bg2: t.bg2, bg3: t.bg3,
            stageBg: atm?.stops?.[1] || t.bg2,
            cardBg: t.bg,
            qBg: t.bg2, qBorder: t.line,
            tableHead: t.bg2,
            codePillBg: t.bg3, codePillBorder: t.line2, codePillFg: t.fg, codePillRadius: 5.5,
            ruleStrong: t.fg, ruleMid: t.line2,
            line: t.line, line2: t.line2,
            fg: t.fg, fg2: t.fg2, fg3,
            accent: t.accent, onAccent: t.onAccent,
            paw: coat === "border-collie" ? t.semOkDot : t.accent,
            ok: t.ok, attn: t.attn, danger: t.danger,
            codeBg: t.codeBg, codeHead: t.codeHead, codeFg: t.codeFg, codeLn,
            redactBg: t.bg3, redactFg,
            qrBg: isDark ? "#f7f7f6" : "#ffffff",
            qrFg: isDark ? t.bg : t.fg,
            qrBorder: t.line2,
          }];
        }),
      ),
    ]),
  );

  function buildGlassTheme(pal) {
    const coat = Object.prototype.hasOwnProperty.call(COAT_ATMOSPHERE, pal.coat) ? pal.coat : "border-collie";
    const atm = COAT_ATMOSPHERE[coat][pal.isDark ? "dark" : "light"];
    const bm = getBezelMetrics(pal.isDark);
    const okRgb = parseHexRgb(pal.ok, pal.isDark ? [94, 196, 140] : [31, 122, 77]);
    const attnRgb = parseHexRgb(pal.attn, pal.isDark ? [224, 162, 88] : [154, 71, 8]);
    const dangerRgb = parseHexRgb(pal.danger, pal.isDark ? [227, 140, 133] : [180, 35, 24]);

    if (!pal.isDark) {
      const ink = atm.ink;
      const white = [255, 255, 255];
      const o = atm.orbs;
      const bo = atm.bezelOrbs;
      const orbSpecs = [
        { cxCard: 0.15, cyCard: 0.09, rxFactor: 0.34, ryFactor: 0.27, c0: o[0], a0: 0.27, mid: 0.50, a1: 0.09, t: 0.16 },
        { cxCard: 0.91, cyCard: 0.30, rxFactor: 0.28, ryFactor: 0.30, c0: o[1], a0: 0.19, mid: 0.50, a1: 0.065, t: 0.22 },
        { cxCard: 0.83, cyCard: 0.91, rxFactor: 0.33, ryFactor: 0.25, c0: o[2], a0: 0.21, mid: 0.52, a1: 0.065, t: 0.22 },
        { cxCard: 0.11, cyCard: 0.87, rxFactor: 0.28, ryFactor: 0.25, c0: o[3], a0: 0.17, mid: 0.52, a1: 0.05, t: 0.20 },
      ].map((s) => {
        const c1 = mixRgb(s.c0, white, s.t);
        return {
          cxCard: s.cxCard,
          cyCard: s.cyCard,
          rxFactor: s.rxFactor,
          ryFactor: s.ryFactor,
          stops: [[0.0, rgbaStr(s.c0, s.a0)], [s.mid, rgbaStr(c1, s.a1)], [1.0, rgbaStr(c1, 0)]],
        };
      });

      const bezelCaustics = [
        {
          cxCard: 0.14, cyCard: 0.05, rxFactor: 0.44, ryFactor: 0.32,
          stops: [
            [0.0, "rgba(255, 255, 255, 0.72)"],
            [0.32, rgbaStr(bo[0], 0.34)],
            [0.70, rgbaStr(mixRgb(bo[0], white, 0.12), 0.11)],
            [1.0, rgbaStr(bo[0], 0)],
          ],
        },
        {
          cxCard: 0.98, cyCard: 0.30, rxFactor: 0.30, ryFactor: 0.38,
          stops: [
            [0.0, rgbaStr(bo[1], 0.30)],
            [0.46, rgbaStr(mixRgb(bo[1], white, 0.24), 0.11)],
            [1.0, rgbaStr(bo[1], 0)],
          ],
        },
        {
          cxCard: 0.86, cyCard: 0.97, rxFactor: 0.40, ryFactor: 0.28,
          stops: [
            [0.0, "rgba(255, 252, 246, 0.64)"],
            [0.44, rgbaStr(bo[2], 0.22)],
            [1.0, rgbaStr(bo[2], 0)],
          ],
        },
        {
          cxCard: 0.04, cyCard: 0.84, rxFactor: 0.28, ryFactor: 0.32,
          stops: [
            [0.0, rgbaStr(bo[3], 0.28)],
            [0.50, rgbaStr(mixRgb(bo[3], white, 0.24), 0.09)],
            [1.0, rgbaStr(bo[3], 0)],
          ],
        },
      ];

      const paneGrad = [
        [0.0, "rgba(255, 255, 255, 0.91)"],
        [0.48, rgbaStr(atm.cardTint, 0.94)],
        [1.0, rgbaStr(atm.cardBot, 0.90)],
      ];
      const bezelCool = mixRgb(bo[0], white, 0.72);
      const bezelMid = mixRgb(atm.domeRgb, white, 0.82);
      const bezelWarm = mixRgb(bo[2], white, 0.76);
      const trGlintSoft = mixRgb(bo[1], white, 0.68);
      const blGlintSoft = mixRgb(bo[3], white, 0.66);
      const tlBloomSoft = mixRgb(bo[0], white, 0.66);
      const brBloomSoft = mixRgb(bo[2], white, 0.56);

      return {
        isDark: false,
        bezel: bm.bezel,
        cardR: bm.cardR,
        innerR: bm.innerR,
        backdropStops: [[0.0, atm.stops[0]], [0.50, atm.stops[1]], [1.0, atm.stops[2]]],
        orbs: orbSpecs,
        daylightLift: {
          stops: [[0.0, "rgba(255, 255, 255, 0.36)"], [0.55, "rgba(255, 255, 255, 0.08)"], [1.0, "rgba(255, 255, 255, 0)"]],
        },
        bezelGlass: {
          shadows: [
            { oy: 7, blur: 15, color: rgbaStr(ink, 0.095) },
            { oy: 2, blur: 4, color: rgbaStr(ink, 0.055) },
          ],
          outerCausticStops: [
            [0.0, "rgba(255, 255, 255, 0.52)"],
            [0.55, "rgba(255, 255, 255, 0.13)"],
            [1.0, "rgba(255, 255, 255, 0)"],
          ],
          baseGrad: [
            [0.0, "rgba(255, 255, 255, 0.56)"],
            [0.26, rgbaStr(bezelCool, 0.34)],
            [0.56, rgbaStr(bezelMid, 0.28)],
            [0.82, rgbaStr(bezelWarm, 0.34)],
            [1.0, "rgba(255, 255, 255, 0.52)"],
          ],
          bezelCaustics,
          domeRgb: atm.domeRgb,
          domeLightRgb: mixRgb(atm.domeRgb, white, 0.18),
          domeWarmRgb: mixRgb(atm.domeRgb, bo[2], 0.24),
          cardTintRgb: atm.cardTint,
          outerRidgeGrad: [
            [0.0, "rgba(255, 255, 255, 0.98)"],
            [0.24, "rgba(255, 255, 255, 0.82)"],
            [0.52, "rgba(255, 255, 255, 0.40)"],
            [0.80, "rgba(255, 255, 255, 0.54)"],
            [1.0, "rgba(255, 255, 255, 0.76)"],
          ],
          cornerGlints: {
            tlCore: { rgb0: white, a0: 0.98, rgb1: white, a1: 0.64, radius: 195, lw: 1.5, d: 1.2 },
            tlBloom: { rgb0: white, a0: 0.42, rgb1: tlBloomSoft, a1: 0.14, radius: 160, lw: 4.2, d: 3.1 },
            brCore: { rgb0: white, a0: 0.72, rgb1: [255, 252, 246], a1: 0.30, radius: 155, lw: 1.35, d: 1.2 },
            brBloom: { rgb0: [255, 253, 248], a0: 0.26, rgb1: brBloomSoft, a1: 0.08, radius: 120, lw: 3.8, d: 3.1 },
            trGraze: { rgb0: white, a0: 0.58, rgb1: trGlintSoft, a1: 0.18, radius: 110, lw: 1.25, d: 1.2 },
            blGraze: { rgb0: white, a0: 0.54, rgb1: blGlintSoft, a1: 0.15, radius: 105, lw: 1.25, d: 1.2 },
          },
          outerCutGrad: [
            [0.0, rgbaStr(ink, 0.095)],
            [0.50, rgbaStr(ink, 0.13)],
            [1.0, rgbaStr(ink, 0.165)],
          ],
          paneGrad,
          paneFeathers: {
            top: [[0.0, "rgba(255, 255, 255, 0.50)"], [1.0, "rgba(255, 255, 255, 0)"]],
            left: [[0.0, "rgba(255, 255, 255, 0.30)"], [1.0, "rgba(255, 255, 255, 0)"]],
            bottom: [[0.0, rgbaStr(atm.qTint, 0.18)], [1.0, rgbaStr(atm.qTint, 0)]],
          },
          // Light mode eliminates BOTH the dark inner recess stroke AND sharp inner box hairline,
          // replacing them with a multi-pass Gaussian-feathered frosted melt across the 9px inner boundary
          innerRecessStroke: null,
          innerFeatherPasses: [
            { lw: 8.5, alpha: 0.14 },
            { lw: 5.5, alpha: 0.24 },
            { lw: 3.0, alpha: 0.34 },
            { lw: 1.4, alpha: 0.28 },
          ],
          innerFeatherGrad: [
            [0.0, "rgba(255, 255, 255, 0.34)"],
            [0.50, rgbaStr(atm.cardTint, 0.26)],
            [1.0, rgbaStr(atm.cardBot, 0.28)],
          ],
          innerFeatherWidth: 5.5,
          innerHairlineGrad: null,
          innerHairlineWidth: 0,
        },
        cardGlass: {
          shadows: [
            { oy: 7, blur: 15, color: rgbaStr(ink, 0.095) },
            { oy: 2, blur: 4, color: rgbaStr(ink, 0.055) },
          ],
          fill: paneGrad,
          coreLiftEnd: "rgba(255, 255, 255, 0)",
          ringEnd: "rgba(255, 255, 255, 0)",
        },
        metaPill: {
          bgTop: rgbaStr(atm.pillTint, 0.86),
          bgBot: rgbaStr(atm.pillBot, 0.72),
          border: rgbaStr(ink, 0.105),
          topSpec: "rgba(255, 255, 255, 0.95)",
        },
        qrGlass: {
          shadows: [{ oy: 2, blur: 6, color: rgbaStr(ink, 0.055) }],
          fill: [[0.0, "rgba(255, 255, 255, 0.72)"], [1.0, rgbaStr(atm.codeHeadTint, 0.56)]],
          border: rgbaStr(ink, 0.125),
          innerSpec: [
            [0.0, "rgba(255, 255, 255, 0.98)"],
            [0.50, "rgba(255, 255, 255, 0.40)"],
            [1.0, "rgba(255, 255, 255, 0.76)"],
          ],
        },
        emblem: {
          shadow: rgbaStr(ink, 0.08),
          bgTop: "rgba(255, 255, 255, 0.96)",
          bgBot: rgbaStr(atm.qBot, 0.86),
          border: rgbaStr(ink, 0.125),
          innerSpec: [
            [0.0, "rgba(255, 255, 255, 1.0)"],
            [0.55, "rgba(255, 255, 255, 0.28)"],
            [1.0, "rgba(255, 255, 255, 0.65)"],
          ],
        },
        dividerColor: rgbaStr(ink, 0.09),
        dividerSheen: "rgba(255, 255, 255, 0.75)",
        qBgTop: rgbaStr(atm.qTint, 0.74),
        qBgBot: rgbaStr(atm.qBot, 0.62),
        qBorder: rgbaStr(ink, 0.095),
        qInnerTop: "rgba(255, 255, 255, 0.95)",
        qInnerBot: "rgba(255, 255, 255, 0.64)",
        qSealBg: "rgba(255, 255, 255, 0.94)",
        qSealBorder: rgbaStr(ink, 0.125),
        qSealFg: pal.fg2,
        avatarBg: rgbaStr(atm.pillTint, 0.95),
        avatarBorder: rgbaStr(ink, 0.125),
        avatarTopSpec: "rgba(255, 255, 255, 0.96)",
        codePillBg: rgbaStr(atm.codePillTint, 0.80),
        codePillBorder: rgbaStr(ink, 0.12),
        codePillFg: pal.codePillFg || pal.fg,
        codePillRadius: 5.5,
        codeBg: rgbaStr(atm.codeTint, 0.90),
        codeHead: rgbaStr(atm.codeHeadTint, 0.86),
        codeBorder: rgbaStr(ink, 0.11),
        codeHeadLine: rgbaStr(ink, 0.085),
        codeHeadSpec: "rgba(255, 255, 255, 0.92)",
        codeLangBg: "rgba(255, 255, 255, 0.88)",
        codeLangBorder: rgbaStr(ink, 0.105),
        tableBg: rgbaStr(atm.codeTint, 0.82),
        tableHeadBg: rgbaStr(atm.codeHeadTint, 0.84),
        tableBorder: rgbaStr(ink, 0.11),
        quoteBg: rgbaStr(atm.qTint, 0.66),
        quoteBorder: rgbaStr(ink, 0.10),
        calloutStyles: {
          TIP: { bg: rgbaStr(okRgb, 0.072), border: rgbaStr(okRgb, 0.20), codeBg: "rgba(255, 255, 255, 0.82)", codeBorder: rgbaStr(okRgb, 0.20) },
          WARNING: { bg: rgbaStr(attnRgb, 0.075), border: rgbaStr(attnRgb, 0.22), codeBg: "rgba(255, 255, 255, 0.82)", codeBorder: rgbaStr(attnRgb, 0.22) },
          CAUTION: { bg: rgbaStr(dangerRgb, 0.072), border: rgbaStr(dangerRgb, 0.22), codeBg: "rgba(255, 255, 255, 0.82)", codeBorder: rgbaStr(dangerRgb, 0.22) },
          NOTE: { bg: rgbaStr(atm.qTint, 0.68), border: rgbaStr(ink, 0.105), codeBg: "rgba(255, 255, 255, 0.82)", codeBorder: rgbaStr(ink, 0.12) },
        },
        emblemDiscBg: "rgba(255, 255, 255, 0.94)",
        emblemDiscBorder: rgbaStr(ink, 0.125),
        emblemHalo: atm.halo,
        qrPadBg: atm.qrPadBg || pal.qrBg || "#ffffff",
        qrInnerBorder: rgbaStr(ink, 0.08),
      };
    }

    const sp = atm.spec;
    const spSoft = atm.specSoft;
    const o = atm.orbs;
    const bo = atm.bezelOrbs;
    const bgz = atm.bezelGlaze;
    const darkBase = parseHexRgb(atm.stops[1], [11, 14, 21]);
    const orbSpecs = [
      { cxCard: 0.15, cyCard: 0.09, rxFactor: 0.34, ryFactor: 0.27, c0: o[0], a0: 0.29, mid: 0.50, a1: 0.095 },
      { cxCard: 0.91, cyCard: 0.30, rxFactor: 0.28, ryFactor: 0.30, c0: o[1], a0: 0.21, mid: 0.50, a1: 0.065 },
      { cxCard: 0.83, cyCard: 0.91, rxFactor: 0.32, ryFactor: 0.25, c0: o[2], a0: 0.19, mid: 0.52, a1: 0.055 },
      { cxCard: 0.11, cyCard: 0.87, rxFactor: 0.28, ryFactor: 0.25, c0: o[3], a0: 0.16, mid: 0.52, a1: 0.045 },
    ].map((s) => {
      const c1 = mixRgb(s.c0, darkBase, 0.36);
      const c2 = mixRgb(s.c0, darkBase, 0.62);
      return {
        cxCard: s.cxCard,
        cyCard: s.cyCard,
        rxFactor: s.rxFactor,
        ryFactor: s.ryFactor,
        stops: [[0.0, rgbaStr(s.c0, s.a0)], [s.mid, rgbaStr(c1, s.a1)], [1.0, rgbaStr(c2, 0)]],
      };
    });

    const bezelCaustics = [
      {
        cxCard: 0.14, cyCard: 0.05, rxFactor: 0.44, ryFactor: 0.31,
        stops: [
          [0.0, rgbaStr(bo[0], 0.38)],
          [0.44, rgbaStr(mixRgb(bo[0], darkBase, 0.30), 0.17)],
          [0.80, rgbaStr(mixRgb(bo[0], darkBase, 0.52), 0.045)],
          [1.0, rgbaStr(mixRgb(bo[0], darkBase, 0.65), 0)],
        ],
      },
      {
        cxCard: 0.98, cyCard: 0.30, rxFactor: 0.28, ryFactor: 0.38,
        stops: [
          [0.0, rgbaStr(bo[1], 0.28)],
          [0.48, rgbaStr(mixRgb(bo[1], darkBase, 0.34), 0.10)],
          [1.0, rgbaStr(mixRgb(bo[1], darkBase, 0.62), 0)],
        ],
      },
      {
        cxCard: 0.86, cyCard: 0.97, rxFactor: 0.40, ryFactor: 0.27,
        stops: [
          [0.0, rgbaStr(bo[2], 0.25)],
          [0.48, rgbaStr(mixRgb(bo[2], darkBase, 0.34), 0.085)],
          [1.0, rgbaStr(mixRgb(bo[2], darkBase, 0.60), 0)],
        ],
      },
      {
        cxCard: 0.04, cyCard: 0.84, rxFactor: 0.26, ryFactor: 0.30,
        stops: [
          [0.0, rgbaStr(bo[3], 0.22)],
          [0.52, rgbaStr(mixRgb(bo[3], darkBase, 0.34), 0.06)],
          [1.0, rgbaStr(mixRgb(bo[3], darkBase, 0.60), 0)],
        ],
      },
    ];

    const paneGrad = [
      [0.0, rgbaStr(atm.cardBase, 0.895)],
      [0.48, rgbaStr(atm.cardMid, 0.935)],
      [1.0, rgbaStr(atm.cardBot, 0.905)],
    ];
    const outerCausticRgb = mixRgb(bo[0], darkBase, 0.22);
    const outerCausticMid = mixRgb(bo[0], darkBase, 0.44);
    const trGlint0 = mixRgb(bo[1], sp, 0.48);
    const trGlint1 = mixRgb(bo[1], darkBase, 0.10);
    const blGlint0 = mixRgb(bo[3], sp, 0.46);
    const blGlint1 = mixRgb(bo[3], darkBase, 0.08);

    return {
      isDark: true,
      bezel: bm.bezel,
      cardR: bm.cardR,
      innerR: bm.innerR,
      backdropStops: [[0.0, atm.stops[0]], [0.50, atm.stops[1]], [1.0, atm.stops[2]]],
      orbs: orbSpecs,
      daylightLift: null,
      bezelGlass: {
        shadows: [
          { oy: 7, blur: 15, color: "rgba(0, 0, 0, 0.56)" },
          { oy: 2, blur: 4.5, color: "rgba(0, 0, 0, 0.36)" },
        ],
        outerCausticStops: [
          [0.0, rgbaStr(outerCausticRgb, 0.12)],
          [0.55, rgbaStr(outerCausticMid, 0.03)],
          [1.0, rgbaStr(darkBase, 0)],
        ],
        baseGrad: [
          [0.0, rgbaStr(bgz[0], 0.22)],
          [0.24, rgbaStr(bgz[1], 0.24)],
          [0.54, rgbaStr(bgz[2], 0.26)],
          [0.82, rgbaStr(bgz[3], 0.23)],
          [1.0, rgbaStr(bgz[4], 0.19)],
        ],
        bezelCaustics,
        domeRgb: mixRgb(atm.coreShade, [0, 0, 0], 0.35),
        domeLightRgb: mixRgb(atm.cardMid, [0, 0, 0], 0.22),
        domeWarmRgb: mixRgb(atm.cardMid, [0, 0, 0], 0.30),
        specRgb: sp,
        specSoftRgb: spSoft,
        specMidRgb: mixRgb(bo[0], darkBase, 0.28),
        specTailRgb: mixRgb(bo[2], spSoft, 0.36),
        outerRidgeGrad: [
          [0.0, rgbaStr(sp, 0.78)],
          [0.22, rgbaStr(spSoft, 0.42)],
          [0.50, rgbaStr(mixRgb(bo[0], darkBase, 0.14), 0.13)],
          [0.80, rgbaStr(mixRgb(bo[2], spSoft, 0.18), 0.18)],
          [1.0, rgbaStr(spSoft, 0.36)],
        ],
        cornerGlints: {
          tlCore: { rgb0: sp, a0: 0.78, rgb1: spSoft, a1: 0.34, radius: 210, lw: 1.6, d: 1.3 },
          tlBloom: { rgb0: mixRgb(bo[0], sp, 0.42), a0: 0.24, rgb1: bo[0], a1: 0.08, radius: 175, lw: 6.4, d: 4.2 },
          brCore: { rgb0: mixRgb(bo[2], sp, 0.48), a0: 0.38, rgb1: bo[2], a1: 0.13, radius: 165, lw: 1.4, d: 1.3 },
          brBloom: { rgb0: bo[2], a0: 0.13, rgb1: mixRgb(bo[2], darkBase, 0.24), a1: 0.04, radius: 130, lw: 5.4, d: 4.2 },
          trGraze: { rgb0: trGlint0, a0: 0.24, rgb1: trGlint1, a1: 0.07, radius: 115, lw: 1.3, d: 1.3 },
          blGraze: { rgb0: blGlint0, a0: 0.22, rgb1: blGlint1, a1: 0.06, radius: 110, lw: 1.3, d: 1.3 },
        },
        outerCutGrad: [
          [0.0, rgbaStr(spSoft, 0.30)],
          [0.34, rgbaStr(mixRgb(bo[0], darkBase, 0.26), 0.15)],
          [0.68, "rgba(0, 0, 0, 0.60)"],
          [1.0, rgbaStr(mixRgb(bo[2], spSoft, 0.24), 0.20)],
        ],
        paneGrad,
        paneFeathers: {
          top: [[0.0, rgbaStr(spSoft, 0.048)], [1.0, rgbaStr(spSoft, 0)]],
          left: [[0.0, rgbaStr(mixRgb(bo[0], spSoft, 0.45), 0.030)], [1.0, rgbaStr(spSoft, 0)]],
          bottom: [[0.0, rgbaStr(mixRgb(bo[2], spSoft, 0.35), 0.025)], [1.0, rgbaStr(spSoft, 0)]],
        },
        innerRecessStroke: "rgba(0, 0, 0, 0.24)",
        innerFeatherGrad: null,
        innerFeatherWidth: 0,
        innerHairlineGrad: [
          [0.0, rgbaStr(sp, 0.25)],
          [0.28, rgbaStr(spSoft, 0.11)],
          [0.58, rgbaStr(mixRgb(bo[0], spSoft, 0.36), 0.055)],
          [0.85, rgbaStr(mixRgb(bo[2], spSoft, 0.42), 0.095)],
          [1.0, rgbaStr(spSoft, 0.16)],
        ],
        innerHairlineWidth: 0.88,
      },
      cardGlass: {
        shadows: [
          { oy: 7, blur: 15, color: "rgba(0, 0, 0, 0.56)" },
          { oy: 2, blur: 4.5, color: "rgba(0, 0, 0, 0.36)" },
        ],
        fill: paneGrad,
        coreLiftEnd: rgbaStr(atm.coreShade, 0),
        ringEnd: rgbaStr(spSoft, 0),
      },
      metaPill: {
        bgTop: "rgba(255, 255, 255, 0.064)",
        bgBot: "rgba(255, 255, 255, 0.034)",
        border: rgbaStr(spSoft, 0.13),
        topSpec: rgbaStr(sp, 0.22),
      },
      qrGlass: {
        shadows: [{ oy: 2, blur: 6, color: "rgba(0, 0, 0, 0.34)" }],
        fill: [[0.0, rgbaStr(spSoft, 0.11)], [1.0, rgbaStr(mixRgb(bo[0], darkBase, 0.20), 0.055)]],
        border: rgbaStr(spSoft, 0.19),
        innerSpec: [
          [0.0, rgbaStr(sp, 0.34)],
          [0.45, rgbaStr(spSoft, 0.07)],
          [1.0, rgbaStr(spSoft, 0.14)],
        ],
      },
      emblem: {
        shadow: "rgba(0, 0, 0, 0.40)",
        bgTop: rgbaStr(spSoft, 0.13),
        bgBot: rgbaStr(mixRgb(bo[0], darkBase, 0.18), 0.055),
        border: rgbaStr(spSoft, 0.22),
        innerSpec: [
          [0.0, rgbaStr(sp, 0.40)],
          [0.45, rgbaStr(spSoft, 0.06)],
          [1.0, rgbaStr(spSoft, 0.14)],
        ],
      },
      dividerColor: rgbaStr(spSoft, 0.095),
      dividerSheen: "rgba(0, 0, 0, 0.25)",
      qBgTop: "rgba(255, 255, 255, 0.056)",
      qBgBot: "rgba(255, 255, 255, 0.036)",
      qBorder: rgbaStr(spSoft, 0.11),
      qInnerTop: rgbaStr(sp, 0.18),
      qInnerBot: rgbaStr(spSoft, 0.08),
      qSealBg: "rgba(255, 255, 255, 0.09)",
      qSealBorder: rgbaStr(spSoft, 0.18),
      qSealFg: pal.fg2,
      avatarBg: "rgba(255, 255, 255, 0.075)",
      avatarBorder: rgbaStr(spSoft, 0.17),
      avatarTopSpec: rgbaStr(sp, 0.28),
      codePillBg: "rgba(255, 255, 255, 0.085)",
      codePillBorder: rgbaStr(spSoft, 0.14),
      codePillFg: pal.codePillFg || pal.fg,
      codePillRadius: 5.5,
      codeBg: rgbaStr(atm.codeTint, 0.86),
      codeHead: rgbaStr(atm.codeHeadTint, 0.88),
      codeBorder: rgbaStr(spSoft, 0.115),
      codeHeadLine: rgbaStr(spSoft, 0.085),
      codeHeadSpec: rgbaStr(spSoft, 0.16),
      codeLangBg: "rgba(255, 255, 255, 0.08)",
      codeLangBorder: rgbaStr(spSoft, 0.13),
      tableBg: rgbaStr(atm.codeTint, 0.78),
      tableHeadBg: rgbaStr(atm.codeHeadTint, 0.86),
      tableBorder: rgbaStr(spSoft, 0.115),
      quoteBg: "rgba(255, 255, 255, 0.050)",
      quoteBorder: rgbaStr(spSoft, 0.11),
      calloutStyles: {
        TIP: { bg: rgbaStr(okRgb, 0.085), border: rgbaStr(okRgb, 0.24), codeBg: "rgba(255, 255, 255, 0.09)", codeBorder: rgbaStr(spSoft, 0.14) },
        WARNING: { bg: rgbaStr(attnRgb, 0.095), border: rgbaStr(attnRgb, 0.26), codeBg: "rgba(255, 255, 255, 0.09)", codeBorder: rgbaStr(spSoft, 0.14) },
        CAUTION: { bg: rgbaStr(dangerRgb, 0.095), border: rgbaStr(dangerRgb, 0.26), codeBg: "rgba(255, 255, 255, 0.09)", codeBorder: rgbaStr(spSoft, 0.14) },
        NOTE: { bg: "rgba(255, 255, 255, 0.056)", border: rgbaStr(spSoft, 0.12), codeBg: "rgba(255, 255, 255, 0.09)", codeBorder: rgbaStr(spSoft, 0.14) },
      },
      emblemDiscBg: rgbaStr(spSoft, 0.11),
      emblemDiscBorder: rgbaStr(spSoft, 0.22),
      emblemHalo: atm.halo,
      qrPadBg: atm.qrPadBg || pal.qrBg || "#dfe5ee",
      qrInnerBorder: "rgba(16, 24, 40, 0.16)",
    };
  }

  function resolvePalette(themeOverride = "") {
    const app = getActiveAppearance(themeOverride);
    const base = Object.assign({}, PALETTE_PRESETS[app.coat][app.theme]);
    base.theme = app.theme;
    base.isDark = app.isDark;
    base.coat = app.coat;
    base.hl = HL_PALETTES[app.theme];
    base.bodyFont = FONT_STACKS[app.fontKey] || FONT_STACKS.sans;
    base.monoFont = FONT_STACKS.mono;
    base.glass = buildGlassTheme(base);
    return base;
  }

  function formatAppearanceBadge(app) {
    const coatName = tr(`share.coat.${app.coat}`, app.coat);
    const themeName = app.isDark ? tr("share.themeDark", "深色") : tr("share.themeLight", "浅色");
    return `${coatName} · ${themeName}`;
  }

