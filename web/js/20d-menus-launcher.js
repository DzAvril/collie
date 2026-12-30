  // ───────────────────────────── menus
  document.addEventListener("click", (e) => {
    const opener = e.target.closest("[data-menu]");
    const clickedMoreInterrupt = !!e.target.closest?.('#more-menu [data-act="interrupt"]');
    const armingMoreInterrupt = !!(clickedMoreInterrupt && current && !isInterruptArmed("detail", current));
    const prevCollieMenuOpen = collieMenuOpen;
    $$(".menu").forEach((m) => {
      if ((!opener || m.id !== opener.dataset.menu) && !(armingMoreInterrupt && m.id === "more-menu")) {
        if (!m.hidden) m.hidden = true;
      }
    });
    if (!clickedMoreInterrupt && $("#more-menu")?.hidden) disarmInterrupt("detail");
    if (opener) {
      const m = $("#" + opener.dataset.menu);
      const willOpen = opener.dataset.menu === "collie-menu" ? !collieMenuOpen : !!m?.hidden;
      if (opener.dataset.menu === "collie-menu" && willOpen && superSearchOpen) {
        closeSuperSearchFn?.(false);
      }
      if (m && m.hidden !== !willOpen) m.hidden = !willOpen;
      if (m?.id === "more-menu" && m.hidden) disarmInterrupt("detail");
      collieMenuOpen = opener.dataset.menu === "collie-menu" ? willOpen : false;
    } else {
      collieMenuOpen = false;
    }
    if (prevCollieMenuOpen !== collieMenuOpen) syncNotebookVisibility();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      if (collieMenuOpen) {
        closeCollieMenus();
        syncNotebookVisibility();
      }
      const moreMenu = $("#more-menu");
      if (moreMenu && !moreMenu.hidden) {
        moreMenu.hidden = true;
        disarmInterrupt("detail");
      }
    }
  });

  const closingSessionKeys = new Set();
  function removeClosedFromStateSlice(s, matchFn) {
    if (!s) return s;
    const agents = Array.isArray(s.agents) ? s.agents.filter((a) => !matchFn(a)) : [];
    const shells = Array.isArray(s.shells) ? s.shells.filter((a) => !matchFn(a)) : [];
    if (agents.length === (s.agents || []).length && shells.length === (s.shells || []).length) return s;
    return { ...s, agents, shells };
  }
  async function closeLiveSession(opts = {}) {
    const paneHint = String(opts.paneId || opts.pane?.pane_id || "").trim();
    const v = opts.pane || (paneHint ? find(paneHint) : null) || null;
    const workerHint = String(opts.worker || "").trim();
    const byName = getWorkerLookup().byName;
    const supW = opts.supW
      || (v && !v.hub ? findWorkerForAgent(v) : null)
      || (workerHint ? byName.get(workerHint) : null)
      || null;
    const managedWorker = !!(supW && !supW.ended && (!v || !v.hub));
    const workerName = managedWorker ? (supW.name || workerHint) : "";
    const wsId = String(v?.workspace_id || opts.workspaceId || (managedWorker ? (supW?.workspace_id || "") : "")).trim();
    if (!managedWorker && !wsId) return false;
    const key = managedWorker ? ("w:" + workerName) : ("ws:" + wsId);
    if (closingSessionKeys.has(key)) return false;

    const displayName = v
      ? (v.is_agent ? title(v) : (v.workspace_label || wsId || base(tilde(v.cwd))))
      : (workerDisplayName(supW) || workerName || wsId);
    const confirmMsg = managedWorker
      ? tx("worker.stopSessionConfirm", "停止任务「{name}」并关闭会话？里面的后台进程会被结束。", { name: displayName })
      : tx("detail.closeWsConfirm", "关闭会话「{name}」？里面的后台进程会被结束。", { name: displayName });
    if (!confirm(confirmMsg)) return false;

    closingSessionKeys.add(key);
    try {
      if (managedWorker) {
        await api("/api/super/stop", { method: "POST", body: { worker: workerName } });
      } else {
        await api(`/api/workspaces/${encodeURIComponent(wsId)}/close`, { method: "POST", body: {} });
      }
      const targetPaneId = v?.pane_id || paneHint || supW?.pane_id || "";
      const matchClosed = (a) => {
        if (!a) return false;
        if (wsId && a.workspace_id && a.workspace_id === wsId) return true;
        if (targetPaneId && a.pane_id && a.pane_id === targetPaneId) return true;
        if (managedWorker && workerName && !a.hub && a.name === workerName) return true;
        return false;
      };
      if (v?.hub && remote.has(v.hub)) {
        const r = remote.get(v.hub);
        if (r?.state) r.state = removeClosedFromStateSlice(r.state, matchClosed);
        state = mergedState();
      } else {
        const nextLocal = removeClosedFromStateSlice(localState, matchClosed);
        if (nextLocal !== localState) setLocalState(nextLocal);
        state = removeClosedFromStateSlice(state, matchClosed);
      }
      if (managedWorker && workerName && Array.isArray(sup?.workers)) {
        let changedSup = false;
        const nextWorkers = sup.workers.map((x) => {
          if (x && x.name === workerName && !x.ended) {
            changedSup = true;
            const stX = workerStatus(x);
            const aborted = !x.report_at || isBlockedReportText(x.last_report)
              || ["starting", "blocked", "waiting", "retrying", "error", "failed"].includes(stX);
            return { ...x, ended: true, stopped: true, ...(aborted ? { aborted: true } : {}), status: "gone", pane_id: "", workspace_id: "" };
          }
          return x;
        });
        if (changedSup) {
          sup = { ...sup, workers: nextWorkers };
        }
      }
      renderSide();
      if (managedWorker && view === "collie") renderSuper();
      const drawerMatches = DrawerShell.matchesWorker({ worker: workerName, paneId: targetPaneId, wsId });
      if (drawerMatches) {
        closeWdMoreMenu({ immediate: true });
        closeWdTopicMenu({ immediate: true });
        closeWorkerDrawer();
      }
      const detailMatches = view === "pane" && current && (
        (targetPaneId && current === targetPaneId) ||
        (wsId && !find(current))
      );
      if (detailMatches) {
        if (store.get("last") === location.hash) store.set("last", "#/collie");
        goBack(true);
      }
      toast(managedWorker
        ? tx("worker.stoppedToast", "已停止任务「{name}」", { name: displayName })
        : tx("detail.closedToast", "已关闭会话「{name}」", { name: displayName }));
      return true;
    } catch (err) {
      toast(err.message, "attn");
      return false;
    } finally {
      closingSessionKeys.delete(key);
    }
  }

  document.addEventListener("click", async (e) => {
    const btn = e.target.closest("[data-act]");
    const act = btn?.dataset.act;
    if (!act) return;
    const v = find(current);
    try {
      if (act === "interrupt") {
        const sent = triggerArmedInterrupt("detail", btn, current, () => sendKeys(["ctrl+c"]), { replaceText: true });
        if (!sent) {
          const m = btn.closest?.(".menu");
          if (m) m.hidden = false;
        }
      }
      if (act === "copy" && v) { await copy(v.pane_id); toast(tx("common.copiedText", "已复制 {text}", { text: v.pane_id })); }
      if (act === "shell-here" && v) {
        const r = await api("/api/agents", { body: { kind: "shell", cwd: v.cwd, machine: v.machine || "" } });
        location.hash = "#/p/" + encodeURIComponent(r.pane_id);
      }
      if (act === "close" && v) {
        await closeLiveSession({ pane: v });
      }
      if (act === "router-open") {
        openRouterSession();
      }
      if (act === "router-restart") {
        if (!confirm(tx("collie.restartConfirm", "重启 Collie？它会读自己的记忆恢复上下文，排队的消息不会丢。"))) return;
        await api("/api/super/router/restart", { method: "POST", body: {} });
        toast(tx("collie.restarting", "Collie 正在重启"));
      }
      if (act === "router-restart-apply") {
        if (btn.disabled || sup.router?.handover || chpOptimisticHandover) return;
        btn.disabled = true;
        btn.setAttribute("aria-busy", "true");
        let handedOver = false;
        try {
          const res = await api("/api/super/router/restart", { method: "POST", body: { handover: true } });
          if (res && res.mode === "handover") {
            handedOver = true;
            if (typeof res.pct === "number" && sup.router) sup.router.context = res.pct;
            chpStartOptimisticHandover();
            chpSig = "";
            chpPopSig = "";
            renderCollieHead();
            renderRouterPendingBars();
          } else {
            toast(tx("collie.restartingApply", "Collie 正在重启应用新设置"));
          }
          api("/api/super").then((d) => applyLiveSuper(d)).catch(() => {});
        } catch (err) {
          toast(pendingApplyHandoverErrText(err && err.code, err), "attn");
          api("/api/super").then((d) => applyLiveSuper(d)).catch(() => {});
        } finally {
          if (!handedOver) {
            btn.disabled = false;
            btn.removeAttribute("aria-busy");
          }
        }
      }
      if (act === "login-retry") {
        if (btn.dataset.busy === "1") return;
        btn.dataset.busy = "1";
        btn.disabled = true;
        const retryLabel = btn.querySelector(".ask-login-retry-label");
        const retryIdleLabel = retryLabel ? retryLabel.textContent : "";
        if (retryLabel) retryLabel.textContent = tx("collie.askLoginRetryBusy", "正在重启，重连中…");
        try {
          await api("/api/super/router/restart", { method: "POST", body: {} });
          toast(tx("collie.askLoginRetryDone", "已触发重启：卡住的登录进程将被结束并重拉，新进程读取最新登录态"));
          api("/api/super").then((d) => {
            sup = normSup(d);
            renderSide();
            renderRouterPendingBars();
            if (view === "collie") renderSuper();
          }).catch(() => {});
          const retryCard = btn.closest(".ask, .ask-card, .router-auth-note");
          if (retryCard) retryCard.dataset.loginRetried = "1";
        } catch (err) {
          toast(err.message, "attn");
          if (retryLabel) retryLabel.textContent = retryIdleLabel;
          btn.dataset.busy = "";
          btn.disabled = false;
        }
        return;
      }
      if (act === "region-retry" || act === "network-retry") {
        if (btn.dataset.busy === "1") return;
        btn.dataset.busy = "1";
        btn.disabled = true;
        const isNet = act === "network-retry";
        const retryLabel = btn.querySelector(".ask-login-retry-label");
        const retryIdleLabel = retryLabel ? retryLabel.textContent : "";
        if (retryLabel) retryLabel.textContent = isNet
          ? tx("collie.networkNotice.retryBusy", "正在重试连接…")
          : tx("collie.regionNotice.retryBusy", "正在重试…");
        try {
          await api("/api/super/router/restart", { method: "POST", body: {} });
          toast(isNet
            ? tx("collie.networkNotice.retryDone", "已触发重试连接，排队中的消息将重新投递")
            : tx("collie.regionNotice.retryDone", "已触发重试，排队中的消息将重新投递"));
          api("/api/super").then((d) => {
            sup = normSup(d);
            renderSide();
            renderRouterPendingBars();
            if (view === "collie") renderSuper();
          }).catch(() => {});
          const retryCard = btn.closest(".ask, .ask-card, .router-auth-note");
          if (retryCard) retryCard.dataset.loginRetried = "1";
        } catch (err) {
          toast(err.message, "attn");
          if (retryLabel) retryLabel.textContent = retryIdleLabel;
          btn.dataset.busy = "";
          btn.disabled = false;
        }
        return;
      }
      if (act === "open-engine-pop") {
        onbOpenHeadPop();
        return;
      }
      if (act === "copy-cli-cmd") {
        const cmd = btn.dataset.cmd || "";
        if (!cmd) return;
        const ok = await copyText(cmd);
        reportCopy(btn, ok);
        return;
      }
      if (act === "logout") {
        await doLogout();
      }
      if (act === "test-notify") {
        sendTestNotification();
      }
      if (act === "pause") {
        const cur = ((await fetchSettingsCached()) || {}).settings || {};
        const res = await api("/api/super/settings", { body: { settings: { ...cur, paused: !cur.paused } } });
        cacheSettingsData(res, true);
        toast(cur.paused ? tx("collie.resumedToast", "已恢复投递") : tx("collie.pausedToast", "已暂停投递"));
      }
      if (act === "auto") location.hash = "#/prefs";
      if (act === "open-prefs") location.hash = "#/prefs";
      if (act === "open-mobile-connect") openMobileConnectSheet?.();
      if (act === "quota") openQuotaPopover();
    } catch (err) { toast(err.message, "attn"); }
  });

  // ───────────────────────────── launcher
  const sheet = $("#launch");
  const cwdInput = $("#l-cwd");
  const nameInput = $("#l-name");
  const launchModeSeg = $("#launch-mode-seg");
  const launchTabAgent = $("#launch-tab-agent");
  const launchTabShell = $("#launch-tab-shell");
  let nameTouched = false;
  let launchMode = "agent";

  function syncLaunchModeTabs() {
    const isShell = launchMode === "shell";
    if (launchTabAgent) {
      launchTabAgent.setAttribute("aria-selected", isShell ? "false" : "true");
      launchTabAgent.tabIndex = isShell ? -1 : 0;
    }
    if (launchTabShell) {
      launchTabShell.setAttribute("aria-selected", isShell ? "true" : "false");
      launchTabShell.tabIndex = isShell ? 0 : -1;
    }
    const noteEl = $("#launch-note");
    if (noteEl) noteEl.hidden = isShell;
  }
  function setLaunchMode(nextMode) {
    const target = nextMode === "shell" ? "shell" : "agent";
    const changed = launchMode !== target;
    launchMode = target;
    syncLaunchModeTabs();
    markKinds();
    suggestName();
    if (changed) {
      const lb = sheet?.querySelector?.(".sheet-body");
      if (lb) lb.scrollTop = 0;
    }
  }
  launchModeSeg?.addEventListener("click", (e) => {
    const b = e.target?.closest?.("[data-launch-mode]");
    if (!b) return;
    setLaunchMode(b.dataset.launchMode);
  });
  launchModeSeg?.addEventListener("keydown", (e) => {
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) return;
    e.preventDefault();
    let next = launchMode;
    if (e.key === "Home") next = "agent";
    else if (e.key === "End") next = "shell";
    else next = launchMode === "agent" ? "shell" : "agent";
    setLaunchMode(next);
    (next === "shell" ? launchTabShell : launchTabAgent)?.focus?.();
  });

  function suggestName() {
    if (!nameTouched) nameInput.value = "";
    // A terminal needs only a computer and a folder.
    const shell = launchMode === "shell";
    $$("#launch .agent-only").forEach((f) => f.hidden = shell);
    const noteEl = $("#launch-note");
    if (noteEl) noteEl.hidden = shell;
    const goBtn = $("#launch-go");
    const selectedAgent = $("input[name=kind]:checked");
    const hasValidAgent = !!(selectedAgent && !selectedAgent.disabled && !selectedAgent.closest?.(".kind-card")?.hidden);
    if (goBtn) {
      goBtn.textContent = shell ? tx("common.open", "打开") : tx("common.start", "启动");
      goBtn.disabled = !shell && !hasValidAgent;
    }
    if (!shell && hasValidAgent) fillLaunchModels();
  }
  // Empty model/effort defers to agent defaults.
  let launchSeq = 0;
  async function fillLaunchModels() {
    const seq = ++launchSeq, kind = $("input[name=kind]:checked")?.value;
    if (!kind) return;
    const mSel = $("#l-model");
    const keep = { model: mSel.value, effort: $("#l-effort").value, key: mSel._key };
    const info = await modelsFor(kind, pickMachine);
    if (seq !== launchSeq) return;
    const same = keep.key === kind + "@" + pickMachine;
    mSel._key = kind + "@" + pickMachine;
    const list = info.models || [];
    const def = defaultModelName(info);
    mSel.innerHTML = `<option value="" data-short="${esc(def ? tx("collie.defaultModelShort", "默认 · {name}", { name: def }) : tx("common.defaultModel", "默认模型"))}" data-sub="${esc(def ? tx("collie.nowModel", "现在是 {name}", { name: def }) : tx("collie.agentOwnSettingShort", "agent 自己的设置"))}">${esc(def ? tx("collie.defaultWithVal", "默认（{val}）", { val: def }) : tx("common.default", "默认"))}</option>` +
      list.map((m) => {
        const disp = friendlyCatalogModelName(m) || m.id;
        return `<option value="${esc(m.id)}" data-sub="${esc(disp && disp !== m.id ? m.id : "")}">${esc(disp)}</option>`;
      }).join("");
    mSel.value = same && list.some((m) => m.id === keep.model) ? keep.model : "";
    fillLaunchEfforts(info, same ? keep.effort : "");
    syncPick(mSel);
  }
  function fillLaunchEfforts(info, want) {
    const kind = $("input[name=kind]:checked")?.value || "";
    const model = $("#l-model").value;
    const eSel = $("#l-effort");
    const effs = effortsFor(info, kind, model);
    const defE = effs.includes(info.default_effort) ? info.default_effort : "";
    eSel.innerHTML = `<option value="" data-short="${esc(tx("effort.chipPrefix", "思考 · {v}", { v: EFFORT_LABEL[defE] || defE || tx("common.default", "默认") }))}">${esc(tx("collie.defaultWithVal", "默认（{val}）", { val: EFFORT_LABEL[defE] || defE || tx("effort.agentOwn", "agent 自己定") }))}</option>` +
        effs.map((e) => `<option value="${esc(e)}" data-short="${esc(tx("effort.chipPrefix", "思考 · {v}", { v: EFFORT_LABEL[e] || e }))}">${esc(EFFORT_LABEL[e] || e)}</option>`).join("");
    eSel.value = effs.includes(want) ? want : "";
    const hide = effs.length === 0;
    eSel.hidden = hide;
    eSel.disabled = hide;
    if (hide && pickOpen === eSel) closePick();
    syncPick(eSel);
  }
  $("#l-model").addEventListener("change", async () => {
    const kind = $("input[name=kind]:checked")?.value || "";
    if (!kind) return;
    fillLaunchEfforts(await modelsFor(kind, pickMachine), $("#l-effort").value);
  });
  let pickMachine = "";
  const recentKey = () => dirRecentKey(pickMachine);
  const launchDirCtrl = enhanceDirInput(cwdInput, { getMachine: () => pickMachine });
  function renderMachinePick() {
    const ms = (state.machines || []).filter((m) => m.local ? state.ok : m.online);
    $("#l-machine-field").hidden = ms.length < 2;
    if (!ms.some((m) => m.id === pickMachine)) pickMachine = ms[0]?.id || "";
    $("#l-machines").innerHTML = ms.map((m) => {
      const alias = String(m.alias || "").trim();
      const raw = String(m.name || "").trim();
      const rawDiffers = alias && raw && raw !== alias;
      // Secondary line: raw hostname when an alias is set, otherwise the
      // "hub" marker for this hub's own machine.
      const sub = rawDiffers ? raw : (m.local ? "hub" : "");
      return `<button type="button" class="${m.id === pickMachine ? "on" : ""}" data-m="${esc(m.id)}" title="${esc(rawDiffers ? tx("dev.renameRawTitle", "自定义名 · 原始名称：{name}（点击修改）", { name: raw }) : machineDisplay(m))}">
      <span class="dot online"></span>${esc(machineDisplay(m))}${sub ? `<small>${esc(sub)}</small>` : ""}</button>`;
    }).join("");
    markKinds();
  }
  let launchPluginsSeq = 0;
  let launchKindUserPicked = false;
  function hydrateLaunchKindIcons() {
    $("#kinds")?.querySelectorAll?.(".kind-ico[data-glyph]").forEach((el) => {
      if (!el.firstElementChild) el.innerHTML = engineGlyph(el.dataset.glyph);
    });
  }
  hydrateLaunchKindIcons();
  function renderLaunchPluginCards() {
    const kindsBox = $("#kinds");
    if (!kindsBox) return;
    hydrateLaunchKindIcons();
    const prevChecked = $("input[name=kind]:checked")?.value || "";
    kindsBox.querySelectorAll(".plugin-kind-card").forEach((el) => el.remove());
    const plugins = standalonePluginsFor(pickMachine);
    for (const p of plugins) {
      const lbl = document.createElement("label");
      lbl.className = "kind-card plugin-kind-card";
      lbl.dataset.pluginKind = p.id;
      const proto = String(p.protocol || "acp").toUpperCase();
      lbl.title = p.installed
        ? `${p.label || p.id} · ${proto} (${p.command})`
        : tx("launch.missingTitle", "这台电脑上没装 {agent}", { agent: p.label || p.id });
      lbl.innerHTML = `<input type="radio" name="kind" value="${esc(p.id)}"${prevChecked === p.id ? " checked" : ""}><span class="kind-ico" aria-hidden="true">${pluginGlyph(p)}</span><b>${esc(p.label || p.id)}</b><small data-cmd="${esc(p.id)}">${esc(p.id)}</small>`;
      kindsBox.appendChild(lbl);
    }
    markKinds();
  }
  async function refreshLaunchPlugins(machine) {
    const seq = ++launchPluginsSeq;
    await loadAgentPlugins(machine || "", true);
    if (seq !== launchPluginsSeq || machine !== pickMachine) return;
    renderLaunchPluginCards();
    if (!launchKindUserPicked && launchMode !== "shell") {
      const wanted = store.get("kind", "claude");
      const radio = $$("input[name=kind]").find((r) => r.value === wanted && !r.disabled && !r.closest?.(".kind-card")?.hidden);
      if (radio) radio.checked = true;
    }
    markKinds();
    suggestName();
  }
  // Hide agents not installed on the selected computer so only usable options appear.
  function markKinds() {
    const have = (state.machines || []).find((m) => m.id === pickMachine)?.agents;
    const plugins = standalonePluginsFor(pickMachine);
    const pluginMap = new Map(plugins.map((p) => [p.id, p]));
    const ovMap = (latestSettingsBase && latestSettingsBase.engine_overrides) || {};
    let installedCount = 0;
    for (const r of $$("input[name=kind]")) {
      const k = r.value === "antigravity" ? "agy" : r.value;
      const card = r.closest(".kind-card"), small = card?.querySelector?.("small");
      if (small) small.dataset.cmd ||= small.textContent;
      const plug = pluginMap.get(r.value);
      if (plug) {
        const missing = !plug.installed;
        r.disabled = missing;
        if (card) {
          card.hidden = missing;
          card.classList.toggle("missing", missing);
          card.title = missing
            ? tx("launch.missingTitle", "这台电脑上没装 {agent}", { agent: plug.label || plug.id })
            : `${plug.label || plug.id} · ${String(plug.protocol || "acp").toUpperCase()} (${plug.command})`;
        }
        if (small) small.textContent = missing ? tx("launch.missingTag", "没装") : small.dataset.cmd;
        if (!missing) installedCount++;
        continue;
      }
      const fileOv = builtinFileOverrideFor(k, pickMachine);
      const settingsOv = ovMap[k] && ovMap[k].command ? ovMap[k] : null;
      const hasOverrideInstalled = (fileOv && fileOv.installed) || !!settingsOv;
      const missing = (k === "windows-codex" && !Array.isArray(have)) || (Array.isArray(have) && k in AGENT_LABEL && !have.includes(k) && !hasOverrideInstalled);
      r.disabled = missing;
      if (card) {
        card.hidden = missing;
        card.classList.toggle("missing", missing);
      }
      const overrideCmd = settingsOv?.command || (fileOv?.command || "");
      const overrideCmdShort = overrideCmd ? (overrideCmd.split(/[\\/]/).filter(Boolean).pop() || overrideCmd) : "";
      if (card) {
        card.title = missing
          ? tx("launch.missingTitle", "这台电脑上没装 {agent}", { agent: AGENT_LABEL[k] })
          : (overrideCmd ? `${AGENT_LABEL[k] || k} (${overrideCmd})` : "");
      }
      if (small) small.textContent = missing ? tx("launch.missingTag", "没装") : (overrideCmdShort || small.dataset.cmd);
      if (!missing) installedCount++;
    }
    const emptyEl = $("#launch-kinds-empty");
    if (emptyEl) emptyEl.hidden = installedCount > 0;
    const curChecked = $("input[name=kind]:checked");
    if (!curChecked || curChecked.disabled || curChecked.closest?.(".kind-card")?.hidden) {
      if (curChecked) curChecked.checked = false;
      const first = $$("input[name=kind]").find((r) => !r.disabled && !r.closest?.(".kind-card")?.hidden);
      if (first) {
        first.checked = true;
        if (launchMode !== "shell") first.dispatchEvent(new Event("change", { bubbles: true }));
      }
    }
  }
  function resetDir() {
    const recent = store.get(recentKey(), []);
    cwdInput.value = recent[0] || "~";
    launchDirCtrl?.refresh();
  }
  $("#l-machines").addEventListener("click", (e) => {
    const b = e.target.closest("[data-m]");
    if (!b) return;
    pickMachine = b.dataset.m;
    store.set("machine", pickMachine);
    renderMachinePick();
    renderLaunchPluginCards();
    resetDir();
    suggestName();
    refreshLaunchPlugins(pickMachine);
  });
  function openLauncher(opts = {}) {
    const mode = opts && typeof opts === "object" ? opts.mode : "";
    launchMode = mode === "shell" ? "shell" : "agent";
    nameTouched = false;
    launchKindUserPicked = launchMode === "shell";
    $("#launch-error").textContent = "";
    $("#l-prompt").value = "";
    pickMachine = store.get("machine", "");
    renderMachinePick();
    renderLaunchPluginCards();
    const recent = store.get(recentKey(), []);
    cwdInput.value = recent[0] || "~";
    const radios = $$("input[name=kind]");
    const savedKind = store.get("kind", "claude");
    const prefer = savedKind && savedKind !== "shell"
      ? radios.find((r) => r.value === savedKind && !r.disabled && !r.closest?.(".kind-card")?.hidden)
      : null;
    const pick = prefer || radios.find((r) => !r.disabled && !r.closest?.(".kind-card")?.hidden);
    if (pick) pick.checked = true;
    syncLaunchModeTabs();
    markKinds();
    suggestName();
    refreshLaunchPlugins(pickMachine);
    launchDirCtrl?.close();
    sheet.showModal();
    const lb = sheet?.querySelector?.(".sheet-body");
    if (lb) lb.scrollTop = 0;
    if (prefs.notify() && "Notification" in window && Notification.permission === "default") Notification.requestPermission();
  }
  sheet.addEventListener("cancel", (e) => {
    if (dirCtx && sheet.contains(dirCtx.input)) {
      e.preventDefault();
      closeDirPick(!narrow());
      return;
    }
    if (pickOpen && sheet.contains(pickOpen)) {
      e.preventDefault();
      closePick(true);
    }
  });
  sheet.addEventListener("close", () => { closePick(); launchDirCtrl?.close(); });
  bindDrawerSheetDrag(
    sheet,
    null,
    [sheet.querySelector(".sheet-head")],
    () => !!sheet?.open && !pickOpen && !dirCtx,
    () => { if (sheet?.open) sheet.close("cancel"); },
    {
      scrollAreas: [sheet.querySelector(".sheet-body")],
      isDialog: true,
      handleClickCloses: false,
      slideOutOnDismiss: true,
      fadeRatio: 0.65,
      fadeMin: 200,
    },
  );
  $("#kinds").addEventListener("change", (e) => {
    if (e.target && e.target.matches && e.target.matches("input[name=kind]")) {
      if (e.isTrusted) launchKindUserPicked = true;
      suggestName();
    }
  });
  nameInput.addEventListener("input", () => { nameTouched = true; });
  $("#launch-form").addEventListener("submit", async (e) => {
    if (e.submitter?.value !== "go") return;
    e.preventDefault();
    launchDirCtrl?.close();
    const shell = launchMode === "shell";
    const checkedRadio = $("input[name=kind]:checked");
    const kind = shell ? "shell" : (checkedRadio && !checkedRadio.disabled ? checkedRadio.value : "");
    if (!kind) return;
    const body = shell ? { kind, cwd: cwdInput.value.trim(), machine: pickMachine }
      : { kind, name: nameInput.value.trim(), cwd: cwdInput.value.trim(), prompt: $("#l-prompt").value, machine: pickMachine,
          model: $("#l-model").value, effort: $("#l-effort").disabled ? "" : $("#l-effort").value };
    const go = $("#launch-go");
    go.disabled = true; go.textContent = shell ? tx("common.opening", "打开中…") : tx("common.starting", "启动中…");
    $("#launch-error").textContent = "";
    try {
      const r = await api("/api/agents", { body });
      if (!shell) store.set("kind", body.kind);
      recordRecentDir(pickMachine, body.cwd);
      sheet.close();
      if (r.warning) toast(r.warning, "attn");
      location.hash = "#/p/" + encodeURIComponent(r.pane_id);
    } catch (err) { $("#launch-error").textContent = err.message; }
    finally { go.disabled = false; go.textContent = shell ? tx("common.open", "打开") : tx("common.start", "启动"); }
  });

