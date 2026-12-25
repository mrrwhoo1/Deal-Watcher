#!/usr/bin/env python3
"""Cross-platform (Linux/Windows) desktop GUI for Phone Deal Watcher.

Shares the watcher.py core (config, scraping, filtering, alerts, SQLite storage)
and adds a Qt/PySide6 interface for settings, controls, deals, and logs.
"""

from __future__ import annotations

import logging
import sys
import threading
import webbrowser
from datetime import datetime
from pathlib import Path
from typing import Any

from PySide6.QtCore import QObject, Qt, QThread, QTimer, QUrl, Signal, Slot
from PySide6.QtGui import QAction, QColor, QDesktopServices, QFont
from PySide6.QtWidgets import (
    QApplication,
    QCheckBox,
    QFormLayout,
    QGroupBox,
    QHBoxLayout,
    QHeaderView,
    QLabel,
    QLineEdit,
    QMainWindow,
    QMessageBox,
    QPlainTextEdit,
    QPushButton,
    QScrollArea,
    QSpinBox,
    QDoubleSpinBox,
    QTabWidget,
    QTableWidget,
    QTableWidgetItem,
    QVBoxLayout,
    QWidget,
)

import watcher

DATA_DIR = watcher.DATA_DIR
RESOURCE_DIR = watcher.RESOURCE_DIR
DEFAULT_CONFIG = watcher.DEFAULT_CONFIG


class LogBridge(QObject):
    message = Signal(str)


log_bridge = LogBridge()


class QtLogHandler(logging.Handler):
    """Forward log records to the GUI log pane via a Qt signal."""

    def __init__(self) -> None:
        super().__init__()
        self.setFormatter(logging.Formatter("%(asctime)s %(levelname)s %(message)s"))

    def emit(self, record: logging.LogRecord) -> None:
        try:
            log_bridge.message.emit(self.format(record))
        except Exception:
            pass


