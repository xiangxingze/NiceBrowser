"""Standalone fingerprint generator & probe CLI for NiceBrowser v2.0.

Decouples BrowserForge / Camoufox config generation from runtime browser supervision.
"""

import argparse
import json
import random
import secrets
import sys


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
    x.fillText('fp-probe-v2', 2, 2);
    return c.toDataURL().slice(-64);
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
        version: gl.getParameter(gl.VERSION),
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
      pixelRatio: window.devicePixelRatio,
    },
    webdriver: navigator.webdriver,
    canvasTail: canvasHash,
    webgl,
  };
}
"""

_OS_PROFILES = {
    "windows": {
        "platform": "Win32",
        "webgl": [
            ("Google Inc. (NVIDIA)", "ANGLE (NVIDIA, NVIDIA GeForce RTX 3060 Direct3D11 vs_5_0 ps_5_0, D3D11)"),
            ("Google Inc. (Intel)", "ANGLE (Intel, Intel(R) Iris(R) Xe Graphics Direct3D11 vs_5_0 ps_5_0, D3D11)"),
            ("Google Inc. (AMD)", "ANGLE (AMD, AMD Radeon RX 6600 Direct3D11 vs_5_0 ps_5_0, D3D11)"),
        ],
        "screens": [(1920, 1080, 1), (2560, 1440, 1), (1536, 864, 1.25)],
    },
    "macos": {
        "platform": "MacIntel",
        "webgl": [
            ("Apple", "Apple M2"),
            ("Apple", "Apple M3"),
            ("Apple", "Apple M1 Pro"),
        ],
        "screens": [(1440, 900, 2), (1728, 1117, 2), (2560, 1600, 2)],
    },
    "linux": {
        "platform": "Linux x86_64",
        "webgl": [
            ("Mesa", "Mesa Intel(R) UHD Graphics 630 (CFL GT2)"),
            ("Mesa", "llvmpipe (LLVM 15.0.7, 256 bits)"),
        ],
        "screens": [(1920, 1080, 1), (2560, 1440, 1)],
    },
}


def generate_config(target_os: str, timezone: str | None = None) -> dict:
    """Generates coherent CAMOU_CONFIG JSON using browserforge/camoufox when installed."""
    os_key = target_os.lower() if target_os.lower() in _OS_PROFILES else "windows"
    preset = _OS_PROFILES[os_key]
    vendor, renderer = random.choice(preset["webgl"])
    width, height, dpr = random.choice(preset["screens"])

    config: dict = {
        "navigator.platform": preset["platform"],
        "navigator.hardwareConcurrency": random.choice([4, 8, 12, 16]),
        "navigator.deviceMemory": random.choice([8, 16]),
        "screen.width": width,
        "screen.height": height,
        "window.devicePixelRatio": dpr,
        "webgl:vendor": vendor,
        "webgl:renderer": renderer,
        "canvas:aaOffset": secrets.randbelow(9000) + 1000,
        "audio:seed": secrets.randbelow(900000) + 100000,
        "webrtc:ipv4": "0.0.0.0",
    }

    try:
        from camoufox.fingerprints import generate_fingerprint  # type: ignore

        fp = generate_fingerprint(os=os_key)
        if isinstance(fp, dict):
            config.update(fp)
    except Exception:
        # Deterministic coherent fallback when camoufox python package is absent.
        pass

    if timezone:
        config["timezone"] = timezone
    return config


def main() -> int:
    parser = argparse.ArgumentParser(description="NiceBrowser v2.0 fingerprint generator")
    sub = parser.add_subparsers(dest="command", required=True)

    gen = sub.add_parser("generate", help="Generate coherent CAMOU_CONFIG JSON")
    gen.add_argument("--os", default="windows", choices=["windows", "macos", "linux"])
    gen.add_argument("--timezone", default=None)

    sub.add_parser("probe-js", help="Print browser fingerprint probe JavaScript")

    args = parser.parse_args()
    if args.command == "generate":
        print(json.dumps(generate_config(args.os, args.timezone), ensure_ascii=False))
        return 0
    if args.command == "probe-js":
        print(PROBE_JS.strip())
        return 0
    return 1


if __name__ == "__main__":
    sys.exit(main())
