package kernel

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/nicebrowser/fingerprint-browser/internal/core"
)

// ChromiumDriver reserves Phase 3 dual-kernel support for Chromium-based profiles.
type ChromiumDriver struct {
	BinDir string
}

// NewChromiumDriver initializes a Chromium driver stub.
func NewChromiumDriver(binDir string) *ChromiumDriver {
	return &ChromiumDriver{BinDir: binDir}
}

func (d *ChromiumDriver) Engine() core.EngineType {
	return core.EngineChromium
}

func (d *ChromiumDriver) execPath() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(d.BinDir, "chrome.exe")
	case "darwin":
		return filepath.Join(d.BinDir, "Chromium.app", "Contents", "MacOS", "Chromium")
	default:
		return filepath.Join(d.BinDir, "chrome")
	}
}

func (d *ChromiumDriver) Status() core.KernelStatus {
	p := d.execPath()
	info, err := os.Stat(p)
	installed := err == nil && !info.IsDir()
	return core.KernelStatus{
		Engine:    core.EngineChromium,
		Installed: installed,
		ExecPath:  p,
	}
}

func (d *ChromiumDriver) Launch(ctx context.Context, opts LaunchOptions) (*ProcessHandle, error) {
	execBin := d.execPath()
	if _, err := os.Stat(execBin); err != nil {
		return nil, fmt.Errorf("chromium kernel not installed at %s: %w", execBin, err)
	}
	if err := os.MkdirAll(opts.BrowserDataDir, 0o755); err != nil {
		return nil, err
	}

	debugPort := opts.DebugPort
	if debugPort == 0 {
		p, err := allocateFreePort()
		if err != nil {
			return nil, err
		}
		debugPort = p
	}

	args := []string{
		"--user-data-dir=" + opts.BrowserDataDir,
		fmt.Sprintf("--remote-debugging-port=%d", debugPort),
		"--no-first-run",
		"--no-default-browser-check",
	}
	if opts.LocalProxyPort > 0 {
		args = append(args, fmt.Sprintf("--proxy-server=http://127.0.0.1:%d", opts.LocalProxyPort))
	}
	if opts.Headless {
		args = append(args, "--headless=new")
	}
	if opts.OpenURL != "" {
		args = append(args, opts.OpenURL)
	}

	cmd := exec.Command(execBin, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		done <- cmd.Wait()
	}()

	return &ProcessHandle{
		Cmd:        cmd,
		PID:        cmd.Process.Pid,
		DebugPort:  debugPort,
		DebugWSURL: fmt.Sprintf("http://127.0.0.1:%d", debugPort),
		Done:       done,
	}, nil
}

func (d *ChromiumDriver) Stop(handle *ProcessHandle) error {
	if handle == nil || handle.Cmd == nil || handle.Cmd.Process == nil {
		return nil
	}
	_ = handle.Cmd.Process.Kill()
	select {
	case <-handle.Done:
	case <-time.After(2 * time.Second):
	}
	return nil
}
