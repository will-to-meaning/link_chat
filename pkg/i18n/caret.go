package i18n

var (
	SetCaretEffect       = T{"光标尾部动效", "Caret effects"}
	SetSendEffect        = T{"发送动效", "Send effects"}
	SendEffectOriginal   = T{"原版", "Original"}
	SendEffectScatter    = T{"逐字飘飞", "Scatter"}
	SendEffectArc        = T{"整段弧线", "Arc"}
	SendEffectTeleport   = T{"逐字瞬移", "Teleport"}
	CaretNone            = T{"无特效", "None"}
	CaretSample          = T{"准备出发", "Ready to go"}
	CaretTrialOffer      = T{"每天任选一款试用 5 分钟", "Try one style daily for 5 minutes"}
	CaretTrialStarted    = T{"已开始试用 %s，限时 5 分钟", "Trying %s for up to 5 minutes"}
	CaretTrialEnded      = T{"已结束动效试用", "Caret effect trial ended"}
	CaretTrialRemaining  = T{"%s · 试用 %d:%02d", "%s · trial %d:%02d"}
	CaretTrialUsed       = T{"今天的试用已使用，每天限一款", "Today's trial has been used. One style per day."}
	CaretTrialUsedLabel  = T{"今日试用已使用", "Daily trial used"}
	CaretTrialAnother    = T{"正在试用 %s，每天限一款", "Currently trying %s. One style per day."}
	CaretEffectOffline   = T{"请连接服务器后再选择动效", "Connect to the server to choose an effect"}
	CaretEffectOldServer = T{"当前服务器尚不支持此动效", "This server does not support this effect yet"}
	CaretTrialFailed     = T{"无法更新动效试用，请重试", "Could not update the effect trial. Try again."}
	VIPCaretEffectPerk   = T{"聊天动效 · VIP 可选 9 款光标动效和 3 款发送动效。普通账号每天从两类中任选一款，试用 5 分钟。", "Chat effects · VIP can choose from 9 caret effects and 3 send effects. Standard accounts can try one style across both groups each day for 5 minutes."}
)

var CaretEffectNames = map[string]T{
	"meteor": {"流星", "Meteor"}, "aurora": {"极光", "Aurora"},
	"ripple": {"涟漪", "Ripple"}, "star": {"星闪", "Starburst"},
	"cruise": {"像素小车", "Pixel car"}, "voice": {"声波", "Voice wave"},
	"wave": {"波涛", "Swell"}, "rain": {"雨滴", "Raindrops"},
	"heartbeat": {"心电图", "ECG"},
}
