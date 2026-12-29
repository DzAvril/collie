  // ───────────────────────────── Worker Detail Status & Transcript Timestamps
  // Compact zero-line-height-inflation time helpers shared by Worker Drawer,
  // standalone agent detail header, and worker execution timeline.

  var WORKER_STALE_ACTIVE_MS = 120 * 1000;

  var WORKER_MIN_EPOCH_SEC = 946684800; // 2000-01-01T00:00:00Z
  var WORKER_MIN_EPOCH_MS = 946684800000;

  function parseWorkerTimeMs(v) {
    if (v == null || v === "" || v === false) return 0;
    if (typeof v === "number") {
      if (!Number.isFinite(v) || v < WORKER_MIN_EPOCH_SEC) return 0;
      return v < 1e11 ? Math.round(v * 1000) : Math.round(v);
    }
    if (v instanceof Date) {
      const t = v.getTime();
      return Number.isFinite(t) && t >= WORKER_MIN_EPOCH_MS ? t : 0;
    }
    const s = String(v).trim();
    if (!s) return 0;
    if (/^\d+(?:\.\d+)?$/.test(s)) {
      const n = Number(s);
      if (!Number.isFinite(n) || n < WORKER_MIN_EPOCH_SEC) return 0;
      return n < 1e11 ? Math.round(n * 1000) : Math.round(n);
    }
    const t = Date.parse(s);
    return Number.isFinite(t) && t >= WORKER_MIN_EPOCH_MS ? t : 0;
  }

  function pad2Time(n) {
    return n < 10 ? "0" + n : String(n);
  }

  function fmtWorkerDurCompact(ms) {
    const safe = Math.max(0, Number(ms) || 0);
    const totalMin = Math.floor(safe / 60000);
    if (totalMin < 1) return "<1m";
    if (totalMin < 60) return `${totalMin}m`;
    const totalHours = Math.floor(totalMin / 60);
    const remMin = totalMin % 60;
    if (totalHours < 24) return remMin > 0 ? `${totalHours}h ${remMin}m` : `${totalHours}h`;
    const days = Math.floor(totalHours / 24);
    const remHours = totalHours % 24;
    return remHours > 0 ? `${days}d ${remHours}h` : `${days}d`;
  }

  function fmtWorkerClock(ms, nowMs = Date.now(), withSec = false) {
    const t = parseWorkerTimeMs(ms);
    if (!t) return "";
    const d = new Date(t);
    const now = new Date(nowMs);
    const hhmm = `${pad2Time(d.getHours())}:${pad2Time(d.getMinutes())}${withSec ? ":" + pad2Time(d.getSeconds()) : ""}`;
    const sameDay = d.getFullYear() === now.getFullYear()
      && d.getMonth() === now.getMonth()
      && d.getDate() === now.getDate();
    if (sameDay) return hhmm;
    const mmdd = `${pad2Time(d.getMonth() + 1)}-${pad2Time(d.getDate())}`;
    if (d.getFullYear() === now.getFullYear()) return `${mmdd} ${hhmm}`;
    return `${d.getFullYear()}-${mmdd} ${hhmm}`;
  }

  function fmtWorkerStepClock(ms, nowMs = Date.now()) {
    const t = parseWorkerTimeMs(ms);
    if (!t) return null;
    const d = new Date(t);
    const hhmm = `${pad2Time(d.getHours())}:${pad2Time(d.getMinutes())}`;
    let iso = "";
    try { iso = d.toISOString(); } catch {}
    return {
      ms: t,
      hhmm,
      iso,
      fullTitle: fmtWorkerClock(t, nowMs, true),
    };
  }

  function renderWorkerStepTimeHtml(startedAtMs, cls = "tl-step-ts", nowMs = Date.now()) {
    const info = fmtWorkerStepClock(startedAtMs, nowMs);
    if (!info) return "";
    return `<time class="${esc(cls)}"${info.iso ? ` datetime="${esc(info.iso)}"` : ""} title="${esc(info.fullTitle)}">${esc(info.hhmm)}</time>`;
  }

  function latestWorkerTranscriptActiveMs(msgs) {
    if (!Array.isArray(msgs) || !msgs.length) return 0;
    let best = 0;
    for (let i = msgs.length - 1; i >= 0; i--) {
      const m = msgs[i];
      if (!m) continue;
      const st = parseWorkerTimeMs(m.started_at);
      if (!st) continue;
      const dur = Number(m.duration_ms);
      const cand = (Number.isFinite(dur) && dur > 0 && dur < 24 * 3600 * 1000) ? (st + Math.round(dur)) : st;
      if (cand > best) best = cand;
    }
    return best;
  }

  function earliestWorkerTranscriptStartMs(msgs) {
    if (!Array.isArray(msgs) || !msgs.length) return 0;
    for (let i = 0; i < msgs.length; i++) {
      const st = parseWorkerTimeMs(msgs[i]?.started_at);
      if (st) return st;
    }
    return 0;
  }

  function resolveWorkerTimeBounds(ctx, msgs = null) {
    const supW = ctx?.supW || null;
    const pane = ctx?.activePane || null;
    const past = ctx?.past || null;
    const live = ctx?.lastLive || null;
    const status = String(ctx?.status || supW?.status || pane?.status || "").toLowerCase();
    const isEnded = !!(
      supW?.ended
      || supW?.hibernating
      || ctx?.archived
      || status === "done"
      || status === "hibernated"
      || status === "error"
      || status === "failed"
      || status === "gone"
      || status === "stopped"
      || status === "idle"
    );
    const isRunning = !isEnded && (
      status === "working"
      || status === "waiting"
      || status === "starting"
      || status === "retrying"
      || status === "blocked"
    );

    const startMs = parseWorkerTimeMs(supW?.created_at)
      || parseWorkerTimeMs(pane?.created_at)
      || parseWorkerTimeMs(pane?.started)
      || parseWorkerTimeMs(past?.created_at)
      || earliestWorkerTranscriptStartMs(msgs);

    const latestMsgMs = latestWorkerTranscriptActiveMs(msgs);
    const activeCandidates = [
      parseWorkerTimeMs(supW?.last_active_at),
      parseWorkerTimeMs(pane?.last_active_at),
      parseWorkerTimeMs(live?.last_active_at),
      parseWorkerTimeMs(supW?.report_at),
      parseWorkerTimeMs(supW?.updated_at),
      parseWorkerTimeMs(pane?.updated),
      latestMsgMs,
    ].filter((n) => n > 0);
    const lastActiveMs = activeCandidates.length ? Math.max(...activeCandidates) : 0;

    const endMs = parseWorkerTimeMs(supW?.ended_at)
      || parseWorkerTimeMs(past?.ended)
      || parseWorkerTimeMs(supW?.idle_since)
      || parseWorkerTimeMs(supW?.report_done_at)
      || parseWorkerTimeMs(supW?.report_at)
      || latestMsgMs;

    return { startMs, lastActiveMs, endMs, isRunning, isEnded };
  }

  function formatWorkerStatusTime(ctx, opts = null) {
    if (!ctx) return null;
    const nowMs = typeof opts?.nowMs === "number" && Number.isFinite(opts.nowMs) ? opts.nowMs : Date.now();
    const { startMs, lastActiveMs, endMs, isRunning, isEnded } = resolveWorkerTimeBounds(ctx, opts?.msgs || null);

    if (isRunning) {
      if (!startMs) return null;
      const elapsedMs = Math.max(0, nowMs - startMs);
      const dur = fmtWorkerDurCompact(elapsedMs);
      const mainText = tx("worker.timeRan", "已跑 {dur}", { dur });
      const idleGap = lastActiveMs > 0 ? Math.max(0, nowMs - lastActiveMs) : 0;
      const isStale = lastActiveMs > 0 && idleGap > WORKER_STALE_ACTIVE_MS;
      const staleText = isStale
        ? tx("worker.timeActiveAgo", "{ago} 前活跃", { ago: fmtWorkerDurCompact(idleGap) })
        : "";
      const startTip = fmtWorkerClock(startMs, nowMs, false);
      const tip = lastActiveMs > 0
        ? tx("worker.timeTipRunningActive", "启动 {start} · 最近活跃 {active}", {
            start: startTip,
            active: fmtWorkerClock(lastActiveMs, nowMs, false),
          })
        : tx("worker.timeTipRunning", "启动 {start}", { start: startTip });
      const extraHtml = staleText
        ? `<span class="wd-time-extra"><span class="wd-status-sep" aria-hidden="true">·</span><span class="wd-time-stale">${esc(staleText)}</span></span>`
        : "";
      return {
        isRunning: true,
        isStale,
        text: staleText ? `${mainText} · ${staleText}` : mainText,
        tip,
        html: `<span class="wd-status-time${isStale ? " is-stale" : ""}" title="${esc(tip)}"><span class="wd-time-main">${esc(mainText)}</span>${extraHtml}</span>`,
      };
    }

    if (isEnded) {
      if (!endMs) return null;
      const endClock = fmtWorkerClock(endMs, nowMs, false);
      let endIso = "";
      try { endIso = new Date(endMs).toISOString(); } catch {}
      if (startMs > 0 && endMs >= startMs) {
        const dur = fmtWorkerDurCompact(endMs - startMs);
        const mainText = tx("worker.timeTook", "耗时 {dur}", { dur });
        const tip = tx("worker.timeTipEnded", "{start} – {end}（耗时 {dur}）", {
          start: fmtWorkerClock(startMs, nowMs, false),
          end: endClock,
          dur,
        });
        return {
          isRunning: false,
          isStale: false,
          text: `${mainText} · ${endClock}`,
          tip,
          html: `<span class="wd-status-time" title="${esc(tip)}"><span class="wd-time-main">${esc(mainText)}</span><span class="wd-time-extra"><span class="wd-status-sep" aria-hidden="true">·</span><time class="wd-time-end"${endIso ? ` datetime="${esc(endIso)}"` : ""}>${esc(endClock)}</time></span></span>`,
        };
      }
      const tip = tx("worker.timeTipEndedOnly", "结束于 {end}", { end: endClock });
      return {
        isRunning: false,
        isStale: false,
        text: endClock,
        tip,
        html: `<span class="wd-status-time" title="${esc(tip)}"><time class="wd-time-main wd-time-end"${endIso ? ` datetime="${esc(endIso)}"` : ""}>${esc(endClock)}</time></span>`,
      };
    }

    return null;
  }
