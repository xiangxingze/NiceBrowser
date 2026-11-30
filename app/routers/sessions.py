from fastapi import APIRouter, HTTPException
from starlette.concurrency import run_in_threadpool

from .. import config
from ..browser_manager import manager
from ..services.fingerprint_probe import collect

router = APIRouter(prefix="/sessions", tags=["sessions"])


def _require(session_id: str):
    session = manager.get(session_id)
    if session is None:
        raise HTTPException(status_code=404, detail="session not found")
    return session


@router.get("")
def list_sessions() -> list[dict]:
    return [
        {
            "id": s.id,
            "profile_id": s.profile_id,
            "started_at": s.started_at,
            "page_url": s.page.url if s.page else None,
        }
        for s in manager.list()
    ]


@router.get("/{session_id}")
def get_session(session_id: str) -> dict:
    s = _require(session_id)
    return {
        "id": s.id,
        "profile_id": s.profile_id,
        "started_at": s.started_at,
        "page_url": s.page.url if s.page else None,
    }


@router.post("/{session_id}/goto")
async def goto(session_id: str, url: str) -> dict:
    s = _require(session_id)
    await run_in_threadpool(
        s.page.goto, url, wait_until="domcontentloaded", timeout=30_000
    )
    return {"ok": True, "url": s.page.url}


@router.get("/{session_id}/fingerprint")
async def fingerprint(session_id: str) -> dict:
    s = _require(session_id)
    if s.page is None:
        raise HTTPException(status_code=409, detail="no page in session")
    return await collect(s.page)


@router.post("/{session_id}/screenshot")
async def screenshot(session_id: str) -> dict:
    s = _require(session_id)
    path = config.SCREENSHOT_DIR / f"{session_id}.png"
    await run_in_threadpool(
        s.page.screenshot,
        path=str(path),
        full_page=False,
    )
    return {"ok": True, "path": str(path)}


@router.delete("/{session_id}")
async def stop_session(session_id: str) -> dict:
    ok = await run_in_threadpool(manager.stop, session_id)
    if not ok:
        raise HTTPException(status_code=404, detail="session not found")
    return {"ok": True, "session_id": session_id}
