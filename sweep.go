package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func RunSweep(cfg *Config, now time.Time, dryRun bool) {
	seen := make(map[string]struct{})
	for _, rule := range cfg.Rules {
		if !rule.Enabled {
			log.Printf("skipping disabled rule %q", rule.Name)
			continue
		}
		for _, folder := range rule.Folders {
			if reason := unsafeFolder(folder); reason != "" {
				log.Printf("skipping folder for rule %q: %s (%s)", rule.Name, folder, reason)
				continue
			}
			info, err := os.Lstat(folder)
			if err != nil {
				log.Printf("skipping folder for rule %q: %s: %v", rule.Name, folder, err)
				continue
			}
			if !info.IsDir() || IsLinkOrReparsePoint(info) {
				log.Printf("skipping folder for rule %q: %s is not a real directory", rule.Name, folder)
				continue
			}
			if rule.Recursive {
				walkFolder(rule, folder, now, dryRun, seen)
			} else {
				listFolder(rule, folder, now, dryRun, seen)
			}
		}
	}
}

func unsafeFolder(folder string) string {
	clean := filepath.Clean(folder)
	if filepath.Dir(clean) == clean {
		return "filesystem root is protected"
	}
	if home, err := os.UserHomeDir(); err == nil && samePath(clean, filepath.Clean(home)) {
		return "user home directory is protected"
	}
	if IsSystemDir(clean) {
		return "operating-system directory is protected"
	}
	return ""
}

func listFolder(rule Rule, folder string, now time.Time, dryRun bool, seen map[string]struct{}) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		log.Printf("cannot read folder for rule %q: %s: %v", rule.Name, folder, err)
		return
	}
	for _, entry := range entries {
		processCandidate(rule, filepath.Join(folder, entry.Name()), folder, now, dryRun, seen)
	}
}

func walkFolder(rule Rule, folder string, now time.Time, dryRun bool, seen map[string]struct{}) {
	err := filepath.WalkDir(folder, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			log.Printf("cannot access path for rule %q: %s: %v", rule.Name, path, walkErr)
			return nil
		}
		if path == folder {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			log.Printf("cannot inspect path for rule %q: %s: %v", rule.Name, path, err)
			return nil
		}
		if IsLinkOrReparsePoint(info) {
			if entry.IsDir() || info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		processCandidate(rule, path, folder, now, dryRun, seen)
		return nil
	})
	if err != nil {
		log.Printf("cannot walk folder for rule %q: %s: %v", rule.Name, folder, err)
	}
}

func processCandidate(rule Rule, path, folder string, now time.Time, dryRun bool, seen map[string]struct{}) {
	cleanPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil || !isWithinFolder(folder, cleanPath) {
		log.Printf("skipping path outside configured folder for rule %q: %s", rule.Name, path)
		return
	}
	info, err := os.Lstat(cleanPath)
	if err != nil {
		log.Printf("cannot inspect file for rule %q: %s: %v", rule.Name, cleanPath, err)
		return
	}
	if !info.Mode().IsRegular() || IsLinkOrReparsePoint(info) {
		return
	}
	key := pathComparisonKey(cleanPath)
	if _, exists := seen[key]; exists {
		return
	}
	if !matchesExtension(rule.Extensions, filepath.Ext(info.Name())) {
		return
	}
	fileTime := info.ModTime()
	if created, available := FileCreationTimeAt(cleanPath, info); available && created.After(fileTime) {
		fileTime = created
	}
	age := now.Sub(fileTime)
	if age <= rule.minAge {
		return
	}
	seen[key] = struct{}{}
	if dryRun {
		log.Printf("dry-run: would delete rule=%q path=%s age=%s mode=%s", rule.Name, cleanPath, age.Round(time.Second), rule.DeleteMode)
		return
	}
	if rule.DeleteMode == "trash" {
		if err := MoveToTrash(cleanPath); err != nil {
			log.Printf("cannot move file to trash for rule %q: %s: %v", rule.Name, cleanPath, err)
			return
		}
	} else if err := os.Remove(cleanPath); err != nil {
		log.Printf("cannot permanently delete file for rule %q: %s: %v", rule.Name, cleanPath, err)
		return
	}
	log.Printf("deleted rule=%q path=%s age=%s mode=%s", rule.Name, cleanPath, age.Round(time.Second), rule.DeleteMode)
}

func matchesExtension(extensions []string, extension string) bool {
	extension = strings.ToLower(extension)
	for _, allowed := range extensions {
		if allowed == "*" || strings.EqualFold(allowed, extension) {
			return true
		}
	}
	return false
}

func isWithinFolder(folder, path string) bool {
	rel, err := filepath.Rel(folder, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	return true
}

func samePath(a, b string) bool {
	return pathComparisonKey(filepath.Clean(a)) == pathComparisonKey(filepath.Clean(b))
}
