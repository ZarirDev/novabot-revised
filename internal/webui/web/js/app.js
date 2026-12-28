// NovaBot WebUI — original interaction logic, connected to the Revised backend.
// Loaded as a single module; API paths use the Revised /api/* convention.

// ── shared helpers and router ──────────────────────────
const PAGES = ["dashboard", "music", "settings", "devices"];
let currentPage = "dashboard";

const $ = id => document.getElementById(id);

function fmtDuration(sec) {
  sec = Math.floor(sec);
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m ${s}s`;
  return `${s}s`;
}

function fmtTime(sec) {
  sec = Math.max(0, Math.floor(sec || 0));
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}:${String(s).padStart(2, "0")}`;
}

function sev(v) {
  if (v >= 90) return "bad";
  if (v >= 70) return "warn";
  return "";
}

function drawSpark(svg, data, max) {
  if (!svg) return;
  if (!data || data.length < 2) { svg.innerHTML = ""; return; }

  const W = 100, H = 100;
  const step = W / (data.length - 1);
  const scale = max > 0 ? H / max : 0;

  let line = "";
  let area = `M0,${H}`;
  for (let i = 0; i < data.length; i++) {
    const x = (i * step).toFixed(2);
    const y = (H - Math.min(data[i], max) * scale).toFixed(2);
    line += (i === 0 ? `M${x},${y}` : ` L${x},${y}`);
    area += ` L${x},${y}`;
  }
  area += ` L${W},${H} Z`;

  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.innerHTML = `<path class="fill" d="${area}"/><path class="line" d="${line}"/>`;
}

function renderRows(el, rows) {
  if (!el) return;
  if (!rows || rows.length === 0) {
    el.innerHTML = `<div class="list-row"><span class="k">no data</span></div>`;
    return;
  }
  el.innerHTML = rows.map(r =>
    `<div class="list-row">` +
      `<span class="k" title="${escapeHTML(r.k)}">${escapeHTML(r.k)}</span>` +
      `<span class="v ${r.cls || ""}">${escapeHTML(r.v)}</span>` +
    `</div>`
  ).join("");
}

