  // ───────────────────────────── input
  const SEQ = {
    "\r": "enter", "\x7f": "backspace", "\b": "backspace", "\t": "tab", "\x1b": "esc",
    "\x1b[A": "up", "\x1b[B": "down", "\x1b[C": "right", "\x1b[D": "left", "\x1b[Z": "shift+tab",
    "\x1b[H": "home", "\x1b[F": "end", "\x1b[3~": "delete", "\x1b[5~": "pageup", "\x1b[6~": "pagedown",
    "\x1bOA": "up", "\x1bOB": "down", "\x1bOC": "right", "\x1bOD": "left",
  };
  function typeIntoSpecificPane(paneId, data) {
    if (!paneId) return;
    if (SEQ[data]) return sendToTargetPane(paneId, "keys", { keys: [SEQ[data]] });
    if (data.length === 1 && data.charCodeAt(0) < 27) return sendToTargetPane(paneId, "keys", { keys: ["ctrl+" + String.fromCharCode(data.charCodeAt(0) + 96)] });
    sendToTargetPane(paneId, "text", { text: data });
  }
  function typeIntoPane(data) {
    if (!current) return;
    typeIntoSpecificPane(current, data);
  }
  // Keystrokes go out one request at a time, in order; text typed while one
  // is on its way rides along in the next.
  let sendChain = Promise.resolve(), sendTail = null;
  function sendToTargetPane(paneId, kind, body) {
    if (!paneId) return;
    const url = paneURL(paneId, kind);
    if (kind === "text" && sendTail && sendTail.url === url && !sendTail.started) {
      sendTail.body.text += body.text;
      return sendTail.done;
    }
    const op = { url, body, started: false };
    op.done = sendChain = sendChain.then(() => {
      op.started = true;
      if (sendTail === op) sendTail = null;
      return api(url, { body: op.body });
    }).catch((e) => toast(e.message));
    sendTail = kind === "text" ? op : null;
    return op.done;
  }
  function sendToPane(kind, body) {
    return sendToTargetPane(current, kind, body);
  }
  function hasRenderedAskCard(scope) {
    const box = scope === "wd" ? $("#wd-live") : $("#live");
    if (!box || box.hidden) return false;
    return typeof box.querySelector === "function"
      ? !!box.querySelector(".ask")
      : String(box.innerHTML || "").includes('class="ask"');
  }
  function makeBlockedSendError(scope, paneId) {
    if (hasRenderedAskCard(scope)) {
      return new Error(tx("detail.blockedSendErr", "agent 正在等你确认，先处理上面的确认卡片"));
    }
    const err = new Error(tx("detail.blockedTermErr", "agent 正在终端等待交互，请先在终端处理"));
    const alreadyScreen = scope === "wd" ? curWdMode() === "screen" : curMode() === "screen";
    if (!alreadyScreen) {
      err.toastOpts = {
        key: "blocked-term:" + (paneId || scope),
        paneId: paneId || "",
        action: {
          label: tx("collie.askViewTerm", "查看终端"),
          onClick: () => {
            if (scope === "wd") {
              if (typeof DrawerShell?.switchWorkerMode === "function") DrawerShell.switchWorkerMode("screen");
            } else if (current && !isShell()) {
              setMode("screen");
            }
          },
        },
      };
    }
    return err;
  }
  async function sendMessageToPane(paneId, text) {
    if (!paneId) return;
    let v = find(paneId);
    if (!v) {
      try { setLocalState(await api("/api/state")); renderSide(); } catch {}
      v = find(paneId) || { pane_id: paneId, is_agent: false };
    }
    if (!text.trim()) { sendToTargetPane(paneId, "keys", { keys: ["enter"] }); return; }
    try {
      if (v.is_agent) await api(`/api/agents/${encodeURIComponent(paneId)}/prompt`, { body: { text } });
      else await api(paneURL(paneId, "text"), { body: { text, enter: true } });
    } catch (err) {
      if (err.message.includes("blocked")) {
        const scope = (wdDrawer && !wdDrawer.hidden && wdPaneId === paneId) ? "wd" : "detail";
        throw makeBlockedSendError(scope, paneId);
      }
      throw new Error(err.message);
    }
  }
  function sendKeys(keys) { return sendToPane("keys", { keys }); }
  function sendText(text) { return sendToPane("text", { text }); }

  $("#keys").addEventListener("click", (e) => {
    const b = e.target.closest("button");
    if (!b || !current) return;
    if (b.dataset.k) sendKeys([b.dataset.k]); else if (b.dataset.t) sendText(b.dataset.t);
  });
  $("#keys").addEventListener("mousedown", (e) => e.preventDefault());

  let _taMeasureMirror = null;
  function applyNoCollapseTextareaHeight(el, maxH) {
    if (!el) return;
    if (typeof document?.createElement === "function" && typeof getComputedStyle === "function" && el.offsetWidth > 0 && typeof document.body?.appendChild === "function") {
      if (!_taMeasureMirror || !_taMeasureMirror.isConnected) {
        _taMeasureMirror = document.createElement("textarea");
        _taMeasureMirror.setAttribute("aria-hidden", "true");
        _taMeasureMirror.tabIndex = -1;
        _taMeasureMirror.readOnly = true;
        Object.assign(_taMeasureMirror.style, {
          position: "fixed",
          top: "-9999px",
          left: "-9999px",
          visibility: "hidden",
          pointerEvents: "none",
          overflow: "hidden",
          height: "0px",
          minHeight: "0px",
          maxHeight: "none",
          resize: "none",
          contain: "layout style",
        });
        document.body.appendChild(_taMeasureMirror);
      }
      const cs = getComputedStyle(el);
      const ms = _taMeasureMirror.style;
      ms.boxSizing = cs.boxSizing;
      ms.width = el.offsetWidth + "px";
      ms.fontFamily = cs.fontFamily;
      ms.fontSize = cs.fontSize;
      ms.fontWeight = cs.fontWeight;
      ms.fontStyle = cs.fontStyle;
      ms.letterSpacing = cs.letterSpacing;
      ms.paddingTop = cs.paddingTop;
      ms.paddingRight = cs.paddingRight;
      ms.paddingBottom = cs.paddingBottom;
      ms.paddingLeft = cs.paddingLeft;
      ms.borderTopWidth = cs.borderTopWidth;
      ms.borderRightWidth = cs.borderRightWidth;
      ms.borderBottomWidth = cs.borderBottomWidth;
      ms.borderLeftWidth = cs.borderLeftWidth;
      ms.borderStyle = cs.borderStyle;
      ms.lineHeight = cs.lineHeight;
      ms.textIndent = cs.textIndent;
      ms.wordBreak = cs.wordBreak;
      ms.overflowWrap = cs.overflowWrap;
      ms.whiteSpace = cs.whiteSpace;
      _taMeasureMirror.value = el.value;
      const borderExtra = cs.boxSizing === "border-box"
        ? (parseFloat(cs.borderTopWidth) || 0) + (parseFloat(cs.borderBottomWidth) || 0)
        : 0;
      const minH = parseFloat(cs.minHeight) || 0;
      const cssMaxH = parseFloat(cs.maxHeight);
      const effMaxH = (Number.isFinite(cssMaxH) && cssMaxH > 0) ? Math.min(maxH, cssMaxH) : maxH;
      const measured = Math.ceil(_taMeasureMirror.scrollHeight + borderExtra);
      const target = Math.max(minH, Math.min(measured, effMaxH));
      const next = target + "px";
      if (el.style.height !== next) el.style.height = next;
      return;
    }
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, maxH) + "px";
  }
  function grow(el) {
    if (!el) return;
    if (el.closest?.(".cbox") && typeof CSS !== "undefined" && CSS.supports?.("field-sizing", "content")) {
      if (el.style.height) el.style.height = "";
      return;
    }
    if (!el.value) {
      if (el.style.height) el.style.height = "";
      return;
    }
    const kbOpen = !!$("#app")?.classList?.contains?.("is-kb-open");
    const maxH = kbOpen && typeof innerHeight === "number" && innerHeight > 0
      ? Math.min(120, Math.max(56, Math.round(innerHeight * 0.26)))
      : innerHeight * 0.4;
    applyNoCollapseTextareaHeight(el, maxH);
  }
  // Upload files to target machine; paths travel in the message.
  function fmtSize(n) { return n < 1024 ? n + " B" : n < 1 << 20 ? Math.round(n / 1024) + " KB" : (n / 1048576).toFixed(1) + " MB"; }
  const MAX_UPLOAD_BYTES = 25 * 1024 * 1024;
  const FILE_SVG = '<svg class="fi-ico" viewBox="0 0 24 24" aria-hidden="true"><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/></svg>';
  const IMG_SVG = '<svg class="fi-ico" viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="4" width="18" height="16" rx="2.5"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="M21 15l-4.5-4.5L7 20"/></svg>';
  const VIDEO_SVG = '<svg class="fi-ico" viewBox="0 0 24 24" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2.5"/><path d="M10 9.5l5 2.5-5 2.5z"/></svg>';
  const EXT_MIME = {
    png: "image/png", jpg: "image/jpeg", jpeg: "image/jpeg", gif: "image/gif",
    webp: "image/webp", bmp: "image/bmp", svg: "image/svg+xml", avif: "image/avif",
    ico: "image/x-icon", heic: "image/heic", heif: "image/heif", tif: "image/tiff", tiff: "image/tiff",
  };
  const MIME_EXT = {
    "image/png": ".png", "image/jpeg": ".jpg", "image/jpg": ".jpg", "image/gif": ".gif",
    "image/webp": ".webp", "image/bmp": ".bmp", "image/svg+xml": ".svg", "image/avif": ".avif",
  };
  function extOf(name) {
    const m = String(name || "").match(/\.([a-z0-9]{1,8})$/i);
    return m ? m[1].toLowerCase() : "";
  }
  function stemOf(name) { return String(name || "").replace(/\.[^.]+$/, "").toLowerCase(); }
  function guessMime(file) { return (file?.type || file?._itemType || "").toLowerCase() || EXT_MIME[extOf(file?.name)] || ""; }
  function isImageFile(file) { return guessMime(file).startsWith("image/"); }
  function isUnpreviewableImage(mime) { return /^image\/(heic|heif|tiff|x-adobe-dng|vnd\.adobe\.photoshop)$/i.test(mime || ""); }
  function isHashCacheName(name) { return /^(?:[0-9a-f]{24,64}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|wx_camera_\d+)(?:_[a-z0-9]+)?\.[a-z0-9]{1,8}$/i.test(String(name || "").trim()); }
  function shortFileName(name, max = 24) {
    const s = String(name || tx("up.file", "文件"));
    if (s.length <= max) return s;
    const dot = s.lastIndexOf(".");
    const ext = dot > 0 && s.length - dot <= 8 ? s.slice(dot) : "";
    const stem = ext ? s.slice(0, dot) : s;
    const keep = Math.max(8, max - ext.length - 1);
    const head = Math.ceil(keep * 0.65), tail = keep - head;
    return stem.slice(0, head) + "…" + (tail > 0 ? stem.slice(-tail) : "") + ext;
  }
  function swapExtForMime(name, mime) {
    const ext = MIME_EXT[(mime || "").toLowerCase()];
    const base = String(name || "").trim();
    if (!ext) return base || tx("up.pastedImgPng", "粘贴的图片.png");
    if (!base || /^image\.[a-z0-9]+$/i.test(base) || isHashCacheName(base)) return tx("up.pastedImg", "粘贴的图片") + ext;
    if (/\.[a-z0-9]{1,8}$/i.test(base)) return base.replace(/\.[a-z0-9]{1,8}$/i, ext);
    return base + ext;
  }
  function sniffImageMime(buf) {
    if (!buf || buf.byteLength < 4) return "";
    const b = new Uint8Array(buf, 0, Math.min(buf.byteLength, 32));
    if (b.length >= 8 && b[0] === 0x89 && b[1] === 0x50 && b[2] === 0x4e && b[3] === 0x47 && b[4] === 0x0d && b[5] === 0x0a && b[6] === 0x1a && b[7] === 0x0a) return "image/png";
    if (b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff) return "image/jpeg";
    if (b[0] === 0x47 && b[1] === 0x49 && b[2] === 0x46 && b[3] === 0x38) return "image/gif";
    if (b.length >= 12 && b[0] === 0x52 && b[1] === 0x49 && b[2] === 0x46 && b[3] === 0x46 && b[8] === 0x57 && b[9] === 0x45 && b[10] === 0x42 && b[11] === 0x50) return "image/webp";
    if (b[0] === 0x42 && b[1] === 0x4d) return "image/bmp";
    if ((b[0] === 0x49 && b[1] === 0x49 && b[2] === 0x2a && b[3] === 0x00) || (b[0] === 0x4d && b[1] === 0x4d && b[2] === 0x00 && b[3] === 0x2a)) return "image/tiff";
    return "";
  }
  async function maybeTranscodeToPng(blob, mime) {
    if (!blob || !/^image\/(tiff|bmp)$/i.test(mime || "")) return null;
    if (typeof document === "undefined" || typeof document.createElement !== "function") return null;
    try {
      const canvas = document.createElement("canvas");
      const ctx = canvas?.getContext?.("2d");
      if (!ctx) return null;
      if (typeof createImageBitmap === "function") {
        const bmp = await createImageBitmap(blob);
        canvas.width = bmp.width;
        canvas.height = bmp.height;
        ctx.drawImage(bmp, 0, 0);
        bmp.close?.();
      } else if (typeof URL?.createObjectURL === "function" && typeof Image === "function") {
        const url = URL.createObjectURL(blob);
        try {
          const img = await new Promise((resolve, reject) => {
            const im = new Image();
            im.onload = () => resolve(im);
            im.onerror = reject;
            im.src = url;
          });
          canvas.width = img.naturalWidth || img.width;
          canvas.height = img.naturalHeight || img.height;
          ctx.drawImage(img, 0, 0);
        } finally {
          URL.revokeObjectURL(url);
        }
      } else {
        return null;
      }
      if (!canvas.width || !canvas.height) return null;
      const pngBlob = await new Promise((resolve) => canvas.toBlob?.(resolve, "image/png"));
      if (!pngBlob || !pngBlob.size) return null;
      return pngBlob;
    } catch {
      return null;
    }
  }
  function decodeDataImageUri(uri) {
    const m = String(uri || "").match(/^data:(image\/[a-z0-9.+-]+)((?:;[^,]*)*),([\s\S]+)$/i);
    if (!m) return null;
    const mime = m[1].toLowerCase();
    const isB64 = /;base64$/i.test(m[2] || "");
    const raw = m[3];
    try {
      let bytes;
      if (isB64) {
        const bin = atob(raw.replace(/\s+/g, ""));
        bytes = new Uint8Array(bin.length);
        for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      } else {
        const str = decodeURIComponent(raw);
        bytes = typeof TextEncoder === "function"
          ? new TextEncoder().encode(str)
          : Uint8Array.from(str, (c) => c.charCodeAt(0) & 0xff);
      }
      if (!bytes.byteLength) return null;
      const sniffed = sniffImageMime(bytes.buffer) || (mime === "image/svg+xml" ? mime : "");
      const finalMime = sniffed || mime;
      const ext = MIME_EXT[finalMime] || ".png";
      const name = tx("up.pastedImg", "粘贴的图片") + ext;
      const blob = typeof Blob === "function" ? new Blob([bytes], { type: finalMime }) : { name, size: bytes.byteLength, type: finalMime, _bytes: bytes };
      return { blob, name, type: finalMime, size: bytes.byteLength, sniffed };
    } catch {
      return null;
    }
  }
  function extractHtmlDataImages(html) {
    if (!html || !/data:image\//i.test(html)) return [];
    const out = [], seen = new Set();
    const re = /<img\b[^>]*?\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)')/gi;
    let m;
    while ((m = re.exec(html))) {
      const src = (m[1] || m[2] || "").replace(/&amp;/g, "&").trim();
      if (!/^data:image\//i.test(src) || seen.has(src)) continue;
      seen.add(src);
      const dec = decodeDataImageUri(src);
      if (dec) out.push(dec);
      if (out.length >= 10) break;
    }
    return out;
  }
  function isSyntheticClipImg(f) {
    if (!f || !isImageFile(f)) return false;
    const n = String(f.name || "").trim();
    return !n
      || /^(?:image|picture|clipboard|paste|粘贴的图片)(?:[ _-]?\d+)?\.(?:png|jpe?g|webp|gif|bmp|tiff?)$/i.test(n);
  }
  var transferEntryMap = typeof WeakMap === "function" ? new WeakMap() : null;
  function getTransferEntry(f) {
    return (f && (transferEntryMap?.get(f) || f._entry)) || null;
  }
  const ENTRY_RETRY_DELAYS = [80, 200];
  function logUploadReadWarn(stage, err, name) {
    try {
      const eName = String(err?.name || "Error");
      const eMsg = String(err?.message || err || "")
        .replace(/(?:\/Users\/|\/home\/|[A-Za-z]:\\)[^\s'"]*/g, "<path>")
        .slice(0, 160);
      console.warn(`[upload] ${stage} (${shortFileName(name || "")}): ${eName}${eMsg ? " - " + eMsg : ""}`);
    } catch {}
  }
  function fetchEntryFile(fsEntry) {
    if (!fsEntry?.isFile || typeof fsEntry.file !== "function") return Promise.resolve(null);
    return new Promise((resolve, reject) => {
      let settled = false;
      const ok = (f) => { if (!settled) { settled = true; resolve(f || null); } };
      const fail = (e) => { if (!settled) { settled = true; reject(e || new Error("entry-file-error")); } };
      try {
        const ret = fsEntry.file(ok, fail);
        if (ret && typeof ret.then === "function") ret.then(ok, fail);
      } catch (e) {
        fail(e);
      }
    });
  }
  function collectTransferFiles(dt) {
    if (!dt) return [];
    const out = [], seenObj = new Set(), itemKeys = new Set();
    const keyOf = (f) => `${f.name || ""}\0${f.size ?? ""}\0${f.type || ""}\0${f.lastModified ?? ""}`;
    if (dt.items && dt.items.length) {
      for (const item of [...dt.items]) {
        if (item?.kind !== "file") continue;
        try {
          let entry = null;
          let isDir = false;
          try {
            const maybeEntry = item.webkitGetAsEntry?.();
            if (maybeEntry?.isDirectory === true) isDir = true;
            else if (maybeEntry?.isFile) entry = maybeEntry;
          } catch {}
          if (isDir) {
            const dirFile = item.getAsFile?.();
            if (dirFile) {
              seenObj.add(dirFile);
              itemKeys.add(keyOf(dirFile));
            }
            continue;
          }
          const f = item.getAsFile?.();
          if (f && !seenObj.has(f)) {
            const origKey = keyOf(f);
            if (!f.type && item.type) {
              try { f._itemType = item.type; } catch {}
            }
            if (entry?.isFile) {
              transferEntryMap?.set(f, entry);
              try { f._entry = entry; } catch {}
            }
            seenObj.add(f);
            itemKeys.add(origKey);
            out.push(f);
          }
        } catch {}
      }
    }
    for (const f of [...(dt.files || [])]) {
      if (!f || seenObj.has(f)) continue;
      if (itemKeys.size && itemKeys.has(keyOf(f))) continue;
      seenObj.add(f);
      out.push(f);
    }
    return out;
  }
  function buildTransferEntries(rawFiles, htmlImgs, source) {
    const htmlCands = (htmlImgs || []).slice(0, 1).map((h) => ({ prebuilt: { ...h, fromHtml: true } }));
    const candOf = (f) => {
      const entry = getTransferEntry(f);
      return entry?.isFile ? { file: f, entry } : { file: f };
    };
    if (!rawFiles.length) {
      return (htmlImgs || []).map((h) => ({ candidates: [{ prebuilt: { ...h, fromHtml: true } }] }));
    }
    if (rawFiles.length === 1) {
      const f = rawFiles[0];
      const extra = (source === "paste" || source === "drop") && isImageFile(f) ? htmlCands : [];
      return [{ candidates: [candOf(f), ...extra] }];
    }
    if (source === "paste") {
      const imgFiles = rawFiles.filter(isImageFile);
      const otherFiles = rawFiles.filter((f) => !isImageFile(f));
      if (imgFiles.length >= 2) {
        const nonSynth = imgFiles.filter((f) => !isSyntheticClipImg(f));
        const sameStem = new Set(imgFiles.map((f) => stemOf(f.name)).filter(Boolean)).size <= 1;
        const hasHashCache = imgFiles.some((f) => isHashCacheName(f.name));
        if (nonSynth.length <= 1 || sameStem || (hasHashCache && imgFiles.length <= 3)) {
          return [
            { candidates: [...imgFiles.map(candOf), ...htmlCands] },
            ...otherFiles.map((f) => ({ candidates: [candOf(f)] })),
          ];
        }
      }
    }
    return rawFiles.map((f) => ({ candidates: [candOf(f), ...(source === "paste" && isImageFile(f) ? htmlCands : [])] }));
  }
  function startReadCandidate(cand, source, opts = {}) {
    if (cand.prebuilt) {
      return Promise.resolve({ ok: true, ...cand.prebuilt, synthetic: true });
    }
    const file = cand.file;
    const entry = cand.entry?.isFile ? cand.entry : getTransferEntry(file);
    const canUseEntry = source !== "paste" && !!entry?.isFile;
    const isCancelled = () => !!opts?.isCancelled?.();
    const waitBackoff = (ms) => new Promise((resolve) => {
      if (isCancelled()) { resolve(false); return; }
      let timer = null;
      const done = (ok) => {
        if (timer !== null) { try { clearTimeout(timer); } catch {} timer = null; }
        resolve(ok);
      };
      opts?.registerCancel?.(() => done(false));
      timer = setTimeout(() => done(!isCancelled()), ms);
    });
    const mimeOf = (target) => guessMime(target) || String(target?._itemType || file?._itemType || "").toLowerCase();
    const mime = mimeOf(file);
    const img = isImageFile(file) || mime.startsWith("image/");
    if ((file?.size || 0) > MAX_UPLOAD_BYTES) {
      return Promise.resolve({ ok: false, reason: "too-large", file, entry });
    }
    const directResult = (target, targetMime, targetIsImg) => ({
      ok: true,
      blob: target,
      name: target?.name || (targetIsImg ? tx("up.pastedImgPng", "粘贴的图片.png") : tx("up.file", "文件")),
      type: targetMime || (targetIsImg ? "image/png" : "application/octet-stream"),
      size: target?.size || 0,
      sniffed: targetIsImg ? targetMime : "",
      synthetic: isSyntheticClipImg(target),
      file: target,
      entry,
    });
    // Non-image drag/drop/pick files (e.g. videos, documents) skip full arrayBuffer() copies
    // and stream directly via POST /api/uploads.
    if (source !== "paste" && !img) {
      if (!opts?.refreshEntry && file && (file.size || 0) > 0) {
        return Promise.resolve(directResult(file, mime, false));
      }
      if (canUseEntry) {
        return (async () => {
          let latest = file || null;
          let lastErr = null;
          const tryFetch = async () => {
            try {
              const nextFile = await fetchEntryFile(entry);
              if (isCancelled()) return { done: true, res: { ok: false, reason: "cancelled", file: latest, entry } };
              if (nextFile) {
                latest = nextFile;
                if ((nextFile.size || 0) > MAX_UPLOAD_BYTES) {
                  return { done: true, res: { ok: false, reason: "too-large", file: nextFile, entry } };
                }
                if ((nextFile.size || 0) > 0) {
                  return { done: true, res: directResult(nextFile, mimeOf(nextFile) || mime, false) };
                }
              }
            } catch (err) {
              if (isCancelled()) return { done: true, res: { ok: false, reason: "cancelled", file: latest, entry } };
              lastErr = err;
              logUploadReadWarn("entry.file", err, file?.name);
            }
            return { done: false };
          };
          if (opts?.refreshEntry) {
            const first = await tryFetch();
            if (first.done) return first.res;
          }
          for (const delay of ENTRY_RETRY_DELAYS) {
            if (!(await waitBackoff(delay)) || isCancelled()) {
              return { ok: false, reason: "cancelled", file: latest, entry };
            }
            const step = await tryFetch();
            if (step.done) return step.res;
          }
          // Persistent 0-byte file after entry.file() retries must fail as unreadable (retryable).
          return { ok: false, reason: "unreadable", err: lastErr, file: latest || file, entry };
        })();
      }
      if (!file) return Promise.resolve({ ok: false, reason: "unreadable", file, entry });
      return Promise.resolve(directResult(file, mime, false));
    }
    const readViaFileReader = (target) => (typeof FileReader === "function" && typeof Blob === "function" && target instanceof Blob)
      ? new Promise((resolve, reject) => {
        const fr = new FileReader();
        fr.onload = () => resolve(fr.result);
        fr.onerror = () => reject(fr.error || new Error("read-error"));
        fr.readAsArrayBuffer(target);
      })
      : null;
    const readTargetBuf = (target) => {
      if (typeof target?.arrayBuffer === "function") {
        return Promise.resolve(target.arrayBuffer()).catch((err) => {
          const frp = readViaFileReader(target);
          if (frp) return frp;
          throw err;
        });
      }
      return readViaFileReader(target);
    };
    const finalizeBuf = async (buf, target) => {
      const targetMime = mimeOf(target) || mime;
      const byteLen = buf?.byteLength || 0;
      if (byteLen > MAX_UPLOAD_BYTES) return { ok: false, reason: "too-large", file: target, entry };
      if (byteLen === 0 && ((target?.size || 0) > 0 || img || source === "paste")) {
        return { ok: false, reason: "unreadable", file: target, entry };
      }
      const sniffed = sniffImageMime(buf) || (targetMime === "image/svg+xml" && byteLen > 0 ? targetMime : "");
      let finalMime = sniffed || targetMime || "application/octet-stream";
      let blob = typeof Blob === "function" ? new Blob([buf], { type: finalMime }) : target;
      let finalSize = byteLen;
      let finalName = target?.name || (finalMime.startsWith("image/") ? tx("up.pastedImg", "粘贴的图片") + (MIME_EXT[finalMime] || ".png") : tx("up.file", "文件"));
      if (/^image\/(tiff|bmp)$/i.test(finalMime)) {
        const pngBlob = await maybeTranscodeToPng(blob, finalMime);
        if (pngBlob) {
          blob = pngBlob;
          finalMime = "image/png";
          finalSize = pngBlob.size;
          finalName = swapExtForMime(finalName, "image/png");
        }
      }
      return {
        ok: true,
        blob,
        name: finalName,
        type: finalMime,
        size: finalSize,
        sniffed: sniffed || (finalMime === "image/png" ? "image/png" : ""),
        synthetic: isSyntheticClipImg(target),
        file: target,
        entry,
      };
    };
    const recoverViaEntry = async (initialErr) => {
      let latest = file || null;
      let lastErr = initialErr || null;
      for (const delay of ENTRY_RETRY_DELAYS) {
        if (!(await waitBackoff(delay)) || isCancelled()) {
          return { ok: false, reason: "cancelled", file: latest, entry };
        }
        try {
          const nextFile = await fetchEntryFile(entry);
          if (isCancelled()) return { ok: false, reason: "cancelled", file: latest, entry };
          if (!nextFile) continue;
          latest = nextFile;
          if ((nextFile.size || 0) > MAX_UPLOAD_BYTES) {
            return { ok: false, reason: "too-large", file: nextFile, entry };
          }
          const retryBufP = readTargetBuf(nextFile);
          if (!retryBufP) {
            if ((nextFile.size || 0) > 0) {
              return directResult(nextFile, mimeOf(nextFile) || mime, isImageFile(nextFile) || mimeOf(nextFile).startsWith("image/"));
            }
            continue;
          }
          const buf = await retryBufP;
          if (isCancelled()) return { ok: false, reason: "cancelled", file: latest, entry };
          const res = await finalizeBuf(buf, nextFile);
          if (res.ok || res.reason === "too-large") return res;
        } catch (err) {
          if (isCancelled()) return { ok: false, reason: "cancelled", file: latest, entry };
          lastErr = err;
          logUploadReadWarn("entry-retry", err, latest?.name || file?.name);
        }
      }
      return { ok: false, reason: "unreadable", err: lastErr, file: latest || file, entry };
    };
    let bufPromise = null;
    try {
      bufPromise = readTargetBuf(file);
    } catch (err) {
      if (!isCancelled() && source !== "paste") logUploadReadWarn("read", err, file?.name);
      if (canUseEntry) return recoverViaEntry(err);
      return Promise.resolve({ ok: false, reason: "unreadable", err, file, entry });
    }
    if (!bufPromise) {
      if ((file?.size || 0) === 0 && (img || source === "paste")) {
        if (canUseEntry) return recoverViaEntry(null);
        return Promise.resolve({ ok: false, reason: "unreadable", file, entry });
      }
      return Promise.resolve(directResult(file, mime, img));
    }
    return bufPromise.then(
      async (buf) => {
        if (isCancelled()) return { ok: false, reason: "cancelled", file, entry };
        const res = await finalizeBuf(buf, file);
        if (!res.ok && res.reason === "unreadable" && canUseEntry) {
          return recoverViaEntry(null);
        }
        return res;
      },
      (err) => {
        if (isCancelled()) return { ok: false, reason: "cancelled", file, entry };
        if (source !== "paste") logUploadReadWarn("read", err, file?.name);
        if (canUseEntry) return recoverViaEntry(err);
        return { ok: false, reason: "unreadable", err, file, entry };
      },
    );
  }
  const CLIP_IMG_TYPES = ["image/png", "image/jpeg", "image/webp", "image/gif"];
  async function readClipboardBitmapFallback(baseName) {
    if (typeof navigator === "undefined" || typeof navigator.clipboard?.read !== "function") return null;
    if (window.isSecureContext === false) return null;
    try {
      const items = await navigator.clipboard.read();
      for (const item of items || []) {
        const types = Array.isArray(item?.types) ? item.types : [];
        const imgTypes = [
          ...CLIP_IMG_TYPES.filter((t) => types.includes(t)),
          ...types.filter((t) => typeof t === "string" && t.startsWith("image/") && !CLIP_IMG_TYPES.includes(t)),
        ];
        if (typeof item?.getType !== "function") continue;
        for (const match of imgTypes) {
          try {
            const raw = await item.getType(match);
            if (!raw) continue;
            const buf = typeof raw.arrayBuffer === "function" ? await raw.arrayBuffer() : null;
            const byteLen = buf ? buf.byteLength : (raw.size || 0);
            if (!byteLen || byteLen > MAX_UPLOAD_BYTES) continue;
            const sniffed = buf ? sniffImageMime(buf) : "";
            let finalMime = sniffed || raw.type || match;
            let blob = buf && typeof Blob === "function" ? new Blob([buf], { type: finalMime }) : raw;
            let finalSize = byteLen;
            if (/^image\/(tiff|bmp)$/i.test(finalMime)) {
              const pngBlob = await maybeTranscodeToPng(blob, finalMime);
              if (pngBlob) {
                blob = pngBlob;
                finalMime = "image/png";
                finalSize = pngBlob.size;
              }
            }
            return {
              ok: true,
              blob,
              name: swapExtForMime(baseName || tx("up.pastedImgPng", "粘贴的图片.png"), finalMime),
              type: finalMime,
              size: finalSize,
              sniffed: sniffed || finalMime,
              synthetic: true,
            };
          } catch {}
        }
        if (types.includes("text/html")) {
          try {
            const htmlBlob = await item.getType("text/html");
            const htmlStr = typeof htmlBlob?.text === "function" ? await htmlBlob.text() : "";
            const htmlImgs = extractHtmlDataImages(htmlStr);
            if (htmlImgs.length) {
              const h = htmlImgs[0];
              return { ok: true, ...h, name: swapExtForMime(baseName || h.name, h.type), synthetic: true };
            }
          } catch {}
        }
      }
    } catch {}
    return null;
  }
  function readFailInfo(source, isImg) {
    if (source === "paste") {
      if (isImg && typeof window !== "undefined" && window.isSecureContext === false) {
        return {
          msg: tx("up.staleHttpImg", "剪贴板里的图片已失效（当前为非加密 HTTP，浏览器禁止读取剪贴板位图；请改用本机地址/HTTPS，或直接拖入/选择文件）"),
        tag: tx("up.staleTag", "已失效"),
        };
      }
      return {
        msg: isImg
          ? tx("up.staleImg", "剪贴板里的图片已失效，请重新复制或直接拖入/选择文件")
          : tx("up.staleFile", "剪贴板里的文件已失效，请重新复制或直接拖入/选择文件"),
        tag: tx("up.staleTag", "已失效"),
      };
    }
    return {
      msg: isImg
          ? tx("up.unreadableImg", "无法读取这张图片，可能已被移动或权限受限，请重新选择")
          : tx("up.unreadableFile", "无法读取这个文件，可能已被移动或权限受限，请重新选择"),
        tag: tx("up.readFailTag", "读取失败"),
    };
  }
  function isMachineOnline(id) {
    const mid = String(id || "").trim();
    if (!mid) return true;
    const ms = state.machines || [];
    if (!ms.length) return true;
    const m = ms.find((x) => x.id === mid);
    if (!m) return false;
    return m.local ? !!state.ok : !!m.online;
  }
  function machineOfflineLabel(id) {
    const mid = String(id || "").trim();
    const m = (state.machines || []).find((x) => x.id === mid);
    return (m ? machineDisplay(m) : mid) || mid;
  }
  function isOfflineMachineUploadResp(res) {
    if (!res || res.status !== 503) return false;
    const d = res.data || {};
    if (d.code === "machine_offline") return true;
    const err = String(d.error || "");
    return /未连上\s*Hub|这台电脑现在不在线|machine.*not connected|node offline/i.test(err);
  }
  function friendlyUploadError(err, status, serverErr, hub, serverData = null) {
    const raw = String(serverErr || err?.message || "").trim();
    const hasCJK = /[\u4e00-\u9fff]/.test(raw);
    if (status === 413) return { msg: tx("up.tooBig", "文件太大了（最多 25 MB）"), tag: tx("up.tooBigTag", "过大"), retryable: false };
    if (status === 401 || status === 403) {
      return {
        msg: hub ? tx("up.hubAuthLost", "{hub} 登录已失效，请在「设备」里重新连接", { hub: hub.name }) : tx("up.authLost", "登录已失效，请刷新页面后重试"),
        tag: tx("up.failTag", "失败"),
        retryable: false,
      };
    }
    if (status === 503 && (serverData?.code === "machine_offline" || /未连上\s*Hub|这台电脑现在不在线/i.test(raw))) {
      const mName = machineOfflineLabel(serverData?.machine || "");
      if (mName) {
        return {
          msg: tx("up.machineOffline", "所选执行机器 {machine} 未连上 Hub（可切换机器或检查该机 collie node）", { machine: mName }),
          tag: tx("up.failTag", "失败"),
          retryable: true,
        };
      }
    }
    if (hasCJK) return { msg: raw, tag: tx("up.failTag", "失败"), retryable: true };
    if (status === 408 || status === 504) return { msg: tx("up.timeout", "上传超时，请点重试"), tag: tx("up.timeoutTag", "超时"), retryable: true };
    if (status === 502 || status === 503) return { msg: tx("up.unavailable", "服务正在重启或暂时不可用，请稍后重试"), tag: tx("up.failTag", "失败"), retryable: true };
    if (status >= 500) return { msg: tx("up.serverErr", "服务暂时出错了，请稍后重试"), tag: tx("up.failTag", "失败"), retryable: true };
    if (status >= 400) return { msg: tx("up.rejected", "上传请求被拒绝，请重试"), tag: tx("up.failTag", "失败"), retryable: true };
    if (typeof navigator !== "undefined" && navigator.onLine === false) {
      return { msg: tx("up.offline", "网络已断开，连上网络后点重试"), tag: tx("up.offlineTag", "断网"), retryable: true };
    }
    if (err?.name === "AbortError" || /timeout|timed out/i.test(raw)) {
      return { msg: tx("up.timeout", "上传超时，请点重试"), tag: tx("up.timeoutTag", "超时"), retryable: true };
    }
    if (/failed to fetch|load failed|networkerror|network request failed|fetch failed|err_|net::/i.test(raw)) {
      return { msg: tx("up.netInterrupted", "网络中断或服务正在重启，请点重试"), tag: tx("up.failTag", "失败"), retryable: true };
    }
    return { msg: tx("up.failed", "上传失败，请稍后重试"), tag: tx("up.failTag", "失败"), retryable: true };
  }
  function fileErrHint(files) {
    return files.some((f) => f.err && f.retryable && (f.blob || f.entry?.isFile || f.rawFile))
      ? tx("up.pendingRetry", "有附件没传上去，点重试或移除后再发")
      : tx("up.pendingRemove", "有附件没传上去，移除后再发");
  }

  function hasDragFiles(dt) {
    const t = dt?.types;
    if (!t) return false;
    return typeof t.includes === "function" ? t.includes("Files") : Array.from(t).includes("Files");
  }
  function seedUploadedThumbs(files) {
    for (const f of files || []) {
      if (f?.path && f.isImage && f.blob && !f.thumbFailed && !isUnpreviewableImage(f.mime) && !thumbs.has(f.path)) {
        try {
          const u = URL.createObjectURL(f.blob);
          thumbs.set(f.path, u);
          thumbMeta.set(f.path, { size: f.size || 0, machine: f.machine || "", path: f.path });
          invalidateMdCacheForImage(f.path);
          for (const el of document.querySelectorAll(".thumb[data-img] img:not([src])")) {
            if (el.parentElement?.dataset?.img === f.path) {
              applyThumbSrc(el, u, f.path);
              el.parentElement.classList.remove("broken");
            }
          }
        } catch {}
      }
    }
  }

  let fileChipSeq = 0;
  function xhrUploadOnce(url, blob, { hub = null, onProgress = null, onUploadLoad = null, setAbort = null } = {}) {
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest();
      let done = false;
      const finish = (fn, val) => {
        if (done) return;
        done = true;
        setAbort?.(null);
        fn(val);
      };
      setAbort?.({
        abort() {
          if (done) return;
          try { xhr.abort(); } catch {}
          const err = new Error("aborted");
          err.name = "AbortError";
          err.aborted = true;
          finish(reject, err);
        },
      });
      xhr.open("POST", url, true);
      xhr.withCredentials = !hub;
      if (hub) xhr.setRequestHeader("Authorization", "Bearer " + hub.token);
      if (xhr.upload) {
        xhr.upload.onprogress = (ev) => {
          if (done || !onProgress) return;
          onProgress(ev);
        };
        xhr.upload.onload = () => {
          if (done || !onUploadLoad) return;
          onUploadLoad();
        };
      }
      xhr.onload = () => {
        const status = xhr.status || 0;
        if (status === 0) {
          finish(reject, new TypeError("NetworkError"));
          return;
        }
        let data = {};
        if (xhr.responseText) {
          try { data = JSON.parse(xhr.responseText); } catch {}
        }
        finish(resolve, {
          ok: status >= 200 && status < 300,
          status,
          statusText: xhr.statusText || "",
          headers: { get: (k) => (typeof xhr.getResponseHeader === "function" ? xhr.getResponseHeader(k) : null) },
          data,
        });
      };
      xhr.onerror = () => finish(reject, new TypeError("NetworkError"));
      xhr.ontimeout = () => {
        const err = new Error("timeout");
        err.name = "AbortError";
        finish(reject, err);
      };
      xhr.onabort = () => {
        const err = new Error("aborted");
        err.name = "AbortError";
        err.aborted = true;
        finish(reject, err);
      };
      try {
        xhr.send(blob);
      } catch (err) {
        finish(reject, err);
      }
    });
  }
  async function authUpload(up, blob, opts = {}) {
    if (typeof XMLHttpRequest !== "function") {
      const ctrl = typeof AbortController === "function" ? new AbortController() : null;
      opts.setAbort?.(ctrl);
      const init = {
        method: "POST",
        body: blob,
        credentials: up.hub ? "omit" : "same-origin",
        headers: up.hub ? { Authorization: "Bearer " + up.hub.token } : {},
      };
      if (ctrl) init.signal = ctrl.signal;
      try {
        const res = await authFetch(up.url, init, !!up.hub);
        const data = await res.json().catch(() => ({}));
        return { ok: !!res.ok, status: res.status || 0, statusText: res.statusText || "", data };
      } finally {
        opts.setAbort?.(null);
      }
    }
    let res = await xhrUploadOnce(up.url, blob, { ...opts, hub: up.hub });
    if (!up.hub && res.status === 401 && !opts.isAborted?.()) {
      if (!isLocalAuth401(res, res.data)) {
        const err = new Error(res.data?.error || tx("common.networkLost", "网络连接中断，请检查服务是否在线后重试"));
        err.status = 401;
        err.transient = true;
        err.nonLocalAuth = true;
        throw err;
      }
      const st = await restoreSessionState();
      if (st === "ok") {
        opts.onReset?.();
        res = await xhrUploadOnce(up.url, blob, { ...opts, hub: up.hub });
        if (res.status === 401 && !isLocalAuth401(res, res.data)) {
          const err = new Error(res.data?.error || tx("common.networkLost", "网络连接中断，请检查服务是否在线后重试"));
          err.status = 401;
          err.transient = true;
          err.nonLocalAuth = true;
          throw err;
        }
      } else if (st === "transient") {
        setConnDotState(false);
        scheduleSessionAutoRecover();
        const err = new Error(tx("common.networkLost", "网络连接中断，请检查服务是否在线后重试"));
        err.transient = true;
        err.status = 503;
        throw err;
      }
    }
    if (!up.hub && ((res.status === 401 && isLocalAuth401(res, res.data)) || (res.status === 403 && isLocalAuth403(res, res.data)))) {
      clearSnapCache();
    }
    return res;
  }

