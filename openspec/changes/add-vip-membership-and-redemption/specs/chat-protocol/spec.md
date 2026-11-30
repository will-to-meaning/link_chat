# Spec Delta

## ADDED Requirements

### Requirement: 会员状态与能力协商

支持会员与福利码的服务端 SHALL 在握手响应中声明 `vip_membership`。已登录客户端可通过 `vip.get` 获取当前账号的有效状态、截止时刻和服务端时间。开通、续期或撤销后，服务端 SHALL 通过 `vip.updated` 通知该账号的连接。时间均为 Unix 毫秒。

#### Scenario: 权益变化在线生效
- **WHEN** 管理员撤销一个在线账号的 VIP
- **THEN** 该账号收到状态更新，下一次受限操作返回 `vip_required`

#### Scenario: 旧服务端
- **WHEN** 新客户端连接到握手未声明该能力的服务端
- **THEN** 登录和普通功能照常使用，VIP 功能保持锁定

### Requirement: 提交福利码

已认证连接 SHALL 可通过 `vip.redeem` 提交福利码。成功响应包含奖励类型、应用的整数秒数、兑换时得到的截止时刻及当前 VIP 状态。失败至少区分 `benefit_code_invalid`、`benefit_code_expired`、`benefit_code_revoked` 和 `benefit_code_used`。服务端 MUST 按账号和可信连接来源对尝试限流，超限返回 `rate_limited`，响应、日志和后台审计不得回显码明文。

#### Scenario: 未认证兑换
- **WHEN** 未登录连接发送 `vip.redeem`
- **THEN** 服务端返回 `unauthorized`，福利码未被使用

#### Scenario: 兑换成功
- **WHEN** 已登录账号发送有效的 VIP 时长码
- **THEN** 返回发放结果与当前会员状态，客户端无需重新登录

#### Scenario: 原账号重复提交已兑换的码
- **WHEN** 原兑换账号再次提交同一个福利码
- **THEN** 返回原发放结果、当前会员状态及 `already_redeemed: true`，只发放首次兑换的奖励

#### Scenario: 同一来源的重复尝试超过限制
- **WHEN** 从同一连接来源发起的兑换尝试超过允许频率
- **THEN** 超限请求返回 `rate_limited`，该请求不消耗码也不发放奖励
