# Proposal

## Why

关停时进度条与面板退场分别计时，说明文字也无法反映当前收起的是哪个面板。让面板、进度条和提示使用同一条时间轴，便于看清关停顺序和后续等待。

## What Changes

- 普通面板均分退场时间，用户面板获得更长的时间。
- 面板退场时显示对应名称和用户、频道的逐项移除进度。
- 面板全部关闭后，进度条显示实际的服务端关停状态。

## Capabilities

### New Capabilities

### Modified Capabilities

- `server-live` 同步面板退场和服务端关停进度。

## Impact

- 服务端终端仪表盘的关停动画与双语提示。

## Version

Minor，8.4.1 → 8.5.0。
