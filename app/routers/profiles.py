import json
import uuid
from pathlib import Path
from typing import Optional

from fastapi import APIRouter, Depends, HTTPException
from sqlalchemy.orm import Session
from starlette.concurrency import run_in_threadpool

from .. import config
from ..browser_manager import manager
from ..db import get_db
from ..models import Profile
from ..schemas import ProfileCreate, ProfileOut, ProxySchema

router = APIRouter(prefix="/profiles", tags=["profiles"])


def _to_out(row: Profile) -> ProfileOut:
    return ProfileOut(
        id=row.id,
        name=row.name,
        engine=row.engine,
        os=row.os,
        proxy=ProxySchema(**json.loads(row.proxy_json)) if row.proxy_json else None,
        fingerprint=json.loads(row.fingerprint_json) if row.fingerprint_json else None,
        geoip=row.geoip,
        humanize=row.humanize,
        storage_path=row.storage_path,
        status=row.status,
        created_at=row.created_at,
        updated_at=row.updated_at,
    )


@router.post("", response_model=ProfileOut)
def create_profile(payload: ProfileCreate, db: Session = Depends(get_db)) -> ProfileOut:
    data = payload.model_dump()
    proxy = data.pop("proxy", None)
    fingerprint = data.pop("fingerprint", None)

    row = Profile(
        name=data["name"],
        engine=data.get("engine") or "camoufox",
        os=data.get("os") or config.DEFAULT_OS,
        proxy_json=json.dumps(proxy) if proxy else None,
        fingerprint_json=json.dumps(fingerprint) if fingerprint else None,
        geoip=data.get("geoip", True),
        humanize=data.get("humanize", False),
        storage_path=str(config.PROFILE_DIR / str(uuid.uuid4())),
    )
    db.add(row)
    db.commit()
    db.refresh(row)
    Path(row.storage_path).mkdir(parents=True, exist_ok=True)
    return _to_out(row)


@router.get("", response_model=list[ProfileOut])
def list_profiles(db: Session = Depends(get_db)) -> list[ProfileOut]:
    rows = db.query(Profile).order_by(Profile.created_at).all()
    return [_to_out(row) for row in rows]


@router.get("/{profile_id}", response_model=ProfileOut)
def get_profile(profile_id: str, db: Session = Depends(get_db)) -> ProfileOut:
    row = db.get(Profile, profile_id)
    if row is None:
        raise HTTPException(status_code=404, detail="profile not found")
    return _to_out(row)


@router.delete("/{profile_id}")
def delete_profile(profile_id: str, db: Session = Depends(get_db)) -> dict:
    row = db.get(Profile, profile_id)
    if row is None:
        raise HTTPException(status_code=404, detail="profile not found")
    manager.stop_by_profile(profile_id)
    db.delete(row)
    db.commit()
    return {"ok": True, "profile_id": profile_id}


@router.post("/{profile_id}/start")
async def start_profile(
    profile_id: str,
    open_url: Optional[str] = None,
    db: Session = Depends(get_db),
) -> dict:
    row = db.get(Profile, profile_id)
    if row is None:
        raise HTTPException(status_code=404, detail="profile not found")

    existing = manager.get_by_profile(profile_id)
    if existing is not None:
        return {
            "session_id": existing.id,
            "profile_id": profile_id,
            "status": "already_running",
            "started_at": existing.started_at,
        }

    try:
        session = await run_in_threadpool(manager.start, row, open_url)
    except Exception as exc:
        raise HTTPException(
            status_code=503,
            detail=f"browser start failed: {exc}",
        ) from exc
    row.status = "running"
    db.commit()
    return {
        "session_id": session.id,
        "profile_id": profile_id,
        "status": "running",
        "started_at": session.started_at,
    }


@router.post("/{profile_id}/stop")
async def stop_profile(profile_id: str, db: Session = Depends(get_db)) -> dict:
    row = db.get(Profile, profile_id)
    if row is None:
        raise HTTPException(status_code=404, detail="profile not found")
    ok = await run_in_threadpool(manager.stop_by_profile, profile_id)
    row.status = "stopped"
    db.commit()
    return {"ok": ok, "profile_id": profile_id}
