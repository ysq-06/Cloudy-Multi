package plugin

import (
	"errors"
	"fmt"
	"strings"

	"netease-music-mygo/internal/legacymusic"
)

// ErrorCode identifies structured, non-fatal business/upstream error categories
// returned by plugins so the host can react accurately without tripping the circuit breaker.
type ErrorCode string

const (
	ErrCodeRateLimited         ErrorCode = "RATE_LIMITED"
	ErrCodeAuthRequired        ErrorCode = "AUTH_REQUIRED"
	ErrCodeCopyrightRestricted ErrorCode = "COPYRIGHT_RESTRICTED"
	ErrCodeGeoBlocked          ErrorCode = "GEO_BLOCKED"
	ErrCodeNotFound            ErrorCode = "NOT_FOUND"
	ErrCodeUpstreamError       ErrorCode = "UPSTREAM_ERROR"
	ErrCodeInvalidArgument     ErrorCode = "INVALID_ARGUMENT"
	ErrCodeNotSupported        ErrorCode = "NOT_SUPPORTED"
	ErrCodeAborted             ErrorCode = "ABORTED"
)

var (
	// ErrValueTooLarge is returned when storage or secret payloads exceed per-key quotas.
	ErrValueTooLarge = errors.New("plugin: value exceeds storage quota")
	// ErrQuotaExceeded is returned when a plugin exceeds active registration/subscription caps.
	ErrQuotaExceeded = errors.New("plugin: active resource quota exceeded")
)

// PluginError represents a structured error thrown or rejected by a plugin.
type PluginError struct {
	Code         ErrorCode `json:"code"`
	Message      string    `json:"message"`
	RetryAfterMs int       `json:"retryAfterMs,omitempty"`
}

func (e *PluginError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return string(e.Code)
}

func (e *PluginError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case ErrCodeAuthRequired:
		return music.ErrNeedLogin
	case ErrCodeCopyrightRestricted, ErrCodeGeoBlocked:
		return music.ErrNoPermission
	default:
		return nil
	}
}

// ParseErrorCode normalizes a raw code string into a known ErrorCode, or "" if unrecognized.
func ParseErrorCode(raw string) ErrorCode {
	switch ErrorCode(strings.ToUpper(strings.TrimSpace(raw))) {
	case ErrCodeRateLimited,
		ErrCodeAuthRequired,
		ErrCodeCopyrightRestricted,
		ErrCodeGeoBlocked,
		ErrCodeNotFound,
		ErrCodeUpstreamError,
		ErrCodeInvalidArgument,
		ErrCodeNotSupported,
		ErrCodeAborted:
		return ErrorCode(strings.ToUpper(strings.TrimSpace(raw)))
	default:
		return ""
	}
}

// NewPluginError constructs a formatted *PluginError.
func NewPluginError(code ErrorCode, msg string, retryAfterMs int) *PluginError {
	return &PluginError{
		Code:         code,
		Message:      strings.TrimSpace(msg),
		RetryAfterMs: retryAfterMs,
	}
}

// IsBusinessError reports whether err represents a normal upstream/business outcome
// (rate-limit, login required, copyright, geo block, not found, upstream 5xx)
// rather than a fatal plugin runtime crash or timeout.
func IsBusinessError(err error) bool {
	if err == nil {
		return false
	}
	var pe *PluginError
	if errors.As(err, &pe) {
		return true
	}
	return errors.Is(err, music.ErrNeedLogin) ||
		errors.Is(err, music.ErrNoPermission) ||
		errors.Is(err, music.ErrNotSupported)
}

func formatPluginErrMsg(code ErrorCode, msg string) string {
	if msg != "" {
		return msg
	}
	return fmt.Sprintf("plugin error (%s)", code)
}
