package department

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/fact"
	"github.com/jiawei-wang-dev/WatchOps-Lite/internal/campus/retrieval"
)

const (
	defaultMaxSteps               = 5
	defaultMaxToolCalls           = 3
	defaultMaxConcurrentToolCalls = 2
	defaultNoProgressLimit        = 2
)

var defaultTimeout = 15 * time.Second

type ConfigRegistry struct {
	configs map[fact.DepartmentID]DepartmentConfig
}

func NewConfigRegistry(configs []DepartmentConfig) (*ConfigRegistry, error) {
	registry := &ConfigRegistry{configs: make(map[fact.DepartmentID]DepartmentConfig, len(configs))}
	for _, config := range configs {
		config = normalizeConfig(config)
		if err := validateConfig(config); err != nil {
			return nil, err
		}
		if _, exists := registry.configs[config.DepartmentID]; exists {
			return nil, fmt.Errorf("%w: duplicate department %q", ErrInvalidConfig, config.DepartmentID)
		}
		registry.configs[config.DepartmentID] = config
	}
	return registry, nil
}

func DefaultConfigRegistry() (*ConfigRegistry, error) {
	departments := fact.FrozenDepartments()
	configs := make([]DepartmentConfig, 0, len(departments))
	for _, department := range departments {
		configs = append(configs, DepartmentConfig{
			DepartmentID: department.ID,
			Name:         department.Name,
			AllowedScope: []fact.DepartmentID{department.ID},
			// Empty means no tools. Runtime access is never implied by a prompt.
			ToolAllowlist: []string{},
			RetrievalMode: retrieval.ModeHybrid,
		})
	}
	return NewConfigRegistry(configs)
}

// DefaultModelConfigRegistry enables grounded generation in the real model
// runtime. The dependency-free registry retains its evidence-only fast path.
func DefaultModelConfigRegistry() (*ConfigRegistry, error) {
	registry, err := DefaultConfigRegistry()
	if err != nil {
		return nil, err
	}
	for id, cfg := range registry.configs {
		cfg.GenerateSummary = true
		cfg.RefundStatusEnabled = id == fact.DepartmentCWC
		registry.configs[id] = cfg
	}
	return registry, nil
}

func (r *ConfigRegistry) Resolve(departmentID fact.DepartmentID) (DepartmentConfig, error) {
	if r == nil {
		return DepartmentConfig{}, fmt.Errorf("%w: registry is nil", ErrInvalidConfig)
	}
	config, ok := r.configs[departmentID]
	if !ok {
		return DepartmentConfig{}, fmt.Errorf("%w: %s", ErrUnknownDepartment, departmentID)
	}
	return cloneConfig(config), nil
}

func (r *ConfigRegistry) Departments() []fact.DepartmentID {
	if r == nil {
		return []fact.DepartmentID{}
	}
	result := make([]fact.DepartmentID, 0, len(r.configs))
	for departmentID := range r.configs {
		result = append(result, departmentID)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func normalizeConfig(config DepartmentConfig) DepartmentConfig {
	config.Name = strings.TrimSpace(config.Name)
	config.AllowedScope = uniqueDepartments(config.AllowedScope)
	config.ToolAllowlist = uniqueStrings(config.ToolAllowlist)
	config.SkillInstructions = uniqueStrings(config.SkillInstructions)
	if config.MaxSteps == 0 {
		config.MaxSteps = defaultMaxSteps
	}
	if config.MaxToolCalls == 0 {
		config.MaxToolCalls = defaultMaxToolCalls
	}
	if config.Timeout == 0 {
		config.Timeout = defaultTimeout
	}
	if config.MaxConcurrentToolCalls == 0 {
		config.MaxConcurrentToolCalls = defaultMaxConcurrentToolCalls
	}
	if config.NoProgressLimit == 0 {
		config.NoProgressLimit = defaultNoProgressLimit
	}
	if config.RetrievalMode == "" {
		config.RetrievalMode = retrieval.ModeHybrid
	}
	return config
}

func validateConfig(config DepartmentConfig) error {
	if !isFrozenDepartment(config.DepartmentID) || config.Name == "" {
		return fmt.Errorf("%w: frozen department ID and name are required", ErrInvalidConfig)
	}
	if !containsDepartment(config.AllowedScope, config.DepartmentID) {
		return fmt.Errorf("%w: allowed scope must include department %q", ErrInvalidConfig, config.DepartmentID)
	}
	if config.MaxSteps <= 0 || config.MaxToolCalls <= 0 || config.Timeout <= 0 ||
		config.MaxConcurrentToolCalls <= 0 || config.NoProgressLimit <= 0 {
		return fmt.Errorf("%w: execution budgets must be positive", ErrInvalidConfig)
	}
	if config.RetrievalMode != retrieval.ModeBM25 && config.RetrievalMode != retrieval.ModeDense &&
		config.RetrievalMode != retrieval.ModeHybrid {
		return fmt.Errorf("%w: unsupported retrieval mode %q", ErrInvalidConfig, config.RetrievalMode)
	}
	return nil
}

func cloneConfig(config DepartmentConfig) DepartmentConfig {
	config.AllowedScope = append([]fact.DepartmentID(nil), config.AllowedScope...)
	config.ToolAllowlist = append([]string(nil), config.ToolAllowlist...)
	config.SkillInstructions = append([]string(nil), config.SkillInstructions...)
	return config
}

func isFrozenDepartment(departmentID fact.DepartmentID) bool {
	for _, department := range fact.FrozenDepartments() {
		if department.ID == departmentID {
			return true
		}
	}
	return false
}

func containsDepartment(values []fact.DepartmentID, expected fact.DepartmentID) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func uniqueDepartments(values []fact.DepartmentID) []fact.DepartmentID {
	seen := make(map[fact.DepartmentID]struct{}, len(values))
	result := make([]fact.DepartmentID, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(string(value)) == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