function escapeHTML(s) {
  return String(s || "").replace(/[&<>"']/g, c => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[c]));
}

function showToast(msg) {
  const el = $("toast");
  if (!el) return;
  el.textContent = msg;
  el.classList.add("show");
  clearTimeout(showToast._t);
  showToast._t = setTimeout(() => el.classList.remove("show"), 2600);
}

// ── router ──────────────────────────────────────────────
function route() {
  const hash = location.hash.replace(/^#\/?/, "");
  const path = window.location.pathname.replace(/^\/+/, "");
  const initial = hash || (PAGES.includes(path) ? path : "") || "dashboard";
  const page = PAGES.includes(initial) ? initial : "dashboard";
  currentPage = page;

  PAGES.forEach(p => {
    const el = document.getElementById("page-" + p);
    if (el) el.classList.toggle("hidden", p !== page);
  });
  document.querySelectorAll(".nav-item[data-page]").forEach(el => {
    el.classList.toggle("active", el.dataset.page === page);
  });

  if (page === "dashboard") {
    pollStats();
  } else if (page === "music") {
    musicStatus();
  } else if (page === "settings") {
    loadSettings();
    loadQuality();
    loadVolume();
    loadDevices();
    loadLogging();
    pollAudioStatus();
  } else if (page === "devices") {
    wolLoad();
  }
}

// ── dashboard ───────────────────────────────────────────
async function pollStats() {
  let s;
  try {
    const r = await fetch("/api/stats", { cache: "no-store" });
    s = await r.json();
  } catch {
    return;
  }

  // CPU
  $("cpu-val").textContent = s.cpu_percent.toFixed(1);
  $("cpu-val").className = "value " + sev(s.cpu_percent);
  $("cpu-cores").textContent = `${s.cpu_cores} threads`;
  drawSpark($("cpu-spark"), s.cpu_history, 100);

  // Memory
  $("mem-val").textContent = s.mem_percent.toFixed(1);
  $("mem-val").className = "value " + sev(s.mem_percent);
  $("mem-meta").textContent = `${s.mem_used_mb} / ${s.mem_total_mb} MB`;
  drawSpark($("mem-spark"), s.mem_history, 100);

  // Load average — normalised against logical core count
  const ratio = s.load_ratio;
  $("load-val").textContent = s.load_avg_1.toFixed(2);
  $("load-val").className = "value " + (ratio > 1 ? "bad" : ratio > 0.7 ? "warn" : "");
  $("load-unit").textContent = `/ ${s.cpu_cores}`;
  $("load-meta").textContent =
    `${(ratio * 100).toFixed(0)}% · 5m ${s.load_avg_5.toFixed(2)} · 15m ${s.load_avg_15.toFixed(2)}`;
  drawSpark($("load-spark"), s.load_history, 2.0);

  // Temperature
  if (s.cpu_temp > 0) {
    $("temp-val").textContent = s.cpu_temp.toFixed(0);
    $("temp-val").className = "value " +
      (s.cpu_temp >= 85 ? "bad" : s.cpu_temp >= 70 ? "warn" : "");
  } else {
    $("temp-val").textContent = "—";
    $("temp-val").className = "value";
  }
  $("temp-meta").textContent = (s.temps || []).length
    ? `${s.temps.length} sensors` : "no sensors";

  const trows = (s.temps || []).slice(0, 6).map(t => ({
    k: t.key.replace(/^(coretemp|k10temp|cpu|acpitz)[_\-]?/i, "").replace(/_/g, " ") || t.key,
    v: `${t.temp.toFixed(0)}°C`,
    cls: t.temp >= 85 ? "bad" : t.temp >= 70 ? "warn" : "",
  }));
  renderRows($("temp-list"), trows);

  // Storage
  const root = s.disk_root || {};
  const rp = root.percent || 0;
  $("disk-val").textContent = rp.toFixed(1);
  $("disk-val").className = "value " + sev(rp);
  $("disk-meta").textContent = root.total_gb
    ? `${root.used_gb} / ${root.total_gb} GB` : "—";

  const drows = [];
  if (root.mount) {
    drows.push({ k: `${root.mount} (${root.fstype})`, v: `${rp.toFixed(0)}%`, cls: sev(rp) });
  }
  (s.disks || []).slice(0, 4).forEach(d => {
    drows.push({ k: `${d.mount} (${d.fstype})`, v: `${d.percent.toFixed(0)}%`, cls: sev(d.percent) });
  });
  renderRows($("disk-list"), drows);

  // Go runtime
  $("bot-val").textContent = s.goroutines;
  $("bot-heap").textContent = `${s.go_heap_mb} MB`;
  $("bot-uptime").textContent = fmtDuration(s.bot_uptime_seconds);

  // Header + footer
  $("host").textContent = s.hostname || "—";
  $("platform").textContent = s.platform || "—";

  $("foot-host").textContent = s.platform || "—";
  $("foot-up").textContent = `host up ${fmtDuration(s.uptime_seconds)}`;
  $("foot-go").textContent = `goroutines ${s.goroutines}`;
}

// ── mode (PC audio ↔ assistant) ─────────────────────────
async function pollMode() {
  try {
    const r = await fetch("/api/settings", { cache: "no-store" });
    const d = await r.json();
    // wake_chime.enabled maps to the original pc_audio_enabled toggle.
    const pcAudio = !!d["app.wake_chime.enabled"];
    const modeEl = $("mode");
    if (modeEl) {
      modeEl.textContent = pcAudio ? "PC_AUDIO" : "ASSISTANT";
      modeEl.setAttribute("data-mode", pcAudio ? "PC_AUDIO" : "ASSISTANT");
    }
    const side = $("side-mode");
    if (side) side.textContent = pcAudio ? "PC_AUDIO" : "ASSISTANT";
  } catch {
    // ignore
  }
}

// ── music ──────────────────────────────────────────────
let seeking = false;

async function musicStatus() {
  let s;
  try {
    const r = await fetch("/api/music/status", { cache: "no-store" });
    s = await r.json();
  } catch {
    return;
  }

  $("np-title").textContent = s.title || "nothing playing";
  $("np-artist").textContent = s.artist || (s.idle ? "—" : "youtube");

  const pos = s.position || 0;
  const dur = s.duration || 0;

  $("np-pos").textContent = fmtTime(pos);
  $("np-dur").textContent = fmtTime(dur);

  if (!seeking) {
    const seek = $("np-seek");
    seek.max = dur > 0 ? dur : 100;
    seek.value = pos;
  }

  $("icon-play").classList.toggle("hidden", !s.paused && !s.idle);
  $("icon-pause").classList.toggle("hidden", s.paused || s.idle);

  const vol = $("np-vol");
  if (document.activeElement !== vol) vol.value = s.volume || 0;
}

async function doSearch() {
  const q = $("search-input").value.trim();
  if (!q) return;

  const el = $("results");
  const t0 = performance.now();
  el.innerHTML = `<div class="empty">searching…</div>`;

  const ctrl = new AbortController();
  const timeout = setTimeout(() => ctrl.abort(), 50000);

  try {
    const r = await fetch(
      `/api/music/search?q=${encodeURIComponent(q)}`,
      { signal: ctrl.signal, cache: "no-store" }
    );
    clearTimeout(timeout);

    const elapsed = Math.round(performance.now() - t0);

    let data;
    const text = await r.text();
    try {
      data = text ? JSON.parse(text) : {};
    } catch (parseErr) {
      el.innerHTML = `<div class="empty">server sent invalid response (status ${r.status})</div>`;
      return;
    }

    if (!r.ok) {
      const msg = data.error || `HTTP ${r.status}`;
      el.innerHTML = `<div class="empty">search failed: ${escapeHTML(msg)}</div>`;
      return;
    }

    // Revised returns a bare array; original wraps in {tracks}. Normalize.
    const tracks = Array.isArray(data) ? data : (data.tracks || []);

    if (tracks.length === 0) {
      el.innerHTML = `<div class="empty">no results</div>`;
      return;
    }

    el.innerHTML = tracks.map((t, i) => `
      <div class="track" data-url="${encodeURIComponent(t.url || t.webpage_url || "")}">
        <span class="track-idx">${String(i + 1).padStart(2, "0")}</span>
        <div class="track-info">
          <div class="track-title">${escapeHTML(t.title)}</div>
          <div class="track-artist">${escapeHTML(t.artist || "")}</div>
        </div>
        <span class="track-dur">${fmtTime(t.duration)}</span>
        <button class="track-play" title="play">
          <svg viewBox="0 0 16 16"><path d="M4 2l9 6-9 6V2z" fill="currentColor"/></svg>
        </button>
      </div>
    `).join("");

    el.querySelectorAll(".track").forEach(node => {
      node.addEventListener("click", async () => {
        const url = decodeURIComponent(node.dataset.url);
        try {
          const res = await fetch("/api/music/play?url=" + encodeURIComponent(url), {
            method: "POST",
          });
          if (!res.ok) {
            console.error(`[music] play failed (${res.status}):`, await res.text());
          }
        } catch (err) {
          console.error("[music] play network error:", err);
        }
        musicStatus();
      });
    });
  } catch (err) {
    clearTimeout(timeout);
    if (err.name === "AbortError") {
      el.innerHTML = `<div class="empty">search timed out after 50s</div>`;
    } else {
      el.innerHTML = `<div class="empty">search error: ${escapeHTML(err.message || err)}</div>`;
    }
  }
}

// ── settings ───────────────────────────────────────────
let settingsCache = { pc_audio_enabled: false };
let qualityCache  = null;
let volumeCache   = 100;
let devicesCache  = { sinks: [], sources: [] };

async function loadSettings() {
  try {
    const r = await fetch("/api/settings", { cache: "no-store" });
    const d = await r.json();
    settingsCache = d;

    const toggle = $("toggle-pc-audio");
    if (toggle) toggle.checked = !!d["app.wake_chime.enabled"];
  } catch (err) {
    console.error("[settings] load failed:", err);
  }
}

async function saveSettings() {
  const enabled = $("toggle-pc-audio").checked;
  try {
    const r = await fetch("/api/settings", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ "app.wake_chime.enabled": enabled }),
    });
    const d = await r.json();
    const toggle = $("toggle-pc-audio");
    if (toggle) toggle.checked = !!d["app.wake_chime.enabled"];
  } catch (err) {
    console.error("[settings] save failed:", err);
    $("toggle-pc-audio").checked = !enabled;
  }
}

