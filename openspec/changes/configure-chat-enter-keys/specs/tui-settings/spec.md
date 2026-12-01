# Spec Delta

## ADDED Requirements

### Requirement: 可交换的聊天回车键

聊天设置 SHALL 提供「聊天回车键」，支持 Ctrl+Enter 发送或 Enter 发送。客户端 MUST 在聊天页的快捷转盘提供同一选项，选定后立即生效并保存到本机配置。

#### Scenario: 直接在聊天页交换按键
- **WHEN** 用户从聊天快捷转盘选择 Enter 发送
- **THEN** Enter 发送、Ctrl+Enter 换行，输入框显示新键位，重启后仍使用该模式
