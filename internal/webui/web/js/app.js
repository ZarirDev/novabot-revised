function showToast(msg) {
  const el = document.getElementById('toast');
  if (!el) return;
  el.textContent = msg;
  el.classList.add('show');
  clearTimeout(showToast._t);
  showToast._t = setTimeout(() => el.classList.remove('show'), 2600);
}

/* ---------- Theme ---------- */
function setTheme(dark) {
  if (dark) {
    document.documentElement.style.setProperty('--bg', '#0b0d12');
    document.documentElement.style.setProperty('--surface', '#111827');
    document.documentElement.style.setProperty('--border', '#1f2937');
    document.documentElement.style.setProperty('--text', '#f3f4f6');
    document.documentElement.style.setProperty('--text-soft', '#d1d5db');
    document.documentElement.style.setProperty('--muted', '#9ca3af');
  } else {
    document.documentElement.style.setProperty('--bg', '#ffffff');
    document.documentElement.style.setProperty('--surface', '#ffffff');
    document.documentElement.style.setProperty('--border', '#e5e7eb');
    document.documentElement.style.setProperty('--text', '#111827');
    document.documentElement.style.setProperty('--text-soft', '#374151');
    document.documentElement.style.setProperty('--muted', '#6b7280');
  }
}

const themeBtn = document.querySelector('.theme-toggle');
let dark = localStorage.getItem('novabot-theme') === '1';
setTheme(dark);
if (themeBtn) {
  themeBtn.textContent = dark ? '&#9729;' : '&#9728;';
  themeBtn.addEventListener('click', () => {
    dark = !dark;
    localStorage.setItem('novabot-theme', dark ? '1' : '0');
    setTheme(dark);
    themeBtn.textContent = dark ? '&#9729;' : '&#9728;';
  });
}

/* ---------- Routing ---------- */
function showPage(name) {
  document.querySelectorAll('nav a').forEach(a => {
    a.classList.toggle('active', a.dataset.page === name);
  });
  window.history.pushState(null, '', '/' + name);

  const frag = document.getElementById('content');
  const section = frag.querySelector('section.page');
  if (section) {
    document.querySelectorAll('section.page').forEach(s => s.classList.remove('active'));
    section.classList.add('active');
  }

  if (name === 'dashboard') refreshStatus();
  if (name === 'music') musicStatus();
  if (name === 'wol') wolList();
  if (name === 'settings') loadSettings();
  if (name === 'logs') { loadLogs(); startLogPoll(); }
  else stopLogPoll();
}
window.onpopstate = () => {
  const path = window.location.pathname.replace('/', '');
  const valid = ['dashboard', 'music', 'wol', 'settings', 'logs'];
  if (valid.includes(path)) {
    loadPage(path);
  }
};

async function loadPage(name) {
  const r = await fetch('/pages/' + name + '.html');
  const html = await r.text();
  const frag = document.getElementById('content');
  frag.innerHTML = html;
  showPage(name);
}

document.querySelectorAll('nav a').forEach(a => {
  a.addEventListener('click', (e) => {
    e.preventDefault();
    loadPage(a.dataset.page);
  });
});

(async () => {
  const path = window.location.pathname.replace('/', '');
  const valid = ['dashboard', 'music', 'wol', 'settings', 'logs'];
  if (valid.includes(path)) {
    await loadPage(path);
  } else {
    await loadPage('dashboard');
  }
})();

/* ---------- Tabs ---------- */
function openTab(evt, tabName) {
  document.querySelectorAll('.tabpanel').forEach(p => p.classList.remove('active'));
  document.querySelectorAll('.tab').forEach(t => t.classList.remove('active'));
  document.getElementById('s-' + tabName).classList.add('active');
  evt.currentTarget.classList.add('active');
}

/* ---------- Dashboard ---------- */
async function refreshStatus() {
  try {
    const r = await fetch('/api/status');
    const d = await r.json();
    const box = document.getElementById('d-body');
    if (!box) return;
    if (d && typeof d === 'object' && Object.keys(d).length) {
      box.innerHTML = '';
      Object.entries(d).forEach(([k, v]) => {
        const row = document.createElement('div');
        row.style.padding = '0.45rem 0';
        row.style.borderBottom = '1px solid var(--border)';
        row.style.fontSize = '0.88rem';
        const key = document.createElement('span');
        key.style.color = 'var(--muted)';
        key.style.marginRight = '0.75rem';
        key.textContent = k;
        const val = document.createElement('span');
        val.textContent = typeof v === 'object' ? JSON.stringify(v) : String(v);
        row.append(key, val);
        box.appendChild(row);
      });
    } else {
      box.textContent = 'No status available.';
    }
  } catch (e) {
    const box = document.getElementById('d-body');
    if (box) box.textContent = 'Error: ' + e;
  }
}

