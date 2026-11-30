import os
from pathlib import Path

BASE_DIR = Path(__file__).resolve().parent.parent


def _env_bool(name: str, default: bool) -> bool:
    raw = os.getenv(name, "true" if default else "false").strip().lower()
    return raw in ("1", "true", "yes", "on")


def _env_headless() -> object:
    raw = os.getenv("HEADLESS", "true").strip().lower()
    if raw in ("1", "true", "yes", "on"):
        return True
    if raw in ("0", "false", "no", "off"):
        return False
    return raw  # 例如 virtual / virtual-gpu


DATA_DIR = Path(os.getenv("DATA_DIR", str(BASE_DIR / "data"))).resolve()
PROFILE_DIR = DATA_DIR / "profiles"
SCREENSHOT_DIR = DATA_DIR / "screenshots"
DB_PATH = DATA_DIR / "profiles.db"

HEADLESS = _env_headless()
AUTO_GEOIP = _env_bool("AUTO_GEOIP", True)
HUMANIZE = _env_bool("HUMANIZE", False)
DEFAULT_OS = os.getenv("DEFAULT_OS", "windows")
API_HOST = os.getenv("API_HOST", "127.0.0.1")
API_PORT = int(os.getenv("API_PORT", "8000"))

for _d in (DATA_DIR, PROFILE_DIR, SCREENSHOT_DIR):
    _d.mkdir(parents=True, exist_ok=True)
