# Spec Delta

## ADDED Requirements

### Requirement: 实况终端显示 VIP 在线状态

服务端实况终端的顶部状态栏 SHALL 显示有效 VIP 的在线账号数和账号总数。启用动效时，有效 VIP 的用户名 SHALL 使用与当前在线状态同色的流光，离线用灰色，在线用绿色。

#### Scenario: 两位 VIP 在线
- **WHEN** 十个 VIP 账号仍有效，其中两个在线
- **THEN** 顶部状态栏显示 VIP 在线 2/10

#### Scenario: VIP 生效或到期
- **WHEN** 账号获得 VIP、VIP 到期或被撤销
- **THEN** 实况在下一次状态刷新更新 VIP 统计及用户名流光
