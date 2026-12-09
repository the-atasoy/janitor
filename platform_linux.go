//go:build linux

package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var ErrAlreadyRunning = errors.New("janitor is already running")

func MoveToTrash(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	filesDir := filepath.Join(home, ".local", "share", "Trash", "files")
	infoDir := filepath.Join(home, ".local", "share", "Trash", "info")
	if err := os.MkdirAll(filesDir, 0700); err != nil {
		return fmt.Errorf("create freedesktop trash files directory: %w", err)
	}
	if err := os.MkdirAll(infoDir, 0700); err != nil {
		return fmt.Errorf("create freedesktop trash info directory: %w", err)
	}
	base := filepath.Base(path)
	for index := 0; ; index++ {
		name := base
		if index > 0 {
			name = fmt.Sprintf("%s.%d", base, index)
		}
		destination := filepath.Join(filesDir, name)
		infoPath := filepath.Join(infoDir, name+".trashinfo")
		if _, err := os.Lstat(destination); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if _, err := os.Lstat(infoPath); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		escapedPath := (&url.URL{Path: path}).EscapedPath()
		body := "[Trash Info]\nPath=" + escapedPath + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
		infoFile, err := os.OpenFile(infoPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("create freedesktop trash metadata: %w", err)
		}
		if _, err := infoFile.Write([]byte(body)); err != nil {
			_ = infoFile.Close()
			_ = os.Remove(infoPath)
			return fmt.Errorf("write freedesktop trash metadata: %w", err)
		}
		if err := infoFile.Close(); err != nil {
			_ = os.Remove(infoPath)
			return fmt.Errorf("close freedesktop trash metadata: %w", err)
		}
		// RENAME_NOREPLACE prevents a concurrent trash operation from overwriting an item.
		if err := unix.Renameat2(unix.AT_FDCWD, path, unix.AT_FDCWD, destination, unix.RENAME_NOREPLACE); err != nil {
			_ = os.Remove(infoPath)
			if errors.Is(err, syscall.EEXIST) {
				continue
			}
			if errors.Is(err, syscall.EXDEV) {
				return fmt.Errorf("file is on another filesystem; per-mount freedesktop trash is not supported: %w", err)
			}
			return fmt.Errorf("move file into freedesktop trash: %w", err)
		}
		return nil
	}
}

func RegisterAutostart(exePath string) error {
	return RegisterAutostartWithConfig(exePath, "")
}

func RegisterAutostartWithConfig(exePath, configPath string) error {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(configDir, "autostart")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "janitor.desktop")
	args := []string{exePath}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	quotedArgs := make([]string, len(args))
	for i, arg := range args {
		quotedArgs[i] = desktopQuote(arg)
	}
	content := "[Desktop Entry]\nType=Application\nName=Janitor\nExec=" + strings.Join(quotedArgs, " ") + "\nX-GNOME-Autostart-enabled=true\n"
	if current, err := os.ReadFile(path); err == nil && string(current) == content {
		return nil
	}
	return os.WriteFile(path, []byte(content), 0600)
}

func desktopQuote(value string) string {
	replacer := strings.NewReplacer(
		"\\", "\\\\",
		" ", "\\s",
		"\t", "\\t",
		"\n", "\\n",
		"\"", "\\\"",
		"`", "\\`",
		"$", "\\$",
		"%", "%%",
	)
	return `"` + replacer.Replace(value) + `"`
}

func UnregisterAutostart() error {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	err = os.Remove(filepath.Join(configDir, "autostart", "janitor.desktop"))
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
	return time.Time{}, false
}

func IsLinkOrReparsePoint(info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func FileCreationTimeAt(path string, info os.FileInfo) (time.Time, bool) {
	var stat unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME, &stat); err != nil {
		return FileCreationTime(info)
	}
	if stat.Mask&unix.STATX_BTIME == 0 {
		return FileCreationTime(info)
	}
	return time.Unix(stat.Btime.Sec, int64(stat.Btime.Nsec)), true
}

func IsSystemDir(path string) bool {
	clean := filepath.Clean(path)
	for _, protected := range []string{"/etc", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/boot", "/System"} {
		if pathIsWithin(protected, clean) {
			return true
		}
	}
	return false
}

func pathIsWithin(base, path string) bool {
	rel, err := filepath.Rel(base, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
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
	procExe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return nil
	}
	if strings.TrimSuffix(procExe, " (deleted)") != exePath {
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
