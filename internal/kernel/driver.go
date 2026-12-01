package kernel

import (
	"context"
	"os/exec"

	"github.com/nicebrowser/fingerprint-browser/internal/core"
)

// LaunchOptions provides runtime arguments for starting an isolated browser kernel process.
type LaunchOptions struct {
	Profile        *core.Profile
	BrowserDataDir string
	LocalProxyPort int // 0 means direct (only allowed when profile has no proxy configured)
	DebugPort      int
	Headless       bool
	OpenURL        string
}

// ProcessHandle tracks a running child browser process.
type ProcessHandle struct {
	Cmd        *exec.Cmd
	PID        int
	DebugPort  int
	DebugWSURL string
	Done       chan error
}

// Driver abstracts browser kernel launch and inspection (Camoufox / Chromium).
type Driver interface {
	Engine() core.EngineType
	Status() core.KernelStatus
	Launch(ctx context.Context, opts LaunchOptions) (*ProcessHandle, error)
	Stop(handle *ProcessHandle) error
}
