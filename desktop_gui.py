#!/usr/bin/env python3
"""Cross-platform (Linux/Windows) desktop GUI for Phone Deal Watcher.

Uses a local web UI (no Qt dependency) so the packaged executable stays small.
Shares watcher.py core (config, scraping, filtering, alerts, SQLite storage).
"""

from __future__ import annotations

import json
import logging
import sys
import threading
import webbrowser
from datetime import datetime
from http import HTTPStatus
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, urlparse

import watcher

DATA_DIR = watcher.DATA_DIR
DEFAULT_CONFIG = watcher.DEFAULT_CONFIG


class LogBuffer(logging.Handler):
    def __init__(self, max_lines: int = 2000) -> None:
        super().__init__()
        self.max_lines = max_lines
        self.lines: list[str] = []
        self._lock = threading.Lock()
        self.setFormatter(logging.Formatter("%(asctime)s %(levelname)s %(message)s"))

    def emit(self, record: logging.LogRecord) -> None:
        line = self.format(record)
        with self._lock:
            self.lines.append(line)
            if len(self.lines) > self.max_lines:
                self.lines = self.lines[-self.max_lines :]

    def get_lines(self, after: int = 0) -> tuple[list[str], int]:
        with self._lock:
            total = len(self.lines)
            if after < 0:
                after = 0
            return self.lines[after:], total


