import json
import uuid
from dataclasses import dataclass
from datetime import datetime, timezone
from typing import Any, Optional

from . import config
from .models import Profile


@dataclass
class Session:
    id: str
    profile_id: str
    started_at: str
    cm: Any = None
    browser: Any = None
    context: Any = None
    page: Any = None


class BrowserManager:
    """进程内管理 Camoufox 会话。多 worker 场景需换成 Redis/数据库状态。"""

    def __init__(self) -> None:
        self._sessions: dict[str, Session] = {}
        self._by_profile: dict[str, str] = {}

    @staticmethod
    def _camoufox_api():
        try:
            from camoufox.sync_api import Camoufox, NewContext

            return Camoufox, NewContext
        except Exception as exc:  # pragma: no cover - 依赖缺失时给出明确提示
            raise RuntimeError(
                "Camoufox 不可用。先执行: pip install -r requirements.txt && camoufox fetch"
            ) from exc

    def start(self, profile: Profile, open_url: Optional[str] = None) -> Session:
        Camoufox, NewContext = self._camoufox_api()

        proxy = json.loads(profile.proxy_json) if profile.proxy_json else None
        cm = Camoufox(
            headless=config.HEADLESS,
            geoip=bool(profile.geoip and proxy),
            humanize=bool(profile.humanize),
        )
        browser = cm.__enter__()
        try:
            if proxy:
                context = NewContext(browser, os=profile.os, proxy=proxy)
            else:
                context = NewContext(browser, os=profile.os)
            page = context.new_page()
            if open_url:
                page.goto(open_url, wait_until="domcontentloaded", timeout=30_000)
        except Exception:
            try:
                cm.__exit__(None, None, None)
            except Exception:
                pass
            raise

        session = Session(
            id=str(uuid.uuid4()),
            profile_id=profile.id,
            started_at=datetime.now(timezone.utc).isoformat(),
            cm=cm,
            browser=browser,
            context=context,
            page=page,
        )
        self._sessions[session.id] = session
        self._by_profile[profile.id] = session.id
        return session

    def stop(self, session_id: str) -> bool:
        session = self._sessions.pop(session_id, None)
        if session is None:
            return False
        try:
            if session.page is not None:
                session.page.close()
            if session.context is not None:
                session.context.close()
        finally:
            if session.cm is not None:
                try:
                    session.cm.__exit__(None, None, None)
                except Exception:
                    pass
        self._by_profile.pop(session.profile_id, None)
        return True

    def stop_by_profile(self, profile_id: str) -> bool:
        session_id = self._by_profile.get(profile_id)
        return self.stop(session_id) if session_id else False

    def get(self, session_id: str) -> Optional[Session]:
        return self._sessions.get(session_id)

    def get_by_profile(self, profile_id: str) -> Optional[Session]:
        session_id = self._by_profile.get(profile_id)
        return self._sessions.get(session_id) if session_id else None

    def list(self) -> list[Session]:
        return list(self._sessions.values())


manager = BrowserManager()
