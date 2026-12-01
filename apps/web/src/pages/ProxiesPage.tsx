import { useEffect, useState } from "react";
import { api } from "../api/client";
import type { ProxyConfig } from "../types/models";

export function ProxiesPage() {
  const [proxies, setProxies] = useState<ProxyConfig[]>([]);
  const [name, setName] = useState("");
  const [scheme, setScheme] = useState<"socks5" | "http" | "https">("socks5");
  const [host, setHost] = useState("");
  const [port, setPort] = useState("1080");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [checkingId, setCheckingId] = useState<string>("");
  const [error, setError] = useState("");

  async function refresh() {
    try {
      setProxies(await api.listProxies());
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  useEffect(() => {
    void refresh();
  }, []);

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!host.trim()) return;
    try {
      await api.createProxy({
        name: name.trim() || undefined,
        scheme,
        host: host.trim(),
        port: Number(port) || 1080,
        username: username.trim() || undefined,
        password: password || undefined,
      });
      setName("");
      setHost("");
      setUsername("");
      setPassword("");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleCheck(id: string) {
    setCheckingId(id);
    try {
      const res = await api.checkProxy(id);
      if (!res.reachable) {
        setError(`代理不可达: ${res.error || "连接失败"}`);
      } else {
        setError("");
      }
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setCheckingId("");
    }
  }

  async function handleDelete(id: string) {
    try {
      await api.deleteProxy(id);
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <div>
      <div className="header-row">
        <h2>代理网关池 (Proxies)</h2>
        <button className="btn btn-secondary" onClick={() => void refresh()}>
          刷新
        </button>
      </div>

      {error && <div className="error-banner">{error}</div>}

      <form className="card" onSubmit={handleCreate}>
        <div className="form-grid">
          <input
            className="input"
            placeholder="名称（可选）"
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <select
            className="select"
            value={scheme}
            onChange={(e) =>
              setScheme(e.target.value as "socks5" | "http" | "https")
            }
          >
            <option value="socks5">SOCKS5</option>
            <option value="http">HTTP</option>
            <option value="https">HTTPS</option>
          </select>
          <input
            className="input"
            placeholder="Host / IP"
            value={host}
            onChange={(e) => setHost(e.target.value)}
          />
          <input
            className="input"
            placeholder="端口"
            value={port}
            onChange={(e) => setPort(e.target.value)}
          />
          <input
            className="input"
            placeholder="用户名（可选）"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
          />
          <input
            className="input"
            type="password"
            placeholder="密码（AES-GCM 加密）"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
          <button className="btn" type="submit">
            添加代理
          </button>
        </div>
      </form>

      <div className="card">
        <table className="table">
          <thead>
            <tr>
              <th>名称</th>
              <th>地址</th>
              <th>鉴权</th>
              <th>出口 IP / 国家 / 时区</th>
              <th>延迟</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {proxies.map((px) => (
              <tr key={px.id}>
                <td>{px.name}</td>
                <td>
                  <code>
                    {px.scheme}://{px.host}:{px.port}
                  </code>
                </td>
                <td>{px.has_password ? "已加密托管" : "无"}</td>
                <td>
                  {px.exit_ip ? (
                    <span>
                      {px.exit_ip} ({px.country || "?"} / {px.timezone || "?"})
                    </span>
                  ) : (
                    <span style={{ color: "var(--muted)" }}>未测速</span>
                  )}
                </td>
                <td>{px.latency_ms ? `${px.latency_ms} ms` : "-"}</td>
                <td style={{ display: "flex", gap: 8 }}>
                  <button
                    className="btn btn-secondary"
                    disabled={checkingId === px.id}
                    onClick={() => void handleCheck(px.id)}
                  >
                    {checkingId === px.id ? "探测中..." : "测速验真"}
                  </button>
                  <button
                    className="btn btn-danger"
                    onClick={() => void handleDelete(px.id)}
                  >
                    删除
                  </button>
                </td>
              </tr>
            ))}
            {proxies.length === 0 && (
              <tr>
                <td colSpan={6} style={{ color: "var(--muted)" }}>
                  暂无代理配置。
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
