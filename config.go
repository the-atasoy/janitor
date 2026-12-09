package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

type Config struct {
	Cron   string `json:"cron"`
	DryRun bool   `json:"dryRun"`
	Rules  []Rule `json:"rules"`
}

type Rule struct {
	Name       string   `json:"name"`
	Enabled    bool     `json:"enabled"`
	Folders    []string `json:"folders"`
	Extensions []string `json:"extensions"`
	MinAge     string   `json:"minAge"`
	DeleteMode string   `json:"deleteMode"`
	Recursive  bool     `json:"recursive"`

	minAge time.Duration
}

func ensureConfig(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve user home for example config: %w", err)
	}
	example := Config{
		Cron: "*/15 * * * *",
		Rules: []Rule{{
			Name:       "cyberark-rdp",
			Enabled:    true,
			Folders:    []string{filepath.ToSlash(filepath.Join(home, "Downloads"))},
			Extensions: []string{".rdp"},
			MinAge:     "2h",
			DeleteMode: "trash",
		}},
	}
	data, err := json.MarshalIndent(example, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return fmt.Errorf("write example config %s: %w", path, err)
	}
	return nil
}

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (cfg *Config) Validate() error {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	if _, err := parser.Parse(cfg.Cron); err != nil {
		return fmt.Errorf("invalid cron expression: %w", err)
	}
	names := make(map[string]struct{}, len(cfg.Rules))
	for i := range cfg.Rules {
		rule := &cfg.Rules[i]
		if strings.TrimSpace(rule.Name) == "" {
			return fmt.Errorf("rule %d: name is required", i+1)
		}
		if _, exists := names[rule.Name]; exists {
			return fmt.Errorf("rule %q: duplicate name", rule.Name)
		}
		names[rule.Name] = struct{}{}
		if len(rule.Folders) == 0 {
			return fmt.Errorf("rule %q: folders must not be empty", rule.Name)
		}
		folders := make([]string, 0, len(rule.Folders))
		for _, folder := range rule.Folders {
			if folder == "" || strings.ContainsAny(folder, "~$%") || !filepath.IsAbs(folder) {
				return fmt.Errorf("rule %q: folder %q must be an absolute path without expansions", rule.Name, folder)
			}
			folder = filepath.Clean(folder)
			duplicate := false
			for _, existing := range folders {
				if samePath(existing, folder) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				folders = append(folders, folder)
			}
		}
		rule.Folders = folders
		if len(rule.Extensions) == 0 {
			return fmt.Errorf("rule %q: extensions must not be empty", rule.Name)
		}
		extensions := make([]string, 0, len(rule.Extensions))
		seenExtensions := make(map[string]struct{}, len(rule.Extensions))
		for _, extension := range rule.Extensions {
			extension = strings.ToLower(extension)
			if extension != "*" && (len(extension) < 2 || extension[0] != '.') {
				return fmt.Errorf("rule %q: extension %q must start with a dot or be *", rule.Name, extension)
			}
			if _, exists := seenExtensions[extension]; !exists {
				extensions = append(extensions, extension)
				seenExtensions[extension] = struct{}{}
			}
		}
		rule.Extensions = extensions
		if _, wildcard := seenExtensions["*"]; wildcard {
			log.Printf("warning: rule %q uses the * extension and may match every file", rule.Name)
		}
		minAge, err := time.ParseDuration(rule.MinAge)
		if err != nil {
			return fmt.Errorf("rule %q: invalid minAge %q: %w", rule.Name, rule.MinAge, err)
		}
		if minAge < 0 {
			return fmt.Errorf("rule %q: minAge must not be negative", rule.Name)
		}
		rule.minAge = minAge
		if rule.DeleteMode != "trash" && rule.DeleteMode != "permanent" {
			return fmt.Errorf("rule %q: deleteMode must be trash or permanent", rule.Name)
		}
	}
	return nil
}
