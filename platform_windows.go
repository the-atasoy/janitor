//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var ErrAlreadyRunning = errors.New("janitor is already running")

func MoveToTrash(path string) error {
	// SHFileOperationW is used because FOF_ALLOWUNDO moves files to the Windows Recycle Bin.
	widePath, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	widePath = append(widePath, 0)
	type fileOperation struct {
		window             uintptr
		function           uint32
		from               *uint16
		to                 *uint16
		flags              uint16
		aborted            int32
		nameMappings       uintptr
		progressWindowText *uint16
	}
	operation := fileOperation{
		function: 3,
		from:     &widePath[0],
		flags:    0x0040 | 0x0010 | 0x0400 | 0x0004,
	}
	shell32 := windows.NewLazySystemDLL("shell32.dll")
	proc := shell32.NewProc("SHFileOperationW")
	if err := shell32.Load(); err != nil {
		return err
	}
	result, _, _ := proc.Call(uintptr(unsafe.Pointer(&operation)))
	if result != 0 {
		return fmt.Errorf("SHFileOperationW failed with code %d", result)
	}
	if operation.aborted != 0 {
		return fmt.Errorf("SHFileOperationW aborted")
	}
	return nil
}

func RegisterAutostart(exePath string) error {
	return RegisterAutostartWithConfig(exePath, "")
}

func RegisterAutostartWithConfig(exePath, configPath string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	value := `"` + exePath + `"`
	if configPath != "" {
		value += ` --config "` + configPath + `"`
	}
	current, _, err := key.GetStringValue("Janitor")
	if err == nil && current == value {
		return nil
	}
	return key.SetStringValue("Janitor", value)
}

func UnregisterAutostart() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	err = key.DeleteValue("Janitor")
	if errors.Is(err, syscall.ERROR_FILE_NOT_FOUND) {
		return nil
	}
	return err
}

func AcquireSingleInstance(appDir string) (func(), error) {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(appDir))))
	hash := hex.EncodeToString(sum[:])
	name, err := windows.UTF16PtrFromString(`Local\Janitor-` + hash)
	if err != nil {
		return nil, err
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return nil, ErrAlreadyRunning
		}
		return nil, err
	}
	return func() { _ = windows.CloseHandle(handle) }, nil
}

func FileCreationTime(info os.FileInfo) (time.Time, bool) {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(0, data.CreationTime.Nanoseconds()), true
}

func IsLinkOrReparsePoint(info os.FileInfo) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		return true
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&0x400 != 0
}

func FileCreationTimeAt(_ string, info os.FileInfo) (time.Time, bool) {
	return FileCreationTime(info)
}

func IsSystemDir(path string) bool {
	clean := filepath.Clean(path)
	roots := []string{os.Getenv("WINDIR"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramW6432")}
	for _, root := range roots {
		if root != "" && windowsPathWithin(root, clean) {
			return true
		}
	}
	return false
}

func windowsPathWithin(base, path string) bool {
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, `..\`) && !strings.HasPrefix(rel, `../`)
}

func pathComparisonKey(path string) string {
	return strings.ToLower(path)
}

func StopRunningInstance(appDir string) error {
	pid, exePath, err := readPIDFile(appDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(process)
	buffer := make([]uint16, 32768)
	size := uint32(len(buffer))
	if err := windows.QueryFullProcessImageName(process, 0, &buffer[0], &size); err != nil {
		return err
	}
	runningPath := windows.UTF16ToString(buffer[:size])
	if !strings.EqualFold(filepath.Clean(runningPath), filepath.Clean(exePath)) {
		return fmt.Errorf("pid file does not identify the janitor executable")
	}
	return windows.TerminateProcess(process, 0)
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
	return pid, filepath.Clean(lines[1]), nil
}