async function pollAudioStatus() {
  try {
    const r = await fetch("/api/settings", { cache: "no-store" });
    const d = await r.json();
    const pcAudio = !!d["app.wake_chime.enabled"];

    const dot = $("audio-status-dot");
    const text = $("audio-status-text");
    const detail = $("audio-status-detail");
    if (!dot || !text || !detail) return;

    if (!pcAudio) {
      dot.setAttribute("data-state", "idle");
      text.textContent = "not active";
      detail.textContent = "PC audio mode is off — wake-word listening active";
    } else {
      dot.setAttribute("data-state", "connected");
      text.textContent = "active";
      detail.textContent = "wake-word confirmation ping enabled";
    }
  } catch {
    return;
  }
}

async function loadQuality() {
  // Revised backend has no audio quality presets (no UDP PC_AUDIO stream).
  // The quality picker section is intentionally omitted from the UI;
  // this function exists for API-compat parity with the original.
  qualityCache = null;
  const el = $("quality-picker");
  if (el) el.innerHTML = `<div class="empty">quality presets not applicable — no PC_AUDIO stream</div>`;
}

async function loadVolume() {
  try {
    const r = await fetch("/api/audio/volume", { cache: "no-store" });
    const data = await r.json();
    volumeCache = data.percent ?? 100;
    updateVolumeUI();
  } catch { /* ignore */ }
}

