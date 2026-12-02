package protocol

import "fmt"

// Error codes. These strings are part of the contract: clients branch on them
// and specs name them. Never repurpose one for a different meaning — add a new
// code instead (see spec chat-protocol / 错误表示).
const (
	CodeMalformed            = "malformed_frame"
	CodeProtocolViolation    = "protocol_violation"
	CodeVersionUnsupported   = "protocol_version_unsupported"
	CodeDuplicateRequestID   = "duplicate_request_id"
	CodeFrameTooLarge        = "frame_too_large"
	CodeRateLimited          = "rate_limited"
	CodeUnauthorized         = "unauthorized"
	CodeForbidden            = "forbidden"
	CodeVIPRequired          = "vip_required"
	CodeBenefitCodeInvalid   = "benefit_code_invalid"
	CodeBenefitCodeExpired   = "benefit_code_expired"
	CodeBenefitCodeRevoked   = "benefit_code_revoked"
	CodeBenefitCodeUsed      = "benefit_code_used"
	CodeInvalidArgument      = "invalid_argument"
	CodeInvalidUsername      = "invalid_username"
	CodeInvalidChannelName   = "invalid_channel_name"
	CodeUsernameTaken        = "username_taken"
	CodeWeakPassword         = "weak_password"
	CodeInvalidCredentials   = "invalid_credentials"
	CodeTokenExpired         = "token_expired"
	CodeChannelExists        = "channel_exists"
	CodeChannelNotFound      = "channel_not_found"
	CodeConversationNotFound = "conversation_not_found"
	CodeMessageTooLong       = "message_too_long"
	CodeMessageNotFound      = "message_not_found"
	CodeUserNotFound         = "user_not_found"
	CodeStorageUnavailable   = "storage_unavailable"
	CodeInternal             = "internal"
	CodeShuttingDown         = "server_shutting_down"
	CodeSecurityQuestionReq  = "security_question_required"
	CodeSecurityAnswerWrong  = "security_answer_incorrect"
	CodeResetTokenInvalid    = "reset_token_invalid"
	CodeResetTokenExpired    = "reset_token_expired"
	CodeCannotRecover        = "cannot_recover"
	// CodeClientOutdated rejects a handshake from a client older than the
	// server's min_client_version (spec chat-protocol / 客户端版本过旧的拒绝).
	CodeClientOutdated = "client_outdated"
	// CodeAccountBanned and CodeMuted carry a SanctionInfo in the error data
	// (spec chat-protocol / 处分相关的错误码).
	CodeAccountBanned = "account_banned"
	CodeMuted         = "muted"
	// Friends, profiles and moments (spec chat-protocol / 好友、主页与动态的错误码).
	CodeAlreadyFriends = "already_friends"
	CodeInvalidProfile = "invalid_profile"
	CodeMomentNotFound = "moment_not_found"
	CodeMomentTooLong  = "moment_too_long"
	CodeNotFound       = "not_found"
	// CodeNotFriends refuses a direct message with someone who is not a friend.
	CodeNotFriends = "not_friends"

	CodeChannelPermanentQuota = "channel_permanent_quota"
	CodeChannelDailyQuota     = "channel_daily_quota"
	CodeChannelLifetime       = "channel_lifetime"
)

// Error is the structured failure carried by a TypeError frame.
type Error struct {
	Code         string
	Message      string
	RetryAfterMS int
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Errf builds an error with a formatted message.
func Errf(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// errorsToClient is the fixed, human-readable text for each code. Keeping the
// wording here (rather than at each call site) means the same failure always
// reads the same way, and no call site accidentally leaks internal detail.
var errorsToClient = map[string]string{
	CodeMalformed:            "frame is not valid JSON",
	CodeProtocolViolation:    "frame arrived out of protocol order",
	CodeVersionUnsupported:   "unsupported protocol version",
	CodeDuplicateRequestID:   "a request with this id is still in flight",
	CodeFrameTooLarge:        "frame exceeds the maximum size",
	CodeRateLimited:          "too many requests, slow down",
	CodeUnauthorized:         "authentication required",
	CodeForbidden:            "not permitted",
	CodeVIPRequired:          "VIP membership required",
	CodeBenefitCodeInvalid:   "invalid benefit code",
	CodeBenefitCodeExpired:   "benefit code expired",
	CodeBenefitCodeRevoked:   "benefit code revoked",
	CodeBenefitCodeUsed:      "benefit code already used",
	CodeInvalidArgument:      "invalid argument",
	CodeInvalidUsername:      "username is not allowed",
	CodeInvalidChannelName:   "channel name is not allowed",
	CodeUsernameTaken:        "username is already taken",
	CodeWeakPassword:         "password is too weak",
	CodeInvalidCredentials:   "username or password is incorrect",
	CodeTokenExpired:         "session token has expired",
	CodeChannelExists:        "channel already exists",
	CodeChannelNotFound:      "channel does not exist",
	CodeConversationNotFound: "conversation does not exist",
	CodeMessageTooLong:       "message exceeds the maximum length",
	CodeMessageNotFound:      "message does not exist",
	CodeAttachmentDailyQuota: "daily attachment upload quota exceeded",
	CodeAttachmentExpired:    "attachment has expired",
	CodeUserNotFound:         "user does not exist",
	CodeStorageUnavailable:   "storage is temporarily unavailable",
	CodeInternal:             "internal server error",
	CodeShuttingDown:         "server is shutting down",
	CodeSecurityQuestionReq:  "a security question and answer are required",
	CodeSecurityAnswerWrong:  "that answer is not correct",
	CodeResetTokenInvalid:    "this reset link is no longer valid",
	CodeResetTokenExpired:    "this reset link has expired",
	CodeCannotRecover:        "this account cannot be recovered",
	CodeClientOutdated:       "client version is too old for this server",
	CodeAccountBanned:        "this account is banned",
	CodeMuted:                "this account is muted",
	CodeAlreadyFriends:       "you are already friends",
	CodeInvalidProfile:       "profile value is not allowed",
	CodeMomentNotFound:       "moment does not exist",
	CodeMomentTooLong:        "moment exceeds the maximum length",
	CodeNotFound:             "not found",
	CodeNotFriends:           "you are not friends",

	CodeChannelPermanentQuota: "permanent channel quota reached",
	CodeChannelDailyQuota:     "daily temporary channel quota reached",
	CodeChannelLifetime:       "invalid channel lifetime",
}

// DefaultMessage returns the standard client-facing text for a code.
func DefaultMessage(code string) string {
	if m, ok := errorsToClient[code]; ok {
		return m
	}
	return errorsToClient[CodeInternal]
}

// NewErrorCode builds an error using the standard message for its code.
func NewErrorCode(code string) *Error {
	return &Error{Code: code, Message: DefaultMessage(code)}
}

// IsKnownCode reports whether code is part of the published set.
func IsKnownCode(code string) bool {
	_, ok := errorsToClient[code]
	return ok
}
