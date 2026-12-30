package webterm

// pageHTML is the self-contained browser terminal page. xterm.js and
// xterm-addon-fit are loaded from jsDelivr; when the CDN is unreachable a
// visible fallback explains the failure and the page still shows its controls.
const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, maximum-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#0b0d14">
<title>Tash WebTerm</title>
<link rel="stylesheet" href="https://cdn.jsdelivr.net/npm/xterm@5.3.0/css/xterm.css">
<style>
  :root { color-scheme: dark; --bg:#0b0d14; --panel:#121622; --line:#252b3d; --text:#e6e9f2; --muted:#8b93a7; --accent:#59c2ff; --good:#5fd38d; --bad:#ff6b6b; }
  * { box-sizing: border-box; }
  html, body { height: 100%; margin: 0; background: var(--bg); color: var(--text); font-family: ui-sans-serif, system-ui, -apple-system, "Segoe UI", sans-serif; overscroll-behavior: none; }
  #app { display: flex; flex-direction: column; height: 100%; height: 100dvh; min-height: 0; }
  .topbar { display: flex; align-items: center; gap: 10px; padding: 8px 12px; padding-top: max(8px, env(safe-area-inset-top)); background: var(--panel); border-bottom: 1px solid var(--line); flex: 0 0 auto; }
  .brand { font-weight: 700; letter-spacing: .06em; color: var(--accent); font-size: 14px; }
  .host { color: var(--muted); font-size: 12px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; flex: 1 1 auto; min-width: 0; }
  .status { font-size: 12px; padding: 2px 8px; border-radius: 999px; border: 1px solid var(--line); color: var(--muted); white-space: nowrap; }
  .status.ok { color: var(--good); border-color: rgba(95,211,141,.45); }
  .status.err { color: var(--bad); border-color: rgba(255,107,107,.45); }
  .reconnect { background: transparent; border: 1px solid var(--line); color: var(--text); border-radius: 8px; min-height: 34px; padding: 0 10px; font-size: 12px; }
  #terminal-wrap { position: relative; flex: 1 1 auto; min-height: 0; padding: 6px 8px; overflow: hidden; }
  #terminal { width: 100%; height: 100%; }
  .xterm { height: 100%; }
  #fallback { position: absolute; inset: 8px; display: flex; flex-direction: column; justify-content: center; align-items: center; text-align: center; gap: 10px; padding: 20px; border: 1px dashed var(--line); border-radius: 12px; background: var(--panel); color: var(--text); }
  #fallback[hidden] { display: none; }
  #fallback h2 { margin: 0; color: var(--accent); font-size: 16px; }
  #fallback p { margin: 0; max-width: 34em; color: var(--muted); font-size: 13px; line-height: 1.5; }
  #fallback code { color: var(--text); background: #0b0d14; padding: 1px 5px; border-radius: 4px; }
  #keys { flex: 0 0 auto; display: flex; flex-wrap: wrap; gap: 6px; padding: 8px; padding-bottom: max(8px, env(safe-area-inset-bottom)); background: var(--panel); border-top: 1px solid var(--line); touch-action: manipulation; }
  #keys button { flex: 1 0 auto; min-width: 46px; min-height: 46px; padding: 0 10px; border-radius: 9px; border: 1px solid var(--line); background: #1a2030; color: var(--text); font-size: 13px; font-weight: 600; user-select: none; -webkit-user-select: none; touch-action: manipulation; }
  #keys button:active { background: #263049; }
  #keys button.toggle.active { background: var(--accent); color: #07111a; border-color: var(--accent); }
  #keys button.wide { flex: 1.6 0 auto; }
  @media (min-width: 720px) { #keys button { flex: 0 0 auto; min-width: 64px; } .host { font-size: 13px; } }
</style>
</head>
<body>
<div id="app">
  <div class="topbar">
    <span class="brand">TASH WEBTERM</span>
    <span class="host" id="hostlabel"></span>
    <span class="status" id="status">connecting</span>
    <button class="reconnect" id="reconnect" type="button">Reconnect</button>
  </div>
  <div id="terminal-wrap">
    <div id="terminal" aria-label="Terminal"></div>
    <div id="fallback" hidden>
      <h2>Terminal renderer unavailable</h2>
      <p>The xterm.js terminal renderer could not be loaded from the CDN. Check this device's internet connection (or that jsDelivr is reachable), then reload the page. The session token is still in the address bar URL or the session cookie.</p>
      <p>Required resources: <code>xterm.js</code> and <code>xterm-addon-fit.js</code> from cdn.jsdelivr.net.</p>
      <p id="fallback-detail"></p>
    </div>
  </div>
  <div id="keys" role="toolbar" aria-label="Touch keyboard controls">
    <button type="button" class="toggle" id="btn-ctrl" aria-pressed="false">Ctrl</button>
    <button type="button" class="toggle" id="btn-alt" aria-pressed="false">Alt</button>
    <button type="button" data-send="&#27;">Esc</button>
    <button type="button" data-send="&#9;">Tab</button>
    <button type="button" data-send="&#13;">Enter</button>
    <button type="button" data-send="&#127;">Bksp</button>
    <button type="button" data-send="&#27;[A" aria-label="Up">&#9650;</button>
    <button type="button" data-send="&#27;[B" aria-label="Down">&#9660;</button>
    <button type="button" data-send="&#27;[C" aria-label="Right">&#9654;</button>
    <button type="button" data-send="&#27;[D" aria-label="Left">&#9664;</button>
    <button type="button" class="wide" id="btn-paste">Paste</button>
  </div>
</div>
<script>
  var rendererFailed = false;
  function showFallback(detail) {
    var fb = document.getElementById('fallback');
    if (!fb) return;
    fb.hidden = false;
    var d = document.getElementById('fallback-detail');
    if (d && detail) d.textContent = detail;
  }
</script>
<script src="https://cdn.jsdelivr.net/npm/xterm@5.3.0/lib/xterm.js" onerror="rendererFailed = true"></script>
<script src="https://cdn.jsdelivr.net/npm/xterm-addon-fit@0.8.0/lib/xterm-addon-fit.js" onerror="rendererFailed = true"></script>
<noscript><div style="padding:16px;color:#ff6b6b">Tash WebTerm needs JavaScript enabled to render the terminal.</div></noscript>
<script>
(function () {
  'use strict';
  var term = null;
  var fitAddon = null;
  var ws = null;
  var ctrlSticky = false;
  var altSticky = false;
  var encoder = new TextEncoder();
  var hostLabel = document.getElementById('hostlabel');
  var statusEl = document.getElementById('status');
  var reconnectBtn = document.getElementById('reconnect');

  if (hostLabel) hostLabel.textContent = location.host;

  function setStatus(text, cls) {
    if (!statusEl) return;
    statusEl.textContent = text;
    statusEl.className = 'status' + (cls ? ' ' + cls : '');
  }

  function wsURL() {
    var u = new URL('/ws', location.href);
    var token = new URLSearchParams(location.search).get('token');
    if (token) u.searchParams.set('token', token);
    u.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    return u.toString();
  }

  function sendRaw(text) {
    if (!ws || ws.readyState !== 1) return;
    ws.send(encoder.encode(text));
  }

  function sendControl(obj) {
    if (!ws || ws.readyState !== 1) return;
    ws.send(JSON.stringify(obj));
  }

  function ctrlChar(ch) {
    var code = ch.charCodeAt(0);
    if (code >= 97 && code <= 122) return String.fromCharCode(code - 96);
    if (code >= 65 && code <= 90) return String.fromCharCode(code - 64);
    if (code === 32) return String.fromCharCode(0);
    if (code >= 64 && code <= 95) return String.fromCharCode(code - 64);
    if (code === 63) return String.fromCharCode(127);
    return ch;
  }

  function applySticky(data) {
    if (!data) return data;
    var out = data;
    if (ctrlSticky) {
      out = ctrlChar(out.charAt(0)) + out.slice(1);
      setSticky('ctrl', false);
    }
    if (altSticky) {
      out = '\u001b' + out;
      setSticky('alt', false);
    }
    return out;
  }

  function setSticky(which, on) {
    if (which === 'ctrl') {
      ctrlSticky = on;
      var b = document.getElementById('btn-ctrl');
      if (b) { b.classList.toggle('active', on); b.setAttribute('aria-pressed', on ? 'true' : 'false'); }
    } else if (which === 'alt') {
      altSticky = on;
      var a = document.getElementById('btn-alt');
      if (a) { a.classList.toggle('active', on); a.setAttribute('aria-pressed', on ? 'true' : 'false'); }
    }
  }

  function sendResize(cols, rows) {
    if (!cols || !rows) return;
    sendControl({ type: 'resize', cols: cols, rows: rows });
  }

  function fitNow() {
    if (!term || !fitAddon) return;
    try { fitAddon.fit(); } catch (e) {}
  }

  function connect() {
    if (ws && (ws.readyState === 0 || ws.readyState === 1)) return;
    setStatus('connecting', '');
    try {
      ws = new WebSocket(wsURL());
    } catch (e) {
      setStatus('error', 'err');
      return;
    }
    ws.binaryType = 'arraybuffer';
    ws.onopen = function () {
      setStatus('connected', 'ok');
      setTimeout(function () {
        fitNow();
        if (term) {
          sendResize(term.cols, term.rows);
          term.focus();
        }
      }, 30);
    };
    ws.onmessage = function (ev) {
      if (!term) return;
      if (ev.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(ev.data));
      } else if (ev.data instanceof Blob) {
        ev.data.arrayBuffer().then(function (buf) { term.write(new Uint8Array(buf)); });
      } else if (typeof ev.data === 'string') {
        term.write(ev.data);
      }
    };
    ws.onclose = function () {
      setStatus('disconnected', 'err');
    };
    ws.onerror = function () {
      setStatus('error', 'err');
    };
  }

  function pasteText() {
    function insert(text) {
      if (!text) return;
      sendRaw(text);
      if (term) term.focus();
    }
    if (navigator.clipboard && navigator.clipboard.readText) {
      navigator.clipboard.readText().then(insert).catch(function () {
        var text = window.prompt('Paste text to send to the terminal:');
        insert(text || '');
      });
    } else {
      var text = window.prompt('Paste text to send to the terminal:');
      insert(text || '');
    }
  }

  function wireButtons() {
    var ctrlBtn = document.getElementById('btn-ctrl');
    if (ctrlBtn) ctrlBtn.addEventListener('click', function () {
      setSticky('ctrl', !ctrlSticky);
      if (term) term.focus();
    });
    var altBtn = document.getElementById('btn-alt');
    if (altBtn) altBtn.addEventListener('click', function () {
      setSticky('alt', !altSticky);
      if (term) term.focus();
    });
    var pasteBtn = document.getElementById('btn-paste');
    if (pasteBtn) pasteBtn.addEventListener('click', pasteText);
    var buttons = document.querySelectorAll('#keys button[data-send]');
    for (var i = 0; i < buttons.length; i++) {
      (function (btn) {
        btn.addEventListener('mousedown', function (e) { e.preventDefault(); });
        btn.addEventListener('click', function () {
          sendRaw(btn.getAttribute('data-send') || '');
          if (term) term.focus();
        });
      })(buttons[i]);
    }
    if (reconnectBtn) reconnectBtn.addEventListener('click', function () {
      if (ws) { try { ws.close(); } catch (e) {} ws = null; }
      connect();
    });
  }

  function boot() {
    wireButtons();
    var haveXterm = !rendererFailed && typeof window.Terminal === 'function' && typeof window.FitAddon === 'object' && typeof window.FitAddon.FitAddon === 'function';
    if (!haveXterm) {
      setStatus('renderer unavailable', 'err');
      showFallback('xterm.js or xterm-addon-fit failed to load.');
      return;
    }
    term = new window.Terminal({
      cursorBlink: true,
      convertEol: false,
      scrollback: 5000,
      fontSize: 15,
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "DejaVu Sans Mono", monospace',
      theme: {
        background: '#0b0d14',
        foreground: '#e6e9f2',
        cursor: '#59c2ff',
        selectionBackground: '#2b3a55'
      }
    });
    fitAddon = new window.FitAddon.FitAddon();
    term.loadAddon(fitAddon);
    term.open(document.getElementById('terminal'));
    term.onData(function (data) {
      sendRaw(applySticky(data));
    });
    term.onResize(function (size) {
      sendResize(size.cols, size.rows);
    });

    var wrap = document.getElementById('terminal-wrap');
    if (wrap) {
      wrap.addEventListener('click', function () { if (term) term.focus(); });
      wrap.addEventListener('touchend', function () { if (term) term.focus(); }, { passive: true });
    }
    window.addEventListener('resize', function () { setTimeout(fitNow, 60); });
    window.addEventListener('orientationchange', function () { setTimeout(fitNow, 200); });
    if (window.visualViewport) {
      window.visualViewport.addEventListener('resize', function () { setTimeout(fitNow, 100); });
    }

    fitNow();
    connect();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
</script>
</body>
</html>
`
