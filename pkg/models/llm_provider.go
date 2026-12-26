package models

import (
	"time"
)

// LLMProvider represents a language model provider configuration.
type LLMProvider struct {
	ID             uint    `json:"id"`
	Name           string  `json:"name"`
	Provider       string  `json:"provider"` // openai, anthropic, ollama
	APIKey         *string `json:"-"`
	Model          *string `json:"model,omitempty"`
	BaseURL        *string `json:"base_url,omitempty"`
	IsDefault      bool    `json:"is_default"`
	IsActive       bool    `json:"is_active"`
	Archived       bool    `json:"archived"`
	MaxTokens      *int    `json:"max_tokens,omitempty"`
	ModelMaxTokens *int    `json:"model_max_tokens,omitempty"`
	ContextWindow  *int    `json:"context_window,omitempty"`
	// ReasoningEffort controls how a reasoning-capable model is asked to spend
	// its thinking budget. Empty ("") means "auto" — send nothing and let the
	// provider decide. Other accepted values: "none", "minimal", "low",
	// "medium", "high". Honored by the OpenAI-compatible client (OpenRouter's
	// `reasoning` object, or top-level `reasoning_effort` otherwise).
	ReasoningEffort *string   `json:"reasoning_effort,omitempty"`
	Config          *string   `json:"config,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
