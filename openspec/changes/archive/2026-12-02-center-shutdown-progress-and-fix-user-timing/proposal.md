# Proposal

## Why

用户多时关停动画会随人数拉长，进度条还会从出场时的顶部跳到最后的中央。固定用户退场时间，并从第一帧沿用中央进度区。

## What Changes

- 用户面板固定占用普通面板三倍时长，逐项退场速度随人数调整。
- 关停进度条始终居中，直到全屏收线。

## Capabilities

### New Capabilities

### Modified Capabilities

- `server-live` 固定用户退场时长和关停进度条位置。

## Impact

服务端终端仪表盘的关停动画。

## Version

Minor，8.5.0 → 8.6.0。