function updateVolumeUI() {
  const slider = $("volume-slider");
  if (!slider) return;
  if (document.activeElement !== slider) slider.value = volumeCache;

  $("volume-pct").textContent = `${volumeCache}%`;
  const db = volumeCache <= 0
    ? "-∞"
    : (20 * Math.log10(volumeCache / 100)).toFixed(1);
  $("volume-db").textContent = `${db} dB`;
}

async function saveVolume(pct) {
  try {
    const r = await fetch("/api/audio/volume", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ percent: pct }),
    });
    const data = await r.json();
    volumeCache = data.percent ?? pct;
    updateVolumeUI();
  } catch (err) {
    console.error("[volume] save failed:", err);
  }
}

async function loadDevices() {
  try {
    const r = await fetch("/api/audio/devices", { cache: "no-store" });
    devicesCache = await r.json();
    renderDevices();
  } catch (err) {
    console.error("[devices] load failed:", err);
  }
}

function renderDevices() {
  renderDeviceSelect("device-sink",   devicesCache.sinks,   "sink");
  renderDeviceSelect("device-source", devicesCache.sources, "source");

  setDeviceHint("sink-hint",   devicesCache.sinks_error);
  setDeviceHint("source-hint", devicesCache.sources_error);
}

function setDeviceHint(id, errText) {
  const el = $(id);
  if (!el) return;
  if (errText) {
    el.textContent = errText;
    el.classList.add("error");
  } else {
    el.textContent = "";
    el.classList.remove("error");
  }
}

function renderDeviceSelect(id, devices, kind) {
  const sel = $(id);
  if (!sel || !devices) return;

  if (document.activeElement === sel) return;

  const newKey = devices.map(d => d.name).join("|");
  const newDefault = currentDefault(devices);
  if (sel.dataset.key === newKey && sel.dataset.default === newDefault) return;
  sel.dataset.key = newKey;
  sel.dataset.default = newDefault;

  sel.innerHTML = devices.length === 0
    ? `<option value="">no devices found</option>`
    : devices.map(d =>
        `<option value="${escapeHTML(d.name)}" ${d.is_default ? "selected" : ""}>` +
          `${escapeHTML(d.description || d.name)}` +
        `</option>`
      ).join("");

  sel.onchange = async () => {
    const name = sel.value;
    try {
      const r = await fetch("/api/audio/devices", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ kind, name }),
      });
      if (!r.ok) {
        console.error(`[devices] set ${kind} failed:`, await r.text());
      }
      await loadDevices();
    } catch (err) {
      console.error(`[devices] network error:`, err);
    }
  };
}

