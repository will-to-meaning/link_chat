# Proposal

## Why

管理员需要在下载前查看可预览的私聊附件，也需要用网页调整启动参数、恢复默认并重启服务，避免每次变更都要回到服务器控制台。

## What Changes

- 私聊附件支持安全的图片和纯文本预览。
- 超级管理员可以编辑启动配置，从内置默认值恢复表单，并确认重启服务。
- 配置保存与重启分开，失败时保留当前服务或尝试用上一套生效配置恢复。

## Capabilities

### New Capabilities

### Modified Capabilities

- `admin-console` 增加可预览附件和启动配置管理。

## Impact

- 后台会话详情、服务器设置、启动配置文件和服务生命周期。

## Version

Minor，8.3.0 → 8.4.0。
