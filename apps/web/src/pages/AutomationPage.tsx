import { useEffect, useState } from "react";
import { api } from "../api/client";
import type { Session, SyncTargetResult, TrafficStats } from "../types/models";

export function AutomationPage() {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [stats, setStats] = useState<TrafficStats[]>([]);
  const [selected, setSelected] = useState<string[]>([]);
  const [targetUrl, setTargetUrl] = useState("https://example.com");
  const [results, setResults] = useState<SyncTargetResult[]>([]);
  const [error, setError] = useState("");

  async function refresh() {
    try {
      const [s, st] = await Promise.all([api.listSessions(), api.proxyStats()]);
      setSessions(s);
      setStats(st);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  useEffect(() => {
    void refresh();
  }, []);

  async function broadcastNavigate() {
    try {
      const res = await api.syncerBroadcast(selected, {
        type: "navigate",
        url: targetUrl.trim(),
      });
      setResults(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  function toggleSession(id: string) {
    setSelected((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }

  const statByProfile = new Map(stats.map((s) => [s.profile_id, s]));

  return (
    <div>
      <div className="header-row">
        <h2>群控同步 & 自动化端点</h2>
        <button className="btn btn-secondary" onClick={() => void refresh()}>
          刷新
        </button>
      </div>

      {error && <div className="error-banner">{error}</div>}

      <div className="card">
        <h3>多窗口群控广播</h3>
        <div className="form-grid">
          <input
            className="input"
            placeholder="输入目标 URL 同步打开标签页..."
            value={targetUrl}
            onChange={(e) => setTargetUrl(e.target.value)}
          />
          <button
            className="btn"
            disabled={sessions.length === 0}
            onClick={() => void broadcastNavigate()}
          >
            广播打开 URL（{selected.length > 0 ? `已选 ${selected.length}` : "全部会话"}）
          </button>
        </div>
        {results.length > 0 && (
          <ul>
            {results.map((r) => (
              <li key={r.session_id} style={{ color: r.ok ? "#86efac" : "#fca5a5" }}>
                Session {r.session_id.slice(0, 8)}: {r.ok ? "OK" : r.error}
              </li>
            ))}
          </ul>
        )}
      </div>

      <div className="card">
        <h3>运行中会话与 Playwright 接管端点</h3>
        <table className="table">
          <thead>
            <tr>
              <th>选</th>
              <th>Profile ID</th>
              <th>PID</th>
              <th>出口 IP</th>
              <th>网关流量 (In / Out)</th>
              <th>调试端口 / WS URL</th>
            </tr>
          </thead>
          <tbody>
            {sessions.map((s) => {
              const st = statByProfile.get(s.profile_id);
              return (
                <tr key={s.id}>
                  <td>
                    <input
                      type="checkbox"
                      checked={selected.includes(s.id)}
                      onChange={() => toggleSession(s.id)}
                    />
                  </td>
                  <td><code>{s.profile_id.slice(0, 8)}</code></td>
                  <td>{s.pid}</td>
                  <td>{s.exit_ip || "直连"}</td>
                  <td>
                    {st
                      ? `${(st.bytes_in / 1024).toFixed(1)} KB / ${(st.bytes_out / 1024).toFixed(1)} KB`
                      : "-"}
                  </td>
                  <td>
                    <code>{s.debug_ws_url || `127.0.0.1:${s.debug_port}`}</code>
                  </td>
                </tr>
              );
            })}
            {sessions.length === 0 && (
              <tr>
                <td colSpan={6} style={{ color: "var(--muted)" }}>
                  当前无运行中会话。
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
