#!/usr/bin/env python3
"""Facebook Marketplace phone-deal watcher

- Polls configured Marketplace search URLs with Playwright (persistent profile)
- Filters listings by keywords/price/exclusions
- Alerts via desktop notification and/or email
- Stores seen listings in SQLite to avoid duplicates

This is best-effort: Facebook's DOM changes often.
"""

from __future__ import annotations

import argparse
import json
import logging
import os
import random
import re
import smtplib
import sqlite3
import subprocess
import sys
import time
from dataclasses import dataclass
from datetime import datetime
from email.message import EmailMessage
from pathlib import Path
from typing import Any
from urllib.parse import urljoin

import yaml
from playwright.sync_api import TimeoutError as PlaywrightTimeoutError
from playwright.sync_api import sync_playwright

BASE_DIR = Path(__file__).resolve().parent
FROZEN = bool(getattr(sys, "frozen", False))
RESOURCE_DIR = Path(getattr(sys, "_MEIPASS", BASE_DIR))


def get_data_dir() -> Path:
    """Writable directory for config/db/logs/profile (persistent in packaged builds)."""
    if not FROZEN:
        return BASE_DIR
    if os.name == "nt":
        base = Path(os.environ.get("LOCALAPPDATA") or os.environ.get("APPDATA") or Path.home())
        return base / "PhoneDealWatcher"
    return Path(os.environ.get("XDG_DATA_HOME") or (Path.home() / ".local" / "share")) / "phone-deal-watcher"


DATA_DIR = get_data_dir()
DATA_DIR.mkdir(parents=True, exist_ok=True)
DEFAULT_CONFIG = DATA_DIR / "config.yaml"


def ensure_default_config() -> Path:
    """Create config.yaml on first run of a packaged build."""
    if not DEFAULT_CONFIG.exists():
        example = RESOURCE_DIR / "config.example.yaml"
        if example.exists():
            import shutil

            shutil.copyfile(example, DEFAULT_CONFIG)
        else:
            save_config(DEFAULT_CONFIG, {})
    return DEFAULT_CONFIG


def ensure_chromium() -> None:
    """Make sure Playwright's Chromium binary is installed before launching.

    Packaged builds ship the Playwright driver but download Chromium once on
    first run into DATA_DIR/ms-playwright so the exe stays reasonably small.
    """
    if FROZEN:
        os.environ["PLAYWRIGHT_BROWSERS_PATH"] = str(DATA_DIR / "ms-playwright")

    try:
        from playwright._impl._driver import compute_driver_executable, get_driver_env
        from playwright.sync_api import sync_playwright

        with sync_playwright() as p:
            exe = Path(p.chromium.executable_path)
            if exe.exists():
                return
        node, cli = compute_driver_executable()
        env = get_driver_env()
        if FROZEN:
            env["PLAYWRIGHT_BROWSERS_PATH"] = str(DATA_DIR / "ms-playwright")
        logging.info("Chromium not found. Downloading it (one-time, ~150MB)...")
        kwargs: dict[str, Any] = {}
        if os.name == "nt":
            kwargs["creationflags"] = getattr(subprocess, "CREATE_NO_WINDOW", 0)
        subprocess.run([node, cli, "install", "chromium"], env=env, check=True, **kwargs)
        logging.info("Chromium installed.")
    except Exception as e:
        logging.error(
            "Could not auto-install Chromium: %s. "
            "Run `python -m playwright install chromium` or check your internet connection.",
            e,
        )
        raise


@dataclass
class Listing:
    listing_id: str
    title: str
    price_zmw: int | None
    price_text: str
    location: str
    url: str
    search_url: str
    matched_model: str | None
    is_hot: bool
    reason: str
    age_text: str = ""
    age_days: float | None = None


def load_config(path: Path) -> dict[str, Any]:
    with path.open("r", encoding="utf-8") as f:
        return yaml.safe_load(f)


def save_config(path: Path, config: dict[str, Any]) -> None:
    """Write config back to YAML without mangling key order or Unicode."""
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", encoding="utf-8") as f:
        yaml.safe_dump(config, f, sort_keys=False, allow_unicode=True)


