package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	openai "github.com/cloudwego/eino-ext/components/model/openai"
)

var (
	ErrInvalidConfig   = errors.New("llm provider configuration is invalid")
	ErrInvalidRequest  = errors.New("llm provider request is invalid")
	ErrUnauthorized    = errors.New("llm provider authentication failed")
	ErrRateLimited     = errors.New("llm provider rate limit exceeded")
	ErrUnavailable     = errors.New("llm provider unavailable")
	ErrInvalidResponse = errors.New("llm provider returned an invalid response")
)

// ProviderError 保留可判断的错误分类和安全诊断信息，不暴露访问凭证。
type ProviderError struct {
	Category   error
	StatusCode int
	Code       string
	Message    string
}

func (e *ProviderError) Error() string {
	detail := strings.TrimSpace(e.Message)
	if detail == "" {
		detail = e.Category.Error()
	}
	if e.StatusCode > 0 {
		return fmt.Sprintf("%s (status=%d): %s", e.Category, e.StatusCode, detail)
	}
	return fmt.Sprintf("%s: %s", e.Category, detail)
}

func (e *ProviderError) Unwrap() error { return e.Category }

func classifyError(err error, apiKey string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}

	category := ErrUnavailable
	statusCode := 0
	code := ""
	message := err.Error()
	var apiErr *openai.APIError
	if errors.As(err, &apiErr) {
		statusCode = apiErr.HTTPStatusCode
		code = fmt.Sprint(apiErr.Code)
		message = apiErr.Message
		switch statusCode {
		case 400, 404, 409, 422:
			category = ErrInvalidRequest
		case 401, 403:
			category = ErrUnauthorized
		case 429:
			category = ErrRateLimited
		default:
			category = ErrUnavailable
		}
	}
	return &ProviderError{
		Category:   category,
		StatusCode: statusCode,
		Code:       sanitizeProviderText(code, apiKey),
		Message:    sanitizeProviderText(message, apiKey),
	}
}

func sanitizeProviderText(value, apiKey string) string {
	if apiKey != "" {
		value = strings.ReplaceAll(value, apiKey, "[REDACTED]")
	}
	value = strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return ' '
		}
		return character
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	characters := []rune(value)
	if len(characters) > 512 {
		value = string(characters[:512])
	}
	return value
}
