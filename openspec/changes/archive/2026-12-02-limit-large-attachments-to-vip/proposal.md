# Proposal

## Why

将大文件发送作为 VIP 权益，让普通账号继续发送日常图片和小文件。会话里的每位成员仍可下载已经发送的附件，会员状态变化也不影响已有文件。

## What Changes

- 普通账号单文件上限为 5 MiB，有效 VIP 上限为 20 MiB。
- 上传时由服务端校验会员状态，客户端在添加文件时提示限制，并在 VIP 中心说明权益。

## Capabilities

### New Capabilities

### Modified Capabilities

- `chat-attachments` 按发送者的会员状态限制单文件大小。

## Impact

- 聊天客户端、VIP 中心和附件上传端点。

## Version

Minor，8.0.2 → 8.1.0。
