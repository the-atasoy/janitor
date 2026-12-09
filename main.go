package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const version = "1.0.0"

func main() {
	configFlag := flag.String("config", "", "path to configuration file")
	uninstall := flag.Bool("uninstall", false, "remove autostart and stop the running instance")
	once := flag.Bool("once", false, "run one cleanup sweep and exit")
	dryRun := flag.Bool("dry-run", false, "log files that would be deleted without deleting them")
	showVersion := flag.Bool("version", false, "print version")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}

	exePath, appDir, err := executablePaths()
	if err != nil {
		startupFailure(err)
		return
	}
	if *uninstall {
		if err := UnregisterAutostart(); err != nil {
			fmt.Fprintf(os.Stderr, "janitor: unregister autostart: %v\n", err)
		}
		if err := StopRunningInstance(appDir); err != nil {
			fmt.Fprintf(os.Stderr, "janitor: stop running instance: %v\n", err)
		}
		return
	}

	release, err := AcquireSingleInstance(appDir)
	if errors.Is(err, ErrAlreadyRunning) {
		return
	}
	if err != nil {
		startupFailure(fmt.Errorf("cannot acquire single-instance lock: %w", err))
		return
	}
	defer release()

	if err := initializeLogger(appDir); err != nil {
		startupFailure(err)
		return
	}

	if err := writePIDFile(appDir, exePath); err != nil {
		log.Printf("cannot write pid file: %v", err)
		return
	}
	defer os.Remove(filepath.Join(appDir, "janitor.pid"))

	configPath := filepath.Join(appDir, "config.json")
	if *configFlag != "" {
		configPath, err = filepath.Abs(*configFlag)
		if err != nil {
			log.Printf("invalid config path: %v", err)
			return
		}
	}
	cfg, err := LoadConfig(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log.Printf("configuration file %q is missing; create it or copy config.example.json to %q", configPath, filepath.Join(appDir, "config.example.json"))
			return
		}
		log.Printf("invalid configuration: %v", err)
		return
	}
	if *dryRun {
		cfg.DryRun = true
	}

	if !*once {
		var registerErr error
		if *configFlag != "" {
			registerErr = RegisterAutostartWithConfig(exePath, configPath)
		} else {
			registerErr = RegisterAutostart(exePath)
		}
		if registerErr != nil {
			log.Printf("cannot register autostart: %v", registerErr)
		}
	}

	var sweepMu sync.Mutex
	var configMu sync.RWMutex
	sweep := func() {
		if !sweepMu.TryLock() {
			log.Printf("skipping sweep because another sweep is running")
			return
		}
		defer sweepMu.Unlock()
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("panic during sweep: %v", recovered)
			}
		}()
		configMu.RLock()
		current := cfg
		configMu.RUnlock()
		RunSweep(current, time.Now(), current.DryRun)
	}

	if *once {
		sweep()
		return
	}

	scheduler, err := newScheduler(cfg.Cron, sweep)
	if err != nil {
		log.Printf("cannot start scheduler: %v", err)
		return
	}
	scheduler.Start()
	defer func() { scheduler.Stop() }()
	log.Printf("janitor %s started; config=%s", version, configPath)

	go func() {
		time.Sleep(10 * time.Second)
		sweep()
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	lastMod, lastHash, signatureErr := configSignature(configPath)
	if signatureErr != nil {
		log.Printf("cannot track configuration changes: %v", signatureErr)
	}
	for {
		select {
		case <-ctx.Done():
			log.Printf("shutdown requested")
			return
		case <-ticker.C:
			mod, hash, signatureErr := configSignature(configPath)
			if signatureErr != nil {
				log.Printf("cannot inspect config for changes: %v", signatureErr)
				continue
			}
			if mod.Equal(lastMod) && hash == lastHash {
				continue
			}
			next, loadErr := LoadConfig(configPath)
			if loadErr != nil {
				log.Printf("config reload failed; keeping existing configuration: %v", loadErr)
				lastMod = mod
				continue
			}
			if *dryRun {
				next.DryRun = true
			}
			nextScheduler, scheduleErr := newScheduler(next.Cron, sweep)
			if scheduleErr != nil {
				log.Printf("config reload failed; keeping existing schedule: %v", scheduleErr)
				lastMod = mod
				continue
			}
			oldScheduler := scheduler
			oldScheduler.Stop()
			scheduler = nextScheduler
			configMu.Lock()
			cfg = next
			configMu.Unlock()
			nextScheduler.Start()
			lastMod = mod
			lastHash = hash
			log.Printf("configuration reloaded from %s", configPath)
		}
	}
}

func executablePaths() (string, string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", fmt.Errorf("resolve executable path: %w", err)
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return "", "", fmt.Errorf("resolve executable symlinks: %w", err)
	}
	return exe, filepath.Dir(exe), nil
}

func writePIDFile(appDir, exePath string) error {
	contents := fmt.Sprintf("%d\n%s\n", os.Getpid(), strings.TrimSpace(exePath))
	return os.WriteFile(filepath.Join(appDir, "janitor.pid"), []byte(contents), 0600)
}

func startupFailure(err error) {
	path := filepath.Join(os.TempDir(), "janitor-startup-error.log")
	message := fmt.Sprintf("janitor startup failed: %v\n", err)
	_ = os.WriteFile(path, []byte(message), 0600)
}

func configSignature(path string) (time.Time, [32]byte, error) {
	var empty [32]byte
	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, empty, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, empty, err
	}
	return info.ModTime(), sha256.Sum256(data), nil
}
