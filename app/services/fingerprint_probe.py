from starlette.concurrency import run_in_threadpool

PROBE_JS = r"""
() => {
  const canvasHash = (() => {
    const c = document.createElement('canvas');
    c.width = 240; c.height = 60;
    const x = c.getContext('2d');
    x.textBaseline = 'top';
    x.font = '14px Arial';
    x.fillStyle = '#f60';
    x.fillRect(0, 0, 120, 30);
    x.fillStyle = '#069';
    x.fillText('fp-skeleton', 2, 2);
    const data = c.toDataURL();
    return data.slice(-64);
  })();

  const webgl = (() => {
    try {
      const c = document.createElement('canvas');
      const gl = c.getContext('webgl') || c.getContext('experimental-webgl');
      if (!gl) return null;
      const ext = gl.getExtension('WEBGL_debug_renderer_info');
      return {
        vendor: ext ? gl.getParameter(ext.UNMASKED_VENDOR_WEBGL) : gl.getParameter(gl.VENDOR),
        renderer: ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER),
        version: gl.getParameter(gl.VERSION)
      };
    } catch (e) {
      return { error: String(e) };
    }
  })();

  return {
    ua: navigator.userAgent,
    platform: navigator.platform,
    languages: navigator.languages,
    hardwareConcurrency: navigator.hardwareConcurrency,
    deviceMemory: navigator.deviceMemory ?? null,
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    screen: {
      width: screen.width,
      height: screen.height,
      availWidth: screen.availWidth,
      availHeight: screen.availHeight,
      colorDepth: screen.colorDepth,
      pixelRatio: window.devicePixelRatio
    },
    webdriver: navigator.webdriver,
    canvasTail: canvasHash,
    webgl: webgl
  };
}
"""


async def collect(page) -> dict:
    """在当前页面采集指纹自检数据。"""
    return await run_in_threadpool(page.evaluate, PROBE_JS)
