  // ───────────────────────────── file viewer
  // A file an agent mentions opens here, read-only, from the computer it is on.
  const IMG_EXT = /\.(png|jpe?g|gif|webp|svg|bmp|ico)$/i;
  const VIDEO_EXT = /\.(mp4|mov|webm|m4v)$/i;
  const AUDIO_EXT = /\.(mp3|wav|m4a|ogg|flac|aac|opus)$/i;
  const ARCHIVE_EXT = /\.(zip|tar|gz|tgz|bz2|xz|7z|rar|zst)$/i;
  const SHEET_EXT = /\.(csv|tsv|xlsx?|ods|json|ya?ml|toml|xml)$/i;
  const CODE_EXT = /\.(js|mjs|cjs|ts|tsx|jsx|go|py|rs|java|kt|c|cc|cpp|h|hpp|sh|bash|zsh|sql|css|scss|ini|env|rb|php|swift|dart|vue|svelte|diff|patch|log)$/i;
  const DOC_EXT = /\.(pdf|docx?|pptx?|rtf|txt|md|markdown|mdx|epub)$/i;
  const MD_EXT = /\.(md|markdown|mdx)$/i;
  const HTML_EXT = /\.html?$/i;
  const HTML_SANDBOX_ATTR = "allow-scripts allow-forms allow-popups allow-modals allow-downloads";
  const CSV_MAX_PARSE_ROWS = 5000;
  const CSV_PAGE_SIZE = 100;
  const FILE_DL_MAX = 100 * (1 << 20), FILE_COPY_MAX = 20 * (1 << 20);
  function ambiguousSubdirError(body) {
    const candidates = body && Array.isArray(body.candidates)
      ? body.candidates.map((c) => String(c == null ? "" : c)).filter(Boolean)
      : [];
    if (candidates.length > 1) {
      return Object.assign(
        new Error(tx("file.subdirAmbiguous", "多个子目录中都存在该相对路径，无法自动确定，请改用包含仓库目录的完整路径：{paths}", { paths: candidates.join("、") })),
        { candidates }
      );
    }
    return null;
  }
  function filePathHeader(res, header = "X-Collie-Resolved-Path") {
    const v = res.headers.get(header);
    if (!v) return "";
    try { return decodeURIComponent(v); } catch { return v; }
  }
  const htmlFileURL = (path, machine = "", relQS = "") => {
    if (typeof window.__collieDemoHtmlUrl === "function") {
      const u = window.__collieDemoHtmlUrl(path);
      if (u) return u;
    }
    return `/api/file?path=${encodeURIComponent(path)}${machine ? "&machine=" + encodeURIComponent(machine) : ""}&as=html${relQS}`;
  };
  const fileReqInit = (r, extra) => ({ headers: r.hub ? { Authorization: "Bearer " + r.hub.token } : {}, credentials: r.hub ? "omit" : "same-origin", ...extra });
  const videoFileURL = (path, machine = "", relQS = "") => `/api/file?path=${encodeURIComponent(path)}${machine ? "&machine=" + encodeURIComponent(machine) : ""}&as=video${relQS}`;
  async function probeVideoFile(path, tries = fileTries(null, path), relQS = "") {
    for (const m of tries) {
      const q = videoFileURL(path, m, relQS);
      const r = routeReq(q);
      const res = await authFetch(r.url, fileReqInit(r, { method: "HEAD" }), !!r.hub);
      if (res.status === 401 && !r.hub) { showLogin(); throw new Error("unauthorized"); }
      if (res.status === 404) continue;
      const tooBig = res.status === 413;
      if (!res.ok && !tooBig) { let e = {}; try { e = await res.json(); } catch {} throw new Error(e.error || tx("file.cantOpen")); }
      const size = +res.headers.get("X-File-Size") || (tooBig ? 0 : +res.headers.get("Content-Length")) || 0;
      return {
        kind: "video", tooBig, size,
        downloadable: !(r.hub || window.__collieDemo) || (!tooBig && size <= FILE_DL_MAX),
        path: filePathHeader(res, "X-File-Path") || path,
        resolvedPath: filePathHeader(res),
        machine: m,
      };
    }
    return null;
  }
  function stopPreviewMedia(container, clearBody = false) {
    if (!container) return 0;
    const list = container.matches?.("video, audio") ? [container] : [...(container.querySelectorAll?.("video, audio") || [])];
    for (const el of list) {
      el._mediaStopped = true;
      if (el._mediaAbort) { try { el._mediaAbort.abort(); } catch {} el._mediaAbort = null; }
      try {
        el.pause?.();
        el.muted = true;
        const u = el.dataset?.previewBlobUrl;
        if (u) { delete el.dataset.previewBlobUrl; URL.revokeObjectURL(u); }
        for (const s of el.querySelectorAll?.("source") || []) { s.removeAttribute?.("src"); s.remove?.(); }
        const had = !!(el.getAttribute?.("src") || el.src);
        el.removeAttribute?.("src");
        if ("srcObject" in el) el.srcObject = null;
        if (el.src && !el.hasAttribute?.("src")) el.src = "";
        if (had) el.load?.();
      } catch {}
    }
    if (clearBody && (container.classList?.contains("is-video") || container.classList?.contains("is-audio"))) {
      container.classList.remove("is-video", "is-audio");
      container.innerHTML = "";
    }
    return list.length;
  }
  async function bindVideoSource(video, path, machine = "", onFail = null) {
    if (!video || !path || video._mediaStopped) return;
    const q = videoFileURL(path, machine);
    const r = routeReq(q);
    if (!window.__collieDemo && !r.hub) {
      video.dataset.videoMachine = machine || "";
      video.src = q + "#t=0.001";
      return;
    }
    const cached = videoBlobs.get(path);
    if (cached) {
      if (!video._mediaStopped && video.isConnected !== false) video.src = cached + "#t=0.001";
      return;
    }
    try {
      const sig = video._mediaAbort?.signal;
      const res = await authFetch(r.url, fileReqInit(r, sig ? { signal: sig } : null), !!r.hub);
      if (video._mediaStopped || video.isConnected === false) return;
      if (res.status === 401 && !r.hub) { showLogin(); return; }
      if (!res.ok) throw new Error("video-fetch-failed");
      const blob = await res.blob();
      if (video._mediaStopped || video.isConnected === false) return;
      const u = URL.createObjectURL(blob);
      if (videoBlobs.size >= 12) {
        const k = videoBlobs.keys().next().value;
        if (k !== undefined) { const old = videoBlobs.get(k); videoBlobs.delete(k); try { URL.revokeObjectURL(old); } catch {} }
      }
      videoBlobs.set(path, u);
      video.src = u + "#t=0.001";
    } catch (err) {
      if (!video._mediaStopped && err?.name !== "AbortError") onFail?.();
    }
  }
  const fileLinkAttrs = (rawPath, escapedPath, titleText, extraCls = "") => {
    const ext = extraCls ? ` ${extraCls}` : "";
    return HTML_EXT.test(rawPath)
      ? `class="fpath html-link${ext}" href="${esc(htmlFileURL(rawPath))}" data-path="${escapedPath}" title="${esc(tx("file.previewHtmlTip", "", { path: rawPath }))}"`
      : IMG_EXT.test(rawPath)
      ? `class="fpath img-link${ext}" href="#" data-path="${escapedPath}" title="${esc(tx("file.viewImgTip", "", { name: rawPath }))}"`
      : `class="fpath${ext}" href="#" data-path="${escapedPath}" title="${titleText}"`;
  };
  const GENERIC_PATH_FILE_RE = /^(?:(?:readme|changelog)(?:\.[a-z0-9-]+)?|summary|design|plan|skill|spec|prd|rfc|notes|todo|agents|claude|gemini|router|overview|architecture)\.(?:md|mdx|txt)$|^(?:index\.[a-z0-9]{1,8}|prototype\.html?|main\.(?:go|py|rs|ts|tsx|js|jsx|c|cc|cpp)|(?:lib|mod)\.rs|__init__\.py|package\.json|tsconfig\.json|go\.mod|cargo\.toml|pyproject\.toml|(?:config|settings)\.(?:json|ya?ml|toml))$/i;
  function compactFilePathParts(rawPath) {
    const p = String(rawPath || "").trim();
    if (!p) return { compact: false, dir: "", name: p };
    const isHome = p.startsWith("~/");
    const isRoot = p.startsWith("/");
    if (!isHome && !isRoot) return { compact: false, dir: "", name: p };
    const body = isHome ? p.slice(2) : p.slice(1);
    const segs = body.split("/").filter(Boolean);
    if (segs.length < 2) return { compact: false, dir: "", name: p };
    const dirCount = segs.length - 1;
    if (dirCount < 3 && p.length <= 28) return { compact: false, dir: "", name: p };
    const name = segs[segs.length - 1];
    const parent = segs[segs.length - 2];
    const showParent = !!parent && GENERIC_PATH_FILE_RE.test(name);
    return { compact: true, dir: showParent ? parent : "", name };
  }
  function renderCompactPathInner(parts) {
    if (!parts.dir) return `<span class="fpath-name">${esc(parts.name)}</span>`;
    return `<span class="fpath-name">${esc(parts.name)}</span><span class="fpath-sep" aria-hidden="true">·</span><span class="fpath-dir">${esc(parts.dir)}</span>`;
  }
  function renderInlineFilePathLink(rawPath, escapedLabel, asCodeChip = false, extraAttrs = "", displayPath = "") {
    const ep = esc(rawPath);
    const parts = compactFilePathParts(displayPath || rawPath);
    if (parts.compact) {
      return `<a ${fileLinkAttrs(rawPath, ep, ep, "has-code-link is-compact-path")}${extraAttrs}><code class="code-link is-compact-path">${renderCompactPathInner(parts)}</code></a>`;
    }
    if (asCodeChip) {
      return `<a ${fileLinkAttrs(rawPath, ep, ep, "has-code-link")}${extraAttrs}><code class="code-link">${escapedLabel}</code></a>`;
    }
    return `<a ${fileLinkAttrs(rawPath, ep, ep)}${extraAttrs}>${escapedLabel}</a>`;
  }
  // RFC 4180 CSV/TSV parser with row cap.
  function parseDelimitedTable(rawText, delimiter = ",", maxRows = CSV_MAX_PARSE_ROWS) {
    let text = String(rawText ?? "");
    if (text.charCodeAt(0) === 0xfeff) text = text.slice(1);
    const len = text.length;
    if (!len) return { headers: [], rows: [], colCount: 0, capped: false };
    const allRows = [];
    let row = [];
    let field = "";
    let inQuotes = false;
    let atFieldStart = true;
    let capped = false;
    let i = 0;
    const pushRow = () => {
      row.push(field);
      field = "";
      allRows.push(row);
      row = [];
      atFieldStart = true;
    };
    while (i < len) {
      const ch = text[i];
      if (inQuotes) {
        if (ch === '"') {
          if (i + 1 < len && text[i + 1] === '"') {
            field += '"';
            i += 2;
          } else {
            inQuotes = false;
            i++;
          }
        } else if (ch === "\r") {
          field += "\n";
          i += (i + 1 < len && text[i + 1] === "\n") ? 2 : 1;
        } else {
          field += ch;
          i++;
        }
        continue;
      }
      if (atFieldStart && ch === '"') {
        inQuotes = true;
        atFieldStart = false;
        i++;
        continue;
      }
      if (ch === delimiter) {
        row.push(field);
        field = "";
        atFieldStart = true;
        i++;
        continue;
      }
      if (ch === "\r" || ch === "\n") {
        pushRow();
        i += (ch === "\r" && i + 1 < len && text[i + 1] === "\n") ? 2 : 1;
        if (allRows.length >= maxRows + 1) {
          if (i < len && text.slice(i).trim() !== "") capped = true;
          break;
        }
        continue;
      }
      field += ch;
      atFieldStart = false;
      i++;
    }
    if (!capped && (!atFieldStart || row.length > 0)) {
      pushRow();
    }
    if (!allRows.length) return { headers: [], rows: [], colCount: 0, capped: false };
    let colCount = 0;
    for (let r = 0; r < allRows.length; r++) {
      if (allRows[r].length > colCount) colCount = allRows[r].length;
    }
    const rawHead = allRows[0];
    const headers = [];
    for (let c = 0; c < colCount; c++) {
      const h = (rawHead[c] ?? "").trim();
      headers.push(h || tx("file.colN", "", { n: c + 1 }));
    }
    const rows = allRows.slice(1).map((r) => {
      if (r.length === colCount) return r;
      const padded = r.slice();
      while (padded.length < colCount) padded.push("");
      return padded;
    });
    return { headers, rows, colCount, capped };
  }
  async function fetchHtmlFile(path, tries = fileTries(null, path), relQS = "", opts = null) {
    const maxAutoBytes = opts && opts.maxAutoBytes > 0 ? opts.maxAutoBytes : 0;
    for (const m of tries) {
      const q = `/api/file?path=${encodeURIComponent(path)}${m ? "&machine=" + encodeURIComponent(m) : ""}&as=html${relQS}`;
      const r = routeReq(q);
      const res = await authFetch(r.url, fileReqInit(r), !!r.hub);
      if (res.status === 401 && !r.hub) { showLogin(); throw new Error("unauthorized"); }
      if (res.status === 404) {
        let body = null;
        try { body = await res.json(); } catch {}
        const amb = ambiguousSubdirError(body);
        if (amb) throw amb;
        continue;
      }
      if (!res.ok) { let e = {}; try { e = await res.json(); } catch {} throw new Error(e.error || tx("file.cantOpenHtml")); }
      const hdrSize = +res.headers?.get?.("X-File-Size") || 0;
      const displayPath = filePathHeader(res, "X-File-Path") || path;
      const resolvedPath = filePathHeader(res);
      if (maxAutoBytes > 0 && hdrSize > maxAutoBytes) {
        try { res.body?.cancel?.(); } catch {}
        return {
          kind: "html",
          size: hdrSize,
          path: displayPath,
          resolvedPath,
          deferred: true,
          machine: m,
        };
      }
      const htmlText = await res.text();
      return {
        kind: "html",
        size: hdrSize || (typeof Blob === "function" ? new Blob([htmlText]).size : htmlText.length),
        path: displayPath,
        resolvedPath,
        htmlText,
        machine: m,
      };
    }
    return null;
  }
  const IMG_TYPE = { svg: "image/svg+xml", jpg: "image/jpeg", jpeg: "image/jpeg", ico: "image/x-icon" };
  const imgMime = (p) => {
    const ext = String(p || "").split(".").pop().toLowerCase();
    return IMG_TYPE[ext] || "image/" + ext;
  };
  const NON_FILE_SCHEME_RE = /^(?:https?|mailto|tel|javascript|vbscript|data|blob|about|ftps?|ssh|wss?|sms|geo|collie):/i;
  function dirnameLocalPath(filePath) {
    let s = String(filePath || "").trim();
    if (!s) return "";
    if (s === "/" || s === "~") return s;
    s = s.replace(/\/+$/, "");
    if (!s) return "/";
    const idx = s.lastIndexOf("/");
    if (idx < 0) return "";
    if (idx === 0) return "/";
    return s.slice(0, idx);
  }
  function parseLocalLinkTarget(rawHref, opts = {}) {
    const allowRelative = !!opts.allowRelative;
    const allowSpaces = !!opts.allowSpaces;
    let s = String(rawHref || "").trim();
    if (!s || /[\x00-\x1f\x7f\\]/.test(s)) return null;
    if (s.startsWith("<")) {
      const end = s.indexOf(">");
      if (end <= 1) return null;
      s = s.slice(1, end).trim();
    } else if (!allowSpaces) {
      const ws = s.search(/\s/);
      if (ws > 0) {
        const tail = s.slice(ws).trim();
        if ((tail.startsWith('"') && tail.endsWith('"')) || (tail.startsWith("'") && tail.endsWith("'"))) {
          s = s.slice(0, ws);
        } else {
          return null;
        }
      }
    }
    if (!s || s.startsWith("#")) return null;
    let fromFileScheme = false;
    if (/^file:\/\//i.test(s)) {
      fromFileScheme = true;
      const rest = s.slice(7);
      if (/^localhost\//i.test(rest)) s = rest.slice(9);
      else if (rest.startsWith("/") || rest.startsWith("~/")) s = rest;
      else return null;
    } else if (NON_FILE_SCHEME_RE.test(s)) {
      return null;
    } else if (/^[A-Za-z][A-Za-z0-9+.-]*:/.test(s)) {
      const colon = s.indexOf(":");
      const before = s.slice(0, colon);
      const after = s.slice(colon + 1);
      if (!((before.includes(".") || before.includes("/")) && /^\d+(?:[-:]\d+)?$/.test(after))) {
        return null;
      }
    }
    let line = "";
    const hashIdx = s.indexOf("#");
    if (hashIdx >= 0) {
      const frag = s.slice(hashIdx + 1);
      const lm = frag.match(/^L(\d+(?:-L?\d+)?)$/i);
      if (lm) line = lm[1];
      s = s.slice(0, hashIdx);
    }
    const qIdx = s.indexOf("?");
    if (qIdx >= 0) s = s.slice(0, qIdx);
    if (!line) {
      const lm = s.match(/:(\d+(?:[-:]\d+)?)$/);
      if (lm) {
        line = lm[1];
        s = s.slice(0, -lm[0].length);
      }
    }
    if (!s || s.endsWith("/")) return null;
    const decSegs = [];
    for (const seg of s.split("/")) {
      if (/%00|%2f|%5c/i.test(seg)) return null;
      let d = seg;
      try { d = decodeURIComponent(seg); } catch {}
      if (/[\x00-\x1f\x7f\/\\]/.test(d)) return null;
      decSegs.push(d);
    }
    const decoded = decSegs.join("/");
    if (!decoded || decoded === "." || decoded === ".." || decoded === "~" || decoded === "/") return null;
    const isAbs = decoded.startsWith("/") || decoded.startsWith("~/");
    if (!isAbs && (!allowRelative || fromFileScheme)) return null;
    return { path: decoded, line, isAbs };
  }
  function normalizeLocalPath(rawPath, baseFilePath = "") {
    const raw = String(rawPath || "").trim();
    if (!raw || /[\x00-\x1f\x7f\\]/.test(raw)) return null;
    let root = "";
    let stack = [];
    let rest = "";
    if (raw.startsWith("~/")) {
      root = "~";
      rest = raw.slice(2);
    } else if (raw.startsWith("/")) {
      root = "/";
      rest = raw.slice(1);
    } else {
      const baseDir = dirnameLocalPath(baseFilePath);
      if (!baseDir) return null;
      if (baseDir === "~") {
        root = "~";
      } else if (baseDir.startsWith("~/")) {
        root = "~";
        stack = baseDir.slice(2).split("/").filter(Boolean);
      } else if (baseDir === "/") {
        root = "/";
      } else if (baseDir.startsWith("/")) {
        root = "/";
        stack = baseDir.slice(1).split("/").filter(Boolean);
      } else {
        return null;
      }
      rest = raw;
    }
    for (const seg of rest.split("/")) {
      if (!seg || seg === ".") continue;
      if (seg === "..") {
        if (!stack.length) return null;
        stack.pop();
      } else {
        stack.push(seg);
      }
    }
    if (!stack.length) return null;
    return root === "~" ? "~/" + stack.join("/") : "/" + stack.join("/");
  }
  function fileContextCwd(originEl = null) {
    if (originEl?.closest?.("#worker-drawer")) {
      if (wdMoreState?.rawCwd) return wdMoreState.rawCwd;
      const archHistId = activeArchiveHistId();
      if (archHistId) {
        const h = (hist || []).find((x) => x.id === archHistId);
        if (h?.cwd) return h.cwd;
        return "";
      }
      const w = wdWorkerName ? (sup.workers || []).find((x) => x.name === wdWorkerName) : null;
      const a = wdPaneId ? find(wdPaneId) : null;
      if (a?.cwd) return a.cwd;
      if (w?.cwd) return w.cwd;
    }
    if (view === "pane") {
      const a = find(current);
      if (a?.cwd) return a.cwd;
    }
    if (view === "ext") {
      const id = extCur || "";
      const x = id.startsWith("h:") ? hist.find((h) => h.id === id.slice(2)) : ext.find((e) => e.id === id);
      if (x?.cwd) return x.cwd;
    }
    return "";
  }
  function buildFileOpenCandidates(rawPath, opts = {}) {
    const out = [];
    const seen = new Set();
    const push = (p) => {
      if (p && !seen.has(p)) { seen.add(p); out.push(p); }
    };
    const basePath = String(opts.basePath || "").trim();
    const cwd = String(opts.cwd || "").trim().replace(/\/+$/, "");
    const rawRel = String(opts.rawRelPath || "").trim();
    const input = String(rawPath || "").trim();
    if (!input) return out;
    if (input.startsWith("/") || input.startsWith("~/")) {
      push(normalizeLocalPath(input, ""));
    } else if (basePath) {
      push(normalizeLocalPath(input, basePath));
    } else if (cwd && (cwd.startsWith("/") || cwd.startsWith("~/"))) {
      push(normalizeLocalPath(input, cwd + "/_"));
    }
    const rel = rawRel || (!input.startsWith("/") && !input.startsWith("~/") ? input : "");
    const isBareRel = rel && !rel.startsWith("/") && !rel.startsWith("~/") && !rel.startsWith("./") && !rel.startsWith("../") && !rel.split("/").includes("..");
    if (isBareRel) {
      if (cwd && (cwd.startsWith("/") || cwd.startsWith("~/"))) {
        push(normalizeLocalPath(rel, cwd + "/_"));
      }
      if (rel.includes("/") && basePath) {
        const baseDir = dirnameLocalPath(basePath);
        const isTilde = baseDir.startsWith("~/");
        const isAbs = baseDir.startsWith("/");
        if (isTilde || isAbs) {
          const segs = (isTilde ? baseDir.slice(2) : baseDir.slice(1)).split("/").filter(Boolean);
          const minDepth = isTilde ? 1 : 2;
          for (let step = 1; step <= 3 && segs.length - step >= minDepth; step++) {
            const parentDir = (isTilde ? "~/" : "/") + segs.slice(0, segs.length - step).join("/");
            push(normalizeLocalPath(rel, parentDir + "/_"));
          }
        }
      }
      if (rel.includes("/") || !basePath) {
        push(normalizeLocalPath("~/" + rel, ""));
      }
    } else if (!out.length && !basePath && !input.startsWith("../") && !input.split("/").includes("..")) {
      const trimmed = input.replace(/^\.\//, "");
      if (trimmed && !trimmed.startsWith("/")) push(normalizeLocalPath("~/" + trimmed, ""));
    }
    return out.slice(0, 6);
  }
  function fileContextMachine() {
    if (view === "pane") return find(current)?.machine;
    if (view === "ext") {
      const id = extCur || "";
      return (id.startsWith("h:") ? hist.find((h) => h.id === id.slice(2)) : ext.find((x) => x.id === id))?.machine;
    }
  }
  function thumbRequestWidth() {
    const vw = typeof vpWidth === "function" ? vpWidth() : (typeof window !== "undefined" ? (window.innerWidth || 0) : 0);
    if (typeof window !== "undefined" && (window.devicePixelRatio || 1) >= 1.5 && vw > 760) {
      return 720;
    }
    return 640;
  }
  async function fetchFile(path, machine, relQS = "", opts = null) {
    const isImg = IMG_EXT.test(path);
    const thumbW = isImg && opts && Number(opts.thumbW) > 0 ? Math.round(Number(opts.thumbW)) : 0;
    const q = `/api/file?path=${encodeURIComponent(path)}${machine ? "&machine=" + encodeURIComponent(machine) : ""}${isImg ? "&as=image" : ""}${thumbW ? "&w=" + thumbW : ""}${relQS}`;
    const r = routeReq(q);
    const headers = r.hub ? { Authorization: "Bearer " + r.hub.token } : {};
    if (opts?.ifNoneMatch) headers["If-None-Match"] = opts.ifNoneMatch;
    const reqInit = { headers, credentials: r.hub ? "omit" : "same-origin" };
    if (opts?.signal) reqInit.signal = opts.signal;
    const res = await authFetch(r.url, reqInit, !!r.hub);
    if (res.status === 304) {
      return { notModified: true, etag: res.headers?.get?.("ETag") || opts?.ifNoneMatch || "", machine };
    }
    if (res.status === 401 && !r.hub) {
      if (opts?.silentAuth) {
        const err = new Error("unauthorized");
        err.status = 401;
        err.authRequired = true;
        throw err;
      }
      showLogin();
      throw new Error("unauthorized");
    }
    if (res.status === 404) {
      let body = null;
      try { body = await res.json(); } catch {}
      const amb = ambiguousSubdirError(body);
      if (amb) throw amb;
      return null;
    }
    if (!res.ok) {
      let raw = "", e = {}, jsonOk = false;
      if (typeof res.text === "function") {
        try { raw = await res.text(); } catch {}
        const parsed = parseJSONBody(res, raw);
        e = parsed.data;
        jsonOk = parsed.ok;
      } else {
        try { e = await res.json(); jsonOk = !!(e && typeof e === "object"); } catch {}
      }
      if (!r.hub && isHubUnreachableResponse(res, e, raw, jsonOk)) {
        throw makeHubUnreachableError(res.status);
      }
      const err = new Error(e.error || tx("file.cantOpen"));
      err.status = res.status;
      if (res.status === 502 || res.status === 503 || res.status === 504 || res.status === 408 || res.status === 429) {
        err.transient = true;
      }
      throw err;
    }
    const isThumb = res.headers.get("X-File-Thumb") === "1";
    const thumbMime = isThumb ? (res.headers.get("X-Thumb-Mime") || "") : "";
    const origW = +res.headers.get("X-Image-Width") || 0;
    const origH = +res.headers.get("X-Image-Height") || 0;
    return { kind: res.headers.get("X-File-Kind"), size: +res.headers.get("X-File-Size") || 0,
      path: filePathHeader(res, "X-File-Path") || path,
      resolvedPath: filePathHeader(res),
      etag: res.headers?.get?.("ETag") || "",
      isThumb, thumbMime, origW, origH,
      blob: await res.blob(), machine };
  }
  // Prefer explicit machine, or online machine matching path's home prefix, then context/hub/others.
  const fileTries = (preferMachine = null, filePath = "") => {
    const ms = (state.machines || []).filter((m) => !m.hub && (m.local || m.online));
    const head = [];
    if (preferMachine) head.push(preferMachine);
    else {
      const p = String(filePath || "").trim();
      let best = null, bl = 0;
      if (p[0] === "/") for (const m of ms) {
        const h = String(m.home || "").replace(/\/+$/, "");
        if (h.length > 1 && (p === h || p.startsWith(h + "/")) && h.length > bl) { best = m; bl = h.length; }
      }
      if (best) head.push(best.local ? "" : best.id);
      if (preferMachine === "") head.push("");
    }
    return [...new Set([...head, fileContextMachine() ?? "", "", ...ms.map((m) => m.local ? "" : m.id)])];
  };
  async function findFile(path, tries = fileTries(null, path), relQS = "", opts = null) {
    for (const m of tries) { const f = await fetchFile(path, m, relQS, opts); if (f) return f; }
    return null;
  }
  let fileUrl = "", wideFileUrl = "", fileSeq = 0, wideSeq = 0;
  let fvCur = null, rvCur = null;
  let fileNavStack = [], fvLastReqPath = "", fvLastMachine = "";
  const wideFileHash = (path, machine = "") => {
    const q = new URLSearchParams({ path });
    if (machine) q.set("machine", machine);
    return "#/file?" + q.toString();
  };
  const baseFileName = (raw) => {
    const s = String(raw || "").split(/[?#]/)[0].replace(/\/+$/, "");
    const n = s.split("/").pop() || "";
    try { return decodeURIComponent(n) || "download"; } catch { return n || "download"; }
  };
  function triggerBlobDownload(blob, fileName) {
    const u = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = u;
    a.download = fileName;
    a.style.display = "none";
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(u), 60000);
  }
  function openSandboxedHtmlWindow(titleText, htmlText, existingWin = null) {
    const win = existingWin || window.open("", "_blank");
    if (!win || win.closed) return false;
    try { win.opener = null; } catch {}
    try {
      const d = win.document;
      d.open();
      d.write(`<!doctype html><meta charset="utf-8"><title>${esc(titleText || tx("file.htmlPreviewTitle"))}</title><style>html,body,iframe{margin:0;width:100%;height:100%;border:0;display:block}</style><iframe sandbox="${HTML_SANDBOX_ATTR}" referrerpolicy="no-referrer"></iframe>`);
      d.close();
      const frame = d.querySelector("iframe");
      if (frame) frame.srcdoc = htmlText;
      return true;
    } catch {
      try { win.close(); } catch {}
      return false;
    }
  }
  function closeWideFileView() {
    cancelPendingLazyFileOpen?.();
    wideSeq++;
    rvCur = null;
    stopPreviewMedia($("#rv-body"), true);
    if (wideFileUrl) { try { URL.revokeObjectURL(wideFileUrl); } catch {} wideFileUrl = ""; }
  }
  function openFile(path, opts = {}) {
    if (typeof cancelPendingLazyWorkerOpen === "function") cancelPendingLazyWorkerOpen();
    return runLazyViewerAction("openFile", [path, opts], { guarded: true, channel: "file" });
  }
  function openWideFile(...args) {
    if (typeof cancelPendingLazyWorkerOpen === "function") cancelPendingLazyWorkerOpen();
    return runLazyViewerAction("openWideFile", args, { guarded: true, channel: "file" });
  }
  function openSandboxedHtmlRemote(path, win) { return runLazyViewerAction("openSandboxedHtmlRemote", [path, win]); }

  // ───────────────────────────── topic-scoped file drawer tabs
  const _FILE_TABS_MAX_TOPICS = 24;
  const _FILE_TABS_MAX_PER_TOPIC = 8;
  const _topicFileTabs = new Map();
  const _fileTabTouchSeq = new WeakMap();
  let _fileTabSeqTick = 0;

  function _normFileTabScope(scope) {
    const s = String(scope || "").trim();
    return s || "main";
  }
  function _fileTabKey(machine, path) {
    return `${String(machine || "")}:${String(path || "").trim()}`;
  }
  function _touchFileTabSlot(scope, create = false) {
    const key = _normFileTabScope(scope);
    let slot = _topicFileTabs.get(key);
    if (!slot) {
      if (!create) return null;
      slot = { tabs: [], activeKey: "", open: false };
      _topicFileTabs.set(key, slot);
      while (_topicFileTabs.size > _FILE_TABS_MAX_TOPICS) {
        const oldest = _topicFileTabs.keys().next().value;
        if (oldest === undefined || oldest === key) break;
        _topicFileTabs.delete(oldest);
      }
      return slot;
    }
    _topicFileTabs.delete(key);
    _topicFileTabs.set(key, slot);
    return slot;
  }
  function _isDesktopFileDrawer() {
    return !!getViewportSnap().desktopDrawer;
  }
  function _isFilePaneOpenNow() {
    const appEl = $("#app");
    const fvEl = $("#file-view");
    return !!(appEl?.classList?.contains?.("has-file") || (fvEl && !fvEl.hidden));
  }
  function _fvCurMatchesTab(tab) {
    if (!fvCur || !tab) return false;
    const p = String(fvCur.path || fvCur.reqPath || "").trim();
    const rp = String(fvCur.reqPath || fvCur.path || "").trim();
    const m = String(fvCur.machine || "");
    if (!p || m !== tab.machine) return false;
    return tab.key === _fileTabKey(m, p) || tab.path === p || tab.reqPath === rp || tab.path === rp || tab.reqPath === p;
  }
  function _captureCurIntoSlot(scope) {
    if (!fvCur) return;
    const slot = _topicFileTabs.get(_normFileTabScope(scope));
    if (!slot || !slot.tabs.length) return;
    const tab = slot.tabs.find((t) => _fvCurMatchesTab(t));
    if (!tab) return;
    const body = $("#fv-body");
    if (body) {
      tab.scrollTop = Math.max(0, Math.round(Number(body.scrollTop) || 0));
      tab.scrollLeft = Math.max(0, Math.round(Number(body.scrollLeft) || 0));
    }
    tab.csvMode = fvCur.isCsv ? (fvCur.viewMode || "table") : "";
    tab.csvPage = fvCur.isCsv ? Math.max(0, Number(fvCur.csvPage) || 0) : 0;
  }
  function _renderFileTabs(scope = FileDrawerTabs.currentScope()) {
    const bar = $("#fv-tabs");
    if (!bar) return;
    const s = _normFileTabScope(scope);
    const slot = _topicFileTabs.get(s);
    const tabs = slot?.tabs || [];
    if (tabs.length < 2) {
      bar.hidden = true;
      if (bar.innerHTML) bar.innerHTML = "";
      return;
    }
    bar.setAttribute("aria-label", tx("file.tabsAria", "当前话题打开的文件"));
    const nameCounts = new Map();
    for (const t of tabs) nameCounts.set(t.name, (nameCounts.get(t.name) || 0) + 1);
    const activeKey = slot.activeKey || tabs[0].key;
    const html = tabs.map((t) => {
      const isActive = t.key === activeKey;
      const dup = (nameCounts.get(t.name) || 0) > 1;
      const dir = dup ? (dirnameLocalPath(t.path || t.reqPath).split("/").filter(Boolean).pop() || "") : "";
      const tip = t.machine ? `${t.machine} · ${t.path || t.reqPath}` : (t.path || t.reqPath);
      const closeAria = tx("file.closeTab", "关闭标签页 {name}", { name: t.name });
      const dirHtml = dir ? `<span class="fv-tab-dir">${esc(dir)}</span>` : "";
      return `<div class="fv-tab-item${isActive ? " is-active" : ""}" data-fv-tab-item="${esc(t.key)}"><button type="button" class="fv-tab" role="tab" aria-selected="${isActive ? "true" : "false"}" tabindex="${isActive ? "0" : "-1"}" data-fv-tab="${esc(t.key)}" title="${esc(tip)}"><span class="fv-tab-name">${esc(t.name)}</span>${dirHtml}</button><button type="button" class="fv-tab-x" tabindex="-1" data-fv-tab-close="${esc(t.key)}" aria-label="${esc(closeAria)}" title="${esc(closeAria)}"><svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7"/></svg></button></div>`;
    }).join("");
    if (bar.innerHTML !== html) bar.innerHTML = html;
    bar.hidden = false;
    const activeBtn = bar.querySelector?.('.fv-tab[aria-selected="true"]');
    if (activeBtn && typeof activeBtn.scrollIntoView === "function") {
      try { activeBtn.scrollIntoView({ block: "nearest", inline: "nearest", container: "nearest" }); }
      catch { try { activeBtn.scrollIntoView({ block: "nearest", inline: "nearest" }); } catch {} }
    }
  }
  const FileDrawerTabs = {
    currentScope() {
      return _normFileTabScope(activeThreadRoot);
    },
    captureCurrent(scope = this.currentScope()) {
      _captureCurIntoSlot(scope);
    },
    recordOpen(scope, cur) {
      if (!cur) return null;
      const path = String(cur.path || cur.reqPath || "").trim();
      const reqPath = String(cur.reqPath || cur.path || "").trim();
      if (!path) return null;
      const s = _normFileTabScope(scope);
      const machine = String(cur.machine || "");
      const key = _fileTabKey(machine, path);
      const name = cleanAttachName(path) || baseFileName(path);
      const slot = _touchFileTabSlot(s, true);
      if (slot.activeKey && slot.activeKey !== key) {
        _captureCurIntoSlot(s);
      }
      let tab = slot.tabs.find((t) =>
        t.key === key || (t.machine === machine && (t.path === path || t.reqPath === reqPath || t.path === reqPath || t.reqPath === path))
      );
      if (tab) {
        tab.key = key;
        tab.path = path;
        tab.reqPath = reqPath;
        tab.name = name;
        if (cur.isCsv) {
          tab.csvMode = cur.viewMode || tab.csvMode || "table";
          tab.csvPage = Math.max(0, Number(cur.csvPage) || 0);
        }
      } else {
        while (slot.tabs.length >= _FILE_TABS_MAX_PER_TOPIC) {
          let evictIdx = -1;
          let minSeq = Infinity;
          for (let i = 0; i < slot.tabs.length; i++) {
            if (slot.tabs[i].key === slot.activeKey && slot.tabs.length > 1) continue;
            const seqVal = _fileTabTouchSeq.get(slot.tabs[i]) || 0;
            if (seqVal < minSeq) { minSeq = seqVal; evictIdx = i; }
          }
          if (evictIdx < 0) evictIdx = 0;
          slot.tabs.splice(evictIdx, 1);
        }
        tab = {
          key,
          path,
          reqPath,
          machine,
          name,
          scrollTop: 0,
          scrollLeft: 0,
          csvMode: cur.isCsv ? (cur.viewMode || "table") : "",
          csvPage: cur.isCsv ? Math.max(0, Number(cur.csvPage) || 0) : 0,
        };
        slot.tabs.push(tab);
      }
      _fileTabTouchSeq.set(tab, ++_fileTabSeqTick);
      slot.activeKey = tab.key;
      slot.open = true;
      if (s === this.currentScope()) _renderFileTabs(s);
      return tab;
    },
    activateTab(scope, key, opts = {}) {
      const s = _normFileTabScope(scope);
      const slot = _touchFileTabSlot(s, false);
      if (!slot || !slot.tabs.length) return false;
      const tab = slot.tabs.find((t) => t.key === key);
      if (!tab) return false;
      const prevActive = slot.activeKey;
      _captureCurIntoSlot(s);
      _fileTabTouchSeq.set(tab, ++_fileTabSeqTick);
      slot.activeKey = tab.key;
      slot.open = true;
      if (s === this.currentScope()) _renderFileTabs(s);
      if (!opts.immediate && prevActive === tab.key && s === this.currentScope() && _isFilePaneOpenNow() && _fvCurMatchesTab(tab)) {
        return true;
      }
      openFile(tab.reqPath || tab.path, {
        machine: tab.machine || "",
        restoreScrollTop: tab.scrollTop || 0,
        restoreScrollLeft: tab.scrollLeft || 0,
        restoreCsvMode: tab.csvMode || "",
        restoreCsvPage: tab.csvPage || 0,
        fromTabSwitch: true,
        preserveReturnStack: true,
        ...(opts.immediate ? { immediate: true } : null),
      });
      return true;
    },
    closeTab(scope, key) {
      const s = _normFileTabScope(scope);
      const slot = _touchFileTabSlot(s, false);
      if (!slot || !slot.tabs.length) return false;
      const idx = slot.tabs.findIndex((t) => t.key === key);
      if (idx < 0) return false;
      const wasActive = slot.activeKey === key;
      slot.tabs.splice(idx, 1);
      if (!slot.tabs.length) {
        slot.activeKey = "";
        slot.open = false;
        if (s === this.currentScope()) {
          _renderFileTabs(s);
          if (_isFilePaneOpenNow()) closeFilePane({ dismissAll: true });
        }
        return true;
      }
      if (wasActive) {
        const nextTab = slot.tabs[Math.min(idx, slot.tabs.length - 1)];
        slot.activeKey = nextTab.key;
        _fileTabTouchSeq.set(nextTab, ++_fileTabSeqTick);
        if (s === this.currentScope()) {
          _renderFileTabs(s);
          if (_isFilePaneOpenNow()) {
            openFile(nextTab.reqPath || nextTab.path, {
              machine: nextTab.machine || "",
              restoreScrollTop: nextTab.scrollTop || 0,
              restoreScrollLeft: nextTab.scrollLeft || 0,
              restoreCsvMode: nextTab.csvMode || "",
              restoreCsvPage: nextTab.csvPage || 0,
              fromTabSwitch: true,
              preserveReturnStack: true,
            });
          }
        }
      } else if (s === this.currentScope()) {
        _renderFileTabs(s);
      }
      return true;
    },
    onPaneClosed(scope, opts = {}) {
      const s = _normFileTabScope(scope);
      _captureCurIntoSlot(s);
      if (opts?.preserveTabs) return;
      const slot = _topicFileTabs.get(s);
      if (!slot) return;
      slot.open = false;
      if (s === this.currentScope()) _renderFileTabs(s);
    },
    onTopicChanged(prevScope, nextScope, opts = {}) {
      const prevKey = _normFileTabScope(prevScope);
      const nextKey = _normFileTabScope(nextScope);
      _captureCurIntoSlot(prevKey);
      if (prevKey === nextKey && !opts?.hideOnly) {
        _renderFileTabs(nextKey);
        return;
      }
      const nextSlot = opts?.hideOnly ? null : _touchFileTabSlot(nextKey, false);
      if (!_isDesktopFileDrawer()) {
        if (_isFilePaneOpenNow()) _renderFileTabs(nextKey);
        return;
      }
      if ((view === "collie" || view === null) && nextSlot && nextSlot.open && nextSlot.activeKey) {
        const activeTab = nextSlot.tabs.find((t) => t.key === nextSlot.activeKey) || nextSlot.tabs[0];
        if (activeTab) {
          nextSlot.activeKey = activeTab.key;
          _fileTabTouchSeq.set(activeTab, ++_fileTabSeqTick);
          _renderFileTabs(nextKey);
          openFile(activeTab.reqPath || activeTab.path, {
            machine: activeTab.machine || "",
            restoreScrollTop: activeTab.scrollTop || 0,
            restoreScrollLeft: activeTab.scrollLeft || 0,
            restoreCsvMode: activeTab.csvMode || "",
            restoreCsvPage: activeTab.csvPage || 0,
            fromTabSwitch: true,
            preserveReturnStack: true,
            immediate: true,
          });
          return;
        }
      }
      if (_isFilePaneOpenNow()) {
        closeFilePane({ immediate: true, switching: true, preserveTabs: true });
        if (view === "collie" && typeof syncActiveFileMarks === "function") {
          syncActiveFileMarks($("#super-thread"), "");
        }
      }
      _renderFileTabs(nextKey);
    },
    render(scope = this.currentScope()) {
      _renderFileTabs(scope);
    },
  };
  const _fvTabsEl = $("#fv-tabs");
  _fvTabsEl?.addEventListener("click", (e) => {
    const closeBtn = e.target?.closest?.("[data-fv-tab-close]");
    if (closeBtn) {
      e.preventDefault();
      e.stopPropagation();
      const key = closeBtn.dataset?.fvTabClose || "";
      if (key) FileDrawerTabs.closeTab(FileDrawerTabs.currentScope(), key);
      return;
    }
    const tabBtn = e.target?.closest?.("[data-fv-tab]");
    if (tabBtn) {
      e.preventDefault();
      const key = tabBtn.dataset?.fvTab || "";
      if (key) FileDrawerTabs.activateTab(FileDrawerTabs.currentScope(), key);
    }
  });
  _fvTabsEl?.addEventListener("auxclick", (e) => {
    if (e.button !== 1) return;
    const item = e.target?.closest?.("[data-fv-tab-item]");
    const key = item?.dataset?.fvTabItem || "";
    if (!key) return;
    e.preventDefault();
    FileDrawerTabs.closeTab(FileDrawerTabs.currentScope(), key);
  });
  _fvTabsEl?.addEventListener("keydown", (e) => {
    const curBtn = e.target?.closest?.("[data-fv-tab]");
    if (!curBtn) return;
    const tabs = [...(_fvTabsEl.querySelectorAll?.("[data-fv-tab]") || [])];
    const idx = tabs.indexOf(curBtn);
    if (idx < 0) return;
    let nextIdx = -1;
    if (e.key === "ArrowRight") nextIdx = (idx + 1) % tabs.length;
    else if (e.key === "ArrowLeft") nextIdx = (idx - 1 + tabs.length) % tabs.length;
    else if (e.key === "Home") nextIdx = 0;
    else if (e.key === "End") nextIdx = tabs.length - 1;
    else if (e.key === "Delete" || e.key === "Backspace") {
      const key = curBtn.dataset?.fvTab || "";
      if (!key) return;
      e.preventDefault();
      FileDrawerTabs.closeTab(FileDrawerTabs.currentScope(), key);
      return;
    } else return;
    e.preventDefault();
    for (let i = 0; i < tabs.length; i++) tabs[i].tabIndex = i === nextIdx ? 0 : -1;
    tabs[nextIdx]?.focus?.();
    if (typeof tabs[nextIdx]?.scrollIntoView === "function") {
      try { tabs[nextIdx].scrollIntoView({ block: "nearest", inline: "nearest", container: "nearest" }); }
      catch { try { tabs[nextIdx].scrollIntoView({ block: "nearest", inline: "nearest" }); } catch {} }
    }
  });
