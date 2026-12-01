## Why

聊天输入区需要方便地编辑多行内容，用户也希望沿用自己习惯的发送键。

## What Changes

- 默认 Enter 换行、Ctrl+Enter 发送。
- 聊天快捷转盘和设置页可交换发送与换行键。进入聊天时，底部在快捷转盘提示旁短暂显示当前键位。
- 多行草稿支持相邻行、行首和行尾的光标移动。快捷转盘提供发送动作。

## Capabilities

### Modified Capabilities

- `tui-chat-client` 的输入区键位、提示和多行编辑。
- `tui-settings` 的聊天回车键设置。

## Impact

影响终端客户端、本机客户端配置和帮助。多行消息沿用现有协议。

## Version

Minor，`7.1.1` → `7.2.0`。