function currentDefault(devices) {
  const d = devices.find(x => x.is_default);
  return d ? d.name : "";
}

async function loadLogging() {
  try {
    const r = await fetch("/api/logging", { cache: "no-store" });
    const data = await r.json();
    const a = $("toggle-audio-stats");
    if (a) a.checked = !!data.audio_stats;
    const w = $("toggle-wakeword-log");
    if (w) w.checked = !!data.wakeword;
  } catch (err) {
    console.error("[logging] load failed:", err);
  }
}

async function saveLogging() {
  const payload = {
    audio_stats: $("toggle-audio-stats")?.checked,
    wakeword:    $("toggle-wakeword-log")?.checked,
  };
  try {
    const r = await fetch("/api/logging", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await r.json();
    const a = $("toggle-audio-stats");
    if (a) a.checked = !!data.audio_stats;
    const w = $("toggle-wakeword-log");
    if (w) w.checked = !!data.wakeword;
  } catch (err) {
    console.error("[logging] save failed:", err);
  }
}

// ── devices / WoL ──────────────────────────────────────
const wolState = {
  saved: [],
  found: [],
  editing: null,
};

let wolLastKey = "";
const wolSelection = {};

function wolWireButtons() {
  const scanBtn = document.getElementById("wol-scan");
  if (scanBtn && !scanBtn.dataset.wired) {
    scanBtn.dataset.wired = "1";
    scanBtn.addEventListener("click", () => wolScan());
  }
  const addBtn = document.getElementById("wol-add-btn");
  if (addBtn && !addBtn.dataset.wired) {
    addBtn.dataset.wired = "1";
    addBtn.addEventListener("click", () => wolAddManual());
  }
  const cancelBtn = document.getElementById("wol-cancel-btn");
  if (cancelBtn && !cancelBtn.dataset.wired) {
    cancelBtn.dataset.wired = "1";
    cancelBtn.addEventListener("click", () => wolCancelEdit());
  }
}

async function wolLoad() {
  wolWireButtons();
  await wolLoadSaved();
}

async function wolLoadSaved() {
  try {
    const r = await fetch("/api/wol/devices", { cache: "no-store" });
    if (!r.ok) return;
    const j = await r.json();
    // Backend returns a raw device array; original wrapped in {devices}.
    const newDevices = Array.isArray(j) ? j : (j.devices || []);
    const key = JSON.stringify(newDevices);
    if (key === wolLastKey) return;
    wolLastKey = key;
    wolState.saved = newDevices;
    wolRenderSaved();
  } catch (e) {
    console.error("[wol] load saved failed:", e);
  }
}

function wolRenderSaved() {
  const root = document.getElementById("wol-saved");
  if (!root) return;
  if (!wolState.saved.length) {
    root.innerHTML =
      '<div class="empty">no saved devices — scan or add one below</div>';
    return;
  }

  root.querySelectorAll(".wol-boot-select").forEach(sel => {
    if (sel.value) wolSelection[sel.dataset.mac] = sel.value;
  });

  root.innerHTML = wolState.saved.map(d => {
    const hasBoot = d.boot_entries && d.boot_entries.length > 0;
    const pending = d.pending_boot || null;

    const defaultOpt =
      `<option value="__default__" data-source="default">default (wake only)</option>`;
    const bootOpts = hasBoot
      ? defaultOpt + d.boot_entries.map(e =>
          `<option value="${escapeHTML(e.id)}" data-source="${escapeHTML(e.source)}">` +
            `${escapeHTML(e.source === "efi" ? "efi · " : "grub · ")}${escapeHTML(e.title)}` +
          `</option>`
        ).join("")
      : defaultOpt;

    const pendingBadge = pending
      ? `<div class="wol-pending">
           <span class="p-label">pending</span>
           <span class="p-what">${escapeHTML(pending.title || pending.id)}</span>
           <span class="p-src">${escapeHTML(pending.source)}</span>
           <button class="wol-cancel-pending" data-mac="${escapeHTML(d.mac)}" type="button">cancel</button>
         </div>`
      : "";

    return `
      <div class="wol-device">
        <div class="wol-device-info">
          <div class="name">${escapeHTML(d.name || d.ip || d.mac)}</div>
          <div class="meta">
            <span class="mac">${escapeHTML(d.mac)}</span>${d.ip ? ` · <span class="ip">${escapeHTML(d.ip)}</span>` : ""}
            ${hasBoot ? ` · <span class="boot-count">${d.boot_entries.length} boot entries</span>` : ""}
          </div>
        </div>
        <button class="wol-edit"   data-mac="${escapeHTML(d.mac)}" type="button">edit</button>
        <button class="wol-remove" data-mac="${escapeHTML(d.mac)}" type="button">remove</button>
        <div class="wol-boot">
          <label for="boot-${escapeHTML(d.mac)}">boot to</label>
          <select id="boot-${escapeHTML(d.mac)}" class="wol-boot-select" data-mac="${escapeHTML(d.mac)}">
            ${bootOpts}
          </select>
          <button class="wol-boot-go" data-mac="${escapeHTML(d.mac)}" type="button">go</button>
        </div>
        ${pendingBadge}
      </div>
    `;
  }).join("");

  root.querySelectorAll(".wol-boot-select").forEach(sel => {
    const prev = wolSelection[sel.dataset.mac];
    if (prev) {
      const opt = Array.from(sel.options).find(o => o.value === prev);
      if (opt) sel.value = prev;
    }
    sel.addEventListener("change", () => {
      wolSelection[sel.dataset.mac] = sel.value;
    });
  });

  root.querySelectorAll(".wol-edit").forEach(b => {
    b.addEventListener("click", () => wolStartEdit(b.dataset.mac));
  });
  root.querySelectorAll(".wol-remove").forEach(b => {
    b.addEventListener("click", () => wolRemove(b.dataset.mac));
  });
  root.querySelectorAll(".wol-boot-go").forEach(b => {
    b.addEventListener("click", () => {
      const mac = b.dataset.mac;
      const sel = root.querySelector(`.wol-boot-select[data-mac="${CSS.escape(mac)}"]`);
      if (!sel) return;
      const opt = sel.options[sel.selectedIndex];
      const source = opt.dataset.source || "efi";
      const id = sel.value === "__default__" ? "default" : sel.value;
      const title = opt.textContent.trim();
      wolBootNext(mac, id, source, title, b);
    });
  });
  root.querySelectorAll(".wol-cancel-pending").forEach(b => {
    b.addEventListener("click", () => wolCancelPending(b.dataset.mac, b));
  });
}

async function wolBootNext(mac, id, source, title, btn) {
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "…";
  try {
    const r = await fetch("/api/wol/boot/" + encodeURIComponent(mac), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id, source, title }),
    });
    const text = await r.text();
    if (!r.ok) throw new Error(text);
    let j = {};
    try { j = JSON.parse(text); } catch {}
    const label = j.mode === "wol-only" ? "woke"
                : j.mode === "wol"      ? "queued"
                : j.mode === "direct"   ? "sent"
                : "✓";
    btn.textContent = label;
    setTimeout(() => { btn.textContent = old; btn.disabled = false; }, 2000);
    wolLastKey = "";
    setTimeout(wolLoadSaved, 300);
  } catch (e) {
    console.error("[wol] boot failed:", e);
    alert("boot failed: " + e.message);
    btn.textContent = old;
    btn.disabled = false;
  }
}

