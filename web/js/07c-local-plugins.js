  // ───────────────────────────── local plugins: cards, sidebar pages & modals
  function pluginStateLabel(p) {
    const k = p?.kind === "provider" || p?.kind === "bridge" ? p.kind : "service", st = p?.state || "unconfigured";
    return st === "connected" ? tx(`plg.st.${k}.ok`) : (st === "connecting" || st === "error" || st === "unconfigured" ? tx("plg.st." + st) : tx(`plg.st.${k}.stop`));
  }
  function pluginCleanSummary(label, rawSummary) {
    let s = String(rawSummary || "").trim();
    const lbl = String(label || "").trim();
    if (!s || !lbl) return s;
    const lowS = s.toLowerCase(), lowL = lbl.toLowerCase();
    if (lowS === lowL) return "";
    if (lowS.startsWith(lowL)) {
      const rest = s.slice(lbl.length);
      if (/^\s*(?:[·•:：\-–—|,/]|\s)/.test(rest)) {
        s = rest.replace(/^\s*(?:[·•:：\-–—|,/]\s*)+/, "").trim();
      }
    }
    return s;
  }
  function sanitizeSafePluginIconSVG(raw) {
    if (typeof raw !== "string") return "";
    const s = raw.trim();
    if (!s || s.length > 4096 || !s.startsWith("<svg") || !s.endsWith("</svg>")) return "";
    if (/<!|<\?|\bon[a-z]+\s*=|javascript:|data:|url\s*\(|\b(?:xlink:)?href\s*=|\bstyle\s*=/i.test(s)) return "";
    const tags = s.match(/<\/?[a-zA-Z0-9:_-]+/g);
    if (!tags || tags.length < 3 || tags.length > 68) return "";
    for (const tok of tags) {
      const name = tok.replace(/^<\/?/, "").toLowerCase();
      if (!["svg", "g", "path", "circle", "ellipse", "rect", "line", "polyline", "polygon"].includes(name)) return "";
    }
    return s;
  }
  function pluginIconSVG(p, iconOverride = "") {
    const ov = String(iconOverride || "").trim();
    const ovLow = ov.toLowerCase();
    if (ov && ovLow !== "plugin") {
      const ovSvg = sanitizeSafePluginIconSVG(ov);
      if (ovSvg) return ovSvg;
    }
    const pIconLow = String(p?.icon || "").trim().toLowerCase();
    if (!ov || ovLow === "plugin" || (pIconLow && ovLow === pIconLow)) {
      const pSvg = sanitizeSafePluginIconSVG(p?.icon_svg);
      if (pSvg) return pSvg;
    }
    const raw = (ovLow && ovLow !== "plugin") ? ovLow : String(p?.icon || "").trim().toLowerCase();
    const key = raw === "git" ? "gitforge" : raw;
    if (typeof inferBrandGlyphKey === "function" && typeof engineGlyph === "function") {
      const explicitBrand = inferBrandGlyphKey(raw);
      if (explicitBrand) return engineGlyph(explicitBrand);
      if (raw === "code" || raw === "spark") return engineGlyph(raw);
      if (raw === "bot" || raw === "agent") return engineGlyph("agent");
      if ((!ov || ovLow === "plugin") && p?.kind === "bridge" && (!raw || raw === "terminal" || raw === "shell" || raw === "cpu" || raw === "plug")) {
        const inferred = inferBrandGlyphKey(p?.detect_as) || inferBrandGlyphKey(p?.id);
        if (inferred) return engineGlyph(inferred);
      }
      if (raw === "shell") return engineGlyph("shell");
    }
    return (key && INT_ICONS[key]) || (p?.kind === "provider" ? INT_ICONS.gitforge : p?.kind === "bridge" ? INT_ICONS.cpu : INT_ICONS.plug);
  }
  function pluginIsEnabledForPage(p) {
    if (!p) return false;
    if (p.kind === "service" || p.capabilities?.start) return p.state === "connected";
    if (!p.readonly && p.capabilities?.toggle) return p.enabled === true && p.state !== "disabled" && p.state !== "error";
    return p.state !== "disabled" && p.state !== "error";
  }
  function pluginCanOpenWeb(p) {
    if (!p || !pluginOpenWebHref(p)) return false;
    return pluginIsEnabledForPage(p);
  }
  function parseSafePluginProxyUrl(rawUrl) {
    const raw = String(rawUrl || "").trim();
    if (!/^\/plugins\/[a-z0-9][a-z0-9_-]{0,31}\/$/.test(raw)) return "";
    return raw;
  }
  function parseSafePluginPageUrl(rawUrl) {
    const raw = String(rawUrl || "").trim();
    if (!raw || raw.length > 2048) return "";
    if (/[\u0000-\u0020\u007f\\]/.test(raw)) return "";
    if (raw.startsWith("/")) {
      if (raw.startsWith("//")) return "";
      const pathPart = raw.split(/[?#]/, 1)[0];
      if (/%5c/i.test(pathPart)) return "";
      if (pathPart.split("/").includes("..")) return "";
      let decoded = pathPart;
      try { decoded = decodeURIComponent(pathPart); } catch { return ""; }
      if (/[\u0000-\u0020\u007f\\]/.test(decoded) || decoded.startsWith("//") || decoded.split("/").includes("..")) return "";
      return raw;
    }
    const parsed = parseSafeExternalUrl(raw);
    if (!parsed || parsed.username || parsed.password) return "";
    return parsed.href;
  }
  function pluginOpenWebHref(p) {
    if (!p) return "";
    const direct = parseSafePluginProxyUrl(p.web_proxy_url) || parseSafeExternalUrl(p.web_url)?.href || "";
    if (direct) return direct;
    if (p.sidebar && typeof p.sidebar === "object" && p.sidebar.enabled !== false) {
      return parseSafePluginPageUrl(p.sidebar.url || p.sidebar.path);
    }
    return "";
  }
  function pluginSidebarEntry(p) {
    if (!p || !pluginIsEnabledForPage(p)) return null;
    const sb = p.sidebar && typeof p.sidebar === "object" ? p.sidebar : null;
    if (sb && sb.enabled === false) return null;
    let href = "";
    if (sb && typeof sb.url === "string" && sb.url.trim()) {
      href = parseSafePluginPageUrl(sb.url);
      if (!href) return null;
    } else if (sb && typeof sb.path === "string" && sb.path.trim()) {
      href = parseSafePluginPageUrl(sb.path);
      if (!href) return null;
    } else {
      href = pluginOpenWebHref(p);
    }
    if (!href) return null;
    const name = String(sb?.title || p.name || p.id || "").trim();
    if (!name) return null;
    const icon = String(sb?.icon || "").trim();
    const rawDv = String(sb?.default_view || "").trim().toLowerCase();
    const defaultView = rawDv === "aux" || rawDv === "split" ? "aux" : (rawDv === "tab" ? "tab" : "");
    const rawPl = String(sb?.placement || "").trim().toLowerCase();
    const placement = rawPl === "sidebar" || rawPl === "aux" || rawPl === "both" ? rawPl : "";
    return { id: String(p.id || name), name, href, icon, kind: p.kind || "service", defaultView, placement, p };
  }
  function sidePluginsGlyphSVG() {
    return `<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="3.5" y="4.5" width="7.5" height="6.5" rx="1.5"/><rect x="13" y="4.5" width="7.5" height="6.5" rx="1.5"/><rect x="3.5" y="13" width="7.5" height="6.5" rx="1.5"/><rect x="13" y="13" width="7.5" height="6.5" rx="1.5"/></svg>`;
  }
  function sidePluginExtSVG() {
    return `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M5.25 10.75L10.75 5.25M6.25 5.25h4.5v4.5"/></svg>`;
  }
  function sidePluginAuxSVG() {
    return `<svg viewBox="0 0 16 16" aria-hidden="true"><rect x="2" y="2.75" width="12" height="10.5" rx="1.75"/><path d="M9.5 2.75v10.5"/></svg>`;
  }
  function sidePluginChevSVG() {
    return `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6.25 3.75L10.5 8l-4.25 4.25"/></svg>`;
  }
  var _sidePluginsSig = "";
  var _sidePluginsPopTrigger = null;
  var _sidePluginsPendingClose = null;
  var _sidePluginsWired = false;
  var _sidePluginsPopWired = false;
  var _sidePluginsCache = null;
  var _sidePluginsCacheLoaded = false;
  function readSidePluginsCache() {
    if (!_sidePluginsCacheLoaded) {
      _sidePluginsCacheLoaded = true;
      try {
        const raw = store.get("sidePlugins", null);
        _sidePluginsCache = Array.isArray(raw) ? raw : null;
      } catch {
        _sidePluginsCache = null;
      }
    }
    return _sidePluginsCache;
  }
  function writeSidePluginsCache(plg) {
    const items = allPagePlugins(plg).map((it) => {
      const p = it.p || {};
      const sbOut = {
        enabled: true,
        title: it.name,
        url: it.href,
        icon: it.icon || "",
      };
      if (it.defaultView) sbOut.default_view = it.defaultView;
      if (it.placement) sbOut.placement = it.placement;
      const out = {
        id: it.id,
        name: p.name || it.name,
        kind: it.kind || "service",
        icon: p.icon || "",
        state: p.state || "connected",
        enabled: p.enabled !== false,
        sidebar: sbOut,
      };
      if (p.icon_svg) out.icon_svg = p.icon_svg;
      if (p.detect_as) out.detect_as = p.detect_as;
      if (p.readonly) out.readonly = true;
      if (p.capabilities && typeof p.capabilities === "object") {
        const caps = {};
        if (p.capabilities.start) caps.start = true;
        if (p.capabilities.toggle) caps.toggle = true;
        if (Object.keys(caps).length) out.capabilities = caps;
      }
      if (p.web_proxy_url) out.web_proxy_url = p.web_proxy_url;
      else if (p.web_url) out.web_url = p.web_url;
      return out;
    });
    _sidePluginsCache = items;
    _sidePluginsCacheLoaded = true;
    try {
      if (items.length) store.set("sidePlugins", items);
      else store.set("sidePlugins", null);
    } catch {}
  }
  function clearSidePluginsCache() {
    _sidePluginsCache = null;
    _sidePluginsCacheLoaded = true;
    try { store.set("sidePlugins", null); } catch {}
  }
  function allPagePlugins(plg = pluginsPayload) {
    let list = Array.isArray(plg?.plugins) ? plg.plugins : null;
    if (!list && plg == null && (sup?.plugins_summary?.total || 0) > 0) {
      const cached = readSidePluginsCache();
      if (Array.isArray(cached) && cached.length) list = cached;
    }
    if (!list) return [];
    const out = [];
    for (const p of list) {
      const entry = pluginSidebarEntry(p);
      if (entry) out.push(entry);
    }
    return out;
  }
  function sidebarWebPlugins(plg = pluginsPayload) {
    return allPagePlugins(plg).filter((it) => it.placement !== "aux");
  }
  function auxWebPlugins(plg = pluginsPayload) {
    return allPagePlugins(plg).filter((it) => it.placement !== "sidebar");
  }
  function isSidePluginsPopOpen(pop = $("#side-plugins-pop")) {
    return isPopoverOpen(pop);
  }
  function syncSidePluginsTriggerAria(open) {
    for (const btn of [$("#nav-plugins-btn"), $("#rail-plugins-btn")]) {
      if (!btn) continue;
      btn.setAttribute("aria-expanded", open && btn === _sidePluginsPopTrigger ? "true" : "false");
    }
  }
  function closeSidePluginsPop({ restoreFocus = false } = {}) {
    const pop = $("#side-plugins-pop");
    const prevTrigger = _sidePluginsPopTrigger;
    _sidePluginsPendingClose = null;
    if (pop && isSidePluginsPopOpen(pop)) {
      if (hasNativePopover && typeof pop.hidePopover === "function") {
        try { pop.hidePopover(); } catch { pop.classList?.remove(":popover-open"); }
      } else {
        pop.classList?.remove(":popover-open");
      }
    }
    _sidePluginsPopTrigger = null;
    syncSidePluginsTriggerAria(false);
    if (restoreFocus && prevTrigger && prevTrigger.isConnected) {
      try { prevTrigger.focus({ preventScroll: true }); } catch { try { prevTrigger.focus(); } catch {} }
    }
  }
  function renderSidePluginsPopBody(items = sidebarWebPlugins()) {
    const pop = $("#side-plugins-pop");
    if (!pop) return;
    const extSvg = sidePluginExtSVG();
    const auxSvg = sidePluginAuxSVG();
    const rows = items.map((it) => {
      const tip = tx("side.pluginOpenTip", "新标签打开 {name}", { name: it.name });
      const canAux = it.placement !== "sidebar";
      const isAuxOn = _pluginAuxOpen && _pluginAuxId === it.id;
      const auxTip = tx("side.pluginAuxTip", "右侧分栏打开 {name}", { name: it.name });
      const auxBtn = canAux
        ? `<button type="button" class="spp-aux-btn${isAuxOn ? " is-active" : ""}" data-aux-plugin-id="${esc(it.id)}" title="${esc(auxTip)}" aria-label="${esc(auxTip)}" aria-pressed="${isAuxOn ? "true" : "false"}">${auxSvg}</button>`
        : "";
      return `<li><div class="spp-row"><a class="spp-item" href="${esc(it.href)}" target="_blank" rel="noopener noreferrer" data-side-plugin-id="${esc(it.id)}"${it.defaultView ? ` data-side-plugin-default="${esc(it.defaultView)}"` : ""} title="${esc(tip)}" aria-label="${esc(tip)}"><span class="spp-ico" aria-hidden="true">${pluginIconSVG(it.p, it.icon)}</span><span class="spp-name">${esc(it.name)}</span><span class="spp-ext" aria-hidden="true">${extSvg}</span></a>${auxBtn}</div></li>`;
    }).join("");
    pop.innerHTML = `<ul class="spp-list" role="list">${rows}</ul><div class="spp-foot"><a class="spp-manage" id="spp-manage-link" href="#/auto?tab=integrations"><span>${esc(tx("common.manage", "管理 ›"))}</span></a></div>`;
  }
  function renderMobSheetPluginsSubpage(container, items = sidebarWebPlugins()) {
    if (!container) return;
    const extSvg = sidePluginExtSVG();
    const rows = items.map((it) => {
      const tip = tx("side.pluginOpenTip", "新标签打开 {name}", { name: it.name });
      return `<li><a class="spp-item" href="${esc(it.href)}" target="_blank" rel="noopener noreferrer" data-side-plugin-id="${esc(it.id)}" title="${esc(tip)}" aria-label="${esc(tip)}"><span class="spp-ico" aria-hidden="true">${pluginIconSVG(it.p, it.icon)}</span><span class="spp-name">${esc(it.name)}</span><span class="spp-ext" aria-hidden="true">${extSvg}</span></a></li>`;
    }).join("");
    container.innerHTML = `<div class="mob-sub-plugins"><ul class="spp-list mob-sub-list" role="list">${rows}</ul><div class="spp-foot mob-sub-foot"><a class="spp-manage" id="mob-spp-manage-link" href="#/auto?tab=integrations"><span>${esc(tx("common.manage", "管理 ›"))}</span></a></div></div>`;
  }
  function positionSidePluginsPop(pop, triggerEl) {
    if (!pop?.style) return;
    pop.style.top = "";
    pop.style.bottom = "";
    pop.style.left = "";
    pop.style.right = "";
    pop.style.width = "";
    pop.style.maxHeight = "";
    const vv = window.visualViewport;
    const vw = vv?.width > 0 ? vv.width : (typeof innerWidth === "number" && innerWidth > 0 ? innerWidth : 1280);
    const vh = vv?.height > 0 ? vv.height : (typeof innerHeight === "number" && innerHeight > 0 ? innerHeight : 800);
    const vtop = vv?.offsetTop > 0 ? vv.offsetTop : 0;
    const vbot = vtop + vh;
    const layH = typeof innerHeight === "number" && innerHeight > 0 ? innerHeight : vbot;
    const r = triggerEl?.getBoundingClientRect?.();
    const hasRect = !!(r && (r.width > 0 || r.height > 0));
    if (narrow()) {
      const w = Math.max(200, vw - 24);
      pop.style.left = "12px";
      pop.style.width = `${Math.round(w)}px`;
      if (hasRect) {
        const spaceBelow = vbot - r.bottom - 14;
        const spaceAbove = r.top - vtop;
        if (spaceBelow >= 156 || spaceAbove < vh * 0.55) {
          const top = Math.max(Math.round(vtop + 10), Math.round(r.bottom + 6));
          pop.style.top = `${top}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(vbot - top - 12)))}px`;
        } else {
          const bottom = Math.max(12, Math.round(layH - r.top + 6));
          pop.style.bottom = `${bottom}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(spaceAbove - 16)))}px`;
        }
      } else {
        pop.style.top = `${Math.round(vtop + 96)}px`;
        pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(vh - 112)))}px`;
      }
      return;
    }
    const popW = Math.min(244, vw - 24);
    pop.style.width = `${Math.round(popW)}px`;
    if (hasRect) {
      const sideRect = triggerEl?.closest?.(".side-full")?.getBoundingClientRect?.() || triggerEl?.closest?.(".side")?.getBoundingClientRect?.();
      const anchorRight = sideRect && sideRect.width > 0 && sideRect.right >= r.right ? sideRect.right : r.right;
      const spaceAboveBottom = r.bottom - vtop;
      const spaceAboveTop = r.top - vtop;
      if (anchorRight + 8 + popW <= vw - 12) {
        pop.style.left = `${Math.round(anchorRight + 8)}px`;
        if (spaceAboveBottom > vh * 0.5) {
          const bottom = Math.max(12, Math.round(layH - r.bottom));
          pop.style.bottom = `${bottom}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(spaceAboveBottom - 12)))}px`;
        } else {
          const top = Math.max(Math.round(vtop + 10), Math.min(Math.round(vbot - 128), Math.round(r.top - 4)));
          pop.style.top = `${top}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(vbot - top - 12)))}px`;
        }
      } else {
        const left = Math.max(10, Math.min(vw - popW - 10, Math.round(r.left)));
        pop.style.left = `${left}px`;
        if (spaceAboveBottom > vh * 0.5) {
          const bottom = Math.max(12, Math.round(layH - r.top + 6));
          pop.style.bottom = `${bottom}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(spaceAboveTop - 16)))}px`;
        } else {
          const top = Math.max(Math.round(vtop + 10), Math.min(Math.round(vbot - 128), Math.round(r.bottom + 6)));
          pop.style.top = `${top}px`;
          pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(vbot - top - 12)))}px`;
        }
      }
    } else {
      pop.style.left = "12px";
      pop.style.top = `${Math.round(vtop + 96)}px`;
      pop.style.maxHeight = `${Math.max(120, Math.min(360, Math.round(vh - 112)))}px`;
    }
  }
  function navigateToPluginIntegrations(e) {
    closeSidePluginsPop();
    try { drawerShell().closeSidebarOverlay(); } catch {}
    autoTab = "integrations";
    store.set("autoTab", autoTab);
    scrollByRoute.delete("auto:integrations");
    if (location.hash === "#/auto?tab=integrations") {
      e?.preventDefault?.();
      if (view === "auto") {
        markProgrammaticScroll();
        const body = $("#auto-body");
        if (body) body.scrollTop = 0;
        openAuto();
      } else {
        route();
      }
      if (narrow()) document.body?.classList?.add("show-main");
    }
  }
  function wireSidePluginsPop() {
    if (_sidePluginsPopWired) return;
    const pop = $("#side-plugins-pop");
    if (!pop) return;
    _sidePluginsPopWired = true;
    pop.addEventListener("toggle", (ev) => {
      const open = ev.newState === "open";
      syncSidePluginsTriggerAria(open);
      if (!open) _sidePluginsPopTrigger = null;
    });
    pop.addEventListener("click", (ev) => {
      const manage = ev.target?.closest?.("#spp-manage-link");
      if (manage) {
        navigateToPluginIntegrations(ev);
        return;
      }
      const auxBtn = ev.target?.closest?.(".spp-aux-btn");
      if (auxBtn) {
        ev.preventDefault();
        ev.stopPropagation();
        const pid = auxBtn.dataset?.auxPluginId || "";
        closeSidePluginsPop();
        try { drawerShell().closeSidebarOverlay(); } catch {}
        if (pid) togglePluginAuxPane(pid, { fromUser: true });
        return;
      }
      const link = ev.target?.closest?.("a.spp-item");
      if (link) {
        const wantsAux = link.dataset?.sidePluginDefault === "aux"
          && !ev.metaKey && !ev.ctrlKey && !ev.shiftKey && !ev.altKey
          && typeof drawerShell === "function" && drawerShell().isDesktopViewport();
        closeSidePluginsPop();
        try { drawerShell().closeSidebarOverlay(); } catch {}
        if (wantsAux) {
          ev.preventDefault();
          const pid = link.dataset?.sidePluginId || "";
          if (pid) openPluginAuxPane(pid, { fromUser: true });
        }
      }
    });
    pop.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        closeSidePluginsPop({ restoreFocus: true });
        return;
      }
      if (ev.key === "Tab") {
        closeSidePluginsPop();
        return;
      }
      if (ev.key === "ArrowDown" || ev.key === "ArrowUp" || ev.key === "Home" || ev.key === "End") {
        const links = [...(pop.querySelectorAll?.("a.spp-item, a.spp-manage") || [])];
        if (!links.length) return;
        const cur = links.indexOf(document.activeElement);
        const next = ev.key === "Home" ? 0
          : ev.key === "End" ? links.length - 1
          : cur < 0 ? 0
          : (cur + (ev.key === "ArrowUp" ? -1 : 1) + links.length) % links.length;
        ev.preventDefault();
        ev.stopPropagation();
        links[next]?.focus?.({ preventScroll: true });
      }
    });
    document.addEventListener("pointerup", (ev) => {
      if (_sidePluginsPendingClose && ev.target !== _sidePluginsPendingClose && !_sidePluginsPendingClose.contains?.(ev.target)) {
        _sidePluginsPendingClose = null;
      }
    });
    document.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape" && !hasNativePopover && isSidePluginsPopOpen(pop)) {
        closeSidePluginsPop({ restoreFocus: true });
      }
    });
    document.addEventListener("click", (ev) => {
      if (!hasNativePopover && isSidePluginsPopOpen(pop)) {
        if (pop.contains?.(ev.target)) return;
        if (_sidePluginsPopTrigger && (ev.target === _sidePluginsPopTrigger || _sidePluginsPopTrigger.contains?.(ev.target))) return;
        closeSidePluginsPop();
      }
    });
    const repositionSidePlugins = () => {
      if (!isSidePluginsPopOpen(pop)) return;
      const trig = _sidePluginsPopTrigger;
      const r = trig?.getBoundingClientRect?.();
      if (!trig || !trig.isConnected || !r || !(r.width > 0 || r.height > 0)) {
        closeSidePluginsPop();
        return;
      }
      positionSidePluginsPop(pop, trig);
    };
    window.addEventListener("resize", repositionSidePlugins);
    window.visualViewport?.addEventListener("resize", repositionSidePlugins);
    window.visualViewport?.addEventListener("scroll", repositionSidePlugins);
  }
  function openSidePluginsPop(triggerEl, { fromPointer = false } = {}) {
    const items = sidebarWebPlugins();
    if (items.length < 3) {
      closeSidePluginsPop();
      return;
    }
    const pop = $("#side-plugins-pop");
    if (!pop || !triggerEl) return;
    wireSidePluginsPop();
    renderSidePluginsPopBody(items);
    _sidePluginsPopTrigger = triggerEl;
    positionSidePluginsPop(pop, triggerEl);
    if (hasNativePopover && typeof pop.showPopover === "function") {
      try {
        if (!isSidePluginsPopOpen(pop)) pop.showPopover();
      } catch {
        pop.classList?.add(":popover-open");
      }
    } else {
      pop.classList?.add(":popover-open");
    }
    syncSidePluginsTriggerAria(true);
    if (!fromPointer) {
      pop.querySelector?.("a.spp-item")?.focus?.({ preventScroll: true });
    }
  }
  function wireSidePluginsContainers() {
    if (_sidePluginsWired) return;
    const boxes = [$("#side-plugins"), $("#rail-plugins")].filter(Boolean);
    if (!boxes.length) return;
    _sidePluginsWired = true;
    window.addEventListener("collie:lang", () => { renderSidePluginPages(); });
    $("#mob-sheet-sub2")?.addEventListener("click", (ev) => {
      const manage = ev.target?.closest?.("#mob-spp-manage-link");
      if (manage) {
        if (typeof setMobileDrawerOpen === "function" && typeof mobDrawerOpen !== "undefined" && mobDrawerOpen) {
          setMobileDrawerOpen(false);
        }
        navigateToPluginIntegrations(ev);
      }
    });
    for (const box of boxes) {
      box.addEventListener("pointerdown", (ev) => {
        if (ev.isPrimary === false) return;
        if (ev.pointerType === "mouse" && ev.button !== 0) return;
        const btn = ev.target?.closest?.(".nav-plugin-trigger, .sr-plugin-trigger");
        if (!btn) return;
        const pop = $("#side-plugins-pop");
        _sidePluginsPendingClose = isSidePluginsPopOpen(pop) && _sidePluginsPopTrigger === btn ? btn : null;
      });
      box.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter" || ev.key === " ") _sidePluginsPendingClose = null;
      });
      box.addEventListener("click", (ev) => {
        const btn = ev.target?.closest?.(".nav-plugin-trigger, .sr-plugin-trigger");
        if (btn) {
          ev.stopPropagation();
          if (btn.id === "nav-plugins-btn" && typeof isMobileBottomSheetActive === "function" && isMobileBottomSheetActive() && typeof pushMobSheetPage === "function") {
            ev.preventDefault();
            _sidePluginsPendingClose = null;
            pushMobSheetPage("plugins", { focusInside: ev.detail === 0 });
            return;
          }
          if (_sidePluginsPendingClose === btn) {
            _sidePluginsPendingClose = null;
            closeSidePluginsPop();
            return;
          }
          _sidePluginsPendingClose = null;
          if (isSidePluginsPopOpen() && _sidePluginsPopTrigger === btn) {
            closeSidePluginsPop();
            return;
          }
          openSidePluginsPop(btn, { fromPointer: ev.detail > 0 });
          return;
        }
        const auxBtn = ev.target?.closest?.(".nav-plugin-aux-btn");
        if (auxBtn) {
          ev.preventDefault();
          ev.stopPropagation();
          const pid = auxBtn.dataset?.auxPluginId || "";
          try { drawerShell().closeSidebarOverlay(); } catch {}
          if (pid) togglePluginAuxPane(pid, { fromUser: true });
          return;
        }
        const extLink = ev.target?.closest?.(".nav-plugin-link, .sr-plugin-link");
        if (extLink) {
          try { drawerShell().closeSidebarOverlay(); } catch {}
          const wantsAux = extLink.dataset?.sidePluginDefault === "aux"
            && !ev.metaKey && !ev.ctrlKey && !ev.shiftKey && !ev.altKey
            && typeof drawerShell === "function" && drawerShell().isDesktopViewport();
          if (wantsAux) {
            ev.preventDefault();
            const pid = extLink.dataset?.sidePluginId || "";
            if (pid) openPluginAuxPane(pid, { fromUser: true });
          }
        }
      });
    }
  }
  function renderSidePluginPages() {
    if (typeof messageActions !== "undefined") messageActions.configure(pluginsPayload);
    wirePluginAuxPane();
    const sideBox = $("#side-plugins");
    const railBox = $("#rail-plugins");
    if (!sideBox && !railBox) {
      syncPluginAuxAfterPluginsChange();
      return;
    }
    wireSidePluginsContainers();
    const items = sidebarWebPlugins();
    const lang = window.CollieI18n?.getLang?.() || document.documentElement?.dataset?.lang || "";
    const mode = items.length === 0 ? "empty" : items.length <= 2 ? "inline" : "popover";
    const auxState = _pluginAuxOpen ? _pluginAuxId : "";
    const sig = `${lang}|${mode}|${auxState}|${items.map((x) => `${x.id}\0${x.name}\0${x.href}\0${x.icon}\0${x.p?.icon_svg || ""}\0${x.kind}\0${x.defaultView}\0${x.placement}`).join("\x1f")}`;
    if (sig === _sidePluginsSig) {
      syncPluginAuxAfterPluginsChange();
      return;
    }
    _sidePluginsSig = sig;
    if (mode === "empty") {
      if (sideBox) {
        if (!sideBox.hidden) sideBox.hidden = true;
        if (sideBox.innerHTML) sideBox.innerHTML = "";
        if (sideBox.dataset?.mode) delete sideBox.dataset.mode;
      }
      if (railBox) {
        if (!railBox.hidden) railBox.hidden = true;
        if (railBox.innerHTML) railBox.innerHTML = "";
        if (railBox.dataset?.mode) delete railBox.dataset.mode;
      }
      closeSidePluginsPop();
      if (typeof mobSheetTopPage === "function" && mobSheetTopPage() === "plugins" && typeof popMobSheetPage === "function") {
        popMobSheetPage({ immediate: true });
      }
      syncPluginAuxAfterPluginsChange();
      return;
    }
    if (mode === "inline") {
      closeSidePluginsPop();
      if (typeof mobSheetTopPage === "function" && mobSheetTopPage() === "plugins" && typeof popMobSheetPage === "function") {
        popMobSheetPage({ immediate: true });
      }
      const extSvg = sidePluginExtSVG();
      const auxSvg = sidePluginAuxSVG();
      if (sideBox) {
        sideBox.hidden = false;
        if (sideBox.dataset) sideBox.dataset.mode = "inline";
        sideBox.innerHTML = items.map((it) => {
          const tip = tx("side.pluginOpenTip", "新标签打开 {name}", { name: it.name });
          const canAux = it.placement !== "sidebar";
          const isAuxOn = _pluginAuxOpen && _pluginAuxId === it.id;
          const auxTip = tx("side.pluginAuxTip", "右侧分栏打开 {name}", { name: it.name });
          const auxBtn = canAux
            ? `<button type="button" class="nav-plugin-aux-btn${isAuxOn ? " is-active" : ""}" data-aux-plugin-id="${esc(it.id)}" title="${esc(auxTip)}" aria-label="${esc(auxTip)}" aria-pressed="${isAuxOn ? "true" : "false"}">${auxSvg}</button>`
            : "";
          return `<div class="nav-plugin-row" data-side-plugin-row="${esc(it.id)}"><a class="nav-item nav-plugin-link" href="${esc(it.href)}" target="_blank" rel="noopener noreferrer" data-side-plugin-id="${esc(it.id)}"${it.defaultView ? ` data-side-plugin-default="${esc(it.defaultView)}"` : ""} title="${esc(tip)}" aria-label="${esc(tip)}"><span class="nav-ico-lite" aria-hidden="true">${pluginIconSVG(it.p, it.icon)}</span><span class="body"><span class="name">${esc(it.name)}</span></span><span class="nav-plugin-ext" aria-hidden="true">${extSvg}</span></a>${auxBtn}</div>`;
        }).join("");
      }
      if (railBox) {
        railBox.hidden = false;
        if (railBox.dataset) railBox.dataset.mode = "inline";
        railBox.innerHTML = items.map((it) => {
          const tip = tx("side.pluginOpenTip", "新标签打开 {name}", { name: it.name });
          return `<a class="sr-btn sr-plugin-link" href="${esc(it.href)}" target="_blank" rel="noopener noreferrer" data-side-plugin-id="${esc(it.id)}"${it.defaultView ? ` data-side-plugin-default="${esc(it.defaultView)}"` : ""} title="${esc(tip)}" aria-label="${esc(tip)}">${pluginIconSVG(it.p, it.icon)}</a>`;
        }).join("");
      }
      syncPluginAuxAfterPluginsChange();
      return;
    }
    const wasPopOpen = isSidePluginsPopOpen();
    const prevTriggerId = _sidePluginsPopTrigger?.id || "";
    const pagesLabel = tx("side.pluginPages", "插件页面");
    const pagesTitle = tx("side.pluginPagesTitle", "已启用的插件页面");
    const glyphSvg = sidePluginsGlyphSVG();
    const chevSvg = sidePluginChevSVG();
    if (sideBox) {
      sideBox.hidden = false;
      if (sideBox.dataset) sideBox.dataset.mode = "popover";
      sideBox.innerHTML = `<button type="button" class="nav-item nav-plugin-trigger" id="nav-plugins-btn" aria-haspopup="dialog" aria-controls="side-plugins-pop" aria-expanded="${wasPopOpen && prevTriggerId === "nav-plugins-btn" ? "true" : "false"}" title="${esc(pagesTitle)}"><span class="nav-ico-lite" aria-hidden="true">${glyphSvg}</span><span class="body"><span class="name">${esc(pagesLabel)}</span></span><span class="nav-plugin-chev" aria-hidden="true">${chevSvg}</span></button>`;
    }
    if (railBox) {
      railBox.hidden = false;
      if (railBox.dataset) railBox.dataset.mode = "popover";
      railBox.innerHTML = `<button type="button" class="sr-btn sr-plugin-trigger" id="rail-plugins-btn" aria-haspopup="dialog" aria-controls="side-plugins-pop" aria-expanded="${wasPopOpen && prevTriggerId === "rail-plugins-btn" ? "true" : "false"}" title="${esc(pagesLabel)}" aria-label="${esc(pagesLabel)}">${glyphSvg}</button>`;
    }
    if (wasPopOpen) {
      _sidePluginsPopTrigger = prevTriggerId ? $("#" + prevTriggerId) : null;
      renderSidePluginsPopBody(items);
      syncSidePluginsTriggerAria(true);
    }
    if (typeof mobSheetTopPage === "function" && mobSheetTopPage() === "plugins") {
      renderMobSheetPluginsSubpage($("#mob-sheet-sub2-scroll"), items);
    }
    syncPluginAuxAfterPluginsChange();
  }

  // ───────────────────────────── local plugin right aux split pane
  var _pluginAuxId = "";
  var _pluginAuxOpen = false;
  var _pluginAuxParked = false;
  var _pluginAuxViewportHidden = false;
  var _pluginAuxW = 0;
  var _pluginAuxLoadedSrc = "";
  var _pluginAuxOverrideUrl = "";
  var _pluginAuxContextReadyFor = "";
  var _pluginAuxWired = false;
  var _pluginAuxPopWired = false;

  function readPluginAuxPref() {
    try {
      const raw = store.get("pluginAux", null);
      if (raw && typeof raw === "object") {
        return { open: !!raw.open, id: typeof raw.id === "string" ? raw.id.trim() : "" };
      }
    } catch {}
    return { open: false, id: "" };
  }
  function writePluginAuxPref(open, id) {
    try {
      store.set("pluginAux", { open: !!open, id: String(id || "").trim() });
    } catch {}
  }
  function pluginAuxDefaultW(overrideSideW) {
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    const avail = sh?.drawerAvail ? sh.drawerAvail(overrideSideW) : Math.max(720, (typeof innerWidth === "number" ? innerWidth : 1440) - 280);
    const target = Math.round(Math.min(760, Math.max(460, avail * 0.48)));
    return Math.max(360, Math.min(target, Math.max(360, avail - 360)));
  }
  function pluginAuxClampW(px, overrideSideW) {
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    const avail = sh?.drawerAvail ? sh.drawerAvail(overrideSideW) : Math.max(720, (typeof innerWidth === "number" ? innerWidth : 1440) - 280);
    const maxW = Math.max(380, avail - 340);
    return Math.max(360, Math.min(Math.round(px), maxW));
  }
  function resolvedPluginAuxW(overrideSideW) {
    const saved = Number(store.get("pluginAuxW", 0)) || 0;
    const raw = saved >= 360 ? saved : pluginAuxDefaultW(overrideSideW);
    return pluginAuxClampW(raw, overrideSideW);
  }
  function setPluginAuxW(px) {
    const w = pluginAuxClampW(px);
    _pluginAuxW = w;
    const pa = $("#plugin-aux-pane");
    if (pa?.style) pa.style.setProperty("--drawer-w", w + "px");
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    if (sh?.setDrawerW) sh.setDrawerW(w);
    else {
      const appEl = $("#app");
      if (appEl?.style) appEl.style.setProperty("--drawer-w", w + "px");
    }
  }
  function pickAuxPluginEntry(preferredId = "") {
    const items = auxWebPlugins();
    if (!items.length) return null;
    const want = String(preferredId || "").trim();
    if (want) {
      const hit = items.find((it) => it.id === want);
      if (hit) return hit;
    }
    const savedId = _pluginAuxId || readPluginAuxPref().id;
    if (savedId) {
      const hit = items.find((it) => it.id === savedId);
      if (hit) return hit;
    }
    return items.find((it) => it.defaultView === "aux" || it.placement === "aux") || items[0];
  }
  function isPluginAuxSwitchPopOpen(pop = $("#pa-switch-pop")) {
    return isPopoverOpen(pop);
  }
  function closePluginAuxSwitchPop({ restoreFocus = false } = {}) {
    const pop = $("#pa-switch-pop");
    const btn = $("#pa-switch-btn");
    if (pop && isPluginAuxSwitchPopOpen(pop)) {
      if (hasNativePopover && typeof pop.hidePopover === "function") {
        try { pop.hidePopover(); } catch { pop.classList?.remove(":popover-open"); }
      } else {
        pop.classList?.remove(":popover-open");
      }
    }
    if (btn) btn.setAttribute("aria-expanded", "false");
    if (restoreFocus && btn?.isConnected) {
      try { btn.focus({ preventScroll: true }); } catch { try { btn.focus(); } catch {} }
    }
  }
  function renderPluginAuxSwitchPop(items = auxWebPlugins()) {
    const pop = $("#pa-switch-pop");
    if (!pop) return;
    const chkSvg = `<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`;
    pop.innerHTML = items.map((it) => {
      const on = it.id === _pluginAuxId;
      return `<button type="button" class="pa-opt${on ? " is-active" : ""}" role="option" aria-selected="${on ? "true" : "false"}" data-pa-pick="${esc(it.id)}"><span class="pa-opt-ico" aria-hidden="true">${pluginIconSVG(it.p, it.icon)}</span><span class="pa-opt-name">${esc(it.name)}</span><span class="pa-opt-chk" aria-hidden="true">${on ? chkSvg : ""}</span></button>`;
    }).join("");
  }
  function positionPluginAuxSwitchPop(pop, trig) {
    if (!pop?.style || !trig?.getBoundingClientRect) return;
    const r = trig.getBoundingClientRect();
    const vw = typeof innerWidth === "number" && innerWidth > 0 ? innerWidth : 1280;
    const popW = Math.min(240, vw - 24);
    const left = Math.max(12, Math.min(vw - popW - 12, Math.round(r.left)));
    const top = Math.max(12, Math.round(r.bottom + 6));
    pop.style.left = `${left}px`;
    pop.style.top = `${top}px`;
  }
  function openPluginAuxSwitchPop() {
    const items = auxWebPlugins();
    if (items.length <= 1) return;
    const pop = $("#pa-switch-pop");
    const btn = $("#pa-switch-btn");
    if (!pop || !btn) return;
    renderPluginAuxSwitchPop(items);
    positionPluginAuxSwitchPop(pop, btn);
    if (hasNativePopover && typeof pop.showPopover === "function") {
      try {
        if (!isPluginAuxSwitchPopOpen(pop)) pop.showPopover();
      } catch {
        pop.classList?.add(":popover-open");
      }
    } else {
      pop.classList?.add(":popover-open");
    }
    btn.setAttribute("aria-expanded", "true");
  }
  function syncPluginAuxControls() {
    const items = auxWebPlugins();
    const btn = $("#plugin-aux-btn");
    if (btn) {
      const hasAny = items.length > 0;
      btn.hidden = !hasAny;
      const on = !!(_pluginAuxOpen && $("#app")?.classList?.contains("has-plugin"));
      btn.classList?.toggle("on", on);
      btn.setAttribute("aria-pressed", on ? "true" : "false");
      const target = pickAuxPluginEntry(_pluginAuxId);
      const tip = target
        ? tx("aux.toggleNamedTitle", "右侧分栏：{name}", { name: target.name })
        : tx("aux.toggleTitle", "右侧分栏打开插件");
      btn.title = tip;
      btn.setAttribute("aria-label", tip);
    }
    const swBtn = $("#pa-switch-btn");
    if (swBtn) {
      swBtn.disabled = items.length <= 1;
      if (items.length <= 1) closePluginAuxSwitchPop();
    }
    const sideBox = $("#side-plugins");
    if (sideBox?.querySelectorAll) {
      for (const b of sideBox.querySelectorAll(".nav-plugin-aux-btn")) {
        const on = !!(_pluginAuxOpen && b.dataset?.auxPluginId === _pluginAuxId);
        b.classList?.toggle("is-active", on);
        b.setAttribute("aria-pressed", on ? "true" : "false");
      }
    }
    const pop = $("#side-plugins-pop");
    if (pop && isSidePluginsPopOpen(pop) && pop.querySelectorAll) {
      for (const b of pop.querySelectorAll(".spp-aux-btn")) {
        const on = !!(_pluginAuxOpen && b.dataset?.auxPluginId === _pluginAuxId);
        b.classList?.toggle("is-active", on);
        b.setAttribute("aria-pressed", on ? "true" : "false");
      }
    }
  }
  function resolveSafePluginAuxUrl(entry, overrideUrl = "") {
    if (!entry) return "";
    const baseHref = parseSafePluginPageUrl(entry.href);
    const rawOverride = String(overrideUrl || "").trim();
    if (!rawOverride) return baseHref;
    const cleanOverride = parseSafePluginPageUrl(rawOverride);
    if (!cleanOverride) return baseHref;
    const proxyPrefix = `/plugins/${entry.id}/`;
    if (cleanOverride.startsWith(proxyPrefix)) return cleanOverride;
    return baseHref;
  }
  function renderPluginAuxHeaderAndFrame(entry, { forceReload = false, urlOverride = "", auxContext = null } = {}) {
    const icoEl = $("#pa-ico");
    const titleEl = $("#pa-title");
    const popoutEl = $("#pa-popout");
    const frameEl = $("#pa-frame");
    const emptyEl = $("#pa-empty");
    const swBtn = $("#pa-switch-btn");
    const items = auxWebPlugins();
    if (swBtn) swBtn.disabled = items.length <= 1;
    if (!entry) {
      if (icoEl) icoEl.innerHTML = "";
      if (titleEl) titleEl.textContent = tx("aux.aria", "插件分栏");
      if (popoutEl) { popoutEl.hidden = true; popoutEl.href = "#"; }
      if (emptyEl) { emptyEl.textContent = tx("aux.unavailable", "当前插件暂不可用或已停止"); emptyEl.hidden = false; }
      if (frameEl) {
        frameEl.hidden = true;
        if (_pluginAuxLoadedSrc) {
          frameEl.src = "about:blank";
          _pluginAuxLoadedSrc = "";
          _pluginAuxOverrideUrl = "";
          _pluginAuxContextReadyFor = "";
        }
      }
      return;
    }
    const safeHref = resolveSafePluginAuxUrl(entry, urlOverride);
    if (!safeHref) return;
    if (icoEl) icoEl.innerHTML = pluginIconSVG(entry.p, entry.icon);
    if (titleEl) titleEl.textContent = entry.name;
    if (popoutEl) {
      popoutEl.href = safeHref;
      popoutEl.hidden = false;
    }
    if (emptyEl) emptyEl.hidden = true;
    if (frameEl) {
      frameEl.hidden = false;
      frameEl.title = entry.name;
      const canPostContext = !forceReload
        && auxContext
        && _pluginAuxContextReadyFor === entry.id
        && _pluginAuxLoadedSrc
        && _pluginAuxLoadedSrc.startsWith(`/plugins/${entry.id}/`)
        && typeof frameEl.contentWindow?.postMessage === "function";
      if (canPostContext) {
        _pluginAuxLoadedSrc = safeHref;
        try {
          frameEl.contentWindow.postMessage(
            { type: "collie-aux-context", ...auxContext },
            location.origin
          );
          return;
        } catch {}
      }
      if (forceReload || _pluginAuxLoadedSrc !== safeHref) {
        _pluginAuxContextReadyFor = "";
        _pluginAuxLoadedSrc = safeHref;
        frameEl.src = safeHref;
      }
    }
  }
  function openPluginAuxPane(pluginId = "", opts = {}) {
    wirePluginAuxPane();
    const entry = pickAuxPluginEntry(pluginId);
    if (!entry) return false;
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    const desktopMode = sh?.isDesktopViewport ? sh.isDesktopViewport() : true;
    const requestedUrl = opts.url ? resolveSafePluginAuxUrl(entry, opts.url) : "";
    if (!desktopMode) {
      const openHref = requestedUrl || entry.href;
      if (opts.fromUser && openHref && typeof window.open === "function") {
        try { window.open(openHref, "_blank", "noopener,noreferrer"); } catch {}
      }
      return false;
    }
    const pa = $("#plugin-aux-pane");
    const appEl = $("#app");
    if (!pa || !appEl) return false;
    if (opts.fromUser && typeof view !== "undefined" && view !== "collie") {
      if (location.hash !== "#/collie") location.hash = "#/collie";
    }
    if (appEl.classList.contains("has-file") || ($("#file-view") && !$("#file-view").hidden)) {
      if (typeof closeFilePane === "function") closeFilePane({ immediate: true, switching: true });
    }
    if (sh?.isWorkerOpen?.() && typeof closeWorkerDrawer === "function") {
      closeWorkerDrawer({ immediate: true, switching: true });
    }
    const switchedPlugin = _pluginAuxId !== entry.id;
    _pluginAuxId = entry.id;
    _pluginAuxOpen = true;
    _pluginAuxParked = false;
    _pluginAuxViewportHidden = false;
    if (requestedUrl) _pluginAuxOverrideUrl = requestedUrl;
    else if (switchedPlugin || opts.resetUrl) _pluginAuxOverrideUrl = "";
    renderPluginAuxHeaderAndFrame(entry, {
      forceReload: !!opts.forceReload,
      urlOverride: _pluginAuxOverrideUrl,
      auxContext: opts.auxContext || null,
    });
    setPluginAuxW(resolvedPluginAuxW());
    pa.hidden = false;
    if ("inert" in pa) pa.inert = false;
    pa.setAttribute("aria-hidden", "false");
    appEl.classList.add("has-plugin");
    sh?.syncDrawerClasses?.();
    if (typeof syncNotebookVisibility === "function") {
      syncNotebookVisibility({ immediate: !!opts.immediate, fromDrawer: true });
    }
    if (!opts.skipPersist) writePluginAuxPref(true, entry.id);
    syncPluginAuxControls();
    return true;
  }
  function closePluginAuxPane(opts = {}) {
    const pa = $("#plugin-aux-pane");
    const appEl = $("#app");
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    const wasOpen = !!(_pluginAuxOpen || appEl?.classList?.contains("has-plugin") || (pa && !pa.hidden));
    closePluginAuxSwitchPop();
    _pluginAuxOpen = false;
    if (opts.routePark) _pluginAuxParked = true;
    else if (!opts.viewportHide) _pluginAuxParked = false;
    if (opts.viewportHide) _pluginAuxViewportHidden = true;
    else if (!opts.routePark) _pluginAuxViewportHidden = false;
    if (!wasOpen) {
      if (!opts.switching && !opts.viewportHide && !opts.routePark && !opts.skipPersist) {
        writePluginAuxPref(false, _pluginAuxId || readPluginAuxPref().id);
      }
      syncPluginAuxControls();
      return;
    }
    const ae = document.activeElement;
    if (ae && pa?.contains?.(ae) && typeof ae.blur === "function") ae.blur();
    appEl?.classList?.remove("has-plugin");
    if (!opts.switching) sh?.syncDrawerClasses?.();
    if (pa) {
      pa.hidden = true;
      if ("inert" in pa) pa.inert = true;
      pa.setAttribute("aria-hidden", "true");
    }
    if (!opts.keepFrame) {
      const frameEl = $("#pa-frame");
      if (frameEl && _pluginAuxLoadedSrc) {
        frameEl.src = "about:blank";
        _pluginAuxLoadedSrc = "";
      }
      _pluginAuxOverrideUrl = "";
      _pluginAuxContextReadyFor = "";
    }
    if (!opts.switching && typeof syncNotebookVisibility === "function") {
      syncNotebookVisibility({ immediate: !!opts.immediate, fromDrawer: true });
    }
    if (!opts.switching && !opts.viewportHide && !opts.routePark && !opts.skipPersist) {
      writePluginAuxPref(false, _pluginAuxId || readPluginAuxPref().id);
    }
    syncPluginAuxControls();
  }
  function togglePluginAuxPane(pluginId = "", opts = {}) {
    const wantId = String(pluginId || "").trim();
    if (_pluginAuxOpen && $("#app")?.classList?.contains("has-plugin") && (!wantId || wantId === _pluginAuxId)) {
      closePluginAuxPane();
      return false;
    }
    return openPluginAuxPane(wantId, opts);
  }
  function parkPluginAuxForRoute() {
    if (_pluginAuxOpen || $("#app")?.classList?.contains("has-plugin")) {
      closePluginAuxPane({ immediate: true, routePark: true, keepFrame: true });
    }
  }
  function syncPluginAuxForRoute() {
    const sh = typeof drawerShell === "function" ? drawerShell() : null;
    const desktopMode = sh?.isDesktopViewport ? sh.isDesktopViewport() : true;
    if (typeof view !== "undefined" && view !== "collie") {
      parkPluginAuxForRoute();
      return;
    }
    if (!desktopMode) {
      if (_pluginAuxOpen || $("#app")?.classList?.contains("has-plugin")) {
        closePluginAuxPane({ immediate: true, viewportHide: true, keepFrame: true });
      }
      syncPluginAuxControls();
      return;
    }
    const appEl = $("#app");
    const otherDrawerOpen = !!(
      sh?.isWorkerOpen?.()
      || appEl?.classList?.contains("has-file")
      || appEl?.classList?.contains("has-worker")
    );
    if (_pluginAuxOpen && appEl?.classList?.contains("has-plugin")) {
      setPluginAuxW(_pluginAuxW || resolvedPluginAuxW());
      syncPluginAuxControls();
      return;
    }
    const pref = readPluginAuxPref();
    if (!otherDrawerOpen && (_pluginAuxParked || _pluginAuxViewportHidden || pref.open) && auxWebPlugins().length > 0) {
      openPluginAuxPane(_pluginAuxId || pref.id, { immediate: true, skipPersist: true });
      return;
    }
    syncPluginAuxControls();
  }
  function syncPluginAuxForViewport() {
    syncPluginAuxForRoute();
  }
  function syncPluginAuxAfterPluginsChange() {
    const items = auxWebPlugins();
    if (_pluginAuxOpen && $("#app")?.classList?.contains("has-plugin")) {
      const cur = items.find((it) => it.id === _pluginAuxId);
      if (cur) {
        renderPluginAuxHeaderAndFrame(cur, { urlOverride: _pluginAuxOverrideUrl });
        if (isPluginAuxSwitchPopOpen()) renderPluginAuxSwitchPop(items);
      } else if (items.length > 0) {
        const next = pickAuxPluginEntry();
        if (next) {
          _pluginAuxId = next.id;
          _pluginAuxOverrideUrl = "";
          renderPluginAuxHeaderAndFrame(next);
          writePluginAuxPref(true, next.id);
        }
      } else {
        closePluginAuxPane({ immediate: true, skipPersist: true });
      }
      syncPluginAuxControls();
      return;
    }
    syncPluginAuxForRoute();
  }
  function wirePluginAuxPane() {
    if (_pluginAuxWired) return;
    const pa = $("#plugin-aux-pane");
    const topBtn = $("#plugin-aux-btn");
    if (!pa && !topBtn) return;
    _pluginAuxWired = true;
    topBtn?.addEventListener("click", () => {
      togglePluginAuxPane("", { fromUser: true });
    });
    $("#pa-close")?.addEventListener("click", () => {
      closePluginAuxPane();
    });
    $("#pa-reload")?.addEventListener("click", () => {
      const entry = pickAuxPluginEntry(_pluginAuxId);
      if (entry) renderPluginAuxHeaderAndFrame(entry, { forceReload: true, urlOverride: _pluginAuxOverrideUrl });
    });
    window.addEventListener("message", (ev) => {
      const frameEl = $("#pa-frame");
      if (!frameEl || ev.source !== frameEl.contentWindow) return;
      if (ev.origin && location?.origin && ev.origin !== location.origin) return;
      const msg = ev.data;
      if (msg && typeof msg === "object" && msg.type === "collie-aux-ready" && _pluginAuxId) {
        _pluginAuxContextReadyFor = _pluginAuxId;
      }
    });
    const swBtn = $("#pa-switch-btn");
    const swPop = $("#pa-switch-pop");
    swBtn?.addEventListener("click", (ev) => {
      ev.stopPropagation();
      if (swBtn.disabled) return;
      if (isPluginAuxSwitchPopOpen(swPop)) closePluginAuxSwitchPop();
      else openPluginAuxSwitchPop();
    });
    if (swPop && !_pluginAuxPopWired) {
      _pluginAuxPopWired = true;
      swPop.addEventListener("toggle", (ev) => {
        swBtn?.setAttribute("aria-expanded", ev.newState === "open" ? "true" : "false");
      });
      swPop.addEventListener("click", (ev) => {
        const opt = ev.target?.closest?.("[data-pa-pick]");
        if (!opt) return;
        const pid = opt.dataset?.paPick || "";
        closePluginAuxSwitchPop();
        if (pid) openPluginAuxPane(pid, { fromUser: true, resetUrl: true });
      });
      swPop.addEventListener("keydown", (ev) => {
        if (ev.key === "Escape") {
          ev.preventDefault();
          ev.stopPropagation();
          closePluginAuxSwitchPop({ restoreFocus: true });
          return;
        }
        if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
          const opts = [...(swPop.querySelectorAll?.("[data-pa-pick]") || [])];
          if (!opts.length) return;
          const cur = opts.indexOf(document.activeElement);
          const next = cur < 0 ? 0 : (cur + (ev.key === "ArrowUp" ? -1 : 1) + opts.length) % opts.length;
          ev.preventDefault();
          opts[next]?.focus?.({ preventScroll: true });
        }
      });
      document.addEventListener("click", (ev) => {
        if (!hasNativePopover && isPluginAuxSwitchPopOpen(swPop)) {
          if (swPop.contains?.(ev.target) || swBtn?.contains?.(ev.target)) return;
          closePluginAuxSwitchPop();
        }
      });
    }
    const grip = $("#pa-grip");
    grip?.addEventListener("dblclick", () => {
      if (typeof drawerShell === "function" && !drawerShell().isDesktopViewport()) return;
      try { store.del("pluginAuxW"); } catch {}
      setPluginAuxW(pluginAuxDefaultW());
    });
    grip?.addEventListener("pointerdown", (e) => {
      if (typeof drawerShell === "function" && !drawerShell().isDesktopViewport()) return;
      e.preventDefault();
      if (typeof finishDrawerGlide === "function") finishDrawerGlide(true);
      const target = e.currentTarget;
      target.setPointerCapture?.(e.pointerId);
      document.body.classList.add("dragging");
      const startX = e.clientX;
      let moved = false;
      const move = (ev) => {
        if (!moved && Math.abs(ev.clientX - startX) < 2) return;
        moved = true;
        const nextW = pluginAuxClampW(innerWidth - ev.clientX);
        if (nextW === _pluginAuxW) return;
        setPluginAuxW(nextW);
      };
      let ended = false;
      const up = () => {
        if (ended) return;
        ended = true;
        target.removeEventListener("pointermove", move);
        target.removeEventListener("pointerup", up);
        target.removeEventListener("pointercancel", up);
        target.removeEventListener("lostpointercapture", up);
        document.body.classList.remove("dragging");
        if (moved && _pluginAuxW >= 360) {
          try { store.set("pluginAuxW", _pluginAuxW); } catch {}
        }
      };
      target.addEventListener("pointermove", move);
      target.addEventListener("pointerup", up, { once: true });
      target.addEventListener("pointercancel", up, { once: true });
      target.addEventListener("lostpointercapture", up, { once: true });
    });
    document.addEventListener("keydown", (e) => {
      if (e.key !== "Escape" || e.defaultPrevented) return;
      if (e.isComposing || e.keyCode === 229) return;
      if (isPluginAuxSwitchPopOpen(swPop)) {
        e.preventDefault();
        closePluginAuxSwitchPop({ restoreFocus: true });
        return;
      }
      if (!$("#app")?.classList?.contains("has-plugin") || pa?.hidden) return;
      if (superSearchOpen || document.querySelector("dialog[open]") || pickOpen || dirCtx) return;
      e.preventDefault();
      closePluginAuxPane();
    });
    window.addEventListener("collie:lang", () => {
      syncPluginAuxControls();
      if (_pluginAuxOpen) {
        const entry = pickAuxPluginEntry(_pluginAuxId);
        if (entry) renderPluginAuxHeaderAndFrame(entry, { urlOverride: _pluginAuxOverrideUrl });
      }
    });
  }
