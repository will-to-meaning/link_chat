package protocol

import (
	"fmt"
	"slices"
)

// Account settings travel with the account (spec user-settings-sync). The table
// below is the one definition of what a setting may hold: the client builds its
// choices from it and the server validates every save against it.

const (
	OpSettingsGet     = "settings.get"
	OpSettingsPut     = "settings.put"
	EvSettingsUpdated = "settings.updated"
)

// Settings maps a setting key to its stored value.
type Settings map[string]string

// SettingSpec is one setting: its key, default and allowed values.
type SettingSpec struct {
	Key        string
	Default    string
	Choices    []string
	VIP        bool
	VIPChoices []string
}

func (s SettingSpec) has(v string) bool {
	for _, c := range s.Choices {
		if c == v {
			return true
		}
	}
	return false
}

// SettingColors are the colour choices of the message colour settings.
var SettingColors = []string{"default", "red", "orange", "yellow", "amber", "lime", "green", "teal", "cyan", "sky", "blue", "violet", "pink", "rose", "gray"}

var messageTextColors = append(slices.Clone(SettingColors), "white")
var vipTextColors = slices.DeleteFunc(slices.Clone(messageTextColors), func(value string) bool {
	switch value {
	case "default", "green", "blue", "red", "gray", "white":
		return true
	}
	return false
})

// WheelKeys are the keys the quick wheel can be opened with.
var WheelKeys = []string{"f1", "ctrl_space", "ctrl_g", "ctrl_k", "ctrl_o"}

// SettingSpecs lists every account setting, in display order.
var SettingSpecs = []SettingSpec{
	{Key: "theme", Default: "ink", Choices: []string{"ink", "paper", "starlight", "tech", "rain"}, VIPChoices: []string{"starlight", "tech", "rain"}},
	{Key: "motion", Default: "on", Choices: []string{"on", "off"}},
	{Key: "language", Default: "zh", Choices: []string{"zh", "en"}},
	{Key: "bubble_width", Default: "70", Choices: []string{"60", "70", "80"}},
	{Key: "density", Default: "comfortable", Choices: []string{"comfortable", "compact"}},
	{Key: "time_format", Default: "24h", Choices: []string{"24h", "12h"}},
	{Key: "msg_border", Default: "show", Choices: []string{"show", "hide"}},
	{Key: "msg_time", Default: "show", Choices: []string{"show", "hide"}},
	{Key: "self_text", Default: "default", Choices: messageTextColors, VIPChoices: vipTextColors},
	{Key: "other_text", Default: "default", Choices: messageTextColors, VIPChoices: vipTextColors},
	{Key: "self_border", Default: "default", Choices: SettingColors},
	{Key: "other_border", Default: "default", Choices: SettingColors},
	// plaza lists the account on everyone's add-friend page.
	{Key: "plaza", Default: "off", Choices: []string{"on", "off"}},
	// wheel_key is the key that opens and closes the quick wheel.
	{Key: "wheel_key", Default: "f1", Choices: WheelKeys},
	{Key: CaretEffectKey, Default: CaretEffectNone, Choices: append([]string{CaretEffectNone}, caretVIPChoices...), VIPChoices: caretVIPChoices},
	{Key: SendEffectKey, Default: SendEffectNone, Choices: append([]string{SendEffectNone}, sendVIPChoices...), VIPChoices: sendVIPChoices},
}

func specFor(key string) (SettingSpec, bool) {
	for _, sp := range SettingSpecs {
		if sp.Key == key {
			return sp, true
		}
	}
	return SettingSpec{}, false
}

func SettingChoices(key string) []string {
	spec, _ := specFor(key)
	return spec.Choices
}

// Validate reports the first unknown key or value outside its choices.
func (s Settings) Validate() error {
	for k, v := range s {
		sp, ok := specFor(k)
		if !ok {
			return fmt.Errorf("unknown setting %q", k)
		}
		if !sp.has(v) {
			return fmt.Errorf("setting %q: invalid value %q", k, v)
		}
	}
	return nil
}

// Normalize returns a complete set: unknown keys and invalid values are dropped
// and every missing setting takes its default.
func (s Settings) Normalize() Settings {
	out := make(Settings, len(SettingSpecs))
	for _, sp := range SettingSpecs {
		if v, ok := s[sp.Key]; ok && sp.has(v) {
			out[sp.Key] = v
		} else {
			out[sp.Key] = sp.Default
		}
	}
	return out
}

// DefaultSettings is the complete set of defaults.
func DefaultSettings() Settings { return Settings(nil).Normalize() }

// SettingRequiresVIP describes gated candidates for clients and servers.
func SettingRequiresVIP(key, value string) bool {
	spec, ok := specFor(key)
	return ok && (spec.VIP || slices.Contains(spec.VIPChoices, value))
}

func SettingHasVIPChoices(key string) bool {
	spec, ok := specFor(key)
	return ok && (spec.VIP || len(spec.VIPChoices) > 0)
}

// EffectiveSettings resolves the account's saved preferences for its current entitlement.
func (s Settings) EffectiveSettings(vip bool) Settings {
	out := s.Normalize()
	if !vip {
		for _, spec := range SettingSpecs {
			if SettingRequiresVIP(spec.Key, out[spec.Key]) {
				out[spec.Key] = spec.Default
			}
		}
	}
	return out
}

// SettingsGetRes answers settings.get. Exists is false when the account has
// never saved settings.
type SettingsGetRes struct {
	Settings Settings `json:"settings"`
	Exists   bool     `json:"exists"`
}

// SettingsPutReq carries only the settings to change.
type SettingsPutReq struct {
	Settings Settings `json:"settings"`
}

// SettingsRes answers settings.put and is the settings.updated event payload:
// the complete settings after the save.
type SettingsRes struct {
	Settings Settings `json:"settings"`
}
