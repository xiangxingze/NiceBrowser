import { useState } from "react";
import { AutomationPage } from "./pages/AutomationPage";
import { ProfilesPage } from "./pages/ProfilesPage";
import { ProxiesPage } from "./pages/ProxiesPage";
import { SettingsPage } from "./pages/SettingsPage";

type Tab = "profiles" | "proxies" | "automation" | "settings";

export function App() {
  const [tab, setTab] = useState<Tab>("profiles");

  return (
    <div className="layout">
      <aside className="sidebar">
        <div className="brand">NiceBrowser v2</div>
        <button
          className={`nav-btn ${tab === "profiles" ? "active" : ""}`}
          onClick={() => setTab("profiles")}
        >
          环境管理
        </button>
        <button
          className={`nav-btn ${tab === "proxies" ? "active" : ""}`}
          onClick={() => setTab("proxies")}
        >
          代理网关
        </button>
        <button
          className={`nav-btn ${tab === "automation" ? "active" : ""}`}
          onClick={() => setTab("automation")}
        >
          群控与自动化
        </button>
        <button
          className={`nav-btn ${tab === "settings" ? "active" : ""}`}
          onClick={() => setTab("settings")}
        >
          内核与审计
        </button>
      </aside>
      <main className="content">
        {tab === "profiles" && <ProfilesPage />}
        {tab === "proxies" && <ProxiesPage />}
        {tab === "automation" && <AutomationPage />}
        {tab === "settings" && <SettingsPage />}
      </main>
    </div>
  );
}
