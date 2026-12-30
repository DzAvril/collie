  function parseSafePastedHttpUrl(rawHref) {
    const cleaned = String(rawHref || "").replace(/[\u0000-\u001f\u007f]+/g, "").trim();
    if (!/^https?:\/\/[^\/\s]/i.test(cleaned)) return null;
    let parsed;
    try {
      parsed = new URL(cleaned);
    } catch {
      return null;
    }
    if ((parsed.protocol !== "http:" && parsed.protocol !== "https:") || !parsed.hostname) return null;
    return { raw: cleaned, parsed };
  }
  function encodeMarkdownUrl(url) {
    const s = String(url || "").replace(/[\s<>"]/g, (ch) => (ch === " " ? "%20" : encodeURIComponent(ch)));
    const openStack = [];
    const bad = new Set();
    for (let i = 0; i < s.length; i++) {
      const ch = s[i];
      if (ch === "(") openStack.push(i);
      else if (ch === ")") {
        if (openStack.length) openStack.pop();
        else bad.add(i);
      }
    }
    for (let i = 0; i < openStack.length; i++) bad.add(openStack[i]);
    if (!bad.size) return s;
    let out = "";
    for (let i = 0; i < s.length; i++) {
      out += bad.has(i) ? (s[i] === "(" ? "%28" : "%29") : s[i];
    }
    return out;
  }
  function stripPastedZeroWidth(s) {
    let out = String(s || "").replace(/[\u200B\u200C\u2060\uFEFF]/g, "");
    if (!out.includes("\u200D")) return out;
    const cps = [...out];
    const kept = [];
    const isEmojiCp = (cp) => {
      const v = cp ? cp.codePointAt(0) : 0;
      return v >= 0x2600 && (v <= 0x27BF || v >= 0x1F000 || v === 0xFE0F);
    };
    for (let i = 0; i < cps.length; i++) {
      if (cps[i] === "\u200D" && !(isEmojiCp(cps[i - 1]) && isEmojiCp(cps[i + 1]))) continue;
      kept.push(cps[i]);
    }
    return kept.join("");
  }
  function isLabelEquivalentToUrl(label, rawHref, parsedUrl) {
    const l = String(label || "").trim();
    const h = String(rawHref || "").trim();
    if (!l || !h) return false;
    if (l === h) return true;
    const stripSlash = (x) => x.replace(/\/+$/, "");
    if (stripSlash(l) === stripSlash(h)) return true;
    if (parsedUrl) {
      try {
        const lu = new URL(l);
        if (lu.href === parsedUrl.href || stripSlash(lu.href) === stripSlash(parsedUrl.href)) return true;
      } catch {}
    }
    return false;
  }
  function extractPastedRichLinks(html, plain) {
    const rawHtml = String(html || "");
    if (!rawHtml || !/<a\b/i.test(rawHtml) || typeof DOMParser !== "function") return null;
    let doc;
    try {
      doc = new DOMParser().parseFromString(rawHtml, "text/html");
    } catch {
      return null;
    }
    if (!doc || !doc.body) return null;

    const skipTags = new Set(["IMG", "SVG", "SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "HEAD", "META", "LINK", "TITLE", "IFRAME", "OBJECT", "EMBED"]);
    const blockTags = new Set(["BODY", "P", "DIV", "LI", "UL", "OL", "BLOCKQUOTE", "H1", "H2", "H3", "H4", "H5", "H6", "TR", "TABLE", "THEAD", "TBODY", "TFOOT", "SECTION", "ARTICLE", "HEADER", "FOOTER", "MAIN", "NAV", "ASIDE", "PRE", "HR", "DT", "DD", "DL", "FIGURE", "FIGCAPTION"]);
    const cellTags = new Set(["TD", "TH"]);

    const nextNonCommentSibling = (node) => {
      const parent = node?.parentNode;
      const kids = parent?.childNodes;
      if (!kids || !kids.length) return null;
      let found = false;
      for (let i = 0; i < kids.length; i++) {
        if (!found) {
          if (kids[i] === node) found = true;
          continue;
        }
        if (kids[i]?.nodeType !== 8) return kids[i];
      }
      return null;
    };

    const extractAnchorRawText = (anchorEl) => {
      let buf = "";
      const walkInner = (node) => {
        if (!node) return;
        if (node.nodeType === 3) {
          buf += node.nodeValue || "";
          return;
        }
        if (node.nodeType !== 1) return;
        const tag = String(node.tagName || "").toUpperCase();
        if (skipTags.has(tag)) return;
        if (tag === "BR") {
          buf += " ";
          return;
        }
        const isBlk = blockTags.has(tag);
        if (isBlk && buf && !/[\s\u00A0]$/.test(buf)) buf += " ";
        const kids = node.childNodes || [];
        for (let i = 0; i < kids.length; i++) walkInner(kids[i]);
        if (isBlk && buf && !/[\s\u00A0]$/.test(buf)) buf += " ";
      };
      const kids = anchorEl.childNodes || [];
      for (let i = 0; i < kids.length; i++) walkInner(kids[i]);
      return buf;
    };

    let out = "";
    let pendingBreak = false;
    let pendingCellTab = false;
    let afterLinkTrailSpace = false;
    const validLinks = [];

    const flushSeparators = () => {
      if (pendingBreak && out) {
        out += "\n";
        pendingBreak = false;
        pendingCellTab = false;
        afterLinkTrailSpace = false;
      } else if (pendingCellTab && out && !out.endsWith("\n")) {
        out += "\t";
        pendingCellTab = false;
        afterLinkTrailSpace = false;
      }
    };

    const walk = (node, inPre) => {
      if (!node) return;
      if (node.nodeType === 3) {
        let text = String(node.nodeValue || "").replace(/\r\n?/g, "\n");
        if (!text) return;
        if (inPre) {
          flushSeparators();
          out += text;
          afterLinkTrailSpace = false;
          return;
        }
        text = text.replace(/\u00A0/g, " ").replace(/[\u200B\uFEFF]/g, "");
        if (!text) return;
        const parentTag = String(node.parentNode?.tagName || "").toUpperCase();
        const nextSib = nextNonCommentSibling(node);
        const nextTag = nextSib?.nodeType === 1 ? String(nextSib.tagName || "").toUpperCase() : "";
        const atBlockStart = !out || out.endsWith("\n") || pendingBreak;
        const atBlockEnd = blockTags.has(nextTag) || (!nextSib && blockTags.has(parentTag));
        if (/^[\t\n ]+$/.test(text) && text.includes("\n")) {
          if (atBlockStart || atBlockEnd) return;
          text = " ";
        } else if (text.includes("\n")) {
          if (atBlockStart) text = text.replace(/^\n[\t ]*/, "");
          if (atBlockEnd) text = text.replace(/\n[\t ]*$/, "");
          if (!text) return;
        }
        if (afterLinkTrailSpace && text.startsWith(" ")) {
          text = text.slice(1);
          afterLinkTrailSpace = false;
          if (!text) return;
        }
        flushSeparators();
        out += text;
        afterLinkTrailSpace = false;
        return;
      }
      if (node.nodeType !== 1) return;
      const tag = String(node.tagName || "").toUpperCase();
      if (skipTags.has(tag)) return;
      if (tag === "BR") {
        flushSeparators();
        out += "\n";
        pendingBreak = false;
        afterLinkTrailSpace = false;
        return;
      }
      if (tag === "A" && !inPre) {
        const cleanedText = stripPastedZeroWidth(extractAnchorRawText(node)).replace(/[\u00A0\r\n\t ]+/g, " ");
        const label = cleanedText.trim();
        if (!label) return;
        const lead = cleanedText.startsWith(" ") ? " " : "";
        const trail = cleanedText.endsWith(" ") && cleanedText.length > 1 ? " " : "";
        const urlInfo = parseSafePastedHttpUrl(node.getAttribute?.("href") || "");
        flushSeparators();
        if (lead && !out.endsWith(" ") && !out.endsWith("\n")) out += lead;
        if (!urlInfo) {
          out += label;
        } else {
          const encodedHref = encodeMarkdownUrl(urlInfo.raw);
          validLinks.push({ raw: urlInfo.raw, encoded: encodedHref, parsedHref: urlInfo.parsed.href, parsed: urlInfo.parsed });
          if (isLabelEquivalentToUrl(label, urlInfo.raw, urlInfo.parsed)) {
            out += encodedHref;
          } else {
            const escapedLabel = label.replace(/([\[\]])/g, "\\$1");
            out += `[${escapedLabel}](${encodedHref})`;
          }
        }
        if (trail) {
          out += trail;
          afterLinkTrailSpace = true;
        } else {
          afterLinkTrailSpace = false;
        }
        return;
      }
      const isPre = inPre || tag === "PRE";
      const isBlock = blockTags.has(tag) && node !== doc.body;
      const isCell = cellTags.has(tag);
      if (isBlock && out && !out.endsWith("\n")) pendingBreak = true;
      const kids = node.childNodes || [];
      for (let i = 0; i < kids.length; i++) walk(kids[i], isPre);
      if (isBlock && out && !out.endsWith("\n")) pendingBreak = true;
      else if (isCell && out && !out.endsWith("\n")) pendingCellTab = true;
    };

    const rootKids = doc.body.childNodes || [];
    for (let i = 0; i < rootKids.length; i++) walk(rootKids[i], false);

    if (!validLinks.length || !out) return null;
    const plainStr = String(plain || "");
    if (plainStr) {
      const urlCharRe = /[A-Za-z0-9._~:/?#\[\]@!$&'()*+,;=-]/;
      const isInPlain = (item) => {
        if (plainStr.includes(item.raw) || plainStr.includes(item.encoded) || (item.parsedHref && plainStr.includes(item.parsedHref))) return true;
        if (item.raw.endsWith("/") && item.parsed.pathname === "/" && !item.parsed.search && !item.parsed.hash) {
          const noTrail = item.raw.slice(0, -1);
          let idx = plainStr.indexOf(noTrail);
          while (idx >= 0) {
            const nextCh = plainStr[idx + noTrail.length] || "";
            if (!nextCh || !urlCharRe.test(nextCh)) return true;
            idx = plainStr.indexOf(noTrail, idx + 1);
          }
        }
        return false;
      };
      if (validLinks.every(isInPlain)) return null;
    }
    return out;
  }
  function insertPastedText(ta, text) {
    if (!ta || ta.readOnly || ta.disabled) return false;
    const converted = String(text ?? "");
    const before = String(ta.value ?? "");
    const start = typeof ta.selectionStart === "number" ? ta.selectionStart : before.length;
    const end = typeof ta.selectionEnd === "number" ? ta.selectionEnd : start;
    const expected = before.slice(0, start) + converted + before.slice(end);
    if (typeof document !== "undefined" && typeof document.execCommand === "function") {
      try {
        if (document.activeElement !== ta && typeof ta.focus === "function") {
          ta.focus({ preventScroll: true });
        }
        if (!document.activeElement || document.activeElement === ta) {
          const ok = document.execCommand("insertText", false, converted);
          if (ok && String(ta.value ?? "") === expected) return true;
        }
      } catch {}
    }
    if (typeof ta.setRangeText === "function") {
      ta.setRangeText(converted, start, end, "end");
    } else {
      ta.value = expected;
      const caret = start + converted.length;
      try { ta.setSelectionRange?.(caret, caret); } catch {}
    }
    try {
      ta.dispatchEvent?.(new Event("input", { bubbles: true }));
    } catch {}
    return true;
  }
  function replaceUserMarkdownLinks(escaped, keep) {
    if (!escaped || !escaped.includes("](")) return escaped;
    let out = "";
    const n = escaped.length;
    for (let i = 0; i < n; ) {
      if (escaped[i] === "[") {
        let j = i + 1;
        let closeBracket = -1;
        while (j < n) {
          const ch = escaped[j];
          if (ch === "\n" || ch === "\r" || ch === "\u0001") break;
          if (ch === "\\" && j + 1 < n && (escaped[j + 1] === "[" || escaped[j + 1] === "]")) {
            j += 2;
            continue;
          }
          if (ch === "[") break;
          if (ch === "]") {
            closeBracket = j;
            break;
          }
          j++;
        }
        if (closeBracket > i + 1 && closeBracket + 1 < n && escaped[closeBracket + 1] === "(") {
          let k = closeBracket + 2;
          let depth = 1;
          let closeParen = -1;
          while (k < n) {
            const ch = escaped[k];
            if (ch === "\n" || ch === "\r" || ch === " " || ch === "\t" || ch === "\u0001") break;
            if (ch === "(") depth++;
            else if (ch === ")") {
              depth--;
              if (depth === 0) {
                closeParen = k;
                break;
              }
            }
            k++;
          }
          if (closeParen > closeBracket + 2) {
            const rawUrlEsc = escaped.slice(closeBracket + 2, closeParen);
            const rawUrl = unesc(rawUrlEsc).replace(/[\u0000-\u001f\u007f]+/g, "").trim();
            if (/^#(e\d+)$/.test(rawUrl) && !(i > 0 && escaped[i - 1] === "!")) {
              const rawLabelEsc = escaped.slice(i + 1, closeBracket);
              const labelRaw = unesc(rawLabelEsc).replace(/\\([\[\]])/g, "$1").trim();
              if (labelRaw && labelRaw.length <= 40) {
                out += keep(renderInlineCitePill(labelRaw, rawUrl.slice(1)));
                i = closeParen + 1;
                continue;
              }
            }
            const urlInfo = (!/[\s<>"]/.test(rawUrl) ? parseSafePastedHttpUrl(rawUrl) : null);
            if (urlInfo && !isNonUrlLocalHost(urlInfo.parsed.hostname)) {
              const rawLabelEsc = escaped.slice(i + 1, closeBracket);
              const labelRaw = unesc(rawLabelEsc).replace(/\\([\[\]])/g, "$1");
              if (labelRaw.trim()) {
                if (isLabelEquivalentToUrl(labelRaw, urlInfo.raw, urlInfo.parsed)) {
                  const ent = parseGitEntityUrl(urlInfo.raw);
                  if (ent) {
                    out += keep(renderGitEntityPill(urlInfo.raw, ent));
                    i = closeParen + 1;
                    continue;
                  }
                }
                const eu = esc(urlInfo.raw);
                out += keep(`<a class="url" href="${eu}" target="_blank" rel="noopener noreferrer" title="${eu}">${esc(labelRaw)}</a>`);
                i = closeParen + 1;
                continue;
              }
            }
          }
        }
      }
      out += escaped[i];
      i++;
    }
    return out;
  }

  function replaceAttachmentThumb(f) {
    if (!f) return;
    if (f.thumb) {
      try { URL.revokeObjectURL(f.thumb); } catch {}
      f.thumb = "";
    }
    if (f.isImage && f.blob && !f.thumbFailed && !isUnpreviewableImage(f.mime)) {
      try { f.thumb = URL.createObjectURL(f.blob); } catch { f.thumb = ""; }
    }
  }
  function openPendingImagePreview(files, clickedIdx) {
    if (!Array.isArray(files) || typeof openLightbox !== "function") return false;
    const target = files[clickedIdx];
    if (!target || target.removed || !target.isImage || !target.thumb || target.thumbFailed) return false;
    const items = [];
    let activeIdx = -1;
    for (let i = 0; i < files.length; i++) {
      const f = files[i];
      if (!f || f.removed || !f.isImage || !f.thumb || f.thumbFailed) continue;
      if (i === clickedIdx) activeIdx = items.length;
      items.push({ url: f.thumb, title: f.name || "", alt: f.name || "" });
    }
    if (!items.length || activeIdx < 0) return false;
    openLightbox(items, activeIdx);
    return true;
  }
  async function uploadAttachmentEntry(f, cfg) {
    if (!f || f.removed || !f.blob) return;
    f.uploading = true;
    f.phase = "uploading";
    f.progress = 0;
    f.pct = 0;
    f.determinate = false;
    f._paintKey = "";
    f.err = "";
    f.errTag = "";
    f.retryable = false;
    cfg.onStart?.(f);
    let m = cfg.getMachine?.() || "";
    let fellBackFrom = "";
    if (cfg.fallbackToHubOnOffline && m && !isMachineOnline(m)) {
      fellBackFrom = m;
      m = "";
    }
    let activeAbort = null;
    const setAbort = (handle) => {
      activeAbort = handle;
      f.abort = handle;
    };
    const sendTo = async (targetMach) => {
      f.machine = targetMach || "";
      const up = routeReq(`/api/uploads?name=${encodeURIComponent(f.name)}${targetMach ? "&machine=" + encodeURIComponent(targetMach) : ""}`);
      const res = await authUpload(up, f.blob, {
        setAbort,
        isAborted: () => !!f.removed,
        onReset: () => {
          if (f.removed) return;
          f.phase = "uploading";
          f.progress = 0;
          f.pct = 0;
          f.determinate = false;
          cfg.onProgress?.(f);
        },
        onProgress: (ev) => {
          if (f.removed) return;
          const loaded = Number(ev?.loaded) || 0;
          const total = (ev?.lengthComputable && ev.total > 0)
            ? Number(ev.total)
            : (f.size > 0 && loaded <= f.size * 1.1 ? f.size : 0);
          if (total > 0) {
            const raw = Math.max(0, Math.min(1, loaded / total));
            f.determinate = true;
            if (raw >= 1) {
              f.progress = 1;
              f.pct = 99;
              f.phase = "processing";
            } else {
              f.progress = raw;
              f.pct = Math.min(99, Math.max(0, Math.round(raw * 100)));
              f.phase = "uploading";
            }
          } else {
            f.determinate = false;
            f.phase = "uploading";
          }
          cfg.onProgress?.(f);
        },
        onUploadLoad: () => {
          if (f.removed || f.path || f.err) return;
          f.determinate = true;
          f.progress = 1;
          f.pct = 99;
          f.phase = "processing";
          cfg.onProgress?.(f);
        },
      });
      return { up, res };
    };
    try {
      let { up, res } = await sendTo(m);
      if (f.removed) return;
      if (cfg.fallbackToHubOnOffline && m && !res.ok && isOfflineMachineUploadResp(res)) {
        fellBackFrom = m;
        m = "";
        ({ up, res } = await sendTo(""));
        if (f.removed) return;
      }
      if (res.status === 401 && !up.hub) {
        const info = friendlyUploadError(null, 401, res.data?.error || res.statusText, up.hub, res.data);
        f.err = info.msg;
        f.errTag = info.tag;
        f.retryable = false;
        f.phase = "error";
        showLogin();
        return;
      }
      const d = res.data || {};
      if (!res.ok) {
        const info = friendlyUploadError(null, res.status, d.error || res.statusText, up.hub, d);
        if (!f.removed) {
          f.err = info.msg;
          f.errTag = info.tag;
          f.retryable = info.retryable && !!(f.blob || f.entry?.isFile || f.rawFile);
          f.phase = "error";
          toast(`${shortFileName(f.name)}：${f.err}`, "attn");
        }
        return;
      }
      if (!f.removed) {
        f.path = d.path;
        f.progress = 1;
        f.pct = 100;
        f.phase = "done";
        if (typeof d.size === "number" && d.size > 0) f.size = d.size;
        if (f.path && Number(d.w) > 0 && Number(d.h) > 0 && !thumbDims.has(f.path)) {
          thumbDims.set(f.path, { w: Number(d.w), h: Number(d.h) });
        }
        if (f.isImage && f.path && f.blob && !thumbs.get(f.path)) {
          try { thumbs.set(f.path, URL.createObjectURL(f.blob)); } catch {}
        }
        if (fellBackFrom) cfg.onOfflineFallback?.(fellBackFrom);
      }
    } catch (err) {
      if (f.removed || err?.aborted) return;
      logUploadReadWarn(cfg.logTag || "upload", err, f.name);
      const info = friendlyUploadError(err, 0, "", false);
      f.err = info.msg;
      f.errTag = info.tag;
      f.retryable = info.retryable && !!(f.blob || f.entry?.isFile || f.rawFile);
      f.phase = "error";
      toast(`${shortFileName(f.name)}：${f.err}`, "attn");
    } finally {
      if (f.abort === activeAbort) f.abort = null;
      f.uploading = false;
      cfg.onFinally?.(f);
    }
  }
  async function retryAttachmentEntry(f, cfg) {
    if (!f || f.removed) return;
    const cancels = [];
    f._cancelRead = () => { while (cancels.length) { try { cancels.pop()(); } catch {} } };
    f.uploading = true;
    f.phase = "preparing";
    f.err = "";
    f.errTag = "";
    f.retryable = false;
    cfg.onStart?.(f);
    let readyToUpload = false;
    try {
      const cand = {
        file: f.rawFile || null,
        entry: f.entry?.isFile ? f.entry : getTransferEntry(f.rawFile),
      };
      const refreshEntry = !!(f.entry?.isFile && f.blob && f.blob === f.rawFile);
      const res = await startReadCandidate(cand, f.source || "drop", {
        refreshEntry,
        isCancelled: () => !!f.removed,
        registerCancel: (fn) => cancels.push(fn),
      });
      if (f.removed || res?.reason === "cancelled") return;
      if (!res?.ok) {
        const tooBig = res?.reason === "too-large";
        const info = tooBig
          ? { msg: tx("up.tooBig", "文件太大了（最多 25 MB）"), tag: tx("up.tooBigTag", "过大") }
          : readFailInfo(f.source || "drop", f.isImage);
        if (res?.err) logUploadReadWarn(cfg.logTag || "retry-read", res.err, f.name);
        if (res?.file) f.rawFile = res.file;
        if (res?.entry?.isFile) f.entry = res.entry;
        f.blob = null;
        f.err = info.msg;
        f.errTag = info.tag;
        f.retryable = !tooBig && (f.source !== "paste") && !!(f.entry?.isFile || f.rawFile);
        f.phase = "error";
        toast(`${shortFileName(f.name)}：${f.err}`, "attn");
        return;
      }
      f.blob = res.blob;
      f.size = res.size;
      f.mime = res.type;
      f.isImage = (res.type || "").startsWith("image/") || f.isImage;
      if (res.name) f.name = res.name;
      if (res.file) f.rawFile = res.file;
      if (res.entry?.isFile) f.entry = res.entry;
      replaceAttachmentThumb(f);
      readyToUpload = true;
    } catch (err) {
      if (f.removed) return;
      logUploadReadWarn(cfg.logTag || "retry-read", err, f.name);
      const info = readFailInfo(f.source || "drop", f.isImage);
      f.err = info.msg;
      f.errTag = info.tag;
      f.retryable = (f.source !== "paste") && !!(f.entry?.isFile || f.rawFile);
      f.phase = "error";
      toast(`${shortFileName(f.name)}：${f.err}`, "attn");
    } finally {
      f._cancelRead = null;
      if (!readyToUpload) {
        f.uploading = false;
        cfg.onFailFinally?.(f);
      }
    }
    if (readyToUpload && !f.removed) {
      await cfg.upload(f);
    }
  }
  function enqueueAttachmentEntries(list, entries, source, cfg) {
    if (!list || !entries?.length) return;
    let pasteClipReadUsed = false;
    let offlineFallbackNotified = false;
    const batchCtx = {
      isOfflineNotified: () => offlineFallbackNotified,
      markOfflineNotified: () => { offlineFallbackNotified = true; },
    };
    for (const entry of entries) {
      const cands = entry.candidates || [];
      if (!cands.length) continue;
      const primary = cands.find((c) => c.file && !isSyntheticClipImg(c.file))?.file
        || cands[0].file
        || cands[0].prebuilt;
      const primaryEntry = cands.find((c) => c.entry?.isFile)?.entry || getTransferEntry(primary);
      const primaryMime = guessMime(primary) || String(primary?._itemType || "").toLowerCase();
      const cancels = [];
      const f = {
        id: "fi" + (++fileChipSeq),
        name: primary?.name || (isImageFile(primary) || primaryMime.startsWith("image/") ? tx("up.pastedImgPng", "粘贴的图片.png") : tx("up.file", "文件")),
        size: primary?.size || 0,
        isImage: isImageFile(primary) || primaryMime.startsWith("image/"),
        thumb: "",
        thumbFailed: false,
        blob: null,
        rawFile: cands.find((c) => c.file)?.file || null,
        entry: primaryEntry?.isFile ? primaryEntry : null,
        source,
        mime: primaryMime,
        machine: "",
        path: "",
        err: "",
        errTag: "",
        retryable: false,
        uploading: true,
        phase: "preparing",
        progress: 0,
        pct: 0,
        determinate: false,
        _paintKey: "",
        _cancelRead: () => { while (cancels.length) { try { cancels.pop()(); } catch {} } },
        removed: false,
        abort: null,
      };
      list.push(f);
      // Read transient clipboard/drop file handles synchronously.
      const attempts = cands.map((c) => startReadCandidate(c, source, {
        isCancelled: () => !!f.removed,
        registerCancel: (fn) => cancels.push(fn),
      }));
      f.done = (async () => {
        const results = await Promise.all(attempts);
        f._cancelRead = null;
        if (f.removed || results.every((r) => r.reason === "cancelled")) return;
        // 1) Prefer readable clipboardData file items first.
        const goodFile = results.filter((r) => r.ok && !r.fromHtml);
        let winner = goodFile.find((r) => !r.synthetic && r.sniffed)
          || goodFile.find((r) => r.sniffed)
          || goodFile.find((r) => !r.synthetic && !isUnpreviewableImage(r.type))
          || goodFile[0];
        const tooBig = !winner && results.some((r) => r.reason === "too-large");
        // 2) Fallback to navigator.clipboard.read() bitmap.
        if (!winner && !tooBig && source === "paste" && f.isImage && !pasteClipReadUsed) {
          pasteClipReadUsed = true;
          winner = await readClipboardBitmapFallback(f.name);
          if (f.removed) return;
        }
        // 3) Final fallback: text/html data:image/ embedded bitmap.
        if (!winner && !tooBig) {
          winner = results.find((r) => r.ok && r.fromHtml) || null;
        }
        if (!winner) {
          const failRes = results.find((r) => !r.ok && r.err);
          const updatedFile = results.find((r) => !r.ok && r.file)?.file;
          const updatedEntry = results.find((r) => !r.ok && r.entry?.isFile)?.entry;
          if (updatedFile) f.rawFile = updatedFile;
          if (updatedEntry) f.entry = updatedEntry;
          if (failRes?.err && source !== "paste") logUploadReadWarn(cfg.logTag || "prepare", failRes.err, f.name);
          const info = tooBig
            ? { msg: tx("up.tooBig", "文件太大了（最多 25 MB）"), tag: tx("up.tooBigTag", "过大") }
            : readFailInfo(source, f.isImage);
          f.err = info.msg;
          f.errTag = info.tag;
          f.retryable = !tooBig && source !== "paste" && !!(f.entry?.isFile || f.rawFile);
          f.uploading = false;
          f.phase = "error";
          toast(`${shortFileName(f.name)}：${f.err}`, "attn");
          cfg.onPrepareFail?.(f);
          return;
        }
        f.blob = winner.blob;
        f.size = winner.size;
        f.mime = winner.type;
        if (winner.file) f.rawFile = winner.file;
        if (winner.entry?.isFile) f.entry = winner.entry;
        f.isImage = (winner.type || "").startsWith("image/") || f.isImage;
        if (winner.synthetic && results.length > 1) {
          f.name = swapExtForMime(f.name, winner.type);
        } else if (winner.name) {
          f.name = winner.name;
        }
        replaceAttachmentThumb(f);
        await cfg.upload(f, batchCtx);
      })();
    }
    cfg.onBatchAdded?.();
  }

  function bindFiles(form, machine, opts = {}) {
    const box = $(".files", form), picker = $('input[type="file"]', form);
    if (!box || !picker) return;
    form._files = [];
    const iconFor = (f) => (f.isImage ? IMG_SVG : VIDEO_EXT.test(f.name || "") || (f.mime || "").startsWith("video/") ? VIDEO_SVG : FILE_SVG);
    const uploadLabelOf = (f) => {
      if (f.err) return f.errTag || tx("up.failTag", "失败");
      if (f.path) return fmtSize(f.size);
      if (f.phase === "processing") return tx("up.processing", "处理中…");
      if (f.determinate) return `${f.pct}%`;
      return tx("up.uploading", "上传中");
    };
    const uploadTipOf = (f) => {
      if (f.err) return f.err;
      if (f.path) return f.path;
      if (f.phase === "processing") return tx("up.processingTip", "已传完，正在等待服务端保存…");
      if (f.determinate) return tx("up.uploadingPct", "上传中 {pct}%", { pct: f.pct });
      return tx("up.uploadingEllipsis", "上传中…");
    };
    const progressScaleOf = (f) => {
      if (f.phase === "processing") return 1;
      if (!f.determinate) return 0;
      return Math.max(0, Math.min(1, Math.round((f.progress || 0) * 1000) / 1000));
    };
    const draw = () => {
      box.hidden = !form._files.length;
      box.innerHTML = form._files.map((f, i) => {
        const busy = !f.err && !f.path;
        const isProc = busy && f.phase === "processing";
        const cls = f.err ? "err" : busy ? (isProc ? "busy is-proc" : "busy") : "";
        const tip = uploadTipOf(f);
        const status = uploadLabelOf(f);
        const canPreview = !!(f.isImage && f.thumb && !f.thumbFailed);
        const media = canPreview
          ? `<img class="fi-thumb" src="${f.thumb}" alt="" data-fi="${i}">`
          : iconFor(f);
        const retryBtn = (f.err && f.retryable && (f.blob || f.entry?.isFile || f.rawFile))
          ? `<button type="button" class="retry" data-retry="${i}" title="${esc(tx("up.retryTitle", "重新上传"))}" aria-label="${esc(tx("up.retryAria", "重新上传 {name}", { name: f.name }))}">${esc(tx("common.retry", "重试"))}</button>`
          : "";
        const rmTitle = busy ? tx("up.cancelTitle", "取消上传") : tx("common.remove", "移除");
        const rmAria = busy
          ? tx("up.cancelAria", "取消上传 {name}", { name: f.name })
          : tx("up.removeAria", "移除 {name}", { name: f.name });
        let progHtml = "";
        if (busy) {
          const det = !!f.determinate;
          const scale = progressScaleOf(f);
          const pCls = isProc ? "fi-prog is-proc" : det ? "fi-prog" : "fi-prog is-indet";
          const ariaNow = (det || isProc) ? ` aria-valuenow="${isProc ? 100 : f.pct}"` : "";
          const fillStyle = (det || isProc) ? ` style="transform:scaleX(${scale})"` : "";
          progHtml = `<span class="${pCls}" role="progressbar" aria-valuemin="0" aria-valuemax="100"${ariaNow} aria-label="${esc(tip)}"><span class="fi-prog-fill"${fillStyle}></span></span>`;
          f._paintKey = `${f.phase}|${det ? 1 : 0}|${scale}|${status}`;
        } else {
          f._paintKey = "";
        }
        const previewAttr = canPreview ? ` data-fi-preview="${i}"` : "";
        return `<span class="file${cls ? " " + cls : ""}" data-fid="${esc(f.id)}"${previewAttr} title="${esc(tip)}">${media}<span class="fn">${esc(f.name)}</span><span class="fs">${esc(status)}</span>${retryBtn}<button type="button" class="rm" data-rm="${i}" title="${esc(rmTitle)}" aria-label="${esc(rmAria)}">×</button>${progHtml}</span>`;
      }).join("");
      opts.onChange?.(form._files);
    };
    const patchProgress = (f) => {
      if (f.removed || !f.uploading || !form._files.includes(f)) return;
      const label = uploadLabelOf(f);
      const scale = progressScaleOf(f);
      const phase = f.phase;
      const det = !!f.determinate;
      const paintKey = `${phase}|${det ? 1 : 0}|${scale}|${label}`;
      if (f._paintKey === paintKey) return;
      f._paintKey = paintKey;
      const chip = box.querySelector?.(`.file[data-fid="${f.id}"]`);
      if (chip && chip.dataset?.fid === f.id) {
        const tip = uploadTipOf(f);
        chip.title = tip;
        chip.classList?.toggle?.("is-proc", phase === "processing");
        const fsEl = chip.querySelector?.(".fs");
        if (fsEl && fsEl.textContent !== label) fsEl.textContent = label;
        const progEl = chip.querySelector?.(".fi-prog");
        if (progEl) {
          progEl.classList?.toggle?.("is-indet", !det && phase !== "processing");
          progEl.classList?.toggle?.("is-proc", phase === "processing");
          progEl.setAttribute?.("aria-label", tip);
          if (det || phase === "processing") {
            progEl.setAttribute?.("aria-valuenow", String(phase === "processing" ? 100 : f.pct));
          } else {
            progEl.removeAttribute?.("aria-valuenow");
          }
        }
        const fillEl = chip.querySelector?.(".fi-prog-fill");
        if (fillEl?.style) {
          if (det || phase === "processing") fillEl.style.transform = `scaleX(${scale})`;
          else fillEl.style.transform = "";
        }
        return;
      }
      draw();
    };
    let lastOfflineFallbackToastAt = 0;
    const notifyOfflineFallback = (offlineId) => {
      const now = Date.now();
      if (now - lastOfflineFallbackToastAt < 1800) return;
      lastOfflineFallbackToastAt = now;
      toast(tx("up.offlineFallbackHub", "{machine} 当前离线，附件已暂存到 Hub 本机", { machine: machineOfflineLabel(offlineId) }));
    };
    const uploadEntry = (f) => uploadAttachmentEntry(f, {
      getMachine: () => machine() || "",
      fallbackToHubOnOffline: !!opts.fallbackToHubOnOffline,
      logTag: "upload",
      onStart: (item) => { if (form._files.includes(item)) draw(); },
      onProgress: patchProgress,
      onOfflineFallback: notifyOfflineFallback,
      onFinally: (item) => { if (!item.removed && form._files.includes(item)) draw(); },
    });
    const retryReadAndUpload = (f) => retryAttachmentEntry(f, {
      logTag: "retry-read",
      onStart: (item) => { if (form._files.includes(item)) draw(); },
      onFailFinally: (item) => { if (!item.removed && form._files.includes(item)) draw(); },
      upload: uploadEntry,
    });
    const addEntries = (entries, source = "pick") => enqueueAttachmentEntries(form._files, entries, source, {
      logTag: "prepare",
      onPrepareFail: draw,
      onBatchAdded: draw,
      upload: (item) => uploadEntry(item),
    });
    const add = (list, source = "pick") => addEntries(list.map((file) => ({ candidates: [{ file }] })), source);
    $(".attach", form)?.addEventListener("click", (ev) => {
      ev?.preventDefault?.();
      try { picker.value = ""; } catch {}
      if (typeof picker.showPicker === "function") {
        try { picker.showPicker(); return; } catch {}
      }
      picker.click();
    });
    picker.addEventListener("change", () => {
      add([...picker.files], "pick");
      picker.value = "";
      if (document.activeElement === picker) picker.blur?.();
      reconcileMobileViewportAfterReturn({ afterExternalReturn: true });
    });
    picker.addEventListener("cancel", () => {
      if (document.activeElement === picker) picker.blur?.();
      reconcileMobileViewportAfterReturn({ afterExternalReturn: true });
    });
    box.addEventListener("error", (e) => {
      const img = e.target;
      if (!img || img.tagName !== "IMG") return;
      const idx = +(img.dataset?.fi ?? -1);
      const f = form._files[idx];
      if (f) {
        if (f.thumb) { try { URL.revokeObjectURL(f.thumb); } catch {} f.thumb = ""; }
        f.thumbFailed = true;
        draw();
      } else {
        const wrap = document.createElement("span");
        wrap.innerHTML = IMG_SVG;
        if (wrap.firstElementChild) img.replaceWith(wrap.firstElementChild);
      }
    }, true);
    box.addEventListener("click", (e) => {
      const retryBtn = e.target.closest?.("[data-retry]");
      if (retryBtn) {
        const f = form._files[+retryBtn.dataset.retry];
        if (!f || f.uploading || f.removed || (!f.blob && !f.entry?.isFile && !f.rawFile)) return;
        const needsRefresh = !f.blob || (f.blob === f.rawFile && !!f.entry?.isFile);
        f.done = needsRefresh ? retryReadAndUpload(f) : uploadEntry(f);
        return;
      }
      const rmBtn = e.target.closest?.("[data-rm]");
      if (rmBtn) {
        const [f] = form._files.splice(+rmBtn.dataset.rm, 1);
        if (f) {
          f.removed = true;
          try { f._cancelRead?.(); } catch {}
          try { f.abort?.abort(); } catch {}
          if (f.thumb) { try { URL.revokeObjectURL(f.thumb); } catch {} f.thumb = ""; }
          f.blob = null;
        }
        draw();
        return;
      }
      const previewEl = e.target.closest?.("[data-fi-preview]");
      if (previewEl) {
        e.preventDefault();
        openPendingImagePreview(form._files, +previewEl.dataset.fiPreview);
      }
    });
    const ta = opts.input || $("textarea", form);
    const handlePaste = (e) => {
      const dt = e.clipboardData;
      const rawFiles = collectTransferFiles(dt);
      const html = dt?.getData?.("text/html") || "";
      const plain = dt?.getData?.("text/plain") || "";
      const htmlImgs = extractHtmlDataImages(html);
      if (rawFiles.length) {
        e.preventDefault();
        addEntries(buildTransferEntries(rawFiles, htmlImgs, "paste"), "paste");
        return;
      }
      if (!plain.trim() && htmlImgs.length) {
        e.preventDefault();
        addEntries(buildTransferEntries([], htmlImgs, "paste"), "paste");
        return;
      }
      if (!plain.trim() && /<img\b[^>]*\bsrc\s*=/i.test(html)) {
        e.preventDefault();
        readClipboardBitmapFallback(tx("up.pastedImgPng", "粘贴的图片.png")).then((rec) => {
          if (rec?.ok) addEntries([{ candidates: [{ prebuilt: rec }] }], "paste");
          else toast(tx("up.pasteStaleToast", "剪贴板里的图片已失效或受限，请重新复制或直接拖入/选择文件"), "attn");
        });
        return;
      }
      const richText = extractPastedRichLinks(html, plain);
      if (richText !== null && insertPastedText(ta, richText)) {
        e.preventDefault();
        form._syncComposerUI?.();
        return;
      }
      if (plain.trim()) {
        Promise.resolve().then(() => { if (ta && ta.isConnected !== false) form._syncComposerUI?.(); });
      }
    };
    form._handlePaste = handlePaste;
    ta?.addEventListener("paste", handlePaste);
    form.addEventListener("dragover", (e) => { if (hasDragFiles(e.dataTransfer)) { e.preventDefault(); form.classList.add("drop"); } });
    form.addEventListener("dragleave", (e) => { if (!e.relatedTarget || !form.contains?.(e.relatedTarget)) form.classList.remove("drop"); });
    form.addEventListener("drop", (e) => {
      form.classList.remove("drop");
      const dt = e.dataTransfer;
      const rawFiles = collectTransferFiles(dt);
      const html = dt?.getData?.("text/html") || "";
      const htmlImgs = extractHtmlDataImages(html);
      if (!rawFiles.length && !htmlImgs.length) return;
      e.preventDefault();
      addEntries(buildTransferEntries(rawFiles, htmlImgs, "drop"), "drop");
    });
    form._takeFiles = () => { const taken = form._files; form._files = []; draw(); return taken; };
    form._restoreFiles = (files) => { if (!files?.length) return; form._files = [...files, ...form._files]; draw(); };
    form._revokeFiles = (files) => {
      (files || []).forEach((f) => {
        if (f.thumb) { try { URL.revokeObjectURL(f.thumb); } catch {} f.thumb = ""; }
        f.blob = null;
      });
    };
    form._clearFiles = () => {
      form._files.forEach((f) => { f.removed = true; try { f._cancelRead?.(); } catch {} try { f.abort?.abort(); } catch {} });
      form._revokeFiles(form._files);
      form._files = [];
      draw();
    };
  }