async function wolCancelPending(mac, btn) {
  if (!confirm("cancel pending boot for " + mac + "?")) return;
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "…";
  try {
    const r = await fetch("/api/wol/boot/" + encodeURIComponent(mac), {
      method: "DELETE",
    });
    if (!r.ok) throw new Error(await r.text());
    wolLastKey = "";
    await wolLoadSaved();
  } catch (e) {
    alert("cancel failed: " + e.message);
    btn.disabled = false;
    btn.textContent = old;
  }
}

function wolRenderFound() {
  const root = document.getElementById("wol-found");
  if (!root) return;
  if (!wolState.found.length) {
    root.innerHTML = '<div class="empty">no scan results yet</div>';
    return;
  }
  root.innerHTML = wolState.found.map((d, i) => `
    <div class="wol-device" data-idx="${i}">
      <div class="wol-device-info">
        <div class="name">${escapeHTML(d.name || d.ip || d.mac)}</div>
        <div class="meta">
          <span class="mac">${escapeHTML(d.mac)}</span>${d.ip ? ` · <span class="ip">${escapeHTML(d.ip)}</span>` : ""}
        </div>
      </div>
      <button class="wol-save" data-idx="${i}" type="button">save</button>
    </div>
  `).join("");
  root.querySelectorAll(".wol-save").forEach(b => {
    b.addEventListener("click", () => wolSaveFound(parseInt(b.dataset.idx, 10), b));
  });
}

