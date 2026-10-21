package release

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
)

var ErrInvalidConfig = errors.New("invalid campus release configuration")

type Mode string

const (
	ModeLegacy Mode = "legacy"
	ModeShadow Mode = "shadow"
	ModeGray   Mode = "gray"
	ModeCampus Mode = "campus"
)

func (m Mode) Valid() bool {
	return m == ModeLegacy || m == ModeShadow || m == ModeGray || m == ModeCampus
}

// Config describes a future cutover policy. Phase 11A validates this model but
// does not connect it to /api/v1/chat.
type Config struct {
	Mode        Mode `json:"mode"`
	GrayPercent int  `json:"gray_percent"`
	KillSwitch  bool `json:"kill_switch"`
}

func (c Config) Validate() error {
	if !c.Mode.Valid() {
		return fmt.Errorf("%w: unsupported release mode %q", ErrInvalidConfig, c.Mode)
	}
	if c.GrayPercent < 0 || c.GrayPercent > 100 {
		return fmt.Errorf("%w: gray percent must be between 0 and 100", ErrInvalidConfig)
	}
	if c.Mode != ModeGray && c.GrayPercent != 0 {
		return fmt.Errorf("%w: gray percent is only valid in gray mode", ErrInvalidConfig)
	}
	return nil
}

func (c Config) EffectiveMode() Mode {
	if c.KillSwitch {
		return ModeLegacy
	}
	return c.Mode
}

// KillSwitch is intentionally small and process-local. A config watcher can
// update it without rebuilding; an enabled switch always fails safe to legacy.
type KillSwitch struct{ enabled atomic.Bool }

func NewKillSwitch(enabled bool) *KillSwitch {
	value := &KillSwitch{}
	value.enabled.Store(enabled)
	return value
}

func (s *KillSwitch) Enable()  { s.enabled.Store(true) }
func (s *KillSwitch) Disable() { s.enabled.Store(false) }
func (s *KillSwitch) Enabled() bool {
	return s == nil || s.enabled.Load()
}

// Assignment is stable for the same user. Session is used only when user ID is
// unavailable. It does not itself switch traffic.
func Assignment(userID, sessionID string, grayPercent int) (bool, error) {
	if grayPercent < 0 || grayPercent > 100 {
		return false, fmt.Errorf("%w: gray percent must be between 0 and 100", ErrInvalidConfig)
	}
	identity := strings.TrimSpace(userID)
	if identity == "" {
		identity = strings.TrimSpace(sessionID)
	}
	if identity == "" {
		return false, fmt.Errorf("%w: user or session identity is required", ErrInvalidConfig)
	}
	digest := sha256.Sum256([]byte(identity))
	bucket := binary.BigEndian.Uint64(digest[:8]) % 100
	return int(bucket) < grayPercent, nil
}
