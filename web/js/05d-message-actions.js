  // Local plugins supply data only. Collie owns every control and all markup.
  var messageActions = (() => {
    let actions = [], workerActions = [], signature = "", panel = null, badgeTimer;
    let currentWorkerCtx = null, workerProbeCtrl = null, workerProbeGen = 0, workerRenderedKey = "", workerInFlightKey = "";
    const workerProbeCache = new Map();
    const visible = new Set();
    let observer, lifecycle, positionRAF = 0;
    const entryID = id => typeof id === "string" && /^e[0-9]{1,20}$/.test(id);
    const text = (s, max = 160) => typeof s === "string" ? s.trim().slice(0, max) : "";
    const list = (v, max) => Array.isArray(v) ? v.slice(0, max) : [];
    const BUILTIN_ACTION_ICONS = ["plug", "cpu", "git", "chat", "terminal", "gauge", "chart", "activity"];

    function declarations(payload) {
      const result = [];
      for (const p of payload?.plugins || []) {
        if (!p?.enabled || p.state !== "connected" || !p.message_actions?.length) continue;
        const base = parseSafePluginProxyUrl(p.web_proxy_url);
        if (!base || base !== "/plugins/" + p.id + "/") continue;
        const pluginSvg = typeof sanitizeSafePluginIconSVG === "function" ? sanitizeSafePluginIconSVG(p.icon_svg) : "";
        const pluginIcon = String(p.icon || "").trim().toLowerCase();
        for (const a of list(p.message_actions, 4)) {
          if (typeof a?.id !== "string" || !/^[a-z][a-z0-9_-]{0,31}$/.test(a.id) || !text(a.title)
            || !["message", "topic", "worker"].includes(a.scope) || typeof a.path !== "string"
            || !/^(\/[A-Za-z0-9_-]+)+$/.test(a.path)) continue;
          const rawAux = typeof a.aux_path === "string" ? a.aux_path : "";
          const auxUrl = (rawAux === "/" || /^(\/[A-Za-z0-9_-]+)+$/.test(rawAux))
            ? base + rawAux.slice(1)
            : "";
          const rawIcon = typeof a.icon === "string" ? a.icon.trim().toLowerCase() : "";
          const actionSvg = typeof sanitizeSafePluginIconSVG === "function" ? sanitizeSafePluginIconSVG(a.icon_svg) : "";
          const inheritPlugin = rawIcon === "" || rawIcon === "plugin";
          const iconSvg = actionSvg || (inheritPlugin ? pluginSvg : "");
          const icon = iconSvg
            ? "plug"
            : (BUILTIN_ACTION_ICONS.includes(rawIcon)
              ? rawIcon
              : (inheritPlugin && BUILTIN_ACTION_ICONS.includes(pluginIcon) ? pluginIcon : "plug"));
          result.push({
            pluginId: p.id,
            id: a.id, url: base + a.path.slice(1), auxUrl, scope: a.scope,
            title: (curLang() === "zh" && text(a.title_zh)) || text(a.title),
            icon, iconSvg,
            summary: a.scope === "topic" && a.summary === true,
          });
        }
      }
      return result;
    }

    async function readActionJSON(url, actionId, owner) {
      const controller = new AbortController();
      const abort = () => controller.abort();
      owner?.addEventListener("abort", abort);
      const timer = setTimeout(abort, 10000);
      try {
        const response = await fetch(url, {
          method: "GET", headers: { "X-Collie-Message-Action": actionId },
          credentials: "same-origin", mode: "same-origin",
          redirect: "error", referrerPolicy: "origin", cache: "no-store", signal: controller.signal,
        });
        if (!response.ok || !/^application\/json\s*(;|$)/i.test(response.headers?.get?.("Content-Type") || "")) {
          controller.abort();
          return null;
        }
        if (response.body?.getReader) {
          const reader = response.body.getReader(), decoder = new TextDecoder();
          let raw = "", size = 0;
          for (;;) {
            const { value, done } = await reader.read();
            if (done) break;
            if ((size += value.length) > 256 * 1024) { controller.abort(); return null; }
            raw += decoder.decode(value, { stream: true });
          }
          return JSON.parse(raw + decoder.decode());
        }
        const raw = await response.text();
        if (raw.length > 256 * 1024) return null;
        return JSON.parse(raw);
      } catch { return null; }
      finally {
        clearTimeout(timer);
        owner?.removeEventListener("abort", abort);
      }
    }

    async function request(action, ids, detail, owner = lifecycle.signal) {
      const params = new URLSearchParams({ view: detail ? "detail" : "summary", lang: curLang() });
      for (const id of ids) params.append(action.scope + "_id", id);
      const data = await readActionJSON(action.url + "?" + params, action.id, owner);
      // Plugin changes normally arrive via plugins_summary. Recheck on failure,
      // but don't turn a persistently failing badge into a plugin probe loop.
      if (!data && !owner?.aborted && !document.hidden && view === "collie" && (detail || !action.summaryFailed)) {
        fetchAutoPlugins();
      }
      if (!detail) action.summaryFailed = !data;
      return data;
    }

    function buildWorkerParams(viewName, c) {
      const params = new URLSearchParams({ view: viewName, lang: curLang() });
      if (c.worker) params.set("worker", c.worker);
      if (c.session) params.set("session", c.session);
      if (c.kind) params.set("kind", c.kind);
      if (c.topic) params.set("topic", c.topic);
      if (c.machine) params.set("machine", c.machine);
      return params;
    }

    function requestWorker(action, c, viewName, owner) {
      return readActionJSON(action.url + "?" + buildWorkerParams(viewName, c), action.id, owner);
    }

    function add(parent, tag, cls, value = "") {
      const el = document.createElement(tag);
      el.className = cls;
      el.textContent = value;
      parent.appendChild(el);
      return el;
    }
    function renderDetails(body, data) {
      const content = document.createDocumentFragment();
      function row(parent, item, cls) {
        const label = text(item?.label), value = text(item?.value);
        if (!label && !value) return;
        const el = add(parent, "div", cls);
        add(el, "span", "", label);
        const v = add(el, "strong", "", value);
        if (text(item.exact)) v.title = text(item.exact, 320);
      }
      const metrics = list(data?.metrics, 8);
      if (metrics.length) {
        const grid = add(content, "div", "ma-metrics");
        for (const metric of metrics) row(grid, metric, "ma-metric");
        if (!grid.childElementCount) grid.remove();
      }
      for (const group of list(data?.groups, 64)) {
        if (!text(group?.title)) continue;
        const fold = group.collapsed === true;
        const section = add(content, fold ? "details" : "section", "ma-group");
        const heading = fold ? add(section, "summary", "") : section;
        add(heading, "h4", "", text(group.title));
        if (text(group.subtitle)) add(heading, "p", "", text(group.subtitle, 320));
        for (const item of list(group.rows, 64)) row(section, item, "ma-row");
      }
      if (text(data?.note)) add(content, "p", "ma-note", text(data.note, 512));
      if (!content.childElementCount) add(content, "p", "ma-note", tx("common.loadFailed"));
      body.replaceChildren(content);
    }

    function cancelPosition() {
      if (!positionRAF) return;
      if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(positionRAF);
      positionRAF = 0;
    }
    function schedulePosition() {
      if (!panel) return;
      if (typeof requestAnimationFrame !== "function") return position();
      if (positionRAF) return;
      const scheduled = panel;
      positionRAF = requestAnimationFrame(() => {
        positionRAF = 0;
        if (!panel || panel !== scheduled) return;
        position();
      });
    }
    function position() {
      cancelPosition();
      if (!panel) return;
      const { button, el, body } = panel;
      if (!button.isConnected) return close();
      // Read phase: measure anchor, bounds, and panel size before writing styles.
      const r = button.getBoundingClientRect();
      const vv = window.visualViewport;
      const left = vv?.offsetLeft || 0, top = vv?.offsetTop || 0;
      const width = vv?.width || window.innerWidth, height = vv?.height || window.innerHeight;
      const right = left + width, bottom = top + height;
      const outside = box => r.bottom <= box.top || r.top >= box.bottom || r.right <= box.left || r.left >= box.right;
      const inWorker = !!button._workerAction;
      if (outside({ left, top, right, bottom })
        || (!inWorker && outside(viewScroller("collie").getBoundingClientRect()))
        || (button.parentElement?.getBoundingClientRect && outside(button.parentElement.getBoundingClientRect()))) return close();

      const rawW = el.offsetWidth, rawH = el.offsetHeight;
      const hasBodyMetrics = body && typeof body.scrollHeight === "number" && typeof body.clientHeight === "number";
      const overflowH = hasBodyMetrics ? Math.max(0, body.scrollHeight - body.clientHeight) : 0;
      const pad = Math.min(12, width / 8, height / 8);
      const above = r.top - top - pad - 8, below = bottom - r.bottom - pad - 8;
      // Allow overlap with the anchor if neither side has room for a usable panel.
      const maxH = Math.min(592, height - 2 * pad, Math.max(120, above, below));
      const maxW = width - 2 * pad;
      const prevMaxW = panel.maxW || 0;
      let panelW = maxW;
      if (Number.isFinite(rawW) && rawW > 0) {
        const wasClampedW = prevMaxW > 0 && rawW >= prevMaxW - 0.5;
        if (!wasClampedW) panel.naturalW = rawW;
        panelW = (wasClampedW && maxW > prevMaxW)
          ? (panel.naturalW > 0 ? Math.min(panel.naturalW, maxW) : maxW)
          : Math.min(rawW, maxW);
      }
      const panelH = Number.isFinite(rawH) && rawH > 0 ? Math.min(rawH + overflowH, maxH) : maxH;
      const y = above > below ? r.top - panelH - 8 : r.bottom + 8;
      const nextLeft = Math.max(left + pad, Math.min(r.left, right - pad - panelW)) + "px";
      const nextTop = Math.max(top + pad, Math.min(y, bottom - pad - panelH)) + "px";
      const nextMaxH = maxH + "px";
      const nextMaxW = maxW + "px";
      panel.maxW = maxW;

      // Write phase: apply dimensions and coordinates without interleaved reads.
      if (el.style.maxHeight !== nextMaxH) el.style.maxHeight = nextMaxH;
      if (el.style.maxWidth !== nextMaxW) el.style.maxWidth = nextMaxW;
      if (el.style.left !== nextLeft) el.style.left = nextLeft;
      if (el.style.top !== nextTop) el.style.top = nextTop;
    }
    function paintAny(button) {
      if (button?._messageAction) return paint(button);
      if (!button?._workerAction) return;
      const expanded = panel?.button === button;
      if (button.getAttribute("aria-expanded") !== String(expanded)) button.setAttribute("aria-expanded", String(expanded));
      if (expanded) button.removeAttribute("title");
      else if (button._workerAction.tip && button.title !== button._workerAction.tip) button.title = button._workerAction.tip;
    }
    function close(restore = false) {
      cancelPosition();
      if (!panel) return;
      const { button, el, events } = panel;
      panel = null;
      const action = button?._messageAction?.action || button?._workerAction?.action;
      if (action?.detail?.expires === Infinity) action.detail = null;
      events.abort();
      paintAny(button);
      el.remove();
      if (restore) button.focus({ preventScroll: true });
    }
    function anchor(button) {
      if (panel.button !== button) {
        const previous = panel.button;
        panel.button = button;
        if (previous) paintAny(previous);
        paintAny(button);
      }
      position();
      panel?.dismiss.focus({ preventScroll: true });
    }
    function mountPanel(button, defaultTitle) {
      close();
      const el = add(document.body, "section", "ma-panel");
      el.setAttribute("role", "dialog");
      el.setAttribute("aria-labelledby", "ma-title");
      const head = add(el, "header", "");
      const title = add(head, "h3", "", defaultTitle);
      title.id = "ma-title";
      const dismiss = add(head, "button", "", "×");
      dismiss.type = "button";
      dismiss.title = tx("common.closeEsc");
      dismiss.setAttribute("aria-label", dismiss.title);
      dismiss.onclick = () => close(true);
      const body = add(el, "div", "ma-body", tx("common.loading"));
      body.setAttribute("aria-live", "polite");
      body.tabIndex = 0;
      const events = new AbortController(), opts = { capture: true, signal: events.signal };
      const passiveOpts = { capture: true, passive: true, signal: events.signal };
      panel = { el, body, events, dismiss };
      document.addEventListener("pointerdown", e => {
        // Let the next button's click reuse an in-flight topic detail.
        if (!el.contains(e.target)
          && !e.target.closest?.(".ma-button")?._messageAction
          && !e.target.closest?.(".wd-plugin-btn")?._workerAction) close();
      }, opts);
      window.addEventListener("keydown", e => {
        if (e.key !== "Escape" || e.isComposing) return;
        e.preventDefault();
        e.stopPropagation();
        close(true);
      }, opts);
      window.addEventListener("resize", schedulePosition, passiveOpts);
      window.visualViewport?.addEventListener("resize", schedulePosition, passiveOpts);
      window.visualViewport?.addEventListener("scroll", schedulePosition, passiveOpts);
      window.addEventListener("scroll", e => {
        if (!panel) return;
        const { button: cur } = panel;
        if (!cur.isConnected) return close();
        if (e.target === document || e.target === window || e.target.contains?.(cur)) schedulePosition();
      }, passiveOpts);
      el.addEventListener("toggle", schedulePosition, opts);
      anchor(button);
      return { el, title, body, events };
    }
    function resolveTopicTitle(button, target) {
      if (typeof findChatEntryById === "function") {
        const ent = findChatEntryById(target);
        const t = text(ent?.topic, 120);
        if (t) return t;
      }
      const row = button?.closest?.(".say, .mine");
      const pill = row?.querySelector?.(".re-topic, .tp-pill");
      return text(pill?.textContent, 120);
    }
    async function open(button) {
      const { action, target } = button._messageAction;
      if (action.auxUrl
        && typeof openPluginAuxPane === "function"
        && typeof drawerShell === "function"
        && drawerShell().isDesktopViewport()) {
        close();
        const params = new URLSearchParams({ lang: curLang() });
        params.set(action.scope + "_id", target);
        const topicTitle = action.scope === "topic" ? resolveTopicTitle(button, target) : "";
        if (topicTitle) params.set("topic", topicTitle);
        const targetUrl = action.auxUrl + "?" + params.toString();
        const auxContext = {
          action_id: action.id,
          scope: action.scope,
          target_id: target,
          topic_id: action.scope === "topic" ? target : "",
          message_id: action.scope === "message" ? target : "",
          topic: topicTitle,
          lang: curLang(),
        };
        if (openPluginAuxPane(action.pluginId, { fromUser: true, url: targetUrl, auxContext })) return;
      }
      if (panel?.button === button) return close(true);
      // Move a shared topic panel without restarting its request.
      if (panel?.button?._messageAction?.action === action
        && action.detail?.target === target && Date.now() < action.detail.expires) {
        return anchor(button);
      }
      const { el, title, body, events } = mountPanel(button, action.title);
      if (!panel) return;
      // Retain just the latest detail per action. Shared topic buttons reuse the flight.
      if (action.detail?.target !== target || Date.now() >= action.detail.expires) {
        const detail = { target, expires: Infinity, result: request(action, [target], true, events.signal) };
        action.detail = detail;
        detail.result.then(data => { detail.expires = data ? Date.now() + 3000 : 0; });
      }
      const data = await action.detail.result;
      if (panel?.el !== el) return;
      title.textContent = text(data?.title) || action.title;
      renderDetails(body, data);
      position();
    }

    function normalizeWorkerCtx(ctx) {
      if (!ctx || typeof ctx !== "object") return null;
      const worker = text(ctx.worker, 128);
      const session = text(ctx.session, 128);
      if (!worker && !session) return null;
      return {
        worker,
        session,
        kind: text(ctx.kind, 48),
        topic: text(ctx.topic, 120),
        machine: text(ctx.machine, 64),
      };
    }
    function isWorkerProbeAvailable(data) {
      if (!data || typeof data !== "object" || Array.isArray(data)) return false;
      if (data.available === true) return true;
      return data.available !== false && Boolean(text(data.summary, 40));
    }
    async function openWorkerAction(button) {
      const { action, ctx, probe } = button._workerAction;
      if (action.auxUrl
        && typeof openPluginAuxPane === "function"
        && typeof drawerShell === "function"
        && drawerShell().isDesktopViewport()) {
        close();
        const params = new URLSearchParams({ lang: curLang() });
        if (ctx.worker) params.set("worker", ctx.worker);
        if (ctx.session) params.set("session", ctx.session);
        const swarmId = text(probe?.swarm_id, 128) || ctx.session;
        if (swarmId) params.set("swarm", swarmId);
        if (ctx.topic) params.set("topic", ctx.topic);
        const auxExtra = {};
        if (probe?.aux_query && typeof probe.aux_query === "object" && !Array.isArray(probe.aux_query)) {
          for (const [k, v] of Object.entries(probe.aux_query).slice(0, 8)) {
            if (!/^[A-Za-z0-9_-]{1,32}$/.test(k) || typeof v !== "string") continue;
            const val = text(v, 256);
            if (val) {
              params.set(k, val);
              auxExtra[k] = val;
            }
          }
        }
        const targetUrl = action.auxUrl + "?" + params.toString();
        const auxContext = {
          action_id: action.id,
          scope: "worker",
          target_id: ctx.worker || ctx.session,
          worker: ctx.worker,
          session: ctx.session,
          swarm: params.get("swarm") || "",
          topic: ctx.topic,
          kind: ctx.kind,
          machine: ctx.machine,
          lang: curLang(),
        };
        if (Object.keys(auxExtra).length) auxContext.aux_query = auxExtra;
        if (openPluginAuxPane(action.pluginId, { fromUser: true, url: targetUrl, auxContext })) return;
      }
      if (panel?.button === button) return close(true);
      const targetKey = `${ctx.worker}\0${ctx.session}`;
      const { el, title, body, events } = mountPanel(button, text(probe?.label, 48) || action.title);
      if (!panel) return;
      if (action.detail?.target !== targetKey || Date.now() >= action.detail.expires) {
        const detail = { target: targetKey, expires: Infinity, result: requestWorker(action, ctx, "detail", events.signal) };
        action.detail = detail;
        detail.result.then(data => { detail.expires = data ? Date.now() + 3000 : 0; });
      }
      const data = await action.detail.result;
      if (panel?.el !== el) return;
      title.textContent = text(data?.title) || text(probe?.label, 48) || action.title;
      renderDetails(body, data);
      position();
    }
    function clearWorker(opts = null) {
      workerProbeCtrl?.abort();
      workerProbeCtrl = null;
      workerProbeGen++;
      workerRenderedKey = "";
      workerInFlightKey = "";
      if (!opts?.keepCtx) currentWorkerCtx = null;
      if (panel?.button?._workerAction) close();
      const slot = $("#wd-plugin-acts");
      if (slot) {
        if (typeof slot.replaceChildren === "function") slot.replaceChildren();
        else slot.textContent = "";
        slot.hidden = true;
      }
    }
    async function syncWorker(ctx, opts = null) {
      const c = normalizeWorkerCtx(ctx);
      if (!c) { clearWorker(); return; }
      currentWorkerCtx = c;
      const slot = $("#wd-plugin-acts");
      if (!slot) return;
      if (!workerActions.length) {
        clearWorker({ keepCtx: true });
        return;
      }
      const ctxKey = [c.worker, c.session, c.kind, c.topic, c.machine, curLang()].join("\0");
      if (!opts?.force && (workerRenderedKey === ctxKey || workerInFlightKey === ctxKey)) return;
      workerProbeCtrl?.abort();
      const ctrl = new AbortController();
      workerProbeCtrl = ctrl;
      const gen = ++workerProbeGen;
      workerInFlightKey = ctxKey;
      const snapshot = workerActions.slice();
      const now = Date.now();
      const results = await Promise.all(snapshot.map(async (action) => {
        const cacheKey = `${action.pluginId}:${action.id}:${c.worker}:${c.session}:${curLang()}`;
        if (!opts?.force) {
          const hit = workerProbeCache.get(cacheKey);
          if (hit && now < hit.expires) return { action, data: hit.data };
        }
        const data = await requestWorker(action, c, "probe", ctrl.signal);
        if (!ctrl.signal.aborted) {
          if (workerProbeCache.size > 64) workerProbeCache.clear();
          workerProbeCache.set(cacheKey, { data, expires: Date.now() + 5000 });
        }
        return { action, data };
      }));
      if (gen !== workerProbeGen || ctrl.signal.aborted) return;
      workerInFlightKey = "";
      workerRenderedKey = ctxKey;
      const frag = document.createDocumentFragment();
      for (const { action, data } of results) {
        if (!isWorkerProbeAvailable(data)) continue;
        const label = text(data.label, 24) || action.title;
        const summary = text(data.summary, 40);
        const tip = text(data.exact, 160) || (summary ? `${label} · ${summary}` : label);
        const b = document.createElement("button");
        b.className = "wd-plugin-btn";
        b.type = "button";
        b._workerAction = { action, ctx: c, probe: data, tip };
        b.title = tip;
        b.setAttribute("aria-label", tip);
        b.setAttribute("aria-expanded", "false");
        if (!action.auxUrl) b.setAttribute("aria-haspopup", "dialog");
        b.appendChild(parseSuperNode(action.iconSvg || pluginIconSVG(null, action.icon)));
        add(b, "span", "wd-plugin-label", label);
        if (summary) add(b, "span", "wd-plugin-sum", summary);
        b.onclick = e => { e.stopPropagation(); openWorkerAction(b); };
        frag.appendChild(b);
      }
      if (typeof slot.replaceChildren === "function") slot.replaceChildren(frag);
      else { slot.textContent = ""; slot.appendChild(frag); }
      slot.hidden = !slot.childElementCount;
    }

    function paint(button) {
      const { action, target } = button._messageAction;
      const badge = action.badges?.[target];
      const value = text(badge?.value, 40);
      const label = action.title + (value ? " · " + (text(badge.exact) || value) : "");
      const expanded = panel?.button === button;
      if (button.getAttribute("aria-expanded") !== String(expanded)) button.setAttribute("aria-expanded", String(expanded));
      if (button.getAttribute("aria-label") !== label) button.setAttribute("aria-label", label);
      if (expanded) button.removeAttribute("title");
      else if (button.title !== label) button.title = label;
      if (button.lastElementChild.textContent !== value) button.lastElementChild.textContent = value;
    }

    function syncView() {
      // Parked chat can keep intersecting on WebKit, even after a long absence.
      if (document.hidden || view !== "collie") close();
      scheduleBadges(150);
    }
    function scheduleBadges(delay) {
      clearTimeout(badgeTimer);
      if (visible.size && !document.hidden && view === "collie") badgeTimer = setTimeout(refreshBadges, delay);
    }
    function refreshBadges() {
      if (document.hidden || view !== "collie") return;
      for (const action of actions) {
        if (!action.summary || action.pending) continue;
        const ids = new Set();
        for (const b of visible) if (b._messageAction.action === action) ids.add(b._messageAction.target);
        if (!ids.size) continue;
        const batch = [...ids].slice(0, 64);
        if (Date.now() < action.next && batch.every(id => action.batch.includes(id))) continue;
        action.pending = true;
        request(action, batch, false).then(data => {
          action.pending = false;
          if (!actions.includes(action)) return;
          // Slow down on idle topics. A newly visible topic bypasses this delay.
          const unchanged = action.batch && JSON.stringify(action.badges) === JSON.stringify(data?.badges);
          action.batch = batch;
          action.next = Date.now() + (data && !unchanged ? 9000 : 29000);
          action.badges = data?.badges;
          for (const b of visible) {
            if (b._messageAction.action !== action) continue;
            paint(b);
            if (batch.length < 64 && !batch.includes(b._messageAction.target)) scheduleBadges(150);
          }
        });
      }
      scheduleBadges(10000);
    }

    function hydrate(rows) {
      if (!actions.length) return;
      for (const row of rows) {
        if (!row.matches(".say, .mine")) continue;
        const bar = row.querySelector(":scope > .msg-acts, :scope > .msg.assistant > .msg-acts");
        if (!bar) continue;
        const id = bar.querySelector("[data-copy]")?.dataset.copy;
        const root = row.dataset.threadRoot;
        let slot = bar.querySelector(".ma-slot");
        const old = new Map([...(slot?.children || [])].map(b => [b._messageAction.action, b]));
        let before = null;
        for (let i = actions.length - 1; i >= 0; i--) {
          const action = actions[i], target = action.scope === "topic" ? root : id;
          if (!entryID(target) || !entryID(id)) continue;
          const current = old.get(action);
          if (current?._messageAction.target === target) {
            old.delete(action);
            before = current;
            continue;
          }
          const b = document.createElement("button");
          b.className = "ma-button";
          b.type = "button";
          b._messageAction = { action, target };
          b.setAttribute("aria-haspopup", "dialog");
          b.appendChild(parseSuperNode(action.iconSvg || pluginIconSVG(null, action.icon)));
          add(b, "span", "");
          paint(b);
          b.onclick = e => { e.stopPropagation(); open(b); };
          if (!slot) {
            slot = document.createElement("span");
            slot.className = "ma-slot";
            bar.insertBefore(slot, row.matches(".mine") ? null : bar.querySelector(".t"));
          }
          slot.insertBefore(b, before);
          before = b;
          if (action.summary) observer?.observe(b);
        }
        for (const b of old.values()) b.remove();
        if (slot && !slot.childElementCount) slot.remove();
      }
      for (const b of visible) if (!b.isConnected) { observer.unobserve(b); visible.delete(b); }
      if (panel && !panel.button.isConnected) close();
    }

    function configure(payload) {
      const next = declarations(payload);
      const key = next.length ? curLang() + JSON.stringify(next) : "";
      if (signature === key) return;
      signature = key;
      close();
      clearTimeout(badgeTimer);
      lifecycle?.abort();
      observer?.disconnect();
      visible.clear();
      const box = $("#super-thread");
      if (actions.length && box) box.querySelectorAll(".msg-acts .ma-slot").forEach(slot => slot.remove());
      actions = next.filter(a => a.scope !== "worker");
      workerActions = next.filter(a => a.scope === "worker");
      workerProbeCache.clear();
      if (currentWorkerCtx) {
        if (workerActions.length) syncWorker(currentWorkerCtx, { force: true });
        else clearWorker({ keepCtx: true });
      }
      if (!actions.length) return;
      lifecycle = new AbortController();
      document.addEventListener("visibilitychange", () => {
        syncView();
        if (!document.hidden && view === "collie") fetchAutoPlugins();
      }, { signal: lifecycle.signal });
      if (actions.some(a => a.summary) && typeof IntersectionObserver === "function") {
        observer = new IntersectionObserver(entries => {
          for (const { target, isIntersecting } of entries) {
            if (isIntersecting && target.isConnected) {
              visible.add(target);
              paint(target);
            } else visible.delete(target);
          }
          scheduleBadges(150);
        });
      }
      if (box) hydrate(box.children);
    }
    return { configure, hydrate, syncView, syncWorker, clearWorker };
  })();