class WatcherController:
    def __init__(self, config_path: Path, log_buffer: LogBuffer) -> None:
        self.config_path = config_path
        self.log_buffer = log_buffer
        self._lock = threading.Lock()
        self._thread: threading.Thread | None = None
        self._stop = threading.Event()
        self._wake = threading.Event()
        self._status = "Stopped"
        self._last_scan = "—"
        self._last_error = ""
        self._new_deals_last_scan = 0
        self._total_new_deals = 0

    def _running(self) -> bool:
        t = self._thread
        return t is not None and t.is_alive()

    def status(self) -> dict[str, Any]:
        with self._lock:
            return {
                "running": self._running(),
                "status": self._status,
                "last_scan": self._last_scan,
                "last_error": self._last_error,
                "new_deals_last_scan": self._new_deals_last_scan,
                "total_new_deals": self._total_new_deals,
                "config_path": str(self.config_path),
                "data_dir": str(DATA_DIR),
            }

    def start(self, *, login_mode: bool = False, once: bool = False) -> dict[str, Any]:
        with self._lock:
            if self._running():
                if once:
                    self._wake.set()
                    return {"ok": True, "message": "Watcher already running; requested a scan now."}
                return {"ok": False, "message": "Watcher is already running."}
            self._stop = threading.Event()
            self._wake = threading.Event()
            self._status = "Starting…"
            self._last_error = ""
            self._thread = threading.Thread(
                target=self._run,
                kwargs={"login_mode": login_mode, "once": once},
                daemon=True,
                name="deal-watcher",
            )
            self._thread.start()
        return {"ok": True, "message": "Started."}

    def stop(self) -> dict[str, Any]:
        with self._lock:
            if not self._running():
                self._status = "Stopped"
                return {"ok": True, "message": "Watcher is not running."}
            self._status = "Stopping…"
            self._stop.set()
            self._wake.set()
        return {"ok": True, "message": "Stop requested."}

    def scan_now(self) -> dict[str, Any]:
        with self._lock:
            if self._running():
                self._wake.set()
                return {"ok": True, "message": "Scan requested."}
        return self.start(once=True)

    def _set(self, **kwargs: Any) -> None:
        with self._lock:
            for k, v in kwargs.items():
                setattr(self, k, v)

    def _run(self, *, login_mode: bool, once: bool) -> None:
        lock_fh = None
        try:
            lock_path = DATA_DIR / ".watcher.lock"
            lock_fh = watcher.try_acquire_lock(lock_path)
            if lock_fh is None:
                msg = "Another watcher instance is already running (CLI or GUI). Stop it first."
                logging.error(msg)
                self._set(_status="Stopped", _last_error=msg)
                return
            self._set(_status="Running")
            first = True
            while not self._stop.is_set():
                try:
                    cfg = watcher.load_config(self.config_path)
                    w = cfg.get("watcher") or {}
                    db_path = DATA_DIR / str(w.get("db_path", "deals.db"))
                    conn = watcher.init_db(db_path)
                    try:
                        new_count = watcher.run_once(cfg, conn, login_mode=login_mode and first)
                    finally:
                        conn.close()
                    first = False
                    total = 0
                    with self._lock:
                        self._new_deals_last_scan = new_count
                        self._total_new_deals += new_count
                        total = self._total_new_deals
                    self._set(
                        _last_scan=f"{datetime.now().strftime('%Y-%m-%d %H:%M:%S')} | new: {new_count} | total new: {total}",
                        _status="Running" if not once else "Stopped",
                        _last_error="",
                    )
                    if once:
                        break
                    self._set(_status="Running (waiting for next scan)")
                    interval = max(1, int(w.get("interval_minutes", 7)))
                    jitter = max(0, int(w.get("jitter_seconds", 30)))
                    wait_s = interval * 60 + (jitter // 2)
                    self._wake.wait(timeout=wait_s)
                    self._wake.clear()
                except Exception as e:
                    logging.exception("Watcher error: %s", e)
                    self._set(_last_error=str(e), _status="Error (retrying in 30s)" if not once else "Error")
                    if once:
                        break
                    self._stop.wait(30)
            if not self._last_error:
                self._set(_status="Stopped")
        finally:
            watcher.release_lock(lock_fh)
            if not self._running():
                with self._lock:
                    if self._status not in ("Stopped", "Error"):
                        self._status = "Stopped"


def config_for_ui(cfg: dict[str, Any]) -> dict[str, Any]:
    loc = cfg.get("location") or {}
    price = cfg.get("price") or {}
    w = cfg.get("watcher") or {}
    alerts = cfg.get("alerts") or {}
    email = alerts.get("email") or {}
    great_lines = [f"{k}: {v}" for k, v in (cfg.get("great_deals") or {}).items()]
    age = w.get("max_age_days", 7)
    return {
        "search_urls": "\n".join(loc.get("search_urls") or []),
        "currency": str(cfg.get("currency", "ZMW")),
        "price_min": int(price.get("min", 500)),
        "price_max": int(price.get("max", 3500)),
        "max_age_days": "" if age is None else str(age),
        "skip_if_age_unknown": bool(w.get("skip_if_age_unknown", False)),
        "include_keywords": "\n".join(cfg.get("include_keywords") or []),
        "exclude_keywords": "\n".join(cfg.get("exclude_keywords") or []),
        "great_deals": "\n".join(great_lines),
        "interval_minutes": int(w.get("interval_minutes", 7)),
        "jitter_seconds": int(w.get("jitter_seconds", 30)),
        "max_listings_per_search": int(w.get("max_listings_per_search", 30)),
        "headless": bool(w.get("headless", True)),
        "desktop_alerts": bool(alerts.get("desktop", True)),
        "email_enabled": bool(email.get("enabled", False)),
        "smtp_host": str(email.get("smtp_host", "smtp.gmail.com")),
        "smtp_port": int(email.get("smtp_port", 587)),
        "smtp_user": str(email.get("smtp_user", "")),
        "smtp_password": str(email.get("smtp_password", "")),
        "from_addr": str(email.get("from_addr", "")),
        "to_addr": str(email.get("to_addr", "")),
    }


def ui_to_config(data: dict[str, Any], existing: dict[str, Any]) -> dict[str, Any]:
    cfg = dict(existing or {})

    def lines(v: Any) -> list[str]:
        return [ln.strip() for ln in str(v or "").splitlines() if ln.strip()]

    great_deals: dict[str, int] = {}
    for ln in lines(data.get("great_deals")):
        if ":" not in ln:
            continue
        k, v = ln.split(":", 1)
        try:
            great_deals[k.strip()] = int(v.strip())
        except ValueError:
            continue

    age_raw = str(data.get("max_age_days", "")).strip()
    max_age_days: float | None
    if age_raw == "" or age_raw.lower() in ("null", "none", "any"):
        max_age_days = None
    else:
        max_age_days = float(age_raw)

    cfg["location"] = {
        **(cfg.get("location") or {}),
        "city": (cfg.get("location") or {}).get("city", "Lusaka"),
        "search_urls": lines(data.get("search_urls")),
    }
    cfg["currency"] = str(data.get("currency") or "ZMW").strip()
    cfg["price"] = {
        "min": int(data.get("price_min") or 0),
        "max": int(data.get("price_max") or 0),
    }
    cfg["include_keywords"] = lines(data.get("include_keywords"))
    cfg["exclude_keywords"] = lines(data.get("exclude_keywords"))
    cfg["great_deals"] = great_deals
    cfg["alerts"] = {
        "desktop": bool(data.get("desktop_alerts")),
        "email": {
            "enabled": bool(data.get("email_enabled")),
            "smtp_host": str(data.get("smtp_host") or "").strip(),
            "smtp_port": int(data.get("smtp_port") or 587),
            "smtp_user": str(data.get("smtp_user") or "").strip(),
            "smtp_password": str(data.get("smtp_password") or ""),
            "from_addr": str(data.get("from_addr") or "").strip(),
            "to_addr": str(data.get("to_addr") or "").strip(),
        },
    }
    w = dict(cfg.get("watcher") or {})
    w.update(
        {
            "interval_minutes": int(data.get("interval_minutes") or 7),
            "jitter_seconds": int(data.get("jitter_seconds") or 0),
            "max_listings_per_search": int(data.get("max_listings_per_search") or 30),
            "headless": bool(data.get("headless")),
            "max_age_days": max_age_days,
            "skip_if_age_unknown": bool(data.get("skip_if_age_unknown")),
            "profile_dir": w.get("profile_dir", ".fb_profile"),
            "db_path": w.get("db_path", "deals.db"),
            "log_path": w.get("log_path", "watcher.log"),
        }
    )
    cfg["watcher"] = w
    return cfg


HTML = r"""<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Phone Deal Watcher</title>
  <style>
    :root { --bg:#f6f7fb; --card:#fff; --line:#d9deea; --text:#1f2937; --muted:#6b7280; --accent:#1f6feb; --good:#15803d; --bad:#b91c1c; --hot:#fff4cc; }
    * { box-sizing: border-box; }
    body { margin:0; font:14px/1.4 system-ui,-apple-system,Segoe UI,Roboto,sans-serif; background:var(--bg); color:var(--text); }
    header { padding:18px 22px; background:#fff; border-bottom:1px solid var(--line); position:sticky; top:0; z-index:2; }
    h1 { margin:0; font-size:22px; }
    .sub { color:var(--muted); margin-top:4px; }
    main { max-width:1280px; margin:0 auto; padding:18px; }
    .tabs { display:flex; gap:8px; margin-bottom:14px; flex-wrap:wrap; }
    .tab { border:1px solid var(--line); background:#fff; padding:9px 14px; border-radius:8px; cursor:pointer; }
    .tab.active { background:var(--accent); color:#fff; border-color:var(--accent); }
    .panel { display:none; }
    .panel.active { display:block; }
    .card { background:var(--card); border:1px solid var(--line); border-radius:12px; padding:16px; margin-bottom:14px; }
    .row { display:flex; gap:10px; flex-wrap:wrap; align-items:center; }
    .grid { display:grid; grid-template-columns:repeat(auto-fit,minmax(280px,1fr)); gap:14px; }
    label { display:block; font-weight:600; margin-bottom:5px; }
    input[type=text], input[type=number], input[type=password], textarea { width:100%; padding:9px 10px; border:1px solid #cfd6e4; border-radius:8px; font:inherit; background:#fff; }
    textarea { min-height:110px; resize:vertical; }
    .hint { color:var(--muted); font-size:12px; margin-top:4px; }
    button { border:1px solid #c9d3e6; background:#fff; padding:9px 14px; border-radius:8px; cursor:pointer; font:inherit; }
    button.primary { background:var(--accent); color:#fff; border-color:var(--accent); }
    button:disabled { opacity:.6; cursor:default; }
    .status { font-weight:700; }
    .ok { color:var(--good); } .err { color:var(--bad); }
    table { width:100%; border-collapse:collapse; font-size:13px; }
    th, td { padding:9px 8px; border-bottom:1px solid #e7eaf2; text-align:left; vertical-align:top; }
    th { position:sticky; top:0; background:#fafbfe; }
    tr.hot td { background:var(--hot); }
    .table-wrap { overflow:auto; max-height:62vh; border:1px solid var(--line); border-radius:10px; }
    a { color:var(--accent); }
    pre { white-space:pre-wrap; word-break:break-word; margin:0; max-height:62vh; overflow:auto; font:12px/1.45 ui-monospace,SFMono-Regular,Menlo,monospace; }
    .pill { display:inline-block; padding:2px 8px; border-radius:999px; background:#eef2ff; font-size:12px; }
    .check { display:flex; gap:8px; align-items:center; font-weight:500; margin:8px 0; }
    .check input { width:auto; }
  </style>
</head>
<body>
<header>
  <h1>Phone Deal Watcher</h1>
  <div class="sub">Facebook Marketplace deals (Lusaka) — local GUI. Keep this tab open while using it.</div>
</header>
<main>
  <div class="tabs">
    <button class="tab active" data-tab="dashboard">Dashboard</button>
    <button class="tab" data-tab="preferences">Preferences</button>
    <button class="tab" data-tab="deals">Deals</button>
    <button class="tab" data-tab="logs">Logs</button>
  </div>

  <section id="dashboard" class="panel active">
    <div class="card">
      <div class="row" style="margin-bottom:12px;">
        <button class="primary" onclick="apiPost('/api/start').then(showMsg)">Start 24/7 Watcher</button>
        <button onclick="apiPost('/api/scan').then(showMsg)">Scan Now</button>
        <button onclick="apiPost('/api/login').then(showMsg)">Facebook Login</button>
        <button onclick="apiPost('/api/stop').then(showMsg)">Stop</button>
        <button onclick="apiPost('/api/test-alert').then(showMsg)">Test Alert</button>
        <button onclick="refreshAll()">Refresh</button>
      </div>
      <div class="grid">
        <div><div class="hint">Watcher</div><div id="stStatus" class="status">—</div></div>
        <div><div class="hint">Last scan</div><div id="stLast">—</div></div>
        <div><div class="hint">Config file</div><div id="stConfig" class="hint">—</div></div>
        <div><div class="hint">Data folder</div><div id="stData" class="hint">—</div></div>
      </div>
      <p id="stError" class="err"></p>
      <p id="msg" class="hint"></p>
      <p class="hint">First time? Click <b>Facebook Login</b>, log in to Facebook in the browser window that opens, then wait ~2 minutes. Your session is saved locally in <code>.fb_profile/</code>.</p>
    </div>
  </section>

  <section id="preferences" class="panel">
    <div class="card">
      <div class="row" style="margin-bottom:12px;">
        <button class="primary" onclick="saveConfig()">Save Preferences</button>
        <button onclick="loadConfig()">Reload</button>
        <span id="saveMsg" class="hint"></span>
      </div>
      <div class="grid">
        <div>
          <label>Search URLs (one per line)</label>
          <textarea id="search_urls"></textarea>
        </div>
        <div>
          <label>Include keywords (one per line)</label>
          <textarea id="include_keywords"></textarea>
          <label style="margin-top:10px;">Exclude keywords (one per line)</label>
          <textarea id="exclude_keywords"></textarea>
        </div>
        <div>
          <label>Great deal caps (model: price per line)</label>
          <textarea id="great_deals"></textarea>
          <div class="hint">Example: <code>iphone 11: 2500</code></div>
        </div>
      </div>
      <div class="grid" style="margin-top:14px;">
        <div><label>Currency</label><input id="currency" type="text"></div>
        <div><label>Min price</label><input id="price_min" type="number"></div>
        <div><label>Max price</label><input id="price_max" type="number"></div>
        <div><label>Max listing age (days)</label><input id="max_age_days" type="text" placeholder="7 (blank = any age)"><div class="hint">1 = 24h, 7 = week, 30 = month, blank = any age.</div></div>
        <div><label>Poll interval (minutes)</label><input id="interval_minutes" type="number"></div>
        <div><label>Random jitter (seconds)</label><input id="jitter_seconds" type="number"></div>
        <div><label>Max listings per search</label><input id="max_listings_per_search" type="number"></div>
      </div>
      <div class="row" style="margin-top:10px;">
        <label class="check"><input id="headless" type="checkbox"> Run browser headless</label>
        <label class="check"><input id="skip_if_age_unknown" type="checkbox"> Skip listings whose age can't be read</label>
        <label class="check"><input id="desktop_alerts" type="checkbox"> Desktop popups/sound</label>
        <label class="check"><input id="email_enabled" type="checkbox"> Email alerts</label>
      </div>
      <div class="grid" style="margin-top:10px;">
        <div><label>SMTP host</label><input id="smtp_host" type="text"></div>
        <div><label>SMTP port</label><input id="smtp_port" type="number"></div>
        <div><label>Email user</label><input id="smtp_user" type="text"></div>
        <div><label>App password</label><input id="smtp_password" type="password"><div class="hint">Gmail needs an App Password (not your normal password).</div></div>
        <div><label>From address</label><input id="from_addr" type="text"></div>
        <div><label>To address</label><input id="to_addr" type="text"></div>
      </div>
    </div>
  </section>

  <section id="deals" class="panel">
    <div class="card">
      <div class="row" style="margin-bottom:10px;">
        <strong>Saved matching deals</strong>
        <span id="dealsCount" class="pill">0</span>
        <span style="flex:1"></span>
        <button onclick="loadDeals()">Refresh</button>
      </div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Hot</th><th>Title</th><th>Price</th><th>Age</th><th>Location</th><th>Matched</th><th>First seen</th><th>Link</th></tr></thead>
          <tbody id="dealsBody"></tbody>
        </table>
      </div>
    </div>
  </section>

  <section id="logs" class="panel">
    <div class="card">
      <div class="row" style="margin-bottom:10px;">
        <strong>Live log</strong>
        <span class="hint">(also saved to watcher.log)</span>
        <span style="flex:1"></span>
        <button onclick="loadLogs(true)">Refresh</button>
      </div>
      <pre id="logView"></pre>
    </div>
  </section>
</main>
<script>
const fields = ["search_urls","currency","price_min","price_max","max_age_days","skip_if_age_unknown","include_keywords","exclude_keywords","great_deals","interval_minutes","jitter_seconds","max_listings_per_search","headless","desktop_alerts","email_enabled","smtp_host","smtp_port","smtp_user","smtp_password","from_addr","to_addr"];
document.querySelectorAll('.tab').forEach(btn => btn.addEventListener('click', () => {
  document.querySelectorAll('.tab,.panel').forEach(el => el.classList.remove('active'));
  btn.classList.add('active'); document.getElementById(btn.dataset.tab).classList.add('active');
}));
function showMsg(r){ const el=document.getElementById('msg'); el.textContent = (r && (r.message||r.error)) || ''; el.className = (r && r.ok===false) ? 'err' : 'hint'; refreshStatus(); }
async function apiGet(url){ const r = await fetch(url); return await r.json(); }
async function apiPost(url, body){ const r = await fetch(url, {method:'POST', headers:{'Content-Type':'application/json'}, body: JSON.stringify(body||{})}); return await r.json(); }
function getVal(id){ const el=document.getElementById(id); return el.type==='checkbox' ? el.checked : el.value; }
function setVal(id, v){ const el=document.getElementById(id); if(el.type==='checkbox') el.checked = !!v; else el.value = v ?? ''; }
async function refreshStatus(){
  try { const s = await apiGet('/api/status');
    document.getElementById('stStatus').textContent = s.status + (s.running ? ' (running)' : '');
    document.getElementById('stStatus').className = 'status ' + (s.last_error ? 'err' : 'ok');
    document.getElementById('stLast').textContent = s.last_scan || '—';
    document.getElementById('stConfig').textContent = s.config_path || '';
    document.getElementById('stData').textContent = s.data_dir || '';
    document.getElementById('stError').textContent = s.last_error || '';
  } catch(e) { document.getElementById('stError').textContent = 'Could not reach local server.'; }
}
async function loadConfig(){ const cfg = await apiGet('/api/config'); fields.forEach(f => setVal(f, cfg[f])); }
async function saveConfig(){
  const body = {}; fields.forEach(f => body[f] = getVal(f));
  const r = await apiPost('/api/config', body);
  const el = document.getElementById('saveMsg'); el.textContent = r.ok ? 'Saved.' : (r.error || 'Save failed'); el.className = r.ok ? 'ok' : 'err';
}
function esc(s){ return String(s??'').replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;').replaceAll('"','&quot;'); }
async function loadDeals(){
  const rows = await apiGet('/api/deals');
  document.getElementById('dealsCount').textContent = rows.length;
  const body = document.getElementById('dealsBody');
  body.innerHTML = rows.map(r => `<tr class="${r.is_hot ? 'hot':''}">
    <td>${r.is_hot ? 'HOT' : ''}</td>
    <td title="${esc(r.reason||'')}">${esc(r.title)}</td>
    <td>${esc(r.price_text||'')}</td>
    <td>${esc(r.age_text||'')}</td>
    <td>${esc(r.location||'')}</td>
    <td>${esc(r.matched_model||'')}</td>
    <td>${esc(r.first_seen||'')}</td>
    <td>${r.url ? `<a href="${esc(r.url)}" target="_blank" rel="noreferrer">Open</a>` : ''}</td>
  </tr>`).join('');
}
let logCursor = 0;
async function loadLogs(reset){
  if(reset){ logCursor = 0; document.getElementById('logView').textContent=''; }
  const r = await apiGet('/api/logs?after=' + logCursor);
  if(r.lines && r.lines.length){ const el=document.getElementById('logView'); el.textContent += r.lines.join('\n') + '\n'; el.scrollTop = el.scrollHeight; }
  logCursor = r.next || logCursor;
}
async function refreshAll(){ await Promise.all([refreshStatus(), loadDeals(), loadLogs(false)]); }
loadConfig(); refreshAll();
setInterval(refreshStatus, 3000);
setInterval(() => loadDeals(), 15000);
setInterval(() => loadLogs(false), 3000);
</script>
</body>
</html>
"""


def make_handler(controller: WatcherController, config_path: Path):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, format: str, *args: Any) -> None:  # noqa: A003
            return

        def _send(self, status: int, body: bytes, content_type: str = "application/json; charset=utf-8") -> None:
            self.send_response(status)
            self.send_header("Content-Type", content_type)
            self.send_header("Content-Length", str(len(body)))
            self.send_header("Cache-Control", "no-store")
            self.end_headers()
            self.wfile.write(body)

        def _json(self, status: int, obj: Any) -> None:
            self._send(status, json.dumps(obj).encode("utf-8"))

        def _read_json(self) -> dict[str, Any]:
            length = int(self.headers.get("Content-Length", "0") or "0")
            raw = self.rfile.read(length) if length else b"{}"
            return json.loads(raw.decode("utf-8") or "{}")

        def do_GET(self) -> None:  # noqa: N802
            parsed = urlparse(self.path)
            path = parsed.path
            qs = parse_qs(parsed.query)
            try:
                if path == "/" or path == "/index.html":
                    return self._send(HTTPStatus.OK, HTML.encode("utf-8"), "text/html; charset=utf-8")
                if path == "/api/status":
                    return self._json(HTTPStatus.OK, controller.status())
                if path == "/api/config":
                    cfg = watcher.load_config(config_path)
                    return self._json(HTTPStatus.OK, config_for_ui(cfg))
                if path == "/api/deals":
                    cfg = watcher.load_config(config_path)
                    db_path = DATA_DIR / str((cfg.get("watcher") or {}).get("db_path", "deals.db"))
                    return self._json(HTTPStatus.OK, watcher.fetch_recent_listings(db_path, limit=500))
                if path == "/api/logs":
                    after = int((qs.get("after") or ["0"])[0] or 0)
                    lines, total = controller.log_buffer.get_lines(after=after)
                    return self._json(HTTPStatus.OK, {"lines": lines, "next": total})
                self._json(HTTPStatus.NOT_FOUND, {"ok": False, "error": "Not found"})
            except Exception as e:
                self._json(HTTPStatus.INTERNAL_SERVER_ERROR, {"ok": False, "error": str(e)})

        def do_POST(self) -> None:  # noqa: N802
            parsed = urlparse(self.path)
            path = parsed.path
            try:
                if path == "/api/config":
                    data = self._read_json()
                    existing = watcher.load_config(config_path) if config_path.exists() else {}
                    cfg = ui_to_config(data, existing)
                    watcher.save_config(config_path, cfg)
                    logging.info("Preferences saved via web GUI: %s", config_path)
                    return self._json(HTTPStatus.OK, {"ok": True, "message": "Preferences saved."})
                if path == "/api/start":
                    return self._json(HTTPStatus.OK, controller.start())
                if path == "/api/stop":
                    return self._json(HTTPStatus.OK, controller.stop())
                if path == "/api/scan":
                    return self._json(HTTPStatus.OK, controller.scan_now())
                if path == "/api/login":
                    return self._json(HTTPStatus.OK, controller.start(login_mode=True, once=True))
                if path == "/api/test-alert":
                    cfg = watcher.load_config(config_path)
                    sample = watcher.Listing(
                        listing_id="gui-test",
                        title="Test Phone Deal",
                        price_zmw=1234,
                        price_text="ZMW1,234",
                        location="Lusaka, Zambia",
                        url="https://www.facebook.com/marketplace/",
                        search_url="(test)",
                        matched_model="test",
                        is_hot=False,
                        reason="test alert",
                        age_text="Listed just now",
                        age_days=0.0,
                    )
                    ok = watcher.alert(cfg, sample)
                    return self._json(HTTPStatus.OK, {"ok": ok, "message": "Test alert sent." if ok else "Test alert failed (see Logs)."})
                self._json(HTTPStatus.NOT_FOUND, {"ok": False, "error": "Not found"})
            except Exception as e:
                logging.exception("API error: %s", e)
                self._json(HTTPStatus.INTERNAL_SERVER_ERROR, {"ok": False, "error": str(e)})

    return Handler


