import { useEffect, useState } from "react";
import { api } from "../api/client";
import type { Profile, Snapshot, ValidationReport } from "../types/models";

interface Props {
  profile: Profile;
  onClose: () => void;
  onUpdated: () => Promise<void>;
}

export function ProfileDetailModal({ profile, onClose, onUpdated }: Props) {
  const [tab, setTab] = useState<"fingerprint" | "snapshots" | "cookies">("fingerprint");
  const [fpText, setFpText] = useState(profile.fingerprint_json || "{}");
  const [validation, setValidation] = useState<ValidationReport | null>(null);
  const [snapshots, setSnapshots] = useState<Snapshot[]>([]);
  const [snapNote, setSnapNote] = useState("");
  const [cookieFormat, setCookieFormat] = useState<"auto" | "json" | "netscape" | "header">("auto");
  const [cookieRaw, setCookieRaw] = useState("");
  const [defaultDomain, setDefaultDomain] = useState("");
  const [statusMsg, setStatusMsg] = useState("");
  const [errMsg, setErrMsg] = useState("");

  async function loadSnapshots() {
    try {
      setSnapshots(await api.listSnapshots(profile.id));
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  useEffect(() => {
    setFpText(profile.fingerprint_json || "{}");
    void loadSnapshots();
  }, [profile]);

  async function saveFingerprint() {
    try {
      await api.updateProfile(profile.id, { fingerprint_json: fpText });
      setStatusMsg("指纹配置已保存");
      setErrMsg("");
      await onUpdated();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function validateFP() {
    try {
      const res = await api.validateFingerprint(profile.id);
      setValidation(res);
      setErrMsg("");
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function regenerateFP() {
    try {
      const updated = await api.regenerateFingerprint(profile.id);
      setFpText(updated.fingerprint_json || "{}");
      setStatusMsg("已重新生成独立指纹种子");
      setErrMsg("");
      await onUpdated();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function createSnap() {
    try {
      await api.createSnapshot(profile.id, snapNote.trim() || "manual snapshot");
      setSnapNote("");
      setStatusMsg("加密快照已创建");
      setErrMsg("");
      await loadSnapshots();
      await onUpdated();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function restoreSnap(snapId: string) {
    try {
      await api.restoreSnapshot(profile.id, snapId);
      setStatusMsg("快照已还原到持久化目录");
      setErrMsg("");
      await onUpdated();
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function importCookies() {
    try {
      const res = await api.importCookies(profile.id, {
        format: cookieFormat,
        raw: cookieRaw,
        default_domain: defaultDomain.trim() || undefined,
      });
      setStatusMsg(`成功导入 ${res.imported} 条 Cookie`);
      setErrMsg("");
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  async function exportCookies(fmt: "json" | "netscape") {
    try {
      const res = await api.exportCookies(profile.id, fmt);
      setCookieRaw(res.content);
      setStatusMsg(`已导出 ${res.count} 条 Cookie (${res.format})`);
      setErrMsg("");
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <div
      style={{
        position: "fixed",
        inset: 0,
        background: "rgba(2, 6, 23, 0.78)",
        display: "flex",
        justifyContent: "center",
        alignItems: "center",
        padding: 24,
        zIndex: 50,
      }}
    >
      <div className="card" style={{ width: "min(860px, 100%)", maxHeight: "90vh", overflowY: "auto" }}>
        <div className="header-row">
          <div>
            <h3 style={{ margin: 0 }}>{profile.name} — 环境详情</h3>
            <small style={{ color: "var(--muted)" }}>{profile.storage_dir}</small>
          </div>
          <button className="btn btn-secondary" onClick={onClose}>
            关闭
          </button>
        </div>

        <div style={{ display: "flex", gap: 8, marginBottom: 14 }}>
          <button
            className={`btn ${tab === "fingerprint" ? "" : "btn-secondary"}`}
            onClick={() => setTab("fingerprint")}
          >
            指纹与校验
          </button>
          <button
            className={`btn ${tab === "snapshots" ? "" : "btn-secondary"}`}
            onClick={() => setTab("snapshots")}
          >
            加密快照 ({snapshots.length})
          </button>
          <button
            className={`btn ${tab === "cookies" ? "" : "btn-secondary"}`}
            onClick={() => setTab("cookies")}
          >
            Cookie 导入导出
          </button>
        </div>

        {errMsg && <div className="error-banner">{errMsg}</div>}
        {statusMsg && (
          <div
            style={{
              background: "rgba(34, 197, 94, 0.16)",
              border: "1px solid rgba(34, 197, 94, 0.4)",
              color: "#bbf7d0",
              padding: "8px 12px",
              borderRadius: 8,
              marginBottom: 12,
            }}
          >
            {statusMsg}
          </div>
        )}

        {tab === "fingerprint" && (
          <div>
            <textarea
              className="input"
              rows={11}
              style={{ fontFamily: "monospace", marginBottom: 10 }}
              value={fpText}
              onChange={(e) => setFpText(e.target.value)}
            />
            <div style={{ display: "flex", gap: 8, marginBottom: 12 }}>
              <button className="btn" onClick={() => void saveFingerprint()}>
                保存指纹 JSON
              </button>
              <button className="btn btn-secondary" onClick={() => void validateFP()}>
                一致性规则校验
              </button>
              <button
                className="btn btn-secondary"
                disabled={profile.status === "running"}
                onClick={() => void regenerateFP()}
              >
                重新随机生成种子
              </button>
            </div>
            {validation && (
              <div className="card" style={{ background: "var(--bg)" }}>
                <strong>校验结论：{validation.valid ? "通过" : "存在冲突"}</strong>
                {validation.issues.length === 0 ? (
                  <p style={{ color: "#86efac", marginBottom: 0 }}>所有硬件、平台与时区规则一致。</p>
                ) : (
                  <ul>
                    {validation.issues.map((iss, idx) => (
                      <li key={idx} style={{ color: iss.severity === "error" ? "#fca5a5" : "#fde68a" }}>
                        [{iss.severity}] {iss.field}: {iss.message}
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        )}

        {tab === "snapshots" && (
          <div>
            <div className="form-grid">
              <input
                className="input"
                placeholder="快照备注（如：已完成二步验证登录）"
                value={snapNote}
                onChange={(e) => setSnapNote(e.target.value)}
              />
              <button
                className="btn"
                disabled={profile.status === "running"}
                onClick={() => void createSnap()}
              >
                打包加密快照 (AES-GCM)
              </button>
            </div>
            <table className="table">
              <thead>
                <tr>
                  <th>版本</th>
                  <th>备注</th>
                  <th>体积</th>
                  <th>时间</th>
                  <th>操作</th>
                </tr>
              </thead>
              <tbody>
                {snapshots.map((sn) => (
                  <tr key={sn.id}>
                    <td>v{sn.version}</td>
                    <td>{sn.note || "-"}</td>
                    <td>{(sn.size_bytes / 1024).toFixed(1)} KB</td>
                    <td>{new Date(sn.created_at).toLocaleString()}</td>
                    <td>
                      <button
                        className="btn btn-secondary"
                        disabled={profile.status === "running"}
                        onClick={() => void restoreSnap(sn.id)}
                      >
                        回滚到此版本
                      </button>
                    </td>
                  </tr>
                ))}
                {snapshots.length === 0 && (
                  <tr>
                    <td colSpan={5} style={{ color: "var(--muted)" }}>
                      暂无历史快照（停止环境后可创建）。
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}

        {tab === "cookies" && (
          <div>
            <div className="form-grid">
              <select
                className="select"
                value={cookieFormat}
                onChange={(e) =>
                  setCookieFormat(e.target.value as "auto" | "json" | "netscape" | "header")
                }
              >
                <option value="auto">自动识别 (JSON / Netscape / Header)</option>
                <option value="json">JSON 数组</option>
                <option value="netscape">Netscape cookies.txt</option>
                <option value="header">Name=Value; 串</option>
              </select>
              <input
                className="input"
                placeholder="默认域名（Header 模式必填，如 .example.com）"
                value={defaultDomain}
                onChange={(e) => setDefaultDomain(e.target.value)}
              />
            </div>
            <textarea
              className="input"
              rows={9}
              style={{ fontFamily: "monospace", marginBottom: 10 }}
              placeholder="在此粘贴 Cookie 内容或点击下方按钮导出..."
              value={cookieRaw}
              onChange={(e) => setCookieRaw(e.target.value)}
            />
            <div style={{ display: "flex", gap: 8 }}>
              <button
                className="btn"
                disabled={profile.status === "running"}
                onClick={() => void importCookies()}
              >
                写入 cookies.sqlite
              </button>
              <button
                className="btn btn-secondary"
                disabled={profile.status === "running"}
                onClick={() => void exportCookies("json")}
              >
                导出 JSON
              </button>
              <button
                className="btn btn-secondary"
                disabled={profile.status === "running"}
                onClick={() => void exportCookies("netscape")}
              >
                导出 Netscape
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