/* ---------- Music ---------- */
async function musicStatus() {
  try {
    const r = await fetch('/api/music/status');
    const d = await r.json();
    const np = document.getElementById('m-now');
    if (np) {
      np.textContent = d.error ? d.error : (d.title || (d.idle ? 'Idle' : 'Playing'));
    }
  } catch (e) {
    const np = document.getElementById('m-now');
    if (np) np.textContent = 'Unavailable';
  }
}
async function musicPause() { await fetch('/api/music/pause', { method: 'POST' }); musicStatus(); }
async function musicStop() { await fetch('/api/music/stop', { method: 'POST' }); musicStatus(); }
async function musicSearch() {
  const q = document.getElementById('m-q').value.trim();
  if (!q) return;
  const ul = document.getElementById('m-results');
  ul.innerHTML = '<li style="color:var(--muted);font-size:0.85rem">Searching&hellip;</li>';
  try {
    const r = await fetch('/api/music/search?q=' + encodeURIComponent(q));
    const tracks = await r.json();
    ul.innerHTML = '';
    if (!tracks || tracks.length === 0) {
      ul.innerHTML = '<li style="color:var(--muted);font-size:0.85rem">No results found.</li>';
      return;
    }
    tracks.forEach(t => {
      const li = document.createElement('li');
      const meta = document.createElement('span');
      meta.style.flex = '1';
      meta.style.fontSize = '0.85rem';
      meta.textContent = t.title + (t.artist ? ' — ' + t.artist : '');
      const btn = document.createElement('button');
      btn.className = 'button ghost';
      btn.textContent = 'Play';
      btn.onclick = async () => {
        const pr = await fetch('/api/music/play?url=' + encodeURIComponent(t.url));
        const txt = await pr.text();
        if (pr.ok) {
          showToast('Playing: ' + t.title);
        } else {
          showToast('Play failed: ' + txt);
        }
        musicStatus();
      };
      li.append(meta, btn);
      ul.appendChild(li);
    });
  } catch (e) {
    ul.innerHTML = '<li style="color:var(--muted);font-size:0.85rem">Search failed.</li>';
  }
}

/* ---------- WoL ---------- */
function renderWolRows(devs, allowRemove) {
  const tbody = document.querySelector('#w-devs tbody');
  if (!tbody) return;
  tbody.innerHTML = '';
  if (!devs || devs.length === 0) {
    tbody.innerHTML = '<tr><td colspan="4" style="color:var(--muted);font-size:0.85rem">No devices found.</td></tr>';
    return;
  }
  devs.forEach(d => {
    const tr = document.createElement('tr');
    tr.innerHTML =
      '<td style="font-size:0.85rem">' + (d.name || d.ip) + '</td>' +
      '<td style="font-size:0.85rem;font-family:ui-monospace,monospace">' + d.ip + '</td>' +
      '<td style="font-size:0.85rem;font-family:ui-monospace,monospace">' + d.mac + '</td>';
    const tdAct = document.createElement('td');
    const wakeBtn = document.createElement('button');
    wakeBtn.className = 'button ghost';
    wakeBtn.textContent = 'Wake';
    wakeBtn.onclick = () => wolWake(d.mac, d.ip);
    tdAct.appendChild(wakeBtn);
    if (allowRemove) {
      const remBtn = document.createElement('button');
      remBtn.className = 'button danger';
      remBtn.textContent = 'Remove';
      remBtn.onclick = () => wolRemove(d.mac);
      tdAct.appendChild(remBtn);
    }
    tr.appendChild(tdAct);
    tbody.appendChild(tr);
  });
}
async function wolList() {
  try {
    const r = await fetch('/api/wol/devices');
    const devs = await r.json();
    renderWolRows(devs, true);
  } catch (e) { renderWolRows([], true); }
}
async function wolScan() {
  const btn = document.querySelector('button[onclick="wolScan()"]');
  if (btn) btn.disabled = true;
  const tbody = document.querySelector('#w-devs tbody');
  if (tbody) tbody.innerHTML = '<tr><td colspan="4" style="color:var(--muted);font-size:0.85rem">Scanning LAN (up to 20s)&hellip;</td></tr>';
  try {
    const r = await fetch('/api/wol/scan');
    const devs = await r.json();
    renderWolRows(devs, false);
    showToast('LAN scan complete');
  } finally {
    if (btn) btn.disabled = false;
  }
}
async function wolWake(mac, ip) {
  await fetch('/api/wol/wake?mac=' + encodeURIComponent(mac) + '&ip=' + encodeURIComponent(ip));
  showToast('Magic packet sent to ' + mac);
}
async function wolAdd() {
  const d = {
    name: document.getElementById('w-name').value.trim(),
    ip: document.getElementById('w-ip').value.trim(),
    mac: document.getElementById('w-mac').value.trim(),
  };
  await fetch('/api/wol/add', { method: 'POST', body: JSON.stringify(d) });
  document.getElementById('w-name').value = '';
  document.getElementById('w-ip').value = '';
  document.getElementById('w-mac').value = '';
  showToast('Device added');
  wolList();
}
async function wolRemove(mac) {
  await fetch('/api/wol/remove?mac=' + encodeURIComponent(mac), { method: 'POST' });
  showToast('Device removed');
  wolList();
}

