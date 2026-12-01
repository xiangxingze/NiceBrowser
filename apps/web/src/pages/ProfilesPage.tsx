import { useEffect, useRef, useState } from "react";
import { api, subscribeEvents } from "../api/client";
import { ProfileDetailModal } from "../components/ProfileDetailModal";
import type { Profile, ProxyConfig, Session } from "../types/models";

export function ProfilesPage() {
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [proxies, setProxies] = useState<ProxyConfig[]>([]);
  const [sessions, setSessions] = useState<Session[]>([]);
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<string>("all");

  const [name, setName] = useState("");
  const [osTarget, setOsTarget] = useState<"windows" | "macos" | "linux">("windows");
  const [groupId, setGroupId] = useState("");
  const [proxyId, setProxyId] = useState("");
  const [detailProfile, setDetailProfile] = useState<Profile | null>(null);
  const [error, setError] = useState("");
  const importInputRef = useRef<HTMLInputElement>(null);

  async function refresh() {
    try {
      const [pList, pxList, sList] = await Promise.all([
        api.listProfiles(),
        api.listProxies(),
        api.listSessions(),
      ]);
      setProfiles(pList);
      setProxies(pxList);
      setSessions(sList);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  useEffect(() => {
    void refresh();
    let cancelFn: (() => void) | undefined;
    void subscribeEvents((ev) => {
      if (ev.startsWith("session.")) {
        void refresh();
      }
    }).then((fn) => {
      cancelFn = fn;
    });
    return () => cancelFn?.();
  }, []);

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    try {
      await api.createProfile({
        name: name.trim(),
        engine: "camoufox",
        os_target: osTarget,
        group_id: groupId.trim() || undefined,
        proxy_id: proxyId || undefined,
        geoip_auto: true,
      });
      setName("");
      setGroupId("");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleStart(id: string, openProbe = false) {
    try {
      await api.startProfile(id, openProbe ? "probe" : undefined);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      await refresh();
    }
  }

  async function handleStop(id: string) {
    try {
      await api.stopProfile(id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleBatch(action: "start" | "stop") {
    for (const id of selectedIds) {
      try {
        if (action === "start") {
          await api.startProfile(id);
        } else {
          await api.stopProfile(id);
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    }
    await refresh();
  }

  async function handleClone(id: string) {
    try {
      await api.cloneProfile(id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleExport(p: Profile) {
    try {
      const blob = await api.exportProfileBundleUrl(p.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `${p.name}.nbp`;
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleImportBundle(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    try {
      const buf = new Uint8Array(await file.arrayBuffer());
      await api.importProfileBundle(buf);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      e.target.value = "";
    }
  }

  async function handleDelete(id: string) {
    try {
      await api.deleteProfile(id);
      setSelectedIds((prev) => prev.filter((x) => x !== id));
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  function toggleSelect(id: string) {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }

  const sessionByProfile = new Map(sessions.map((s) => [s.profile_id, s]));
  const proxyById = new Map(proxies.map((px) => [px.id, px]));

  const filtered = profiles.filter((p) => {
    const matchesSearch =
      !search.trim() ||
      p.name.toLowerCase().includes(search.toLowerCase()) ||
      (p.group_id || "").toLowerCase().includes(search.toLowerCase());
    const matchesStatus = statusFilter === "all" || p.status === statusFilter;
    return matchesSearch && matchesStatus;
  });

  return (
    <div>
      <div className="header-row">
        <h2>环境管理 (Profiles)</h2>
        <div style={{ display: "flex", gap: 8 }}>
          <input
            ref={importInputRef}
            type="file"
            accept=".nbp"
            style={{ display: "none" }}
            onChange={(e) => void handleImportBundle(e)}
          />
          <button
            className="btn btn-secondary"
            onClick={() => importInputRef.current?.click()}
          >
            导入环境包 (.nbp)
          </button>
          <button className="btn btn-secondary" onClick={() => void refresh()}>
            刷新
          </button>
        </div>
      </div>

      {error && <div className="error-banner">{error}</div>}

      <form className="card" onSubmit={handleCreate}>
        <div className="form-grid">
          <input
            className="input"
            placeholder="环境名称（如：TikTok-US-01）"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <input
            className="input"
            placeholder="分组（可选，如：北美店铺）"
            value={groupId}
            onChange={(e) => setGroupId(e.target.value)}
          />
          <select
            className="select"
            value={osTarget}
            onChange={(e) =>
              setOsTarget(e.target.value as "windows" | "macos" | "linux")
            }
          >
            <option value="windows">Windows</option>
            <option value="macos">macOS</option>
            <option value="linux">Linux</option>
          </select>
          <select
            className="select"
            value={proxyId}
            onChange={(e) => setProxyId(e.target.value)}
          >
            <option value="">直连（无代理）</option>
            {proxies.map((px) => (
              <option key={px.id} value={px.id}>
                {px.name} ({px.country || px.scheme})
              </option>
            ))}
          </select>
          <button className="btn" type="submit">
            新建独立环境
          </button>
        </div>
      </form>

      <div className="card">
        <div className="form-grid" style={{ marginBottom: 14 }}>
          <input
            className="input"
            placeholder="搜索环境名称或分组..."
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <select
            className="select"
            value={statusFilter}
            onChange={(e) => setStatusFilter(e.target.value)}
          >
            <option value="all">全部状态</option>
            <option value="running">运行中</option>
            <option value="stopped">已停止</option>
            <option value="error">异常</option>
          </select>
          <div style={{ display: "flex", gap: 8 }}>
            <button
              className="btn btn-secondary"
              disabled={selectedIds.length === 0}
              onClick={() => void handleBatch("start")}
            >
              批量启动 ({selectedIds.length})
            </button>
            <button
              className="btn btn-secondary"
              disabled={selectedIds.length === 0}
              onClick={() => void handleBatch("stop")}
            >
              批量停止
            </button>
          </div>
        </div>

        <table className="table">
          <thead>
            <tr>
              <th>选</th>
              <th>名称 / 分组</th>
              <th>内核 / OS</th>
              <th>代理出口</th>
              <th>状态</th>
              <th>调试端口 / 网关</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {filtered.map((p) => {
              const sess = sessionByProfile.get(p.id);
              const px = p.proxy_id ? proxyById.get(p.proxy_id) : undefined;
              const badgeClass =
                p.status === "running"
                  ? "badge badge-running"
                  : p.status === "error"
                    ? "badge badge-error"
                    : "badge badge-stopped";
              return (
                <tr key={p.id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={selectedIds.includes(p.id)}
                      onChange={() => toggleSelect(p.id)}
                    />
                  </td>
                  <td>
                    <div>
                      <strong>{p.name}</strong>{" "}
                      {p.group_id && (
                        <small style={{ color: "var(--muted)" }}>[{p.group_id}]</small>
                      )}
                    </div>
                    {p.last_error && (
                      <small style={{ color: "#fca5a5" }}>{p.last_error}</small>
                    )}
                  </td>
                  <td>
                    {p.engine} / {p.os_target}
                  </td>
                  <td>
                    {px ? (
                      <span>
                        {px.country || px.scheme} · {px.exit_ip || px.host}
                      </span>
                    ) : (
                      <span style={{ color: "var(--muted)" }}>直连</span>
                    )}
                  </td>
                  <td>
                    <span className={badgeClass}>{p.status}</span>
                  </td>
                  <td>
                    {sess ? (
                      <code>
                        CDP:{sess.debug_port} | GW:{sess.local_proxy_port}
                      </code>
                    ) : (
                      `v${p.snapshot_version}`
                    )}
                  </td>
                  <td style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                    {p.status === "running" ? (
                      <button
                        className="btn btn-secondary"
                        onClick={() => void handleStop(p.id)}
                      >
                        停止
                      </button>
                    ) : (
                      <>
                        <button
                          className="btn"
                          onClick={() => void handleStart(p.id, false)}
                        >
                          启动
                        </button>
                        <button
                          className="btn btn-secondary"
                          onClick={() => void handleStart(p.id, true)}
                        >
                          自检启动
                        </button>
                      </>
                    )}
                    <button
                      className="btn btn-secondary"
                      onClick={() => setDetailProfile(p)}
                    >
                      详情
                    </button>
                    <button
                      className="btn btn-secondary"
                      onClick={() => void handleClone(p.id)}
                    >
                      克隆
                    </button>
                    <button
                      className="btn btn-secondary"
                      disabled={p.status === "running"}
                      onClick={() => void handleExport(p)}
                    >
                      导出
                    </button>
                    <button
                      className="btn btn-danger"
                      onClick={() => void handleDelete(p.id)}
                    >
                      删除
                    </button>
                  </td>
                </tr>
              );
            })}
            {filtered.length === 0 && (
              <tr>
                <td colSpan={7} style={{ color: "var(--muted)" }}>
                  暂无匹配环境，请创建或导入一个独立指纹环境。
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>

      {detailProfile && (
        <ProfileDetailModal
          profile={detailProfile}
          onClose={() => setDetailProfile(null)}
          onUpdated={async () => {
            await refresh();
          }}
        />
      )}
    </div>
  );
}
