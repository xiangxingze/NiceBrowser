package api

import "net/http"

const probeHTMLPage = `<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8" />
  <title>NiceBrowser 指纹一致性自检页</title>
  <style>
    body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; background: #0f172a; color: #e2e8f0; margin: 0; padding: 24px; }
    .card { max-width: 920px; margin: 0 auto; background: #1e293b; border: 1px solid #334155; border-radius: 12px; padding: 20px; }
    h1 { margin-top: 0; font-size: 20px; color: #38bdf8; }
    table { width: 100%; border-collapse: collapse; margin-top: 12px; font-size: 14px; }
    th, td { text-align: left; padding: 8px 10px; border-bottom: 1px solid #334155; vertical-align: top; }
    th { width: 220px; color: #94a3b8; }
    code { color: #a5f3fc; word-break: break-all; }
    .ok { color: #4ade80; font-weight: 600; }
    .warn { color: #f87171; font-weight: 600; }
  </style>
</head>
<body>
  <div class="card">
    <h1>NiceBrowser 本地指纹一致性自检（零外联探测）</h1>
    <p id="summary">正在采集浏览器指纹...</p>
    <table id="rows"></table>
  </div>
  <script>
    (async function runProbe() {
      const canvasTail = (() => {
        const c = document.createElement('canvas');
        c.width = 240; c.height = 60;
        const x = c.getContext('2d');
        x.textBaseline = 'top';
        x.font = '14px Arial';
        x.fillStyle = '#f60';
        x.fillRect(0, 0, 120, 30);
        x.fillStyle = '#069';
        x.fillText('nicebrowser-v2-probe', 2, 2);
        return c.toDataURL().slice(-64);
      })();

      const webgl = (() => {
        try {
          const c = document.createElement('canvas');
          const gl = c.getContext('webgl') || c.getContext('experimental-webgl');
          if (!gl) return { error: 'unavailable' };
          const ext = gl.getExtension('WEBGL_debug_renderer_info');
          return {
            vendor: ext ? gl.getParameter(ext.UNMASKED_VENDOR_WEBGL) : gl.getParameter(gl.VENDOR),
            renderer: ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER),
          };
        } catch (e) {
          return { error: String(e) };
        }
      })();

      const webrtcIPs = await new Promise((resolve) => {
        try {
          const ips = new Set();
          const pc = new RTCPeerConnection({ iceServers: [] });
          pc.createDataChannel('');
          pc.onicecandidate = (ev) => {
            if (!ev || !ev.candidate) {
              pc.close();
              resolve(Array.from(ips));
              return;
            }
            const m = /([0-9]{1,3}(\.[0-9]{1,3}){3})/.exec(ev.candidate.candidate || '');
            if (m) ips.add(m[1]);
          };
          pc.createOffer().then((o) => pc.setLocalDescription(o)).catch(() => resolve([]));
          setTimeout(() => resolve(Array.from(ips)), 1200);
        } catch {
          resolve([]);
        }
      });

      const report = [
        ['navigator.userAgent', navigator.userAgent],
        ['navigator.platform', navigator.platform],
        ['navigator.languages', JSON.stringify(navigator.languages)],
        ['hardwareConcurrency / deviceMemory', navigator.hardwareConcurrency + ' / ' + (navigator.deviceMemory ?? 'n/a')],
        ['Intl Timezone', Intl.DateTimeFormat().resolvedOptions().timeZone],
        ['Screen / DPR', screen.width + 'x' + screen.height + ' @ ' + window.devicePixelRatio],
        ['navigator.webdriver', String(navigator.webdriver)],
        ['WebGL Vendor / Renderer', (webgl.vendor || '') + ' | ' + (webgl.renderer || webgl.error || '')],
        ['Canvas Tail Hash', canvasTail],
        ['WebRTC Local Candidates', webrtcIPs.length ? webrtcIPs.join(', ') : 'None (Protected)'],
      ];

      const tbody = document.getElementById('rows');
      for (const [k, v] of report) {
        const tr = document.createElement('tr');
        tr.innerHTML = '<th>' + k + '</th><td><code>' + v.replace(/</g, '&lt;') + '</code></td>';
        tbody.appendChild(tr);
      }

      const leaked = webrtcIPs.some((ip) => !ip.startsWith('0.0.0.0'));
      const summary = document.getElementById('summary');
      if (navigator.webdriver === true || leaked) {
        summary.className = 'warn';
        summary.textContent = '警告：检测到 webdriver 暴露或 WebRTC 本地 IP 候选，请检查内核配置！';
      } else {
        summary.className = 'ok';
        summary.textContent = '自检通过：navigator.webdriver 未暴露，WebRTC 本地候选已受控，指纹参数已固定。';
      }
      window.__NICEBROWSER_PROBE__ = { report, webrtcIPs };
    })();
  </script>
</body>
</html>`

func (s *Server) handleProbePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(probeHTMLPage))
}
