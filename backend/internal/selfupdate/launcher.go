package selfupdate

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Environment handed from the image binary to the installed one.
const (
	// envLaunched marks a process started by the launcher, so it does not
	// try to launch again.
	envLaunched = "JELLYIDE_LAUNCHED"
	// envImageVersion is the version of the binary shipped in the image.
	envImageVersion = "JELLYIDE_IMAGE_VERSION"
	// envImageBin and envImageDir locate the image binary and its working
	// directory, which a restart goes back through.
	envImageBin = "JELLYIDE_IMAGE_BIN"
	envImageDir = "JELLYIDE_IMAGE_DIR"
)

// File names inside the app dir.
const (
	currentFile = "current"
	serverBin   = "server"
)

// execFunc replaces the process image; tests substitute it.
var execFunc = defaultExec

// defaultExec is syscall.Exec.
var defaultExec = syscall.Exec

// Launcher starts the installed update in place of the image binary.
type Launcher struct {
	// AppDir is <DATA_DIR>/app.
	AppDir string
	// Version is the version of the running binary.
	Version string
}

// NewLauncher returns the launcher for appDir, for a process at version.
func NewLauncher(appDir, version string) *Launcher {
	return &Launcher{AppDir: appDir, Version: version}
}

// Launched reports whether this process was started by the launcher (it
// runs an installed update rather than the image binary).
func Launched() bool {
	return os.Getenv(envLaunched) != ""
}

// ImageVersion is the version of the binary shipped in the image: the
// running version unless this process is an installed update.
func (l *Launcher) ImageVersion() string {
	if v := os.Getenv(envImageVersion); Launched() && v != "" {
		return v
	}
	return l.Version
}

// Installed returns the version <app>/current points at, or "".
func (l *Launcher) Installed() string {
	data, err := os.ReadFile(filepath.Join(l.AppDir, currentFile)) //nolint:gosec // G304 - fixed name in the data dir
	if err != nil {
		return ""
	}
	v := strings.TrimSpace(string(data))
	if !IsRelease(v) || filepath.Base(v) != v {
		return ""
	}
	return v
}

// versionDir is the install directory of version v.
func (l *Launcher) versionDir(v string) string {
	return filepath.Join(l.AppDir, v)
}

// ExecInstalled is called first thing at startup. When an installed
// update newer than this (image) binary exists, it replaces the process
// with it and does not return. It returns nil when there is nothing to
// launch: no update, a dev build, an image at least as new as the update
// (the stale update is then removed), or a process that was launched
// already.
func (l *Launcher) ExecInstalled() error {
	if Launched() {
		return nil
	}
	l.rememberImage()
	installed := l.Installed()
	if installed == "" {
		return nil
	}
	if !IsRelease(l.Version) {
		log.Printf("selfupdate: %s build, not starting installed update %s", l.Version, installed)
		return nil
	}
	if !IsNewer(l.Version, installed) {
		log.Printf("selfupdate: image %s is not older than installed update %s; removing the update", l.Version, installed)
		l.clearInstalled()
		return nil
	}
	dir := l.versionDir(installed)
	bin := filepath.Join(dir, serverBin)
	if _, err := os.Stat(bin); err != nil {
		log.Printf("selfupdate: installed update %s is incomplete (%v); starting the image version", installed, err)
		l.clearInstalled()
		return nil
	}
	if err := os.Chdir(dir); err != nil {
		return fmt.Errorf("selfupdate: enter %s: %w", dir, err)
	}
	env := append(os.Environ(), envLaunched+"="+installed, envImageVersion+"="+l.Version)
	log.Printf("selfupdate: starting installed JellyIDE %s (image %s)", installed, l.Version)
	err := execFunc(bin, append([]string{bin}, os.Args[1:]...), env)
	// Exec only returns on failure: carry on with the image binary.
	if back := os.Getenv(envImageDir); back != "" {
		_ = os.Chdir(back)
	}
	return fmt.Errorf("selfupdate: start %s: %w", bin, err)
}

// rememberImage records where the image binary lives so that a restart
// from an installed update can go back through it.
func (l *Launcher) rememberImage() {
	if os.Getenv(envImageBin) == "" {
		if exe, err := os.Executable(); err == nil {
			_ = os.Setenv(envImageBin, exe)
		}
	}
	if os.Getenv(envImageDir) == "" {
		if wd, err := os.Getwd(); err == nil {
			_ = os.Setenv(envImageDir, wd)
		}
	}
}

// Restart replaces the process with the image binary, which then starts
// whatever <app>/current says (or itself). It only returns on failure.
func (l *Launcher) Restart() error {
	l.rememberImage()
	bin, dir := os.Getenv(envImageBin), os.Getenv(envImageDir)
	if bin == "" {
		return errors.New("selfupdate: image binary unknown")
	}
	if dir != "" {
		if err := os.Chdir(dir); err != nil {
			return fmt.Errorf("selfupdate: enter %s: %w", dir, err)
		}
	}
	env := make([]string, 0, len(os.Environ()))
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, envLaunched+"=") || strings.HasPrefix(kv, envImageVersion+"=") {
			continue
		}
		env = append(env, kv)
	}
	log.Printf("selfupdate: restarting")
	return execFunc(bin, append([]string{bin}, os.Args[1:]...), env)
}

// setInstalled points <app>/current at version v (atomically).
func (l *Launcher) setInstalled(v string) error {
	tmp := filepath.Join(l.AppDir, currentFile+".tmp")
	if err := os.WriteFile(tmp, []byte(v+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(l.AppDir, currentFile))
}

// clearInstalled removes the current pointer and every installed version.
func (l *Launcher) clearInstalled() {
	if err := os.Remove(filepath.Join(l.AppDir, currentFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("selfupdate: remove pointer: %v", err)
	}
	l.prune("")
}

// prune deletes installed versions other than keep (and leftovers of
// interrupted downloads).
func (l *Launcher) prune(keep string) {
	entries, err := os.ReadDir(l.AppDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if name == currentFile || name == keep {
			continue
		}
		if e.IsDir() && (IsRelease(name) || strings.HasPrefix(name, ".staging-")) ||
			strings.HasPrefix(name, ".download-") {
			if err := os.RemoveAll(filepath.Join(l.AppDir, name)); err != nil {
				log.Printf("selfupdate: remove %s: %v", name, err)
			}
		}
	}
}
