export type EngineType = "camoufox" | "chromium";

export type ProfileStatus =
  | "stopped"
  | "starting"
  | "running"
  | "stopping"
  | "error";

export interface HealthInfo {
  status: string;
  version: string;
  node_id: string;
  cloud_sync: boolean;
  time: string;
}

export interface ProxyConfig {
  id: string;
  name: string;
  scheme: "socks5" | "http" | "https";
  host: string;
  port: number;
  username?: string;
  password?: string;
  has_password: boolean;
  exit_ip?: string;
  country?: string;
  timezone?: string;
  latency_ms?: number;
  created_at: string;
  updated_at: string;
}

export interface Profile {
  id: string;
  name: string;
  engine: EngineType;
  os_target: "windows" | "macos" | "linux";
  group_id?: string;
  tags?: string[];
  proxy_id?: string;
  fingerprint_json?: string;
  geoip_auto: boolean;
  humanize: boolean;
  storage_dir: string;
  snapshot_version: number;
  status: ProfileStatus;
  last_error?: string;
  created_at: string;
  updated_at: string;
}

export interface Session {
  id: string;
  profile_id: string;
  engine: string;
  pid: number;
  local_proxy_port: number;
  debug_port: number;
  debug_ws_url?: string;
  exit_ip?: string;
  started_at: string;
}

export interface Snapshot {
  id: string;
  profile_id: string;
  version: number;
  file_path: string;
  size_bytes: number;
  sha256: string;
  note?: string;
  created_at: string;
}

export interface KernelStatus {
  engine: EngineType;
  installed: boolean;
  version?: string;
  exec_path?: string;
  sha256?: string;
}

export interface AuditLog {
  id: number;
  timestamp: string;
  actor_id: string;
  profile_id?: string;
  action: string;
  target?: string;
  ip?: string;
  result: string;
  detail?: string;
}

export interface ProbeResult {
  reachable: boolean;
  exit_ip?: string;
  country?: string;
  timezone?: string;
  latency_ms: number;
  error?: string;
}

export interface ValidationIssue {
  field: string;
  severity: "error" | "warning";
  message: string;
}

export interface ValidationReport {
  valid: boolean;
  issues: ValidationIssue[];
}

export interface TrafficStats {
  profile_id: string;
  port: number;
  bytes_in: number;
  bytes_out: number;
}

export interface SyncTargetResult {
  session_id: string;
  profile_id: string;
  ok: boolean;
  error?: string;
}

export interface CookieExportResult {
  format: string;
  count: number;
  content: string;
}