/* ---------- Settings ---------- */
async function loadSettings() {
  try {
    const r = await fetch('/api/settings');
    const d = await r.json();
    for (const [key, val] of Object.entries(d)) {
      const el = document.querySelector('[data-key="' + key + '"]');
      if (el) el.value = val;
    }
  } catch (e) {
    showToast('Failed to load settings');
  }
}
async function saveSettings() {
  const body = {};
  document.querySelectorAll('[data-key]').forEach(el => {
    body[el.getAttribute('data-key')] = el.value;
  });
  try {
    await fetch('/api/settings', { method: 'POST', body: JSON.stringify(body) });
    document.getElementById('s-status').textContent = 'saved';
    setTimeout(() => { document.getElementById('s-status').textContent = ''; }, 2000);
  } catch (e) {
    document.getElementById('s-status').textContent = 'save failed';
  }
}

/* ---------- Logs ---------- */
let logPollTimer = null;
function startLogPoll() {
  stopLogPoll();
  logPollTimer = setInterval(loadLogs, 3000);
}
function stopLogPoll() {
  if (logPollTimer) { clearInterval(logPollTimer); logPollTimer = null; }
}
async function loadLogs() {
  try {
    const r = await fetch('/api/logs?n=200');
    const d = await r.json();
    const box = document.getElementById('l-body');
    if (box) box.textContent = (d.lines || []).join('\n');
    if (box) box.scrollTop = box.scrollHeight;
  } catch (e) {
    const box = document.getElementById('l-body');
    if (box) box.textContent = 'Error loading logs: ' + e;
  }
}
function showExportModal() {
  const m = document.createElement('div');
  m.style.cssText = 'position:fixed;inset:0;background:rgba(0,0,0,0.35);display:flex;align-items:center;justify-content:center;z-index:1000';
  m.innerHTML = '<div style="background:var(--surface);border:1px solid var(--border);border-radius:var(--radius);padding:1.25rem;min-width:300px;box-shadow:var(--shadow)">' +
    '<h3 style="font-size:1rem;margin-bottom:0.5rem">Export logs</h3>' +
    '<p style="font-size:0.85rem;color:var(--muted);margin-bottom:1rem">How many of the last lines?</p>' +
    '<input id="exp-n" type="number" value="100" style="padding:0.45rem;border:1px solid var(--border);border-radius:var(--radius);font-size:0.85rem;width:90px">' +
    '<br><br>' +
    '<button class="button primary" onclick="doExport()">Export</button> ' +
    '<button class="button ghost" onclick="this.closest(\'div\').parentElement.remove()">Cancel</button>' +
    '</div>';
  document.body.appendChild(m);
}
async function doExport() {
  const n = document.getElementById('exp-n').value;
  const r = await fetch('/api/logs?n=' + n);
  const d = await r.json();
  const blob = new Blob([(d.lines || []).join('\n')], { type: 'text/plain' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url; a.download = 'novabot.log'; a.click();
  URL.revokeObjectURL(url);
  document.querySelector('div[style*="position:fixed"]').remove();
}