package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/arran4/gocdm/internal/dashboard"
	"github.com/arran4/gocdm/internal/dashboard/builtins"
)

// ConfigPaths is a snapshot of configuration discovery inputs. Empty paths
// disable their corresponding optional source.
type ConfigPaths struct {
	Home, XDGConfigHome, System, LegacySystem string
}

// Loader owns discovery paths and a read-only filesystem for one invocation.
// Secure authenticated-user reads retain the real openat/fstat boundary.
type Loader struct {
	paths ConfigPaths
	files fs.FS
}

type hostConfigFiles struct{}

func (hostConfigFiles) Open(path string) (fs.File, error) { return os.Open(path) }

// NewLoader accepts explicit discovery inputs and an optional filesystem. A nil
// filesystem uses real OS files. Paths use the supplied filesystem's namespace.
func NewLoader(paths ConfigPaths, files fs.FS) *Loader {
	if files == nil {
		files = hostConfigFiles{}
	}
	return &Loader{paths: paths, files: files}
}

func defaultLoader() *Loader {
	home, _ := os.UserHomeDir()
	return NewLoader(ConfigPaths{Home: home, XDGConfigHome: os.Getenv("XDG_CONFIG_HOME"), System: SystemConfigPath, LegacySystem: LegacySystemConfigPath}, nil)
}

// UserConfigPaths keeps both canonical user locations ahead of legacy ones.
func UserConfigPaths(home, xdg string) []string {
	if xdg == "" && home != "" {
		xdg = filepath.Join(home, ".config")
	}
	var paths []string
	if home != "" {
		paths = append(paths, filepath.Join(home, ".gocdmrc"))
	}
	if xdg != "" {
		paths = append(paths, filepath.Join(xdg, "gocdm", "gocdmrc"))
	}
	if home != "" {
		paths = append(paths, filepath.Join(home, ".cdmrc"))
	}
	if xdg != "" {
		paths = append(paths, filepath.Join(xdg, "cdm", "cdmrc"))
	}
	for i := range paths {
		paths[i] = filepath.ToSlash(paths[i])
	}
	return paths
}

func (loader *Loader) systemPaths() []string {
	return []string{loader.paths.System, loader.paths.LegacySystem}
}

// DiscoverConfigPath preserves the legacy path-only helper. LoadConfig returns
// actionable discovery errors; callers needing diagnostics should use it.
func DiscoverConfigPath() string {
	loader := defaultLoader()
	paths := append(UserConfigPaths(loader.paths.Home, loader.paths.XDGConfigHome), loader.systemPaths()...)
	for _, path := range paths {
		if path == "" {
			continue
		}
		if _, err := fs.Stat(loader.files, path); err == nil {
			return path
		}
	}
	return ""
}

func LoadConfig(path string) (*Config, error) { return defaultLoader().Load(path) }

// Load uses an explicit path or the home, XDG and system sources in that order.
// Only missing optional sources are ignored; read/parse/close failures surface.
func (loader *Loader) Load(path string) (*Config, error) {
	if path != "" {
		return loader.read(path)
	}
	paths := append(UserConfigPaths(loader.paths.Home, loader.paths.XDGConfigHome), loader.systemPaths()...)
	return loader.first(paths)
}

func LoadSystemConfig(path string) (*Config, error) { return defaultLoader().LoadSystem(path) }

// LoadSystem ignores the launcher's home and XDG paths.
func (loader *Loader) LoadSystem(path string) (*Config, error) {
	if path != "" {
		return loader.read(path)
	}
	return loader.first(loader.systemPaths())
}

func (loader *Loader) first(paths []string) (*Config, error) {
	for _, path := range paths {
		if path == "" {
			continue
		}
		cfg, err := loader.readPath(path, true)
		if cfg != nil || err != nil {
			return cfg, err
		}
	}
	return DefaultConfig(), nil
}

func (loader *Loader) read(path string) (*Config, error) {
	return loader.readPath(path, false)
}

func (loader *Loader) readPath(path string, optional bool) (cfg *Config, result error) {
	file, err := loader.files.Open(path)
	if optional && errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open config %q: %w", path, err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			result = errors.Join(result, fmt.Errorf("close config %q: %w", path, err))
		}
	}()
	cfg, err = ReadConfig(file)
	if err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	return cfg, nil
}

// ReadConfig parses and validates an already acquired configuration stream.
func ReadConfig(reader io.Reader) (*Config, error) {
	return ReadConfigWithDashboard(reader, dashboard.Config{})
}

// ReadConfigWithDashboard preserves only dashboard settings from the system
// configuration; other legacy user configuration semantics remain unchanged.
func ReadConfigWithDashboard(reader io.Reader, inherited dashboard.Config) (*Config, error) {
	cfg := DefaultConfig()
	cfg.Dashboard = inherited.Clone()
	const maxConfigSize = 1 << 20
	limited := &io.LimitedReader{R: reader, N: maxConfigSize + 1}
	if err := parseConfigReader(limited, cfg); err != nil {
		return nil, err
	}
	if limited.N == 0 {
		return nil, fmt.Errorf("configuration exceeds %d bytes", maxConfigSize)
	}
	if err := cfg.Dashboard.Validate(builtins.Registry()); err != nil {
		return nil, err
	}
	if err := validateSessionLists(cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func LoadConfigForUser(path, home string, uid int, privileged bool) (*Config, error) {
	return defaultLoader().LoadForUser(path, home, uid, privileged)
}

// LoadForUser resolves authenticated-user configuration, retaining the secure
// reader for privileged access. The privileged flag chooses a stricter policy;
// actual kernel identity controls ownership enforcement inside that reader.
func (loader *Loader) LoadForUser(path, home string, uid int, privileged bool) (*Config, error) {
	if path != "" {
		return loader.read(path)
	}
	if home != "" && ValidateHomeDir(home) == nil {
		if privileged {
			for _, relative := range UserConfigPaths(".", ".config") {
				data, err := SafeReadUserFile(home, relative, uid, false)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return nil, err
				}
				return ReadConfig(bytes.NewReader(data))
			}
		} else {
			paths := append(UserConfigPaths(home, loader.paths.XDGConfigHome), loader.systemPaths()...)
			return loader.first(paths)
		}
	}
	return loader.LoadSystem("")
}
