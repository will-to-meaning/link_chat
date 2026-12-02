package protocol

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	StandardAttachmentBytes      = 5 << 20
	MaxAttachmentBytes           = 20 << 20
	StandardAttachmentDailyBytes = 10 << 20
	VIPAttachmentDailyBytes      = 1 << 30

	CodeAttachmentTooLarge   = "attachment_too_large"
	CodeAttachmentQuota      = "attachment_quota"
	CodeAttachmentDailyQuota = "attachment_daily_quota"
	CodeAttachmentExpired    = "attachment_expired"
	OpAttachmentQuota        = "attachment.quota"
)

type Attachment struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Type      string `json:"type"`
	ExpiresAt int64  `json:"expires_at,omitempty"`
}

func (a Attachment) Expired(now int64) bool { return a.ExpiresAt > 0 && a.ExpiresAt <= now }

type AttachmentQuotaStatus struct {
	Limit     int64 `json:"limit"`
	Remaining int64 `json:"remaining"`
	ResetAt   int64 `json:"reset_at"`
}

// ValidAttachmentName keeps the transmitted basename usable as a suggested
// filename and safe to render in the terminal.
func ValidAttachmentName(name string) bool {
	if !utf8.ValidString(name) || len(name) == 0 || len(name) > 255 ||
		strings.TrimSpace(name) != name || strings.ContainsAny(name, "/\\:<>|\"?*") ||
		strings.HasSuffix(name, ".") || strings.ContainsFunc(name, unicode.IsControl) ||
		strings.ContainsFunc(name, func(r rune) bool { return unicode.Is(unicode.Bidi_Control, r) }) {
		return false
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimRight(base, " ")
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	for _, prefix := range []string{"COM", "LPT"} {
		if suffix, ok := strings.CutPrefix(base, prefix); ok &&
			utf8.RuneCountInString(suffix) == 1 && strings.Contains("123456789¹²³", suffix) {
			return false
		}
	}
	return true
}

// ImageExtension is restricted to raster formats recognized by content.
func (a Attachment) ImageExtension() string {
	switch a.Type {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/bmp":
		return ".bmp"
	case "image/webp":
		return ".webp"
	default:
		return ""
	}
}
