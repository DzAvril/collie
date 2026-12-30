  /* ──────────────────────────────────────────────────────────────────────────
     3b. Pure Static SVG Sanitizer & --collie-* Theme Variable Resolver
     ────────────────────────────────────────────────────────────────────────── */
  const SVG_STATIC_ALLOWED_TAGS = new Set([
    "svg", "g", "defs", "symbol", "use", "title", "desc", "style", "a",
    "path", "rect", "circle", "ellipse", "line", "polyline", "polygon",
    "text", "tspan", "textpath",
    "lineargradient", "radialgradient", "stop",
    "clippath", "mask", "marker", "pattern",
    "filter", "fegaussianblur", "fedropshadow", "feoffset", "femerge",
    "femergenode", "fecolormatrix", "feblend", "fecomposite", "feflood",
  ]);
  const SVG_DRAWABLE_TAGS = new Set([
    "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text", "use",
  ]);
  const SVG_HREF_LOCAL_TAGS = new Set([
    "use", "lineargradient", "radialgradient", "pattern", "filter", "textpath",
  ]);
  const SVG_PAINT_ATTRS = new Set([
    "fill", "stroke", "stop-color", "flood-color", "color",
    "filter", "clip-path", "mask", "marker-start", "marker-mid", "marker-end",
  ]);
  const SVG_STATIC_ALLOWED_ATTRS = new Set([
    "id", "class", "style", "lang", "role", "xmlns", "xmlns:xlink", "version", "baseprofile", "xml:space",
    "aria-label", "aria-labelledby", "aria-describedby", "aria-hidden", "viewbox", "preserveaspectratio",
    "x", "y", "x1", "y1", "x2", "y2", "cx", "cy", "r", "rx", "ry", "width", "height", "d", "points", "pathlength",
    "dx", "dy", "rotate", "textlength", "lengthadjust", "startoffset",
    "fill", "fill-opacity", "fill-rule", "stroke", "stroke-width", "stroke-opacity", "stroke-linecap", "stroke-linejoin",
    "stroke-dasharray", "stroke-dashoffset", "stroke-miterlimit", "opacity", "color", "visibility", "display", "overflow",
    "paint-order", "vector-effect", "shape-rendering", "text-rendering", "color-interpolation", "color-interpolation-filters",
    "mix-blend-mode", "isolation", "font-family", "font-size", "font-weight", "font-style", "font-variant", "font-stretch",
    "letter-spacing", "word-spacing", "text-anchor", "dominant-baseline", "alignment-baseline", "baseline-shift",
    "text-decoration", "direction", "unicode-bidi", "writing-mode", "transform", "transform-origin", "transform-box",
    "clip-path", "clip-rule", "clippathunits", "mask", "maskunits", "maskcontentunits",
    "marker-start", "marker-mid", "marker-end", "markerwidth", "markerheight", "markerunits", "refx", "refy", "orient",
    "gradientunits", "gradienttransform", "spreadmethod", "fx", "fy", "fr", "offset", "stop-color", "stop-opacity",
    "patternunits", "patterncontentunits", "patterntransform",
    "filter", "filterunits", "primitiveunits", "in", "in2", "result", "stddeviation", "edgemode",
    "flood-color", "flood-opacity", "mode", "operator", "k1", "k2", "k3", "k4", "values", "type", "slope", "intercept",
    "href", "xlink:href",
  ]);
  const SVG_STATIC_STYLE_PROPS = new Set([
    "fill", "fill-opacity", "fill-rule", "stroke", "stroke-width", "stroke-opacity", "stroke-linecap", "stroke-linejoin",
    "stroke-dasharray", "stroke-dashoffset", "stroke-miterlimit", "opacity", "color", "visibility", "display", "paint-order",
    "font", "font-family", "font-size", "font-weight", "font-style", "font-variant", "text-anchor", "dominant-baseline",
    "alignment-baseline", "letter-spacing", "word-spacing", "transform", "transform-box", "transform-origin", "translate",
    "scale", "rotate", "vector-effect", "clip-path", "clip-rule", "mask", "filter", "marker-start", "marker-mid", "marker-end",
    "rx", "ry", "stop-color", "stop-opacity", "mix-blend-mode", "shape-rendering", "text-rendering", "text-decoration",
  ]);
  const SVG_CANONICAL_TAGS = {
    lineargradient: "linearGradient",
    radialgradient: "radialGradient",
    clippath: "clipPath",
    textpath: "textPath",
    fegaussianblur: "feGaussianBlur",
    fedropshadow: "feDropShadow",
    feoffset: "feOffset",
    femerge: "feMerge",
    femergenode: "feMergeNode",
    fecolormatrix: "feColorMatrix",
    feblend: "feBlend",
    fecomposite: "feComposite",
    feflood: "feFlood",
  };
  const SVG_CANONICAL_ATTRS = {
    viewbox: "viewBox",
    preserveaspectratio: "preserveAspectRatio",
    pathlength: "pathLength",
    textlength: "textLength",
    lengthadjust: "lengthAdjust",
    startoffset: "startOffset",
    baseprofile: "baseProfile",
    clippathunits: "clipPathUnits",
    maskunits: "maskUnits",
    maskcontentunits: "maskContentUnits",
    markerwidth: "markerWidth",
    markerheight: "markerHeight",
    markerunits: "markerUnits",
    refx: "refX",
    refy: "refY",
    gradientunits: "gradientUnits",
    gradienttransform: "gradientTransform",
    spreadmethod: "spreadMethod",
    patternunits: "patternUnits",
    patterncontentunits: "patternContentUnits",
    patterntransform: "patternTransform",
    filterunits: "filterUnits",
    primitiveunits: "primitiveUnits",
    stddeviation: "stdDeviation",
    edgemode: "edgeMode",
  };

  function hashSvgScope(str) {
    let h = 2166136261;
    const s = String(str || "");
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 16777619);
    }
    return "scs_" + (h >>> 0).toString(36);
  }

  function decodeXmlEntities(str) {
    return String(str ?? "").replace(/&(?:#x([0-9a-fA-F]+)|#(\d+)|(amp|lt|gt|quot|apos));/g, (m, hex, dec, named) => {
      if (named) {
        if (named === "amp") return "&";
        if (named === "lt") return "<";
        if (named === "gt") return ">";
        if (named === "quot") return '"';
        if (named === "apos") return "'";
      }
      const cp = hex ? parseInt(hex, 16) : parseInt(dec, 10);
      if (!Number.isFinite(cp) || cp <= 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) return "";
      try { return String.fromCodePoint(cp); } catch { return ""; }
    });
  }

  function collieSvgThemeVars(pal) {
    const p = pal || resolvePalette();
    const fontSan = String(p.bodyFont || FONT_STACKS.sans).replace(/"/g, "'");
    const monoSan = String(p.monoFont || FONT_STACKS.mono).replace(/"/g, "'");
    return {
      "--collie-bg": p.cardBg || p.bg,
      "--collie-surface": p.bg2,
      "--collie-surface-2": p.bg3 || p.bg2,
      "--collie-ink": p.fg,
      "--collie-fg": p.fg,
      "--collie-fg-2": p.fg2,
      "--collie-muted": p.fg3,
      "--collie-line": p.line,
      "--collie-line-2": p.line2,
      "--collie-accent": p.accent,
      "--collie-on-accent": p.onAccent,
      "--collie-ok": p.ok,
      "--collie-attn": p.attn || p.accent,
      "--collie-danger": p.danger,
      "--collie-font": fontSan,
      "--collie-mono": monoSan,
    };
  }

  function resolveCollieCssVars(raw, varMap) {
    let s = String(raw ?? "");
    if (!/var\s*\(/i.test(s)) return s;
    for (let pass = 0; pass < 4; pass++) {
      let changed = false;
      let out = "";
      let i = 0;
      while (i < s.length) {
        const m = s.slice(i).match(/^var\s*\(/i);
        if (!m) {
          out += s[i++];
          continue;
        }
        const start = i + m[0].length;
        let depth = 1;
        let j = start;
        let q = "";
        let commaIdx = -1;
        while (j < s.length && depth > 0) {
          const ch = s[j];
          if (q) {
            if (ch === q) q = "";
          } else if (ch === '"' || ch === "'") {
            q = ch;
          } else if (ch === "(") {
            depth++;
          } else if (ch === ")") {
            depth--;
            if (depth === 0) break;
          } else if (ch === "," && depth === 1 && commaIdx < 0) {
            commaIdx = j;
          }
          j++;
        }
        if (depth !== 0) {
          out += s.slice(i);
          break;
        }
        const name = (commaIdx >= 0 ? s.slice(start, commaIdx) : s.slice(start, j)).trim().toLowerCase();
        const fallback = commaIdx >= 0 ? s.slice(commaIdx + 1, j).trim() : "";
        if (Object.prototype.hasOwnProperty.call(varMap, name)) {
          out += varMap[name];
          changed = true;
        } else if (name.startsWith("--collie-")) {
          out += fallback || varMap["--collie-fg"];
          changed = true;
        } else {
          out += s.slice(i, j + 1);
        }
        i = j + 1;
      }
      s = out;
      if (!changed || !/var\s*\(/i.test(s)) break;
    }
    return s;
  }

  function scopeSvgId(rawId, scopeId) {
    const clean = String(rawId || "").trim();
    if (!/^[A-Za-z_][A-Za-z0-9_.:-]*$/.test(clean)) return "";
    return clean.startsWith(scopeId + "_") ? clean : `${scopeId}_${clean}`;
  }

  function normalizeSvgCss(raw) {
    const s = String(raw || "").replace(/\u0000/g, "").replace(/\r\n?/g, "\n").replace(/\\\n/g, "");
    const stripComments = (str) => str.replace(/\/\*[\s\S]*?(?:\*\/|$)/g, "");
    const decodeEscapes = (str) => str
      .replace(/\\([0-9a-fA-F]{1,6})[ \t\n\f]?/g, (_, hex) => {
        const cp = parseInt(hex, 16);
        if (!Number.isFinite(cp) || cp <= 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) return "";
        try { return String.fromCodePoint(cp); } catch { return ""; }
      })
      .replace(/\\([^\n\f0-9a-fA-F])/g, "$1");
    return stripComments(decodeEscapes(stripComments(s)));
  }

  function splitCssTopLevel(str, sep) {
    const parts = [];
    let start = 0, depth = 0, q = "";
    for (let i = 0; i < str.length; i++) {
      const ch = str[i];
      if (q) { if (ch === q) q = ""; continue; }
      if (ch === '"' || ch === "'") { q = ch; continue; }
      if (ch === "(") depth++;
      else if (ch === ")" && depth > 0) depth--;
      else if (ch === sep && depth === 0) {
        parts.push(str.slice(start, i));
        start = i + 1;
      }
    }
    parts.push(str.slice(start));
    return parts;
  }

  function hasUnsafeSvgUri(val) {
    const compact = String(val || "").replace(/[\u0000-\u0020]+/g, "");
    return /(?:https?|javascript|vbscript|data|file):|\/\//i.test(compact)
      || /expression\s*\(|(?:behavior|-moz-binding)\b|(?:image-set|cross-fade|element)\s*\(|@import/i.test(String(val || ""));
  }

  function sanitizeSvgUrlRefs(val, scopeId) {
    const s = String(val || "");
    if (!/\burl\s*\(/i.test(s)) return s;
    let out = "", pos = 0;
    const re = /\burl\s*\(/gi;
    let m;
    while ((m = re.exec(s)) !== null) {
      out += s.slice(pos, m.index);
      const openEnd = m.index + m[0].length;
      const closeIdx = s.indexOf(")", openEnd);
      if (closeIdx < 0) return null;
      const inner = s.slice(openEnd, closeIdx).trim().replace(/^(['"])(.*)\1$/, "$2").trim();
      if (!inner.startsWith("#")) return null;
      const scoped = scopeSvgId(inner.slice(1), scopeId);
      if (!scoped) return null;
      out += `url(#${scoped})`;
      pos = closeIdx + 1;
      re.lastIndex = pos;
    }
    out += s.slice(pos);
    return out;
  }

  function sanitizeStaticSvgDecls(rawDecls, scopeId, varMap) {
    const norm = resolveCollieCssVars(normalizeSvgCss(rawDecls), varMap);
    const out = [];
    for (const part of splitCssTopLevel(norm, ";")) {
      const idx = part.indexOf(":");
      if (idx <= 0) continue;
      const prop = part.slice(0, idx).trim().toLowerCase();
      if (!SVG_STATIC_STYLE_PROPS.has(prop)) continue;
      let val = part.slice(idx + 1).trim().replace(/\s*!important\s*$/i, "").trim();
      if (!val || /[{};<>&]/.test(val) || hasUnsafeSvgUri(val)) continue;
      const urlChecked = sanitizeSvgUrlRefs(val, scopeId);
      if (urlChecked === null) continue;
      val = urlChecked;
      out.push(`${prop}:${val}`);
    }
    return out.join(";");
  }

  function sanitizeStaticSvgStyleSheet(rawCss, scopeId, varMap) {
    const css = normalizeSvgCss(rawCss);
    const out = [];
    const n = css.length;
    let i = 0;
    while (i < n) {
      while (i < n && /[\s;]/.test(css[i])) i++;
      if (i >= n) break;
      const start = i;
      let q = "";
      while (i < n) {
        const ch = css[i];
        if (q) { if (ch === q) q = ""; i++; continue; }
        if (ch === '"' || ch === "'") { q = ch; i++; continue; }
        if (ch === "{" || ch === ";") break;
        i++;
      }
      if (i >= n) break;
      const prelude = css.slice(start, i).trim();
      if (css[i] === ";") { i++; continue; }
      i++; // consume '{'
      const bodyStart = i;
      let depth = 1;
      q = "";
      while (i < n && depth > 0) {
        const ch = css[i];
        if (q) { if (ch === q) q = ""; i++; continue; }
        if (ch === '"' || ch === "'") { q = ch; i++; continue; }
        if (ch === "{") depth++;
        else if (ch === "}") depth--;
        if (depth > 0) i++;
      }
      if (depth !== 0) break;
      const body = css.slice(bodyStart, i);
      i++; // consume '}'
      if (!prelude || prelude.startsWith("@")) continue; // strip @import/@font-face/@keyframes/@media
      const sels = [];
      for (const rawSel of prelude.split(",")) {
        let sel = rawSel.trim().replace(/\s+/g, " ");
        if (!sel || /[\[\]{};@\\"'<>:]/.test(sel)) continue;
        if (!/^[A-Za-z0-9_\s.*#>+~-]+$/.test(sel)) continue;
        if (/(?:^|[\s>+~])(?:html|body|head|script|style)(?=$|[\s>+~.#])/i.test(sel)) continue;
        sel = sel.replace(/#([A-Za-z_][A-Za-z0-9_.:-]*)/g, (_, id) => {
          const scoped = scopeSvgId(id, scopeId);
          return scoped ? `#${scoped}` : `#${id}`;
        });
        if (/^svg(?=$|[\s>+~.#])/i.test(sel)) {
          sel = `svg[data-svg-scope="${scopeId}"]` + sel.slice(3);
        } else {
          sel = `[data-svg-scope="${scopeId}"] ${sel}`;
        }
        sels.push(sel);
      }
      if (!sels.length) continue;
      const decls = sanitizeStaticSvgDecls(body, scopeId, varMap);
      if (decls) out.push(`${sels.join(",")}{${decls}}`);
    }
    return out.join("\n");
  }

  function svgNeedsLightCanvas(rawSrc, pal) {
    if (!pal || !pal.isDark) return false;
    const raw = String(rawSrc || "");
    if (!raw) return false;
    if (/currentColor|prefers-color-scheme|--collie-/i.test(raw)) return false;
    if (/<rect\b[^>]*fill\s*=\s*["']\s*(?:#(?:0[0-9a-f]|1[0-9a-f]|2[0-9a-f])[0-9a-f]{3,5}|#(?:0|1|2)[0-9a-f]{2}|black|rgb\(\s*[0-4]\d)/i.test(raw)) {
      return false;
    }
    if (/(?:stroke|fill)\s*=\s*["']\s*(?:#(?:d|e|f)[0-9a-f]{2,5}|white)/i.test(raw)
      && !/(?:stroke|fill)\s*=\s*["']\s*(?:#(?:0|1|2|3)[0-9a-f]{2,5}|black)/i.test(raw)) {
      return false;
    }
    return true;
  }

  function parseSvgTagAttrs(rawAttrStr) {
    const attrs = [];
    const s = String(rawAttrStr || "");
    const re = /([A-Za-z_:][A-Za-z0-9_.:-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/g;
    let m;
    while ((m = re.exec(s)) !== null) {
      const val = m[2] !== undefined ? m[2] : (m[3] !== undefined ? m[3] : (m[4] !== undefined ? m[4] : ""));
      attrs.push([m[1], decodeXmlEntities(val)]);
    }
    return attrs;
  }

  function sanitizeAndThemeSvg(rawInput, pal, sanitize = false) {
    const raw = String(rawInput ?? "").replace(/^\uFEFF/, "").replace(/\u0000/g, "").trim();
    if (!raw || !/<svg[\s>]/i.test(raw)) return null;

    const p = pal || resolvePalette();
    const lightCanvas = svgNeedsLightCanvas(raw, p);
    const varMap = collieSvgThemeVars(p);
    const scopeId = hashSvgScope(raw);

    // Strip processing instructions, DOCTYPE/ENTITY declarations, and comments before parsing
    const cleanedSrc = raw
      .replace(/<\?[\s\S]*?\?>/g, "")
      .replace(/<!DOCTYPE\b[\s\S]*?(?:\[[\s\S]*?\]\s*)?>/gi, "")
      .replace(/<!(?:ENTITY|ELEMENT|ATTLIST|NOTATION)\b[^>]*>/gi, "")
      .replace(/<!--[\s\S]*?-->/g, "");

    const svgStart = cleanedSrc.search(/<svg(?=[\s>\/])/i);
    if (svgStart < 0) return null;

    const stack = [];
    let rootNode = null;
    let skipDepth = 0;
    let skipTag = "";
    let pos = svgStart;
    const len = cleanedSrc.length;

    while (pos < len) {
      const lt = cleanedSrc.indexOf("<", pos);
      if (lt < 0) {
        if (skipDepth === 0 && stack.length > 0) {
          stack[stack.length - 1].children.push({ type: "text", text: decodeXmlEntities(cleanedSrc.slice(pos)) });
        }
        break;
      }
      if (lt > pos && skipDepth === 0 && stack.length > 0) {
        stack[stack.length - 1].children.push({ type: "text", text: decodeXmlEntities(cleanedSrc.slice(pos, lt)) });
      }
      if (cleanedSrc.startsWith("<![CDATA[", lt)) {
        const cdEnd = cleanedSrc.indexOf("]]>", lt + 9);
        const rawCd = cdEnd >= 0 ? cleanedSrc.slice(lt + 9, cdEnd) : cleanedSrc.slice(lt + 9);
        if (skipDepth === 0 && stack.length > 0) {
          stack[stack.length - 1].children.push({ type: "text", text: rawCd });
        }
        pos = cdEnd >= 0 ? cdEnd + 3 : len;
        continue;
      }

      // Find end of tag respecting quoted attribute values
      let gt = lt + 1;
      let q = "";
      while (gt < len) {
        const ch = cleanedSrc[gt];
        if (q) { if (ch === q) q = ""; }
        else if (ch === '"' || ch === "'") q = ch;
        else if (ch === ">") break;
        gt++;
      }
      if (gt >= len) break;

      const rawTagInner = cleanedSrc.slice(lt + 1, gt).trim();
      pos = gt + 1;
      if (!rawTagInner || rawTagInner.startsWith("!") || rawTagInner.startsWith("?")) continue;

      // Closing tag
      if (rawTagInner.startsWith("/")) {
        const closeName = rawTagInner.slice(1).trim().split(/\s+/)[0].toLowerCase().replace(/^svg:/, "");
        if (skipDepth > 0) {
          if (closeName === skipTag) skipDepth--;
          continue;
        }
        for (let si = stack.length - 1; si >= 0; si--) {
          if (stack[si].lowTag === closeName) {
            stack.length = si;
            break;
          }
        }
        if (stack.length === 0 && rootNode) break;
        continue;
      }

      const selfClosing = rawTagInner.endsWith("/");
      const tagBody = selfClosing ? rawTagInner.slice(0, -1).trim() : rawTagInner;
      const nameMatch = tagBody.match(/^([A-Za-z_:][A-Za-z0-9_.:-]*)/);
      if (!nameMatch) continue;
      const rawName = nameMatch[1];
      const hasDisallowedNs = rawName.includes(":") && !/^svg:/i.test(rawName);
      const lowTag = rawName.toLowerCase().replace(/^svg:/, "");
      const attrPart = tagBody.slice(rawName.length);

      // Inside a skipped unsafe subtree
      if (skipDepth > 0) {
        if (!selfClosing && lowTag === skipTag) skipDepth++;
        continue;
      }

      // Raw-text skip for <script> so '<' inside JS never breaks tag scan
      if (lowTag === "script" || hasDisallowedNs || !SVG_STATIC_ALLOWED_TAGS.has(lowTag)) {
        if (lowTag === "script" && !selfClosing) {
          const endRe = /<\/\s*(?:svg:)?script\s*>/gi;
          endRe.lastIndex = pos;
          const em = endRe.exec(cleanedSrc);
          pos = em ? endRe.lastIndex : len;
        } else if (!selfClosing) {
          skipDepth = 1;
          skipTag = lowTag;
        }
        continue;
      }

      // Special raw-text handling for <style>
      if (lowTag === "style") {
        if (!selfClosing) {
          const endRe = /<\/\s*(?:svg:)?style\s*>/gi;
          endRe.lastIndex = pos;
          const em = endRe.exec(cleanedSrc);
          const rawCss = em ? cleanedSrc.slice(pos, em.index) : cleanedSrc.slice(pos);
          pos = em ? endRe.lastIndex : len;
          const unwrapped = rawCss.replace(/<!\[CDATA\[([\s\S]*?)\]\]>/g, "$1");
          if (stack.length > 0) {
            stack[stack.length - 1].children.push({
              type: "elem",
              lowTag: "style",
              tag: "style",
              attrs: [],
              children: [{ type: "text", text: unwrapped }],
            });
          }
        }
        continue;
      }

      const node = {
        type: "elem",
        lowTag,
        tag: SVG_CANONICAL_TAGS[lowTag] || lowTag,
        attrs: parseSvgTagAttrs(attrPart),
        children: [],
      };
      if (!rootNode) {
        if (lowTag !== "svg") continue;
        rootNode = node;
      } else if (stack.length > 0) {
        stack[stack.length - 1].children.push(node);
      }
      if (!selfClosing) {
        stack.push(node);
      } else if (node === rootNode) {
        break;
      }
    }

    if (!rootNode) return null;

    let usesXlink = false;
    let drawableCount = 0;
    let titleText = "";

    const sanitizeNode = (node, isRoot) => {
      if (node.type === "text") return node;
      const lowTag = node.lowTag;
      if (lowTag === "style") {
        const cssRaw = node.children.map((c) => (c.type === "text" ? c.text : "")).join("");
        const cleanCss = sanitizeStaticSvgStyleSheet(cssRaw, scopeId, varMap);
        if (!cleanCss) return null;
        return { type: "elem", lowTag: "style", tag: "style", attrs: [], children: [{ type: "text", text: cleanCss }] };
      }

      const cleanAttrs = new Map();
      for (const [rawKey, rawVal] of node.attrs) {
        const lowKey = rawKey.toLowerCase();
        if (/^on/i.test(lowKey)) continue;
        if (lowKey === "xmlns") {
          if (isRoot && rawVal.trim() === SVG_NS) cleanAttrs.set("xmlns", SVG_NS);
          continue;
        }
        if (lowKey === "xmlns:xlink") {
          if (isRoot && rawVal.trim() === XLINK_NS) cleanAttrs.set("xmlns:xlink", XLINK_NS);
          continue;
        }
        if (lowKey.startsWith("xmlns:")) continue;
        if (!SVG_STATIC_ALLOWED_ATTRS.has(lowKey)) continue;

        const canonKey = SVG_CANONICAL_ATTRS[lowKey] || lowKey;
        let val = String(rawVal ?? "").trim();

        if (lowKey === "id") {
          const scoped = scopeSvgId(val, scopeId);
          if (scoped) cleanAttrs.set("id", scoped);
          continue;
        }
        if (lowKey === "aria-labelledby" || lowKey === "aria-describedby") {
          const ids = val.split(/\s+/).map((id) => scopeSvgId(id, scopeId)).filter(Boolean);
          if (ids.length) cleanAttrs.set(canonKey, ids.join(" "));
          continue;
        }
        if (lowKey === "href" || lowKey === "xlink:href") {
          if (isRoot || !SVG_HREF_LOCAL_TAGS.has(lowTag) || !val.startsWith("#")) continue;
          const scoped = scopeSvgId(val.slice(1), scopeId);
          if (!scoped) continue;
          if (lowKey === "xlink:href") usesXlink = true;
          cleanAttrs.set(lowKey, "#" + scoped);
          continue;
        }
        if (lowKey === "style") {
          const cleanedStyle = sanitizeStaticSvgDecls(val, scopeId, varMap);
          if (cleanedStyle) cleanAttrs.set("style", cleanedStyle);
          continue;
        }

        val = resolveCollieCssVars(val, varMap);
        if (hasUnsafeSvgUri(val)) continue;
        if (SVG_PAINT_ATTRS.has(lowKey)) {
          const rewritten = sanitizeSvgUrlRefs(val, scopeId);
          if (rewritten === null) continue;
          val = rewritten;
        }
        cleanAttrs.set(canonKey, val);
      }

      const nextChildren = [];
      for (const ch of node.children) {
        if (ch.type === "text") {
          let txt = ch.text;
          if (lowTag === "title" && !titleText && txt.trim()) {
            titleText = txt.trim();
          }
          if (sanitize && (lowTag === "text" || lowTag === "tspan" || lowTag === "title" || lowTag === "desc")) {
            txt = splitSensitiveSegments(txt, true).map((seg) => (seg.kind === "masked" ? "•••" : seg.text)).join("");
          }
          if (txt) nextChildren.push({ type: "text", text: txt });
        } else {
          const sanitizedChild = sanitizeNode(ch, false);
          if (sanitizedChild) nextChildren.push(sanitizedChild);
        }
      }

      if (SVG_DRAWABLE_TAGS.has(lowTag)) drawableCount++;
      return { type: "elem", lowTag, tag: node.tag, attrs: cleanAttrs, children: nextChildren };
    };

    const cleanRoot = sanitizeNode(rootNode, true);
    if (!cleanRoot || drawableCount === 0) return null;

    // Extract or synthesize viewBox dimensions
    let vbW = 0, vbH = 0;
    const vbRaw = cleanRoot.attrs.get("viewBox") || "";
    const vbNums = vbRaw.trim().split(/[\s,]+/).map(Number);
    if (vbNums.length === 4 && vbNums.every(Number.isFinite) && vbNums[2] > 0 && vbNums[3] > 0) {
      vbW = vbNums[2];
      vbH = vbNums[3];
    } else {
      const aw = parseFloat(cleanRoot.attrs.get("width") || "");
      const ah = parseFloat(cleanRoot.attrs.get("height") || "");
      if (Number.isFinite(aw) && aw > 0 && Number.isFinite(ah) && ah > 0) {
        vbW = aw;
        vbH = ah;
      } else {
        vbW = 480;
        vbH = 220;
      }
      cleanRoot.attrs.set("viewBox", `0 0 ${vbW} ${vbH}`);
    }

    cleanRoot.attrs.set("xmlns", SVG_NS);
    if (usesXlink) cleanRoot.attrs.set("xmlns:xlink", XLINK_NS);
    else cleanRoot.attrs.delete("xmlns:xlink");
    cleanRoot.attrs.set("data-svg-scope", scopeId);
    const rootInk = lightCanvas ? "#111111" : p.fg;
    if (!cleanRoot.attrs.has("color")) cleanRoot.attrs.set("color", rootInk);
    cleanRoot.attrs.delete("width");
    cleanRoot.attrs.delete("height");

    const serialize = (node, rootDimOverride = null) => {
      if (node.type === "text") return esc(node.text);
      const attrs = new Map(node.attrs);
      if (rootDimOverride) {
        attrs.set("width", String(rootDimOverride.w));
        attrs.set("height", String(rootDimOverride.h));
      }
      let attrStr = "";
      for (const [k, v] of attrs.entries()) {
        attrStr += ` ${k}="${esc(v)}"`;
      }
      if (!node.children.length) return `<${node.tag}${attrStr}/>`;
      if (node.lowTag === "style") {
        // CSS text inside <style> must not escape quotes/combinators, only guard '</style'
        const cssText = node.children.map((c) => c.text).join("").replace(/<\/style/gi, "<\\/style");
        return `<style>${cssText}</style>`;
      }
      const inner = node.children.map((c) => serialize(c, null)).join("");
      return `<${node.tag}${attrStr}>${inner}</${node.tag}>`;
    };

    const svgHtml = serialize(cleanRoot, null);
    return {
      svgHtml,
      toCanvasXml(drawW, drawH, scale = 2) {
        const pxW = Math.max(1, Math.round(drawW * scale));
        const pxH = Math.max(1, Math.round(drawH * scale));
        return serialize(cleanRoot, { w: pxW, h: pxH });
      },
      vbW,
      vbH,
      lightCanvas,
      title: sanitize && titleText
        ? splitSensitiveSegments(titleText, true).map((seg) => (seg.kind === "masked" ? "•••" : seg.text)).join("")
        : titleText,
      scopeId,
    };
  }

  function svgToDataUrl(svgXml) {
    return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(String(svgXml || ""));
  }

