import uuid
from datetime import datetime, timezone

from sqlalchemy import Boolean, DateTime, String, Text
from sqlalchemy.orm import Mapped, mapped_column

from .db import Base


def _now() -> datetime:
    return datetime.now(timezone.utc)


def _uuid() -> str:
    return str(uuid.uuid4())


class Profile(Base):
    __tablename__ = "profiles"

    id: Mapped[str] = mapped_column(String(36), primary_key=True, default=_uuid)
    name: Mapped[str] = mapped_column(String(120), nullable=False)
    engine: Mapped[str] = mapped_column(String(32), default="camoufox", nullable=False)
    os: Mapped[str] = mapped_column(String(32), default="windows", nullable=False)
    proxy_json: Mapped[str | None] = mapped_column(Text, nullable=True)
    fingerprint_json: Mapped[str | None] = mapped_column(Text, nullable=True)
    geoip: Mapped[bool] = mapped_column(Boolean, default=True, nullable=False)
    humanize: Mapped[bool] = mapped_column(Boolean, default=False, nullable=False)
    storage_path: Mapped[str] = mapped_column(String(512), nullable=False)
    status: Mapped[str] = mapped_column(String(16), default="stopped", nullable=False)
    created_at: Mapped[datetime] = mapped_column(DateTime, default=_now, nullable=False)
    updated_at: Mapped[datetime] = mapped_column(
        DateTime, default=_now, onupdate=_now, nullable=False
    )