def setup_gui_logging(cfg_path: Path, log_buffer: LogBuffer) -> None:
    try:
        cfg = watcher.load_config(cfg_path) or {}
        log_path = DATA_DIR / str((cfg.get("watcher") or {}).get("log_path", "watcher.log"))
    except Exception:
        log_path = DATA_DIR / "watcher.log"
    watcher.setup_logging(log_path)
    root = logging.getLogger()
    if not any(isinstance(h, LogBuffer) for h in root.handlers):
        root.addHandler(log_buffer)


def run_gui(config_path: Path | None = None) -> int:
    cfg_path = Path(config_path).resolve() if config_path else watcher.ensure_default_config()
    log_buffer = LogBuffer()
    setup_gui_logging(cfg_path, log_buffer)
    controller = WatcherController(cfg_path, log_buffer)

    server = ThreadingHTTPServer(("127.0.0.1", 8765), make_handler(controller, cfg_path))
    url = "http://127.0.0.1:8765/"
    logging.info("Deal Watcher GUI running at %s", url)
    print(f"Deal Watcher GUI running at {url}")
    print("Keep this window open. Press Ctrl+C to quit.")
    threading.Timer(0.5, lambda: webbrowser.open(url)).start()
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        controller.stop()
        server.server_close()
    return 0


if __name__ == "__main__":
    raise SystemExit(run_gui(DEFAULT_CONFIG))
