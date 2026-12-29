// Package dashboard defines the configuration, registry and layout of console panels.
package dashboard

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

type Stage string

const (
	Login     Stage = "login"
	Selection Stage = "selection"
	Overflow  Stage = "overflow"
)

type Mode string

const (
	BestFit Mode = "best-fit"
	Compact Mode = "compact"
)

type Instance struct {
	Provider string
	Args     []string
}
type StageConfig struct {
	Modules    []string
	ModuleArgs map[string][]string
	Mode       Mode
	Configured bool
}
type Config struct {
	Stages    map[Stage]StageConfig
	Instances map[string]Instance
	Mode      Mode
}

var namePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,63}$`)

func (c Config) Clone() Config {
	c.Stages = maps.Clone(c.Stages)
	c.Instances = maps.Clone(c.Instances)
	for k, v := range c.Stages {
		v.Modules = slices.Clone(v.Modules)
		v.ModuleArgs = maps.Clone(v.ModuleArgs)
		for name, args := range v.ModuleArgs {
			v.ModuleArgs[name] = slices.Clone(args)
		}
		c.Stages[k] = v
	}
	for k, v := range c.Instances {
		v.Args = slices.Clone(v.Args)
		c.Instances[k] = v
	}
	return c
}

func (c Config) Stage(stage Stage) StageConfig {
	s := c.Stages[stage]
	if s.Mode == "" {
		s.Mode = c.Mode
	}
	if s.Mode == "" {
		s.Mode = BestFit
	}
	return s
}

// Set parses one dashboard.* key, without consulting the OS.
func (c *Config) Set(key, value string) error {
	if c.Stages == nil {
		c.Stages = make(map[Stage]StageConfig)
	}
	if c.Instances == nil {
		c.Instances = make(map[string]Instance)
	}
	fields := strings.Fields(value)
	if key == "dashboard.layout" {
		if len(fields) != 1 || !validMode(Mode(fields[0])) {
			return fmt.Errorf("layout must be best-fit or compact")
		}
		c.Mode = Mode(fields[0])
		return nil
	}
	if name, ok := strings.CutPrefix(key, "dashboard.module."); ok {
		if !namePattern.MatchString(name) || len(fields) < 1 || len(fields) > 17 {
			return fmt.Errorf("invalid module instance")
		}
		c.Instances[name] = Instance{Provider: fields[0], Args: slices.Clone(fields[1:])}
		return nil
	}
	for _, stage := range []Stage{Login, Selection, Overflow} {
		s := c.Stages[stage]
		if name, ok := strings.CutPrefix(key, "dashboard."+string(stage)+".module."); ok {
			if !namePattern.MatchString(name) || name == "none" || len(fields) > 16 {
				return fmt.Errorf("invalid stage module arguments")
			}
			if s.ModuleArgs == nil {
				s.ModuleArgs = make(map[string][]string)
			}
			s.ModuleArgs[name] = slices.Clone(fields)
			c.Stages[stage] = s
			return nil
		}
		switch key {
		case "dashboard." + string(stage):
			if len(fields) > 32 {
				return fmt.Errorf("at most 32 modules per stage")
			}
			if len(fields) == 1 && fields[0] == "none" {
				fields = nil
			}
			for _, field := range fields {
				if !namePattern.MatchString(field) || field == "none" {
					return fmt.Errorf("invalid module name %q", field)
				}
			}
			s.Modules = slices.Clone(fields)
			s.Configured = true
			c.Stages[stage] = s
			return nil
		case "dashboard." + string(stage) + ".layout":
			if len(fields) != 1 || !validMode(Mode(fields[0])) {
				return fmt.Errorf("layout must be best-fit or compact")
			}
			s.Mode = Mode(fields[0])
			c.Stages[stage] = s
			return nil
		}
	}
	return fmt.Errorf("unknown dashboard key %q", key)
}

func validMode(m Mode) bool { return m == BestFit || m == Compact }

type Resolved struct {
	Name       string
	PanelKey   string
	Definition Definition
	Args       []string
}

// instance resolves a globally named instance or a direct provider ID, then
// applies an argument-only override for this exact stage and module name.
func (c Config) instance(stage Stage, name string) Instance {
	inst, ok := c.Instances[name]
	if !ok {
		inst = Instance{Provider: name}
	}
	if args, ok := c.Stages[stage].ModuleArgs[name]; ok {
		inst.Args = args
	}
	return inst
}

func (c Config) resolve(stage Stage, name string, r Registry) (Resolved, error) {
	inst := c.instance(stage, name)
	def, ok := r[inst.Provider]
	if !ok {
		return Resolved{}, fmt.Errorf("unknown dashboard provider %q", inst.Provider)
	}
	if def.AccountOnly && stage == Login {
		return Resolved{}, fmt.Errorf("module %q requires authenticated account", name)
	}
	if err := def.Validate(inst.Args); err != nil {
		return Resolved{}, fmt.Errorf("module %q: %w", name, err)
	}
	key := name
	// An overflow panel with different arguments is not the panel already
	// displayed at selection, even when it uses the same instance name.
	if stage == Overflow && !slices.Equal(inst.Args, c.instance(Selection, name).Args) {
		key = "@overflow:" + name
	}
	return Resolved{Name: name, PanelKey: key, Definition: def, Args: slices.Clone(inst.Args)}, nil
}

// Resolve validates module IDs, variants and stage visibility; no collection
// occurs until the caller has entered the corresponding credential boundary.
func (c Config) Resolve(stage Stage, r Registry) ([]Resolved, error) {
	seen := map[string]bool{}
	var result []Resolved
	for _, name := range c.Stage(stage).Modules {
		if seen[name] {
			return nil, fmt.Errorf("duplicate dashboard module %q", name)
		}
		seen[name] = true
		resolved, err := c.resolve(stage, name, r)
		if err != nil {
			return nil, err
		}
		result = append(result, resolved)
	}
	return result, nil
}

func (c Config) Validate(r Registry) error {
	for name, inst := range c.Instances {
		def, ok := r[inst.Provider]
		if !ok {
			return fmt.Errorf("module %q: unknown provider %q", name, inst.Provider)
		}
		if err := def.Validate(inst.Args); err != nil {
			return fmt.Errorf("module %q: %w", name, err)
		}
	}
	for _, stage := range []Stage{Login, Selection, Overflow} {
		for name := range c.Stages[stage].ModuleArgs {
			if _, err := c.resolve(stage, name, r); err != nil {
				return fmt.Errorf("dashboard.%s.module.%s: %w", stage, name, err)
			}
		}
		if _, err := c.Resolve(stage, r); err != nil {
			return err
		}
	}
	return nil
}
