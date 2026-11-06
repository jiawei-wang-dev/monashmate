package config

import (
	"strings"
	"testing"
	"time"
)

func TestSiliconFlowLLMDefaultsAreConfiguredButDisabled(t *testing.T) {
	cfg := Default()
	if cfg.LLM.Enabled || cfg.LLM.Provider != "openai_compatible" ||
		cfg.LLM.BaseURL != "https://api.siliconflow.cn/v1" ||
		cfg.LLM.APIKeyEnv != "SILICONFLOW_API_KEY" ||
		cfg.LLM.Model != "Qwen/Qwen3.8-27B" || cfg.LLM.MaxTokens != 1024 ||
		cfg.LLM.RequestTimeout.Value() != 60*time.Second || !cfg.LLM.DisableThinking {
		t.Fatalf("LLM defaults = %#v", cfg.LLM)
	}
}

func TestSiliconFlowThinkingCanBeEnabledExplicitly(t *testing.T) {
	t.Setenv("WATCHOPS_LLM_DISABLE_THINKING", "false")
	cfg, err := Load("../../configs/config.json")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLM.DisableThinking {
		t.Fatalf("LLM config = %#v", cfg.LLM)
	}
}

func TestEnabledLLMRequiresModelAndBaseURL(t *testing.T) {
	for _, test := range []struct {
		name   string
		mutate func(*Config)
	}{
		{name: "missing model", mutate: func(cfg *Config) { cfg.LLM.Model = "" }},
		{name: "missing base URL", mutate: func(cfg *Config) { cfg.LLM.BaseURL = "" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := Default()
			cfg.LLM.Enabled = true
			test.mutate(&cfg)
			if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "llm.base_url and llm.model") {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}
