# Proposal

## Why

聊天文件目前长期保留，服务器存储会持续增长。为附件设定可管理的有效期，并让用户在上传前知道自己的每日额度和剩余用量。

## What Changes

- 文件默认 24 小时有效，到期停止下载并自动清理文件数据。
- 管理后台可调整新附件的有效时长。
- 普通账号每日 10 MiB，有效 VIP 每日 1 GiB，准备发送时显示当天总额度与剩余额度。

## Capabilities

### New Capabilities

### Modified Capabilities

- `chat-attachments` 增加文件有效期和每日上传限额。
- `admin-console` 增加附件有效时长设置。

## Impact

- SQLite 附件与用量迁移、附件服务、后台管理和聊天输入区。

## Version

Minor，8.1.0 → 8.2.0。
