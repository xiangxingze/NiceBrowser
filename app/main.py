from contextlib import asynccontextmanager

from fastapi import FastAPI

from .db import Base, engine
from .routers import health, profiles, sessions


@asynccontextmanager
async def lifespan(app: FastAPI):
    Base.metadata.create_all(bind=engine)
    yield
    from .browser_manager import manager

    for session_id in list(manager._sessions.keys()):
        manager.stop(session_id)


app = FastAPI(
    title="Fingerprint Browser Skeleton",
    version="0.1.0",
    lifespan=lifespan,
)

app.include_router(health.router)
app.include_router(profiles.router)
app.include_router(sessions.router)
