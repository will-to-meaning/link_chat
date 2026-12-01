package protocol

import "slices"

const (
	CaretEffectKey  = "caret_effect"
	CaretEffectNone = "none"
	OpCaretTrial    = "caret.trial"
)

var caretVIPChoices = []string{"meteor", "aurora", "ripple", "star", "cruise", "voice", "wave", "rain", "heartbeat"}

func IsVIPCaretEffect(effect string) bool { return slices.Contains(caretVIPChoices, effect) }

type CaretTrialRequest struct {
	// Empty reads the trial. "none" ends it without restoring the allowance.
	Effect string `json:"effect,omitempty"`
}

type CaretTrialStatus struct {
	Effect     string `json:"effect,omitempty"`
	ExpiresAt  int64  `json:"expires_at"`
	ServerTime int64  `json:"server_time"`
	Revision   int64  `json:"revision"`
	ResetAt    int64  `json:"reset_at"`
	Available  bool   `json:"available"`
}