def setup_logging(log_path: Path) -> None:
    log_path.parent.mkdir(parents=True, exist_ok=True)
    handlers = [logging.FileHandler(log_path, encoding="utf-8")]
    if sys.stdout is not None:
        handlers.append(logging.StreamHandler(sys.stdout))
    logging.basicConfig(
        level=logging.INFO,
        format="%(asctime)s %(levelname)s %(message)s",
        handlers=handlers,
    )


def try_acquire_lock(lock_path: Path):
    """Acquire exclusive run lock. Returns an open file handle, or None if busy."""
    lock_path.parent.mkdir(parents=True, exist_ok=True)
    f = open(lock_path, "a+")
    try:
        if os.name == "nt":
            import msvcrt

            f.seek(0)
            msvcrt.locking(f.fileno(), msvcrt.LK_NBLCK, 1)
        else:
            import fcntl

            fcntl.flock(f.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        f.close()
        return None
    f.seek(0)
    f.truncate()
    f.write(str(os.getpid()))
    f.flush()
    return f


def release_lock(lock_fh) -> None:
    if lock_fh is None:
        return
    try:
        if os.name == "nt":
            import msvcrt

            lock_fh.seek(0)
            msvcrt.locking(lock_fh.fileno(), msvcrt.LK_UNLCK, 1)
        else:
            import fcntl

            fcntl.flock(lock_fh.fileno(), fcntl.LOCK_UN)
    except OSError:
        pass
    finally:
        lock_fh.close()


def acquire_lock(lock_path: Path):
    """Prevent multiple watcher instances from running at the same time."""
    f = try_acquire_lock(lock_path)
    if f is None:
        logging.error(
            "Another watcher instance is already running (lock: %s). Exiting.",
            lock_path,
        )
        sys.exit(1)
    return f


def init_db(db_path: Path) -> sqlite3.Connection:
    conn = sqlite3.connect(db_path)
    conn.execute(
        """
        CREATE TABLE IF NOT EXISTS listings (
            listing_id TEXT PRIMARY KEY,
            title TEXT,
            price_zmw INTEGER,
            price_text TEXT,
            location TEXT,
            url TEXT,
            search_url TEXT,
            matched_model TEXT,
            is_hot INTEGER,
            reason TEXT,
            first_seen TEXT,
            notified INTEGER DEFAULT 0
        )
        """
    )
    # Add age columns to databases created before the age filter existed.
    existing_cols = {
        row[1] for row in conn.execute("PRAGMA table_info(listings)").fetchall()
    }
    if "age_text" not in existing_cols:
        conn.execute("ALTER TABLE listings ADD COLUMN age_text TEXT DEFAULT ''")
    if "age_days" not in existing_cols:
        conn.execute("ALTER TABLE listings ADD COLUMN age_days REAL")
    conn.execute(
        "CREATE INDEX IF NOT EXISTS idx_listings_first_seen ON listings(first_seen)"
    )
    conn.commit()
    return conn


def fetch_recent_listings(db_path: Path, limit: int = 500) -> list[dict[str, Any]]:
    """Return recent saved listings for display in the GUI."""
    conn = init_db(db_path)
    try:
        conn.row_factory = sqlite3.Row
        rows = conn.execute(
            """
            SELECT listing_id, title, price_zmw, price_text, location, url,
                   matched_model, is_hot, reason, age_text, age_days,
                   first_seen, notified
            FROM listings
            ORDER BY first_seen DESC, rowid DESC
            LIMIT ?
            """,
            (limit,),
        ).fetchall()
        return [dict(row) for row in rows]
    finally:
        conn.close()


def get_listing_status(conn: sqlite3.Connection, listing_id: str) -> str | None:
    """Return 'new', 'unnotified', 'notified', or None."""
    row = conn.execute(
        "SELECT notified FROM listings WHERE listing_id = ?", (listing_id,)
    ).fetchone()
    if row is None:
        return None
    return "notified" if row[0] else "unnotified"


def insert_listing(conn: sqlite3.Connection, listing: Listing) -> None:
    conn.execute(
        """
        INSERT OR IGNORE INTO listings
        (listing_id, title, price_zmw, price_text, location, url, search_url,
         matched_model, is_hot, reason, age_text, age_days, first_seen, notified)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
        """,
        (
            listing.listing_id,
            listing.title,
            listing.price_zmw,
            listing.price_text,
            listing.location,
            listing.url,
            listing.search_url,
            listing.matched_model,
            1 if listing.is_hot else 0,
            listing.reason,
            listing.age_text,
            listing.age_days,
            datetime.now().isoformat(timespec="seconds"),
        ),
    )
    conn.commit()


def mark_notified(conn: sqlite3.Connection, listing_id: str) -> None:
    conn.execute("UPDATE listings SET notified = 1 WHERE listing_id = ?", (listing_id,))
    conn.commit()


def normalize(text: str) -> str:
    return re.sub(r"\s+", " ", text.lower()).strip()


def parse_age_days(text: str) -> float | None:
    """Parse a Facebook-style relative age like 'Listed 2 days ago' into days (float)."""
    if not text:
        return None
    t = normalize(text)
    if "just now" in t or "moment" in t:
        return 0.0
    m = re.search(
        r"(?:listed\s+)?(?:about\s+)?(a|an|\d+)\s*(minute|min|hour|hr|day|week|wk|month|year)s?\s+ago",
        t,
    )
    if not m:
        return None
    n_raw, unit = m.group(1), m.group(2)
    n = 1.0 if n_raw in ("a", "an") else float(int(n_raw))
    unit = unit.lower()
    if unit in ("minute", "min"):
        return n / (60 * 24)
    if unit in ("hour", "hr"):
        return n / 24
    if unit == "day":
        return n
    if unit in ("week", "wk"):
        return n * 7
    if unit == "month":
        return n * 30
    if unit == "year":
        return n * 365
    return None


def parse_price_zmw(text: str) -> int | None:
    # Handles "ZMW3,500", "K3,500", "K 3 500", "ZK 3500", "3500" etc.
    t = text.upper().replace("\xa0", " ")
    # Prefer numbers that appear with a currency marker.
    m = re.search(r"(?:ZMW|ZMK|K)\s*([0-9][0-9,\. ]{1,12})", t)
    if not m:
        # fallback: any number-like token (less safe)
        m = re.search(r"([0-9][0-9,\. ]{2,12})", t)
    if not m:
        return None
    num = re.sub(r"[^0-9]", "", m.group(1))
    if not num:
        return None
    try:
        value = int(num)
    except ValueError:
        return None
    # sanity: ignore absurdly tiny/huge values
    if value < 1 or value > 10_000_000:
        return None
    return value


def extract_listing_id(url: str) -> str | None:
    m = re.search(r"/marketplace/item/(\d+)", url)
    if m:
        return m.group(1)
    # fallback: use full url as id
    m = re.search(r"[?&]id=(\d+)", url)
    if m:
        return m.group(1)
    return None


def keyword_match(text: str, keywords: list[str]) -> str | None:
    t = normalize(text)
    for kw in keywords:
        if normalize(kw) in t:
            return kw
    return None


def matches_target_models(text: str, include_keywords: list[str]) -> str | None:
    # Return the matched include keyword/model (first match).
    return keyword_match(text, include_keywords)


def is_excluded(text: str, exclude_keywords: list[str]) -> str | None:
    return keyword_match(text, exclude_keywords)


def pick_great_deal_model(
    title: str, great_deals: dict[str, Any]
) -> tuple[str | None, int | None]:
    t = normalize(title)
    # Prefer longer/more specific keys first.
    for model in sorted(great_deals.keys(), key=lambda x: len(x), reverse=True):
        if normalize(model) in t:
            try:
                return model, int(great_deals[model])
            except Exception:
                return model, None
    return None, None


def evaluate_listing(
    raw: dict[str, str],
    config: dict[str, Any],
    search_url: str,
) -> Listing | None:
    title = (raw.get("title") or "").strip()
    price_text = (raw.get("price_text") or "").strip()
    location = (raw.get("location") or "").strip()
    age_text = (raw.get("age_text") or "").strip()
    url = raw.get("url") or ""
    if not title or not url:
        return None

    listing_id = extract_listing_id(url)
    if not listing_id:
        return None

    full_text = f"{title} {price_text} {location}"
    include_keywords = config.get("include_keywords", [])
    exclude_keywords = config.get("exclude_keywords", [])

    matched = matches_target_models(full_text, include_keywords)
    if not matched:
        return None

    excluded = is_excluded(full_text, exclude_keywords)
    if excluded:
        logging.info("Skip excluded (%s): %s", excluded, title)
        return None

    price = parse_price_zmw(price_text)
    min_price = int(config.get("price", {}).get("min", 0))
    max_price = int(config.get("price", {}).get("max", 10**9))
    if price is None:
        # If we can't parse price, skip (avoids noisy junk). Adjust if needed.
        logging.info("Skip no-price: %s | %s", title, price_text)
        return None
    if price < min_price or price > max_price:
        return None

    # Age filter (how far back to look).
    watcher = config.get("watcher") or {}
    max_age_days = watcher.get("max_age_days", None)
    skip_if_age_unknown = bool(watcher.get("skip_if_age_unknown", False))
    age_days = parse_age_days(age_text)
    if max_age_days is not None:
        try:
            max_age_days = float(max_age_days)
        except Exception:
            max_age_days = None
    if max_age_days is not None:
        if age_days is None:
            if skip_if_age_unknown:
                logging.info("Skip unknown age (max_age_days=%s): %s", max_age_days, title)
                return None
        elif age_days > max_age_days:
            logging.info("Skip too old (%.1fd > %.1fd): %s | %s", age_days, max_age_days, title, age_text)
            return None

    great_deals = config.get("great_deals", {}) or {}
    model_key, great_price = pick_great_deal_model(title, great_deals)
    is_hot = bool(great_price is not None and price <= great_price)

    reason_parts = [
        f"matched '{matched}'",
        f"price {config.get('currency', 'ZMW')} {price}",
    ]
    if age_text:
        reason_parts.append(f"age: {age_text}")
    if model_key and great_price is not None:
        reason_parts.append(
            f"target {model_key} <= {great_price} ({'HOT' if is_hot else 'ok'})"
        )
    reason = "; ".join(reason_parts)

    return Listing(
        listing_id=listing_id,
        title=title,
        price_zmw=price,
        price_text=price_text,
        location=location,
        url=url,
        search_url=search_url,
        matched_model=model_key or matched,
        is_hot=is_hot,
        reason=reason,
        age_text=age_text,
        age_days=age_days,
    )


def _play_alert_sound() -> None:
    # Best-effort sound so you notice even if popup notifications are broken.
    if os.name == "nt":
        try:
            import winsound

            winsound.MessageBeep(winsound.MB_ICONEXCLAMATION)
            return
        except Exception:
            pass
    sounds = [
        "/usr/share/sounds/freedesktop/stereo/message-new-instant.oga",
        "/usr/share/sounds/freedesktop/stereo/complete.oga",
        "/usr/share/sounds/freedesktop/stereo/bell.oga",
    ]
    sound = next((s for s in sounds if Path(s).exists()), None)
    players = [
        (["paplay", sound] if sound else None),
        (["pw-play", sound] if sound else None),
        (["aplay", sound] if sound else None),
        (["canberra-gtk-play", "-i", "message-new-instant"]),
    ]
    for cmd in players:
        if not cmd or not shutil_which(cmd[0]):
            continue
        try:
            subprocess.Popen(cmd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            return
        except Exception:
            continue


def shutil_which(name: str) -> str | None:
    # tiny local helper to avoid importing shutil at top-level in older edits
    import shutil

    return shutil.which(name)


def send_desktop_notification(listing: Listing) -> bool:
    title = "HOT phone deal" if listing.is_hot else "Phone deal found"
    age_line = f"\n{listing.age_text}" if listing.age_text else ""
    body = f"{listing.title}\n{listing.price_text} {('- ' + listing.location) if listing.location else ''}{age_line}\n{listing.url}"
    urgency = "critical" if listing.is_hot else "normal"

    # Play a sound regardless (non-blocking) so you get an audible cue.
    _play_alert_sound()

    # 1) notify-send (common on most Linux desktops)
    try:
        r = subprocess.run(
            [
                "notify-send",
                "-a",
                "PhoneDealWatcher",
                "-u",
                urgency,
                "-t",
                "15000",
                title,
                body,
            ],
            check=False,
            timeout=4,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE,
            text=True,
        )
        if r.returncode == 0:
            return True
        logging.warning(
            "notify-send exited %s: %s", r.returncode, (r.stderr or "").strip()
        )
    except FileNotFoundError:
        logging.warning(
            "notify-send not found. Install libnotify (e.g. `sudo pacman -S libnotify` or `sudo apt install libnotify-bin`)."
        )
    except subprocess.TimeoutExpired:
        logging.warning(
            "notify-send timed out (notification daemon may not be responding)."
        )
    except Exception as e:
        logging.warning("notify-send failed: %s", e)

    # 2) gdbus fallback (GNOME / works on many systems with DBus notifications)
    try:
        r = subprocess.run(
            [
                "gdbus",
                "call",
                "--session",
                "--dest",
                "org.freedesktop.Notifications",
                "--object-path",
                "/org/freedesktop/Notifications",
                "--method",
                "org.freedesktop.Notifications.Notify",
                "PhoneDealWatcher",
                "0",
                "phone",
                title,
                body,
                "[]",
                "{}",
                "15000",
            ],
            check=False,
            timeout=4,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE,
            text=True,
        )
        if r.returncode == 0:
            return True
        logging.warning(
            "gdbus notify failed (%s): %s", r.returncode, (r.stderr or "").strip()
        )
    except FileNotFoundError:
        pass
    except Exception as e:
        logging.warning("gdbus notify failed: %s", e)

    # 3) KDE fallback
    try:
        r = subprocess.run(
            [
                "kdialog",
                "--title",
                "PhoneDealWatcher",
                "--passivepopup",
                f"{title}\n{body}",
                "15",
            ],
            check=False,
            timeout=4,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE,
            text=True,
        )
        if r.returncode == 0:
            return True
    except Exception:
        pass

    # 4) Last resort: terminal bell + visible log
    try:
        sys.stdout.write("\a")
        sys.stdout.flush()
    except Exception:
        pass
    logging.warning(
        "Desktop popup could not be delivered (sound was played). Deal: %s | %s",
        title,
        body.replace("\n", " | "),
    )
    # Popup failed; sound/bell was attempted. Return False so caller knows popup didn't work.
    return False


def send_email(config: dict[str, Any], listing: Listing) -> None:
    email_cfg = (config.get("alerts") or {}).get("email") or {}
    if not email_cfg.get("enabled"):
        return
    host = email_cfg.get("smtp_host")
    port = int(email_cfg.get("smtp_port", 587))
    user = email_cfg.get("smtp_user")
    password = email_cfg.get("smtp_password")
    from_addr = email_cfg.get("from_addr") or user
    to_addr = email_cfg.get("to_addr") or user
    if not all([host, user, password, from_addr, to_addr]):
        logging.warning("Email alert enabled but not fully configured; skipping.")
        return

    subject_prefix = "HOT DEAL" if listing.is_hot else "Deal"
    msg = EmailMessage()
    msg["Subject"] = f"[{subject_prefix}] {listing.title} - {listing.price_text}"
    msg["From"] = from_addr
    msg["To"] = to_addr
    msg.set_content(
        "\n".join(
            [
                f"Title: {listing.title}",
                f"Price: {listing.price_text} (parsed: {listing.price_zmw} ZMW)",
                f"Location: {listing.location or 'n/a'}",
                f"Age: {listing.age_text or 'unknown'}",
                f"Matched: {listing.matched_model or 'n/a'}",
                f"Why: {listing.reason}",
                f"Link: {listing.url}",
                f"Search: {listing.search_url}",
                f"Found at: {datetime.now().isoformat(timespec='seconds')}",
            ]
        )
    )

    with smtplib.SMTP(host, port, timeout=30) as smtp:
        smtp.starttls()
        smtp.login(user, password)
        smtp.send_message(msg)


def alert(config: dict[str, Any], listing: Listing) -> bool:
    alerts = config.get("alerts") or {}
    did = False
    if alerts.get("desktop", True):
        try:
            if send_desktop_notification(listing):
                did = True
        except Exception as e:
            logging.error("Desktop alert error: %s", e)
    email_cfg = alerts.get("email") or {}
    if email_cfg.get("enabled"):
        try:
            send_email(config, listing)
            did = True
        except Exception as e:
            logging.error("Email alert failed: %s", e)
    return did


def collect_listings_from_search(
    page, search_url: str, max_items: int
) -> list[dict[str, str]]:
    """Collect listing cards from a Marketplace search results page.

    Facebook's markup is dynamic; we use resilient heuristics:
    - find anchors linking to /marketplace/item/<id>
    - walk up to a container and pull visible text lines
    - derive price/location from text
    """
    page.goto(search_url, wait_until="domcontentloaded", timeout=60000)
    # give FB time to render results
    page.wait_for_timeout(3000)
    # light scroll to load a few more
    for _ in range(2):
        page.mouse.wheel(0, 1200)
        page.wait_for_timeout(1000)

    anchors = page.locator('a[href*="/marketplace/item/"]')
    count = anchors.count()
    results: list[dict[str, str]] = []
    seen_urls: set[str] = set()

    for i in range(count):
        if len(results) >= max_items:
            break
        a = anchors.nth(i)
        try:
            href = a.get_attribute("href") or ""
        except Exception:
            continue
        if not href:
            continue
        url = urljoin("https://www.facebook.com", href.split("?")[0])
        if url in seen_urls:
            continue
        seen_urls.add(url)

        # Try to get text from the anchor; if empty, use parent container.
        text = ""
        try:
            text = (a.inner_text(timeout=1000) or "").strip()
        except Exception:
            text = ""
        if not text:
            try:
                text = (
                    a.locator("xpath=ancestor::*[self::div][1]").inner_text(
                        timeout=1000
                    )
                    or ""
                ).strip()
            except Exception:
                text = ""

        lines = [ln.strip() for ln in text.splitlines() if ln.strip()]
        # Heuristic parsing of lines
        price_text = ""
        title = ""
        location = ""
        for ln in lines:
            if not price_text and re.search(
                r"(ZMW|ZMK|K\s*[0-9]|^\s*[0-9][0-9,\. ]+$)", ln.upper()
            ):
                price_text = ln
                continue
        # Title: first non-price, reasonably long line
        for ln in lines:
            if ln == price_text:
                continue
            if len(ln) >= 4 and not re.fullmatch(r"[0-9,\. ]+", ln):
                title = ln
                break
        # Location: often last line containing Lusaka/Zambia or a place-like token
        for ln in reversed(lines):
            if ln in (price_text, title):
                continue
            if len(ln) <= 60:
                location = ln
                break

        # Age: Facebook often shows "Listed X days ago" / "Listed a week ago" etc.
        age_text = ""
        for ln in lines:
            if re.search(r"\b(ago|just now|minute|min|hour|hr|day|week|wk|month|year)s?\b", ln.lower()):
                age_text = ln
                break

        # Fallback: use image alt if present
        if not title:
            try:
                img = a.locator("img").first
                alt = img.get_attribute("alt") or ""
                if alt:
                    title = alt.strip()
            except Exception:
                pass

        if not title:
            # skip unusable card
            continue

        results.append(
            {
                "title": title,
                "price_text": price_text,
                "location": location,
                "age_text": age_text,
                "url": url,
            }
        )

    return results


def run_once(
    config: dict[str, Any], conn: sqlite3.Connection, *, login_mode: bool = False
) -> int:
    watcher = config.get("watcher") or {}
    profile_dir = DATA_DIR / str(watcher.get("profile_dir", ".fb_profile"))
    headless = bool(watcher.get("headless", True))
    if login_mode:
        headless = False
    max_per_search = int(watcher.get("max_listings_per_search", 30))
    search_urls = (config.get("location") or {}).get("search_urls") or []
    if not search_urls:
        raise SystemExit("No search_urls configured in config.yaml")

    ensure_chromium()
    new_alerts = 0
    with sync_playwright() as p:
        context = p.chromium.launch_persistent_context(
            user_data_dir=str(profile_dir),
            headless=headless,
            viewport={"width": 1366, "height": 900},
            args=["--disable-blink-features=AutomationControlled"],
        )
        page = context.new_page()
        page.set_default_timeout(30000)

        if login_mode:
            logging.info(
                "Login mode: opening Facebook Marketplace. Log in, then close the window or wait."
            )
            page.goto(
                "https://www.facebook.com/marketplace/", wait_until="domcontentloaded"
            )
            # Give the user time to log in manually.
            page.wait_for_timeout(120000)  # 2 minutes

        for search_url in search_urls:
            logging.info("Checking: %s", search_url)
            try:
                raw_items = collect_listings_from_search(
                    page, search_url, max_per_search
                )
            except PlaywrightTimeoutError as e:
                logging.warning("Timeout loading %s: %s", search_url, e)
                continue
            except Exception as e:
                logging.warning("Error loading %s: %s", search_url, e)
                continue

            logging.info("Found %d raw listings", len(raw_items))
            for raw in raw_items:
                listing = evaluate_listing(raw, config, search_url)
                if not listing:
                    continue
                status = get_listing_status(conn, listing.listing_id)
                if status == "notified":
                    continue
                if status is None:
                    insert_listing(conn, listing)
                # status is None (new) or 'unnotified' (retry) -> alert
                notified = False
                try:
                    notified = alert(config, listing)
                except Exception as e:
                    logging.error("Alert error for %s: %s", listing.url, e)
                if notified:
                    mark_notified(conn, listing.listing_id)
                new_alerts += 1
                logging.info(
                    "NEW DEAL%s: %s | %s | %s",
                    " (HOT)" if listing.is_hot else "",
                    listing.title,
                    listing.price_text,
                    listing.url,
                )

            # small pause between searches
            time.sleep(random.uniform(2, 5))

        context.close()
    return new_alerts


def main() -> None:
    parser = argparse.ArgumentParser(
        description="Watch Facebook Marketplace for phone deals."
    )
    parser.add_argument(
        "--config", default=str(DEFAULT_CONFIG), help="Path to config.yaml"
    )
    parser.add_argument("--once", action="store_true", help="Run one scan and exit")
    parser.add_argument(
        "--login",
        action="store_true",
        help="Open non-headless for Facebook login, then scan",
    )
    parser.add_argument(
        "--test-alert",
        action="store_true",
        help="Send a test desktop/email alert and exit",
    )
    parser.add_argument(
        "--gui",
        action="store_true",
        help="Launch the desktop GUI (Linux/Windows)",
    )
    parser.add_argument(
        "--max-age-days",
        type=float,
        default=None,
        help="Only alert on listings posted within this many days (overrides config). Example: 1, 7, 30",
    )
    args = parser.parse_args()

    config_path = Path(args.config).resolve()
    if not config_path.exists() and config_path == DEFAULT_CONFIG:
        ensure_default_config()
    config = load_config(config_path)
    if args.max_age_days is not None:
        config.setdefault("watcher", {})
        config["watcher"]["max_age_days"] = args.max_age_days

    watcher = config.get("watcher") or {}
    db_path = DATA_DIR / str(watcher.get("db_path", "deals.db"))
    log_path = DATA_DIR / str(watcher.get("log_path", "watcher.log"))
    setup_logging(log_path)

    if args.gui:
        from desktop_gui import run_gui

        run_gui(config_path)
        return

    if args.test_alert:
        sample = Listing(
            listing_id="test",
            title="Test Phone Deal",
            price_zmw=1234,
            price_text="ZMW1,234",
            location="Lusaka, Zambia",
            url="https://www.facebook.com/marketplace/",
            search_url="(test)",
            matched_model="test",
            is_hot=False,
            reason="test alert",
        )
        ok = alert(config, sample)
        logging.info("Test alert %s.", "sent" if ok else "FAILED (see warnings above)")
        return

    lock_path = DATA_DIR / ".watcher.lock"
    lock_fh = acquire_lock(lock_path)

    conn = init_db(db_path)
    logging.info(
        "Phone Deal Watcher started. config=%s db=%s pid=%s",
        config_path,
        db_path,
        os.getpid(),
    )

    interval = int(watcher.get("interval_minutes", 7))
    jitter = int(watcher.get("jitter_seconds", 30))

    try:
        if args.once:
            n = run_once(config, conn, login_mode=args.login)
            logging.info("Run complete. New alerts: %d", n)
            return

        # continuous loop
        while True:
            start = time.time()
            try:
                n = run_once(config, conn, login_mode=args.login)
                logging.info("Scan complete. New alerts: %d", n)
            except KeyboardInterrupt:
                raise
            except Exception as e:
                logging.exception("Scan failed: %s", e)

            # sleep until next interval (with jitter)
            elapsed = time.time() - start
            sleep_for = max(30, interval * 60 - elapsed + random.uniform(0, jitter))
            logging.info("Sleeping %.0f seconds", sleep_for)
            time.sleep(sleep_for)
    except KeyboardInterrupt:
        logging.info("Stopped by user.")
    finally:
        conn.close()


if __name__ == "__main__":
    main()
