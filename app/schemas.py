from datetime import datetime
from typing import Any, Optional

from pydantic import BaseModel, ConfigDict, Field


class ProxySchema(BaseModel):
    server: str = Field(description="例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080")
    username: Optional[str] = None
    password: Optional[str] = None


class ProfileCreate(BaseModel):
    name: str = Field(min_length=1, max_length=120)
    engine: str = "camoufox"
    os: str = "windows"
    proxy: Optional[ProxySchema] = None
    fingerprint: Optional[dict[str, Any]] = None
    geoip: bool = True
    humanize: bool = False


class ProfileOut(BaseModel):
    model_config = ConfigDict(from_attributes=True)

    id: str
    name: str
    engine: str
    os: str
    proxy: Optional[ProxySchema] = None
    fingerprint: Optional[dict[str, Any]] = None
    geoip: bool
    humanize: bool
    storage_path: str
    status: str
    created_at: datetime
    updated_at: datetime
