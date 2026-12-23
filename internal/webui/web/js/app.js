async function loadPartial(id, url) {
  const r = await fetch(url);
  document.getElementById(id).innerHTML = await r.text();
}

async function loadPage(name) {
  const r = await fetch('/pages/' + name + '.html');
  document.getElementById('content').innerHTML = await r.text();
  if (name === 'status') refreshStatus();
  if (name === 'config') refreshConfig();
}

async function refreshStatus() {
  try {
    const r = await fetch('/api/status');
    const d = await r.json();
    document.getElementById('status-box').textContent = JSON.stringify(d, null, 2);
  } catch (e) {
    document.getElementById('status-box').textContent = 'Error: ' + e;
  }
}

async function refreshConfig() {
  try {
    const r = await fetch('/api/config');
    const d = await r.json();
    document.getElementById('config-box').textContent = JSON.stringify(d, null, 2);
  } catch (e) {
    document.getElementById('config-box').textContent = 'Error: ' + e;
  }
}

async function sendCommand() {
  const text = document.getElementById('cmd-input').value;
  const r = await fetch('/api/command', { method: 'POST', body: text });
  const d = await r.text();
  document.getElementById('cmd-result').textContent = d;
}

document.querySelectorAll('nav button').forEach(b => {
  b.addEventListener('click', () => loadPage(b.dataset.page));
});

(async () => {
  await loadPartial('header', '/pages/header.html');
  await loadPartial('footer', '/pages/footer.html');
  await loadPage('status');
})();