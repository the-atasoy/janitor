//go:build darwin

package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var ErrAlreadyRunning = errors.New("janitor is already running")

func MoveToTrash(path string) error {
	// A direct move avoids AppleScript and cgo; it does not retain Finder's Put Back metadata.
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	trashDir := filepath.Join(home, ".Trash")
	if err := os.MkdirAll(trashDir, 0700); err != nil {
		return err
	}
	base := filepath.Base(path)
	for index := 0; ; index++ {
		name := base
		if index > 0 {
			name = fmt.Sprintf("%s %d", base, index)
		}
		destination := filepath.Join(trashDir, name)
		if _, err := os.Lstat(destination); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.Rename(path, destination); err != nil {
			if errors.Is(err, syscall.EXDEV) {
				return fmt.Errorf("file is on another filesystem and cannot be moved to ~/.Trash: %w", err)
			}
			return err
		}
		return nil
	}
}

func RegisterAutostart(exePath string) error {
	return RegisterAutostartWithConfig(exePath, "")
}

func RegisterAutostartWithConfig(exePath, configPath string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "com.janitor.agent.plist")
	args := []string{exePath}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	var escapedArgs strings.Builder
	for _, arg := range args {
		var escaped strings.Builder
		if err := xml.EscapeText(&escaped, []byte(arg)); err != nil {
			return err
		}
		escapedArgs.WriteString("<string>")
		escapedArgs.WriteString(escaped.String())
		escapedArgs.WriteString("</string>")
	}
	content := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.janitor.agent</string>
  <key>ProgramArguments</key><array>` + escapedArgs.String() + `</array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`
	if current, err := os.ReadFile(path); err == nil && string(current) == content {
		return nil
	}
	return os.WriteFile(path, []byte(content), 0600)
}

func UnregisterAutostart() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(home, "Library", "LaunchAgents", "com.janitor.agent.plist"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func AcquireSingleInstance(appDir string) (func(), error) {
	path := filepath.Join(appDir, ".janitor.lock")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		_ = file.Close()
	}, nil
}

func FileCreationTime(info os.FileInfo) (time.Time, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(stat.Birthtimespec.Sec, stat.Birthtimespec.Nsec), true
}

func IsLinkOrReparsePoint(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func FileCreationTimeAt(_ string, info os.FileInfo) (time.Time, bool) {
	return FileCreationTime(info)
}

func IsSystemDir(path string) bool {
	clean := filepath.Clean(path)
	for _, root := range []string{"/System", "/Library", "/usr", "/bin", "/sbin", "/etc", "/private/etc"} {
		rel, err := filepath.Rel(root, clean)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func pathComparisonKey(path string) string {
	return path
}

func StopRunningInstance(appDir string) error {
	pid, exePath, err := readPIDFile(appDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	output, err := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "comm=").Output()
	if err != nil {
		return nil
	}
	command := strings.TrimSpace(string(output))
	if command != exePath && !strings.HasPrefix(command, exePath+" ") {
		return fmt.Errorf("pid file does not identify the janitor executable")
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func readPIDFile(appDir string) (int, string, error) {
	data, err := os.ReadFile(filepath.Join(appDir, "janitor.pid"))
	if err != nil {
		return 0, "", err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		return 0, "", fmt.Errorf("invalid pid file")
	}
	pid, err := strconv.Atoi(lines[0])
	if err != nil || pid <= 0 {
		return 0, "", fmt.Errorf("invalid pid in pid file")
	}
	exe, err := filepath.Abs(lines[1])
	if err != nil {
		return 0, "", err
	}
	return pid, exe, nil
}