function wolStartEdit(mac) {
  const d = wolState.saved.find(x => x.mac.toLowerCase() === mac.toLowerCase());
  if (!d) return;
  wolState.editing = d.mac;
  document.getElementById("wol-add-name").value = d.name || "";
  document.getElementById("wol-add-mac").value  = d.mac;
  document.getElementById("wol-add-ip").value   = d.ip || "";
  const title = document.getElementById("wol-form-title");
  if (title) title.textContent = `editing ${d.name || d.mac}`;
  const saveBtn = document.getElementById("wol-add-btn");
  if (saveBtn) saveBtn.textContent = "update";
  const cancelBtn = document.getElementById("wol-cancel-btn");
  if (cancelBtn) cancelBtn.style.display = "";
  document.getElementById("wol-add-name")?.focus();
  document.querySelector("#page-devices .wol-add")?.scrollIntoView({
    behavior: "smooth", block: "center",
  });
}

function wolCancelEdit() {
  wolState.editing = null;
  document.getElementById("wol-add-name").value = "";
  document.getElementById("wol-add-mac").value  = "";
  document.getElementById("wol-add-ip").value   = "";
  const title = document.getElementById("wol-form-title");
  if (title) title.textContent = "add device manually";
  const saveBtn = document.getElementById("wol-add-btn");
  if (saveBtn) saveBtn.textContent = "save";
  const cancelBtn = document.getElementById("wol-cancel-btn");
  if (cancelBtn) cancelBtn.style.display = "none";
}

async function wolScan() {
  const btn = document.getElementById("wol-scan");
  if (!btn) return;
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "scanning…";
  const root = document.getElementById("wol-found");
  if (root) root.innerHTML = '<div class="empty">scanning the lan…</div>';
  try {
    const r = await fetch("/api/wol/scan", { method: "POST", cache: "no-store" });
    const text = await r.text();
    if (!r.ok) {
      alert(`scan failed (${r.status}): ${text.slice(0, 200)}`);
      return;
    }
    const j = JSON.parse(text);
    // Backend returns a raw device array; original wrapped in {devices}.
    wolState.found = Array.isArray(j) ? j : (j.devices || []);
    wolRenderFound();
  } catch (e) {
    alert("scan error: " + e.message);
  } finally {
    btn.disabled = false;
    btn.textContent = old;
  }
}

async function wolSaveFound(idx, btn) {
  const d = wolState.found[idx];
  if (!d) return;
  const old = btn.textContent;
  btn.disabled = true;
  btn.textContent = "saving…";
  try {
    const r = await fetch("/api/wol/add", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ name: d.name || d.ip || d.mac, mac: d.mac, ip: d.ip }),
    });
    if (!r.ok) throw new Error(await r.text());
    wolState.found.splice(idx, 1);
    wolRenderFound();
    wolLastKey = "";
    await wolLoadSaved();
  } catch (e) {
    alert("save failed: " + e.message);
    btn.disabled = false;
    btn.textContent = old;
  }
}

async function wolRemove(mac) {
  if (!confirm("remove " + mac + "?")) return;
  await fetch("/api/wol/devices/" + encodeURIComponent(mac), { method: "DELETE" });
  if (wolState.editing && wolState.editing.toLowerCase() === mac.toLowerCase()) {
    wolCancelEdit();
  }
  wolLastKey = "";
  await wolLoadSaved();
}

