package config

import (
	"bufio"
	"fmt"
	"github.com/arran4/gocdm/internal/commandline"
	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/session"
	"io"
	"strconv"
	"strings"
)

// SystemConfigPath is the immutable system-wide fallback configuration path.
const SystemConfigPath = "/etc/gocdmrc"

// LegacySystemConfigPath is consulted only if the canonical file is missing.
const LegacySystemConfigPath = "/etc/cdmrc"

type Config struct {
	DialogRC           string
	LoginStatus        string
	LoginBriefing      string
	Dashboard          dashboard.Config
	CountFrom          int
	Display            int
	XTTY               string // "keep" or an absolute VT number
	LockTTY            bool
	ConsoleKit         bool
	ConsoleKitExplicit bool
	CKTimeout          int
	AltStartX          bool
	StartXLog          string
	BinList            []string
	NameList           []string
	FlagList           []string
	ServerArgs         []string
}

func parseConfigReader(r io.Reader, cfg *Config) error {
	s := bufio.NewScanner(r)
	lineNo := 0
	for s.Scan() {
		lineNo++
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		if strings.HasPrefix(key, "dashboard.") {
			if err := cfg.Dashboard.Set(key, trimShellQuotes(value)); err != nil {
				return fmt.Errorf("config line %d (%s): %w", lineNo, key, err)
			}
			continue
		}
		switch key {
		case "dialogrc":
			cfg.DialogRC = trimShellQuotes(value)
		case "loginstatus":
			fields := strings.Fields(trimShellQuotes(value))
			for _, field := range fields {
				if field != "clock" && field != "os" && field != "battery" && field != "uptime" && field != "network" && field != "ssid" && (field != "none" || len(fields) != 1) {
					return fmt.Errorf("config line %d (loginstatus): use clock, os, uptime, battery, network, ssid or none", lineNo)
				}
			}
			cfg.LoginStatus = strings.Join(fields, " ")
		case "loginbriefing":
			fields := strings.Fields(trimShellQuotes(value))
			seen := map[string]bool{}
			for _, field := range fields {
				switch field {
				case "greeting", "session", "motd":
				case "none":
					if len(fields) == 1 {
						break
					}
					fallthrough
				default:
					return fmt.Errorf("config line %d (loginbriefing): use greeting, session, motd or none", lineNo)
				}
				if seen[field] {
					return fmt.Errorf("config line %d (loginbriefing): duplicate section %q", lineNo, field)
				}
				seen[field] = true
			}
			cfg.LoginBriefing = strings.Join(fields, " ")
		case "countfrom":
			if v, err := strconv.Atoi(trimShellQuotes(value)); err == nil {
				cfg.CountFrom = v
			}
		case "display":
			if v, err := strconv.Atoi(trimShellQuotes(value)); err == nil {
				cfg.Display = v
			}
		case "xtty":
			cfg.XTTY = trimShellQuotes(value)
		case "locktty":
			cfg.LockTTY = parseBool(trimShellQuotes(value))
		case "consolekit":
			cfg.ConsoleKit = parseBool(trimShellQuotes(value))
			cfg.ConsoleKitExplicit = true
		case "cktimeout":
			if v, err := strconv.Atoi(trimShellQuotes(value)); err == nil {
				cfg.CKTimeout = v
			}
		case "altstartx":
			cfg.AltStartX = parseBool(trimShellQuotes(value))
		case "startxlog":
			cfg.StartXLog = trimShellQuotes(value)
		case "binlist", "namelist", "flaglist", "serverargs":
			arr, err := parseShellArray(value)
			if err != nil {
				return fmt.Errorf("config line %d (%s): %w", lineNo, key, err)
			}
			switch key {
			case "binlist":
				cfg.BinList = arr
			case "namelist":
				cfg.NameList = arr
			case "flaglist":
				cfg.FlagList = arr
			case "serverargs":
				cfg.ServerArgs = arr
			}
		}
	}
	if err := s.Err(); err != nil {
		return fmt.Errorf("scan config: %w", err)
	}
	return nil
}

func validateSessionLists(cfg *Config) error {
	if len(cfg.BinList) == 0 {
		return nil
	}
	if len(cfg.NameList) > 0 && len(cfg.NameList) != len(cfg.BinList) {
		return fmt.Errorf("namelist length %d does not match binlist length %d", len(cfg.NameList), len(cfg.BinList))
	}
	if len(cfg.FlagList) > 0 && len(cfg.FlagList) != len(cfg.BinList) {
		return fmt.Errorf("flaglist length %d does not match binlist length %d", len(cfg.FlagList), len(cfg.BinList))
	}
	for i, raw := range cfg.FlagList {
		kind, err := session.ParseKind(raw)
		if err != nil {
			return fmt.Errorf("flaglist entry %d: %w", i+1, err)
		}
		cfg.FlagList[i] = string(kind)
	}
	return nil
}

func parseShellArray(value string) ([]string, error) {
	v := strings.TrimSpace(value)
	if !strings.HasPrefix(v, "(") || !strings.HasSuffix(v, ")") {
		return nil, fmt.Errorf("malformed array: expected parentheses")
	}
	inner := strings.TrimSpace(v[1 : len(v)-1])
	if inner == "" {
		return []string{}, nil
	}
	return shellSplit(inner)
}

// SplitCommand parses a shell-quoted command string into argv tokens without invoking a shell.
func SplitCommand(s string) ([]string, error) {
	return shellSplit(s)
}

func shellSplit(s string) ([]string, error) { return commandline.Split(s) }

func trimShellQuotes(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}

func DefaultConfig() *Config {
	return &Config{
		CountFrom:  0,
		Display:    0,
		LockTTY:    false,
		ConsoleKit: true,
		CKTimeout:  30,
		AltStartX:  false,
		StartXLog:  "",
		ServerArgs: []string{"-nolisten", "tcp"},
	}
}

func parseBool(v string) bool {
	v = strings.ToLower(v)
	return v == "yes" || v == "true" || v == "on" || v == "1"
}
