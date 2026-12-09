package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"gopkg.in/natefinch/lumberjack.v2"
)

func initializeLogger(appDir string) error {
	logPath := filepath.Join(appDir, "janitor.log")
	file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("cannot write log beside executable at %s: %w; move janitor to a user-writable folder", logPath, err)
	}
	if err := file.Close(); err != nil {
		return err
	}
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	log.SetOutput(&lumberjack.Logger{
		Filename:   logPath,
		MaxSize:    1,
		MaxBackups: 3,
		Compress:   true,
	})
	return nil
}
