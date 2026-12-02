package i18n

var (
	AttachmentAdd            = T{"添加附件", "Add attachment"}
	AttachmentRemove         = T{"移除待发附件", "Remove pending attachment"}
	AttachmentBrowse         = T{"聊天附件", "Chat attachments"}
	AttachmentSave           = T{"另存为…", "Save as…"}
	AttachmentOpenImage      = T{"查看图片", "View image"}
	AttachmentPending        = T{"待发送 · %s", "Ready to attach · %s"}
	AttachmentSending        = T{"正在上传 · %s", "Uploading · %s"}
	AttachmentTag            = T{"附件", "File"}
	AttachmentImageTag       = T{"图片", "Image"}
	AttachmentNav            = T{"↑↓ 选择 · Enter 确认 · Esc 返回", "↑↓ Select · Enter Confirm · Esc Back"}
	AttachmentPathHint       = T{"输入完整文件路径 · Enter 确认 · Esc 取消", "Enter a full file path · Enter Confirm · Esc Cancel"}
	AttachmentPickerHint     = T{"请在系统窗口中选择文件", "Choose a file in the system dialog"}
	AttachmentBadFile        = T{"无法添加这个文件，请选择可读取的普通文件", "Choose a readable regular file"}
	AttachmentTooLarge       = T{"文件不能超过 20 MiB", "Files are limited to 20 MiB"}
	AttachmentVIPRequired    = T{"普通账号单文件上限 5 MiB，VIP 可发送至 20 MiB", "Standard accounts: 5 MiB per file. VIP: up to 20 MiB."}
	AttachmentQuota          = T{"已达到 200 MiB 附件额度", "The 200 MiB attachment quota is full"}
	AttachmentDailyQuota     = T{"文件超过今日剩余上传额度", "File exceeds the remaining daily upload quota"}
	AttachmentQuotaLabel     = T{"今日额度 %s · 剩余 %s", "Daily quota %s · %s remaining"}
	AttachmentQuotaLoading   = T{"正在查询今日附件额度…", "Checking today's attachment quota…"}
	AttachmentQuotaMissing   = T{"暂时无法查询今日附件额度", "Today's attachment quota is temporarily unavailable"}
	AttachmentExpired        = T{"附件已过期", "Attachment expired"}
	AttachmentOne            = T{"每条消息可带一个文件，请先移除当前附件", "Remove the current attachment before adding another"}
	AttachmentUploadFailed   = T{"上传失败，请按发送键重试", "Upload failed · press Send to retry"}
	AttachmentDownloadFailed = T{"未能保存附件", "Could not save attachment"}
	AttachmentOpenFailed     = T{"未能打开图片", "Could not open image"}
	AttachmentSaved          = T{"附件已保存", "Attachment saved"}
	AttachmentFileExists     = T{"该路径已存在，请选择另一个文件名", "The destination exists · choose another name"}
	AttachmentDownloading    = T{"正在下载附件…", "Downloading attachment…"}
)