class WatcherWorker(QThread):
    """Runs the watcher loop (or a one-shot scan/login) off the UI thread."""

    status = Signal(str)
    finished_info = Signal(int, str)
    error = Signal(str)

    def __init__(
        self,
        config_path: Path,
        *,
        loop: bool = True,
        login_mode: bool = False,
        max_age_override: float | None = None,
        parent: QObject | None = None,
    ) -> None:
        super().__init__(parent)
        self.config_path = config_path
        self.loop = loop
        self.login_mode = login_mode
        self.max_age_override = max_age_override
        self._stop = threading.Event()
        self._wake = threading.Event()

    def request_stop(self) -> None:
        self._stop.set()
        self._wake.set()

    def request_scan_now(self) -> None:
        self._wake.set()

    def run(self) -> None:
        lock_fh = None
        try:
            lock_path = DATA_DIR / ".watcher.lock"
            lock_fh = watcher.try_acquire_lock(lock_path)
            if lock_fh is None:
                self.error.emit(
                    "Another watcher instance is already running (CLI or GUI). "
                    "Stop it first or wait for it to finish."
                )
                return
            self.status.emit("Running")
            total_new = 0
            while not self._stop.is_set():
                try:
                    cfg = watcher.load_config(self.config_path)
                    if self.max_age_override is not None:
                        cfg.setdefault("watcher", {})
                        cfg["watcher"]["max_age_days"] = self.max_age_override
                    w = cfg.get("watcher") or {}
                    db_path = DATA_DIR / str(w.get("db_path", "deals.db"))
                    conn = watcher.init_db(db_path)
                    try:
                        new_count = watcher.run_once(
                            cfg,
                            conn,
                            login_mode=self.login_mode and total_new == 0,
                        )
                    finally:
                        conn.close()
                    total_new += new_count
                    self.finished_info.emit(
                        new_count,
                        f"Last scan: {datetime.now().strftime('%H:%M:%S')} | "
                        f"new deals this run: {new_count}",
                    )
                    if not self.loop:
                        break
                    self.status.emit("Running (waiting for next scan)")
                    interval = max(1, int(w.get("interval_minutes", 7)))
                    jitter = max(0, int(w.get("jitter_seconds", 30)))
                    wait_s = interval * 60 + (jitter // 2)
                    self._wake.wait(timeout=wait_s)
                    self._wake.clear()
                except Exception as e:
                    logging.exception("GUI worker error: %s", e)
                    self.error.emit(f"Scan failed: {e}")
                    if not self.loop:
                        break
                    self._stop.wait(30)
            self.status.emit("Stopped")
            self.finished_info.emit(total_new, f"Stopped. Total new deals: {total_new}")
        finally:
            watcher.release_lock(lock_fh)


class AlertTestWorker(QThread):
    done = Signal(bool, str)

    def __init__(self, config_path: Path, parent: QObject | None = None) -> None:
        super().__init__(parent)
        self.config_path = config_path

    def run(self) -> None:
        try:
            cfg = watcher.load_config(self.config_path)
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
            self.done.emit(
                ok,
                "Test alert sent (check your desktop/email)."
                if ok
                else "Test alert failed — see the Logs tab.",
            )
        except Exception as e:
            self.done.emit(False, f"Test alert failed: {e}")


class MainWindow(QMainWindow):
    def __init__(self, config_path: Path) -> None:
        super().__init__()
        self.config_path = config_path
        self.worker: WatcherWorker | None = None
        self.alert_worker: AlertTestWorker | None = None

        self.setWindowTitle("Phone Deal Watcher")
        self.resize(1080, 760)
        self.setMinimumSize(820, 560)

        self.tabs = QTabWidget()
        self.setCentralWidget(self.tabs)
        self.dashboard_tab = self._build_dashboard()
        self.prefs_tab = self._build_preferences()
        self.deals_tab = self._build_deals()
        self.logs_tab = self._build_logs()
        self.tabs.addTab(self.dashboard_tab, "Dashboard")
        self.tabs.addTab(self.prefs_tab, "Preferences")
        self.tabs.addTab(self.deals_tab, "Deals")
        self.tabs.addTab(self.logs_tab, "Logs")

        self.status_bar = self.statusBar()
        self._build_menus()
        self._load_config_to_form()

        self.log_handler = QtLogHandler()
        logging.getLogger().addHandler(self.log_handler)
        log_bridge.message.connect(self.append_log)

        self.refresh_timer = QTimer(self)
        self.refresh_timer.timeout.connect(self.refresh_deals)
        self.refresh_timer.start(15000)

        self.refresh_deals()
        self.status_bar.showMessage(f"Config: {self.config_path}")
        self._update_controls()

    # ---------------- Tabs ----------------

    def _build_dashboard(self) -> QWidget:
        page = QWidget()
        layout = QVBoxLayout(page)

        header = QLabel("Phone Deal Watcher — Facebook Marketplace (Lusaka)")
        header.setFont(QFont("", 15, QFont.Bold))
        layout.addWidget(header)

        controls = QGroupBox("Controls")
        row = QHBoxLayout(controls)
        self.start_btn = QPushButton("Start 24/7 Watcher")
        self.stop_btn = QPushButton("Stop")
        self.scan_btn = QPushButton("Scan Now")
        self.login_btn = QPushButton("Facebook Login")
        self.test_alert_btn = QPushButton("Test Alert")
        for b in (self.start_btn, self.stop_btn, self.scan_btn, self.login_btn, self.test_alert_btn):
            row.addWidget(b)
        row.addStretch()
        layout.addWidget(controls)

        self.start_btn.clicked.connect(self.start_watcher)
        self.stop_btn.clicked.connect(self.stop_watcher)
        self.scan_btn.clicked.connect(self.scan_now)
        self.login_btn.clicked.connect(self.facebook_login)
        self.test_alert_btn.clicked.connect(self.test_alert)

        status_box = QGroupBox("Status")
        form = QFormLayout(status_box)
        self.state_label = QLabel("Stopped")
        self.last_scan_label = QLabel("—")
        self.config_label = QLabel(str(self.config_path))
        form.addRow("Watcher:", self.state_label)
        form.addRow("Last scan:", self.last_scan_label)
        form.addRow("Config file:", self.config_label)
        layout.addWidget(status_box)

        tip = QLabel(
            "First time? Click 'Facebook Login', log in to Facebook in the browser window "
            "that opens, then wait for it to finish (about 2 minutes). "
            "Your session is saved locally in .fb_profile/."
        )
        tip.setWordWrap(True)
        layout.addWidget(tip)

        hint = QLabel(
            "Tip: change Preferences and click Save — the watcher picks up the new settings "
            "on its next scan without restarting."
        )
        hint.setWordWrap(True)
        layout.addWidget(hint)
        layout.addStretch()
        return page

    def _build_preferences(self) -> QWidget:
        outer = QWidget()
        outer_layout = QVBoxLayout(outer)
        scroll = QScrollArea()
        scroll.setWidgetResizable(True)
        inner = QWidget()
        form = QFormLayout(inner)
        scroll.setWidget(inner)
        outer_layout.addWidget(scroll)

        # Search / targets
        self.search_urls = QPlainTextEdit()
        self.search_urls.setFixedHeight(110)
        form.addRow("Search URLs\n(one per line)", self.search_urls)

        self.currency = QLineEdit()
        form.addRow("Currency", self.currency)

        self.price_min = QSpinBox()
        self.price_min.setRange(0, 10_000_000)
        self.price_max = QSpinBox()
        self.price_max.setRange(0, 10_000_000)
        price_row = QWidget()
        pr = QHBoxLayout(price_row)
        pr.setContentsMargins(0, 0, 0, 0)
        pr.addWidget(QLabel("Min:"))
        pr.addWidget(self.price_min)
        pr.addWidget(QLabel("Max:"))
        pr.addWidget(self.price_max)
        form.addRow("Price range (ZMW)", price_row)

        self.max_age_days = QDoubleSpinBox()
        self.max_age_days.setRange(-1, 3650)
        self.max_age_days.setDecimals(1)
        self.max_age_days.setSpecialValueText("Any age (disabled)")
        form.addRow("Max listing age (days)", self.max_age_days)
        self.skip_unknown_age = QCheckBox("Skip listings whose age can't be read")
        form.addRow("", self.skip_unknown_age)

        self.include_keywords = QPlainTextEdit()
        self.include_keywords.setFixedHeight(120)
        form.addRow("Include keywords\n(one per line)", self.include_keywords)
        self.exclude_keywords = QPlainTextEdit()
        self.exclude_keywords.setFixedHeight(120)
        form.addRow("Exclude keywords\n(one per line)", self.exclude_keywords)
        self.great_deals = QPlainTextEdit()
        self.great_deals.setFixedHeight(140)
        form.addRow('Great deal caps\n(model: price per line)', self.great_deals)

        # Watcher timing
        self.interval_minutes = QSpinBox()
        self.interval_minutes.setRange(1, 1440)
        form.addRow("Poll interval (minutes)", self.interval_minutes)
        self.jitter_seconds = QSpinBox()
        self.jitter_seconds.setRange(0, 600)
        form.addRow("Random jitter (seconds)", self.jitter_seconds)
        self.max_listings = QSpinBox()
        self.max_listings.setRange(1, 200)
        form.addRow("Max listings per search", self.max_listings)
        self.headless = QCheckBox("Run browser headless (no visible window)")
        form.addRow("", self.headless)

        # Alerts
        self.desktop_alerts = QCheckBox("Desktop popups / sound")
        form.addRow("Alerts", self.desktop_alerts)
        self.email_enabled = QCheckBox("Email alerts")
        form.addRow("", self.email_enabled)
        self.smtp_host = QLineEdit()
        form.addRow("SMTP host", self.smtp_host)
        self.smtp_port = QSpinBox()
        self.smtp_port.setRange(1, 65535)
        form.addRow("SMTP port", self.smtp_port)
        self.smtp_user = QLineEdit()
        form.addRow("Email user", self.smtp_user)
        self.smtp_password = QLineEdit()
        self.smtp_password.setEchoMode(QLineEdit.Password)
        form.addRow("App password", self.smtp_password)
        self.from_addr = QLineEdit()
        form.addRow("From address", self.from_addr)
        self.to_addr = QLineEdit()
        form.addRow("To address", self.to_addr)

        buttons = QWidget()
        bl = QHBoxLayout(buttons)
        self.save_btn = QPushButton("Save Preferences")
        self.reload_btn = QPushButton("Reload From Disk")
        self.open_config_btn = QPushButton("Open Config Folder")
        bl.addWidget(self.save_btn)
        bl.addWidget(self.reload_btn)
        bl.addWidget(self.open_config_btn)
        bl.addStretch()
        outer_layout.addWidget(buttons)

        self.save_btn.clicked.connect(self.save_preferences)
        self.reload_btn.clicked.connect(self._load_config_to_form)
        self.open_config_btn.clicked.connect(self.open_config_folder)
        return outer

    def _build_deals(self) -> QWidget:
        page = QWidget()
        layout = QVBoxLayout(page)
        bar = QHBoxLayout()
        bar.addWidget(QLabel("Saved matching deals:"))
        bar.addStretch()
        refresh_btn = QPushButton("Refresh")
        open_btn = QPushButton("Open Selected Link")
        bar.addWidget(refresh_btn)
        bar.addWidget(open_btn)
        layout.addLayout(bar)

        self.deals_table = QTableWidget(0, 8)
        self.deals_table.setHorizontalHeaderLabels(
            ["Hot", "Title", "Price", "Age", "Location", "Matched", "First seen", "Notified"]
        )
        self.deals_table.horizontalHeader().setSectionResizeMode(1, QHeaderView.Stretch)
        self.deals_table.setEditTriggers(QTableWidget.NoEditTriggers)
        self.deals_table.setSelectionBehavior(QTableWidget.SelectRows)
        self.deals_table.doubleClicked.connect(self.open_selected_deal)
        layout.addWidget(self.deals_table)
        refresh_btn.clicked.connect(self.refresh_deals)
        open_btn.clicked.connect(self.open_selected_deal)
        return page

    def _build_logs(self) -> QWidget:
        page = QWidget()
        layout = QVBoxLayout(page)
        bar = QHBoxLayout()
        bar.addWidget(QLabel("Live log (also saved to watcher.log):"))
        bar.addStretch()
        clear_btn = QPushButton("Clear View")
        bar.addWidget(clear_btn)
        layout.addLayout(bar)
        self.log_view = QPlainTextEdit()
        self.log_view.setReadOnly(True)
        self.log_view.setMaximumBlockCount(3000)
        layout.addWidget(self.log_view)
        clear_btn.clicked.connect(self.log_view.clear)
        return page

    def _build_menus(self) -> None:
        menubar = self.menuBar()
        file_menu = menubar.addMenu("File")
        save_action = QAction("Save Preferences", self)
        save_action.triggered.connect(self.save_preferences)
        file_menu.addAction(save_action)
        quit_action = QAction("Quit", self)
        quit_action.triggered.connect(self.close)
        file_menu.addAction(quit_action)

    # ---------------- Config form ----------------

    def _load_config_to_form(self) -> None:
        try:
            cfg = watcher.load_config(self.config_path)
        except Exception as e:
            QMessageBox.warning(self, "Config error", f"Could not load config: {e}")
            return
        loc = cfg.get("location") or {}
        price = cfg.get("price") or {}
        w = cfg.get("watcher") or {}
        alerts = cfg.get("alerts") or {}
        email = alerts.get("email") or {}

        self.search_urls.setPlainText("\n".join(loc.get("search_urls") or []))
        self.currency.setText(str(cfg.get("currency", "ZMW")))
        self.price_min.setValue(int(price.get("min", 500)))
        self.price_max.setValue(int(price.get("max", 3500)))
        age = w.get("max_age_days", 7)
        self.max_age_days.setValue(-1 if age is None else float(age))
        self.skip_unknown_age.setChecked(bool(w.get("skip_if_age_unknown", False)))
        self.include_keywords.setPlainText("\n".join(cfg.get("include_keywords") or []))
        self.exclude_keywords.setPlainText("\n".join(cfg.get("exclude_keywords") or []))
        deals_lines = [
            f"{k}: {v}" for k, v in (cfg.get("great_deals") or {}).items()
        ]
        self.great_deals.setPlainText("\n".join(deals_lines))
        self.interval_minutes.setValue(int(w.get("interval_minutes", 7)))
        self.jitter_seconds.setValue(int(w.get("jitter_seconds", 30)))
        self.max_listings.setValue(int(w.get("max_listings_per_search", 30)))
        self.headless.setChecked(bool(w.get("headless", True)))
        self.desktop_alerts.setChecked(bool(alerts.get("desktop", True)))
        self.email_enabled.setChecked(bool(email.get("enabled", False)))
        self.smtp_host.setText(str(email.get("smtp_host", "smtp.gmail.com")))
        self.smtp_port.setValue(int(email.get("smtp_port", 587)))
        self.smtp_user.setText(str(email.get("smtp_user", "")))
        self.smtp_password.setText(str(email.get("smtp_password", "")))
        self.from_addr.setText(str(email.get("from_addr", "")))
        self.to_addr.setText(str(email.get("to_addr", "")))
        self.status_bar.showMessage("Preferences loaded from disk.")

    def _collect_form_to_config(self) -> dict[str, Any]:
        try:
            cfg = watcher.load_config(self.config_path) or {}
        except Exception:
            cfg = {}

        def lines(text: str) -> list[str]:
            return [ln.strip() for ln in text.splitlines() if ln.strip()]

        great_deals: dict[str, int] = {}
        for ln in lines(self.great_deals.toPlainText()):
            if ":" not in ln:
                continue
            k, v = ln.split(":", 1)
            try:
                great_deals[k.strip()] = int(v.strip())
            except ValueError:
                continue

        age_val = self.max_age_days.value()
        cfg["location"] = {
            **(cfg.get("location") or {}),
            "city": (cfg.get("location") or {}).get("city", "Lusaka"),
            "search_urls": lines(self.search_urls.toPlainText()),
        }
        cfg["currency"] = self.currency.text().strip() or "ZMW"
        cfg["price"] = {
            "min": self.price_min.value(),
            "max": self.price_max.value(),
        }
        cfg["include_keywords"] = lines(self.include_keywords.toPlainText())
        cfg["exclude_keywords"] = lines(self.exclude_keywords.toPlainText())
        cfg["great_deals"] = great_deals
        cfg["alerts"] = {
            "desktop": self.desktop_alerts.isChecked(),
            "email": {
                "enabled": self.email_enabled.isChecked(),
                "smtp_host": self.smtp_host.text().strip(),
                "smtp_port": self.smtp_port.value(),
                "smtp_user": self.smtp_user.text().strip(),
                "smtp_password": self.smtp_password.text(),
                "from_addr": self.from_addr.text().strip(),
                "to_addr": self.to_addr.text().strip(),
            },
        }
        w = {
            **(cfg.get("watcher") or {}),
            "interval_minutes": self.interval_minutes.value(),
            "jitter_seconds": self.jitter_seconds.value(),
            "max_listings_per_search": self.max_listings.value(),
            "headless": self.headless.isChecked(),
            "profile_dir": (cfg.get("watcher") or {}).get("profile_dir", ".fb_profile"),
            "db_path": (cfg.get("watcher") or {}).get("db_path", "deals.db"),
            "log_path": (cfg.get("watcher") or {}).get("log_path", "watcher.log"),
            "max_age_days": None if age_val < 0 else age_val,
            "skip_if_age_unknown": self.skip_unknown_age.isChecked(),
        }
        cfg["watcher"] = w
        return cfg

    def save_preferences(self) -> None:
        cfg = self._collect_form_to_config()
        try:
            watcher.save_config(self.config_path, cfg)
            self.status_bar.showMessage("Preferences saved.")
            logging.info("Preferences saved via GUI: %s", self.config_path)
        except Exception as e:
            QMessageBox.critical(self, "Save failed", str(e))

    def open_config_folder(self) -> None:
        QDesktopServices.openUrl(QUrl.fromLocalFile(str(self.config_path.parent)))

    # ---------------- Controls ----------------

    def _worker_running(self) -> bool:
        return self.worker is not None and self.worker.isRunning()

    def _update_controls(self) -> None:
        running = self._worker_running()
        self.start_btn.setEnabled(not running)
        self.stop_btn.setEnabled(running)
        self.scan_btn.setEnabled(True)
        self.login_btn.setEnabled(not running)
        self.test_alert_btn.setEnabled(True)
        self.state_label.setText("Running" if running else "Stopped")

    def start_watcher(self) -> None:
        if self._worker_running():
            return
        self.save_preferences()
        self.worker = WatcherWorker(self.config_path, loop=True, parent=self)
        self.worker.status.connect(self._on_worker_status)
        self.worker.finished_info.connect(self._on_scan_finished)
        self.worker.error.connect(self._on_worker_error)
        self.worker.finished.connect(self._on_worker_finished)
        self.worker.start()
        self._update_controls()

    def stop_watcher(self) -> None:
        if self.worker and self.worker.isRunning():
            self.state_label.setText("Stopping…")
            self.worker.request_stop()

    def scan_now(self) -> None:
        if self._worker_running() and self.worker:
            self.worker.request_scan_now()
            return
        self.save_preferences()
        self.worker = WatcherWorker(self.config_path, loop=False, parent=self)
        self.worker.status.connect(self._on_worker_status)
        self.worker.finished_info.connect(self._on_scan_finished)
        self.worker.error.connect(self._on_worker_error)
        self.worker.finished.connect(self._on_worker_finished)
        self.worker.start()
        self._update_controls()

    def facebook_login(self) -> None:
        if self._worker_running():
            QMessageBox.information(
                self,
                "Watcher running",
                "Stop the watcher before doing the Facebook login.",
            )
            return
        QMessageBox.information(
            self,
            "Facebook Login",
            "A browser window will open. Log in to Facebook and wait up to 2 minutes, "
            "or close the browser when Marketplace is loaded. Your session is saved for future runs.",
        )
        self.worker = WatcherWorker(self.config_path, loop=False, login_mode=True, parent=self)
        self.worker.status.connect(self._on_worker_status)
        self.worker.finished_info.connect(self._on_scan_finished)
        self.worker.error.connect(self._on_worker_error)
        self.worker.finished.connect(self._on_worker_finished)
        self.worker.start()
        self._update_controls()

    def test_alert(self) -> None:
        self.save_preferences()
        self.alert_worker = AlertTestWorker(self.config_path, parent=self)
        self.alert_worker.done.connect(self._on_test_alert_done)
        self.alert_worker.start()

    @Slot(str)
    def _on_worker_status(self, text: str) -> None:
        self.state_label.setText(text)

    @Slot(int, str)
    def _on_scan_finished(self, new_count: int, summary: str) -> None:
        self.last_scan_label.setText(summary)
        if new_count:
            self.refresh_deals()

    @Slot(str)
    def _on_worker_error(self, text: str) -> None:
        logging.error(text)
        self.status_bar.showMessage(text)

    @Slot()
    def _on_worker_finished(self) -> None:
        self._update_controls()
        self.refresh_deals()

    @Slot(bool, str)
    def _on_test_alert_done(self, ok: bool, msg: str) -> None:
        self.status_bar.showMessage(msg)
        if not ok:
            logging.warning(msg)

    @Slot(str)
    def append_log(self, line: str) -> None:
        self.log_view.appendPlainText(line)

    # ---------------- Deals ----------------

    def refresh_deals(self) -> None:
        try:
            cfg = watcher.load_config(self.config_path) or {}
            w = cfg.get("watcher") or {}
            db_path = DATA_DIR / str(w.get("db_path", "deals.db"))
            rows = watcher.fetch_recent_listings(db_path, limit=500)
        except Exception as e:
            self.status_bar.showMessage(f"Could not load deals: {e}")
            return
        self.deals_table.setRowCount(len(rows))
        for r, row in enumerate(rows):
            values = [
                "HOT" if row.get("is_hot") else "",
                row.get("title") or "",
                row.get("price_text") or "",
                row.get("age_text") or "",
                row.get("location") or "",
                row.get("matched_model") or "",
                row.get("first_seen") or "",
                "Yes" if row.get("notified") else "No",
            ]
            for c, val in enumerate(values):
                item = QTableWidgetItem(str(val))
                if c == 0 and row.get("is_hot"):
                    item.setBackground(QColor("#ffe08a"))
                if c == 1:
                    item.setToolTip(str(row.get("reason") or ""))
                    item.setData(256, row.get("url") or "")  # UserRole
                self.deals_table.setItem(r, c, item)

    def open_selected_deal(self) -> None:
        row = self.deals_table.currentRow()
        if row < 0:
            return
        item = self.deals_table.item(row, 1)
        url = item.data(256) if item else ""
        if url:
            webbrowser.open(url)

    def closeEvent(self, event) -> None:
        if self.worker and self.worker.isRunning():
            self.worker.request_stop()
            self.worker.wait(5000)
        logging.getLogger().removeHandler(self.log_handler)
        super().closeEvent(event)


def run_gui(config_path: Path | None = None) -> int:
    cfg_path = Path(config_path).resolve() if config_path else watcher.ensure_default_config()
    setup_gui_logging(cfg_path)
    app = QApplication(sys.argv)
    win = MainWindow(cfg_path)
    win.show()
    return app.exec()


def setup_gui_logging(cfg_path: Path) -> None:
    try:
        cfg = watcher.load_config(cfg_path) or {}
        log_path = DATA_DIR / str((cfg.get("watcher") or {}).get("log_path", "watcher.log"))
    except Exception:
        log_path = DATA_DIR / "watcher.log"
    watcher.setup_logging(log_path)


if __name__ == "__main__":
    sys.exit(run_gui(DEFAULT_CONFIG))
