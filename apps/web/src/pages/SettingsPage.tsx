import { useEffect, useState } from "react";
import { api, desktopShell, isTauriRuntime, subscribeEvents } from "../api/client";
import type { AuditLog, HealthInfo, KernelStatus } from "../types/models";

export function SettingsPage() {
  const [health, setHealth] = useState<HealthInfo | null>(null);
  const [kernels, setKernels] = useState<KernelStatus[]>([]);
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [dataDir, setDataDir] = useState("");
  const [archivePath, setArchivePath] = useState("");
  const [installProgress, setInstallProgress] = useState("");
  const [error, setError] = useState("");

  async function refresh() {
    try {
      const [h, k, l, dir] = await Promise.all([
        api.health(),
        api.kernelStatus(),
        api.listAuditLogs(),
        desktopShell.getDataDir(),
      ]);
      setHealth(h);
      setKernels(k);
      setLogs(l);
      setDataDir(dir);
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  useEffect(() => {
    void refresh();
    let cancelFn: (() => void) | undefined;
    void subscribeEvents((ev, payload) => {
      if (ev === "kernel.install.progress" && payload && typeof payload === "object") {
        const p = payload as { stage?: string; percent?: number };
        setInstallProgress(`${p.stage || "installing"} (${p.percent || 0}%)`);
      }
    }).then((fn) => {
      cancelFn = fn;
    });
    return () => cancelFn?.();
  }, []);

  async function installOnline() {
    setInstallProgress("starting download...");
    try {
      await api.installKernel({});
      setInstallProgress("installed");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setInstallProgress("");
    }
  }

  async function pickAndInstallArchive() {
    const chosen = await desktopShell.pickArchiveFile();
    const target = chosen || archivePath.trim();
    if (!target) return;
    setArchivePath(target);
    setInstallProgress("extracting offline package...");
    try {
      await api.installKernel({ archive_path: target });
      setInstallProgress("installed");
      await refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setInstallProgress("");
    }
  }

  return (
    <div>
      <div className="header-row">
        <h2>内核管理、存储与审计日志</h2>
        <button className="btn btn-secondary" onClick={() => void refresh()}>
          刷新
        </button>
      </div>

      {error && <div className="error-banner">{error}</div>}

      <div className="card">
        <h3>节点状态与数据目录</h3>
        <p style={{ margin: "6px 0" }}>
          节点 ID：<code>{health?.node_id || "-"}</code> · 云端同步：
          <strong>{health?.cloud_sync ? "已接入中心服务" : "纯本地离线模式"}</strong>
        </p>
        <div style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap" }}>
          <span>数据目录：<code>{dataDir || "-"}</code></span>
          {isTauriRuntime() && (
            <button
              className="btn btn-secondary"
              onClick={() => void desktopShell.openDataDir()}
            >
              打开数据目录
            </button>
          )}
        </div>
      </div>

      <div className="card">
        <h3>浏览器内核管理</h3>
        <div className="form-grid" style={{ marginBottom: 12 }}>
          <button className="btn" onClick={() => void installOnline()}>
            在线下载安装 Camoufox 内核
          </button>
          <input
            className="input"
            placeholder="或填写离线安装包路径 (.zip / .tar.gz)"
            value={archivePath}
            onChange={(e) => setArchivePath(e.target.value)}
          />
          <button
            className="btn btn-secondary"
            onClick={() => void pickAndInstallArchive()}
          >
            {isTauriRuntime() ? "选择离线包并安装" : "安装指定离线包"}
          </button>
        </div>
        {installProgress && (
          <p style={{ color: "var(--accent)" }}>安装进度：{installProgress}</p>
        )}
        <table className="table">
          <thead>
            <tr>
              <th>引擎</th>
              <th>安装状态</th>
              <th>版本</th>
              <th>二进制路径</th>
            </tr>
          </thead>
          <tbody>
            {kernels.map((k) => (
              <tr key={k.engine}>
                <td>{k.engine}</td>
                <td>
                  <span
                    className={
                      k.installed
                        ? "badge badge-running"
                        : "badge badge-stopped"
                    }
                  >
                    {k.installed ? "已就绪" : "未安装"}
                  </span>
                </td>
                <td>{k.version || "-"}</td>
                <td>
                  <code>{k.exec_path || "-"}</code>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="card">
        <h3>本地脱敏审计日志</h3>
        <table className="table">
          <thead>
            <tr>
              <th>时间</th>
              <th>操作</th>
              <th>对象</th>
              <th>结果</th>
              <th>详情</th>
            </tr>
          </thead>
          <tbody>
            {logs.map((l) => (
              <tr key={l.id}>
                <td>{new Date(l.timestamp).toLocaleString()}</td>
                <td>{l.action}</td>
                <td>{l.target || l.profile_id || "-"}</td>
                <td>{l.result}</td>
                <td>{l.detail || "-"}</td>
              </tr>
            ))}
            {logs.length === 0 && (
              <tr>
                <td colSpan={5} style={{ color: "var(--muted)" }}>
                  暂无审计记录。
                </td>
              </tr>
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
