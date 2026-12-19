package manager

import (
	"io"
	"os"
	"os/exec"
	"syscall"

	"appimagemanager/internal/registry"
)

// Launch starts an installed app detached from the manager: the app keeps
// running when AppImageManager exits, and its output goes to the void.
func Launch(app *registry.App) error {
	if _, err := os.Stat(app.AppImage); err != nil {
		return err
	}
	cmd := exec.Command(app.AppImage)
	cmd.Dir = app.Dir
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
