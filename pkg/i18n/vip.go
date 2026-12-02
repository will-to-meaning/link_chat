package i18n

var (
	VIPCenter               = T{"VIP 中心", "VIP Center"}
	VIPRedeemPerks          = T{"兑换 VIP 权益", "Redeem your vip perks"}
	VIPCenterKeys           = T{"Enter 兑换 · ↑↓ 浏览 · Esc 返回", "Enter Redeem · ↑↓ Scroll · Esc Back"}
	VIPCurrentPerks         = T{"当前权益", "Available perks"}
	VIPThemePerk            = T{"专属主题 · 星夜、科技和雨夜可供所有账号预览，有效 VIP 可启用。", "VIP themes · Everyone can preview Starlight, Tech, and Rain. Active VIP members can enable them."}
	VIPMessageColorPerk     = T{"消息文字颜色 · VIP 可用全部配色。普通账号可选默认、绿、蓝、红、灰、白。", "Message text colors · VIP unlocks the full palette. Standard accounts can choose default, green, blue, red, gray, or white."}
	VIPAttachmentPerk       = T{"聊天附件 · VIP 单文件上限 20 MiB，普通账号上限 5 MiB。", "Chat attachments · Up to 20 MiB per file for VIP, or 5 MiB for standard accounts."}
	VIPAttachmentDailyPerk  = T{"附件每日额度 · VIP 1 GiB，普通账号 10 MiB，UTC 零点重置。", "Daily attachment quota · 1 GiB for VIP and 10 MiB for standard accounts. Resets at midnight UTC."}
	VIPPlannedChannels      = T{"频道权益（待上线）", "Channel perks (planned)"}
	VIPChannelStandard      = T{"普通账号 · 永久公开频道 1 个，永久私有频道 5 个。", "Standard · 1 permanent public channel and 5 permanent private channels."}
	VIPChannelMember        = T{"VIP · 永久公开频道 3 个，永久私有频道 10 个。", "VIP · 3 permanent public channels and 10 permanent private channels."}
	VIPChannelTemporary     = T{"临时频道 · 每人每天可创建 10 个，公开和私有共用次数，UTC 0 点重置。有效期为 1 到 7 天，到期自动删除。", "Temporary channels · Create up to 10 per account across both visibilities, resetting at 00:00 UTC. Channels expire and are removed after 1 to 7 days."}
	VIPChannelDowngrade     = T{"VIP 失效 · 公开和私有分别保留最早创建的普通额度。超出的最新频道转为 7 天临时频道，保留公开或私有属性，且不占当天创建次数。", "When VIP ends · Keep the oldest channels up to each standard limit. The newest excess channels become temporary for 7 days, keep their visibility, and do not count toward the daily creation limit."}
	VIPChannelRestore       = T{"重新开通 VIP · 在频道设置逐个恢复还有效的临时频道，每个频道占用对应的永久额度。", "After renewal · Restore unexpired temporary channels individually in channel settings, within the matching permanent channel limit."}
	ThemeStarlight          = T{"星夜", "Starlight"}
	ThemeTech               = T{"科技", "Tech"}
	ThemeRain               = T{"雨夜", "Rain"}
	VIPOpen                 = T{"VIP 开放", "VIP"}
	VIPRequired             = T{"此选项需要有效的 VIP。", "This option requires an active VIP membership."}
	VIPRedeem               = T{"兑换福利码", "Redeem a benefit code"}
	VIPRedeemHint           = T{"输入福利码，Enter 兑换，Esc 返回", "Enter a code. Enter to redeem, Esc to go back."}
	VIPRedeeming            = T{"正在兑换…", "Redeeming…"}
	VIPRedeemSuccess        = T{"已兑换 %s VIP，到期 %s", "Redeemed %s of VIP. Grant expires %s."}
	VIPRedeemAlreadyUsed    = T{"你已兑换过此福利码。每个码仅可使用一次。", "You already redeemed this code. Each code can be used once."}
	VIPRedeemAlreadyExpired = T{"你已兑换过此福利码，原 VIP 试用已于 %s 到期。", "You already redeemed this code. The original VIP grant expired at %s."}
	VIPDurationDays         = T{"%d 天", "%d d"}
	VIPDurationHours        = T{"%d 小时", "%d hr"}
	VIPDurationMinutes      = T{"%d 分钟", "%d min"}
	VIPInactive             = T{"VIP 未开通或已到期", "VIP inactive"}
	VIPChecking             = T{"正在确认 VIP 状态…", "Checking VIP status…"}
	VIPUnsupported          = T{"当前服务器暂不支持 VIP 和福利码", "This server does not support VIP or benefit codes."}
	VIPOffline              = T{"连接恢复后可查看 VIP 和兑换福利码", "Reconnect to check VIP or redeem a code."}
	VIPRemainingDays        = T{"%d 天 %d 小时", "%dd %dh"}
	VIPCodeInvalid          = T{"福利码无效，请检查后重试。", "Invalid benefit code. Check the code and try again."}
	VIPCodeExpired          = T{"该福利码已过期。", "This benefit code has expired."}
	VIPCodeRevoked          = T{"该福利码已撤销。", "This benefit code was revoked."}
	VIPCodeUsed             = T{"该福利码已被使用。", "This benefit code was already used."}
	VIPCodeRateLimited      = T{"兑换尝试过于频繁，请稍后重试。", "Too many attempts. Try again later."}
	VIPCodeRetry            = T{"未收到兑换结果，可以用原码重试。", "No redemption result received. Retry with the same code."}
	VIPSettingSaving        = T{"正在保存设置…", "Saving setting…"}
)
