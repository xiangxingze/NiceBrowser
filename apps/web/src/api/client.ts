import type {
  AuditLog,
  CookieExportResult,
  HealthInfo,
  KernelStatus,
  ProbeResult,
  Profile,
  ProxyConfig,
  Session,
  Snapshot,
  SyncTargetResult,
  TrafficStats,
  ValidationReport,
} from "../types/models";

interface AgentEndpoint {
  base_url: string;
  token: string;
}

let cachedEndpoint: AgentEndpoint | null = null;

export function isTauriRuntime(): boolean {
  return typeof window !== "undefined" && "__TAURI_INTERNALS__" in window;
}

async function resolveEndpoint(): Promise<AgentEndpoint> {
  if (cachedEndpoint) {
    return cachedEndpoint;
  }
  if (isTauriRuntime()) {
    const { invoke } = await import("@tauri-apps/api/core");
    cachedEndpoint = await invoke<AgentEndpoint>("get_agent_endpoint");
    return cachedEndpoint;
  }
  cachedEndpoint = {
    base_url: import.meta.env.VITE_AGENT_URL || "http://127.0.0.1:17890",
    token: import.meta.env.VITE_AGENT_TOKEN || "",
  };
  return cachedEndpoint;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const { base_url, token } = await resolveEndpoint();
  const headers = new Headers(init.headers);
  if (token) {
    headers.set("Authorization", `Bearer ${token}`);
  }
  if (init.body && !(init.body instanceof Uint8Array) && !(init.body instanceof ArrayBuffer) && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  const resp = await fetch(`${base_url}${path}`, {
    ...init,
    headers,
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) {
    throw new Error(data.error || `Request failed (${resp.status})`);
  }
  return data as T;
}

export async function subscribeEvents(
  onMessage: (event: string, payload: unknown) => void,
): Promise<() => void> {
  const controller = new AbortController();
  try {
    const { base_url, token } = await resolveEndpoint();
    const headers: Record<string, string> = {};
    if (token) {
      headers.Authorization = `Bearer ${token}`;
    }
    const resp = await fetch(`${base_url}/api/v1/events`, {
      headers,
      signal: controller.signal,
    });
    if (resp.ok && resp.body) {
      const reader = resp.body.getReader();
      const decoder = new TextDecoder();
      let buffer = "";
      void (async () => {
        try {
          while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            buffer += decoder.decode(value, { stream: true });
            const chunks = buffer.split("\n\n");
            buffer = chunks.pop() || "";
            for (const chunk of chunks) {
              const line = chunk.trim();
              if (!line.startsWith("data:")) continue;
              try {
                const parsed = JSON.parse(line.slice(5).trim()) as {
                  event: string;
                  payload?: unknown;
                };
                onMessage(parsed.event, parsed.payload);
              } catch {
                // Ignore malformed SSE lines
              }
            }
          }
        } catch {
          // Stream closed on unmount
        }
      })();
    }
  } catch {
    // Ignore initial connection errors when agent is still booting
  }
  return () => controller.abort();
}

export const desktopShell = {
  getDataDir: async (): Promise<string> => {
    if (!isTauriRuntime()) return "data/v2";
    const { invoke } = await import("@tauri-apps/api/core");
    return invoke<string>("get_data_dir");
  },
  openDataDir: async (): Promise<void> => {
    if (!isTauriRuntime()) return;
    const { invoke } = await import("@tauri-apps/api/core");
    await invoke("open_data_dir");
  },
  pickArchiveFile: async (): Promise<string | null> => {
    if (!isTauriRuntime()) return null;
    const { invoke } = await import("@tauri-apps/api/core");
    return invoke<string | null>("pick_archive_file");
  },
};

export const api = {
  health: () => request<HealthInfo>("/api/v1/health"),
  kernelStatus: () => request<KernelStatus[]>("/api/v1/kernel/status"),
  installKernel: (payload: { archive_path?: string; download_url?: string; version?: string }) =>
    request<KernelStatus>("/api/v1/kernel/install", {
      method: "POST",
      body: JSON.stringify(payload),
    }),

  listProfiles: () => request<Profile[]>("/api/v1/profiles"),
  createProfile: (payload: {
    name: string;
    engine?: string;
    os_target?: string;
    group_id?: string;
    tags?: string[];
    proxy_id?: string;
    fingerprint_json?: string;
    geoip_auto?: boolean;
    humanize?: boolean;
  }) =>
    request<Profile>("/api/v1/profiles", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  updateProfile: (
    id: string,
    payload: Partial<{
      name: string;
      group_id: string;
      tags: string[];
      proxy_id: string;
      fingerprint_json: string;
      geoip_auto: boolean;
      humanize: boolean;
    }>,
  ) =>
    request<Profile>(`/api/v1/profiles/${id}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    }),
  cloneProfile: (id: string, name?: string, copyStorage = false) =>
    request<Profile>(`/api/v1/profiles/${id}/clone`, {
      method: "POST",
      body: JSON.stringify({ name, copy_storage: copyStorage }),
    }),
  deleteProfile: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/profiles/${id}`, { method: "DELETE" }),
  exportProfileBundleUrl: async (id: string): Promise<Blob> => {
    const { base_url, token } = await resolveEndpoint();
    const resp = await fetch(`${base_url}/api/v1/profiles/${id}/export`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err.error || "导出失败");
    }
    return resp.blob();
  },
  importProfileBundle: (bytes: Uint8Array) =>
    request<Profile>("/api/v1/profiles/import", {
      method: "POST",
      headers: { "Content-Type": "application/octet-stream" },
      body: bytes as unknown as BodyInit,
    }),

  startProfile: (id: string, openUrl?: string) => {
    const q = openUrl ? `?open_url=${encodeURIComponent(openUrl)}` : "";
    return request<Session>(`/api/v1/profiles/${id}/start${q}`, {
      method: "POST",
    });
  },
  stopProfile: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/profiles/${id}/stop`, {
      method: "POST",
    }),

  validateFingerprint: (id: string) =>
    request<ValidationReport>(`/api/v1/profiles/${id}/fingerprint/validate`, {
      method: "POST",
    }),
  regenerateFingerprint: (id: string) =>
    request<Profile>(`/api/v1/profiles/${id}/fingerprint/regenerate`, {
      method: "POST",
    }),

  importCookies: (
    profileId: string,
    payload: { format: string; raw: string; default_domain?: string },
  ) =>
    request<{ ok: boolean; imported: number }>(
      `/api/v1/profiles/${profileId}/cookies/import`,
      { method: "POST", body: JSON.stringify(payload) },
    ),
  exportCookies: (profileId: string, format: "json" | "netscape" = "json") =>
    request<CookieExportResult>(
      `/api/v1/profiles/${profileId}/cookies/export?format=${format}`,
    ),

  listSnapshots: (profileId: string) =>
    request<Snapshot[]>(`/api/v1/profiles/${profileId}/snapshots`),
  createSnapshot: (profileId: string, note: string) =>
    request<Snapshot>(`/api/v1/profiles/${profileId}/snapshots`, {
      method: "POST",
      body: JSON.stringify({ note }),
    }),
  restoreSnapshot: (profileId: string, snapId: string) =>
    request<{ ok: boolean }>(
      `/api/v1/profiles/${profileId}/snapshots/${snapId}/restore`,
      { method: "POST" },
    ),

  cloudPush: (profileId: string) =>
    request<{ ok: boolean; bytes: number }>(`/api/v1/cloud/push/${profileId}`, {
      method: "POST",
    }),

  listProxies: () => request<ProxyConfig[]>("/api/v1/proxies"),
  createProxy: (payload: {
    name?: string;
    scheme: "socks5" | "http" | "https";
    host: string;
    port: number;
    username?: string;
    password?: string;
  }) =>
    request<ProxyConfig>("/api/v1/proxies", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  deleteProxy: (id: string) =>
    request<{ ok: boolean }>(`/api/v1/proxies/${id}`, { method: "DELETE" }),
  checkProxy: (proxyId: string) =>
    request<ProbeResult>("/api/v1/proxies/check", {
      method: "POST",
      body: JSON.stringify({ proxy_id: proxyId }),
    }),
  proxyStats: () => request<TrafficStats[]>("/api/v1/proxies/stats"),

  listSessions: () => request<Session[]>("/api/v1/sessions"),
  syncerBroadcast: (
    sessionIds: string[],
    command: { type: "navigate" | "ping"; url?: string },
  ) =>
    request<SyncTargetResult[]>("/api/v1/syncer/broadcast", {
      method: "POST",
      body: JSON.stringify({ session_ids: sessionIds, command }),
    }),
  listAuditLogs: () => request<AuditLog[]>("/api/v1/audit/logs"),
};