async function wolAddManual() {
  const nameEl = document.getElementById("wol-add-name");
  const macEl  = document.getElementById("wol-add-mac");
  const ipEl   = document.getElementById("wol-add-ip");
  const name = nameEl.value.trim();
  const mac  = macEl.value.trim();
  const ip   = ipEl.value.trim();
  if (!name || !mac) {
    alert("hostname and MAC are required");
    return;
  }
  if (wolState.editing && wolState.editing.toLowerCase() !== mac.toLowerCase()) {
    await fetch("/api/wol/devices/" + encodeURIComponent(wolState.editing), {
      method: "DELETE",
    });
  }
  const r = await fetch("/api/wol/add", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name, mac, ip }),
  });
  if (!r.ok) {
    alert("save failed: " + (await r.text()));
    return;
  }
  wolCancelEdit();
  wolLastKey = "";
  await wolLoadSaved();
}

// ── event wiring ───────────────────────────────────────

window.addEventListener("hashchange", route);
route();

// Dashboard stats poll (1.5s).
setInterval(() => {
  if (currentPage === "dashboard") pollStats();
}, 1500);

// Mode poll (1s) — keeps the PC_AUDIO / ASSISTANT pill in sync.
setInterval(() => {
  pollMode();
}, 1000);

// Music status poll (1s).
setInterval(() => {
  if (currentPage === "music") musicStatus();
}, 1000);

// Settings polling loop (3s).
setInterval(() => {
  if (currentPage !== "settings") return;
  loadSettings();
  loadVolume();
  loadDevices();
  loadLogging();
  pollAudioStatus();
}, 3000);

// Devices polling loop (3s) — pending boot badges.
setInterval(() => {
  if (currentPage === "devices") wolLoad();
}, 3000);

// Music page wiring.
$("search-input")?.addEventListener("keydown", e => {
  if (e.key === "Enter") doSearch();
});
$("search-btn")?.addEventListener("click", doSearch);

$("btn-play")?.addEventListener("click", async () => {
  await fetch("/api/music/pause", { method: "POST" });
  musicStatus();
});
$("btn-next")?.addEventListener("click", async () => {
  await fetch("/api/music/next", { method: "POST" });
  musicStatus();
});
$("btn-prev")?.addEventListener("click", async () => {
  await fetch("/api/music/prev", { method: "POST" });
  musicStatus();
});

const seek = $("np-seek");
seek?.addEventListener("pointerdown", () => { seeking = true; });
seek?.addEventListener("input", () => {
  $("np-pos").textContent = fmtTime(seek.value);
});
seek?.addEventListener("change", async () => {
  const pos = parseFloat(seek.value);
  seeking = false;
  await fetch("/api/music/seek", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ position: pos }),
  });
});

const vol = $("np-vol");
vol?.addEventListener("input", () => {
  fetch("/api/music/volume", {
    method: "POST",
    headers: { "content-type": "application/json" },
    body: JSON.stringify({ volume: parseFloat(vol.value) }),
  });
});

// Settings page wiring.
$("toggle-pc-audio")?.addEventListener("change", saveSettings);

$("volume-slider")?.addEventListener("input", e => {
  const pct = parseInt(e.target.value, 10);
  $("volume-pct").textContent = `${pct}%`;
  const db = pct <= 0 ? "-∞" : (20 * Math.log10(pct / 100)).toFixed(1);
  $("volume-db").textContent = `${db} dB`;
});

$("volume-slider")?.addEventListener("change", e => {
  saveVolume(parseInt(e.target.value, 10));
});

$("toggle-audio-stats")?.addEventListener("change", saveLogging);
$("toggle-wakeword-log")?.addEventListener("change", saveLogging);

// WoL page: wire buttons on load if already on devices page.
if (document.readyState === "loading") {
  document.addEventListener("DOMContentLoaded", () => {
    wolWireButtons();
    if (location.hash.startsWith("#/devices")) wolLoad();
  });
} else {
  wolWireButtons();
  if (location.hash.startsWith("#/devices")) wolLoad();
}
