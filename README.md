# DTS-ATM 市值管理工具

自动化市值管理系统:通过项目方自持的"资金钱包",按预设策略(每日基准价 + 涨跌幅区间 + 周期调控)自动买卖 ATM/DTS,把价格维持在目标区间内,调控完成后进入自由市场状态。

架构参照 `docs/` 与实现方案(`C:\Users\Administrator\.claude\plans\zippy-rolling-lampson.md`):

- **合约不承载策略逻辑**——只接收 Keeper 下达的具体买卖指令并执行链上兑换,不做资金沉淀。
- 所有策略计算(基准价、区间判断、2跳缓冲、自适应金额)在链下 Go Keeper 完成。
- 前端负责数据可视化、参数配置、操作控制,交互模型参照 safutoken.xyz/atm 但权限模型完全独立实现。

## 目录结构

```
contracts/     Hardhat + OpenZeppelin v5,DtsAtmMarketMaker.sol 核心合约
keeper-bot/    Go 链下执行 Bot(调度/价格采集/策略/链交互/统计/API)
frontend/      React + Vite + wagmi + RainbowKit 前端
docs/          部署 checklist 等运维文档
```

## 开发环境启动

```bash
# 合约
cd contracts && cp .env.example .env && npm test

# Keeper
cd keeper-bot && cp .env.example .env && go run ./cmd/keeper

# 前端
cd frontend && cp .env.example .env && npm run dev
```

## 当前进度

见项目根目录 `TaskList`(阶段0~5),当前处于阶段0(三端脚手架)。
