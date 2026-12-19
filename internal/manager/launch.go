package manager

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"appimagemanager/internal/registry"
)

// LaunchFile starts an unmanaged AppImage directly, without installing it.
// The file is never modified: a missing executable bit surfaces as an
// error from the OS.
func LaunchFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	return startDetached(exec.Command(path), filepath.Dir(path))
}

// Launch starts an installed app detached from the manager: the app keeps
// running when AppImageManager exits, and its output goes to the void.
func Launch(app *registry.App) error {
	if _, err := os.Stat(app.AppImage); err != nil {
		return err
	}
	return startDetached(exec.Command(app.AppImage), app.Dir)
}

// startDetached runs cmd in its own session, detached from the manager.
func startDetached(cmd *exec.Cmd, workDir string) error {
	cmd.Dir = workDir
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	// Reap the child when it exits so it does not linger as a zombie.
	go func() { _ = cmd.Wait() }()
	return nil
}
