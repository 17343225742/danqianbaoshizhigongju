# DTS-ATM 市值管理工具 —— 部署 Checklist

> 初稿,随开发推进持续补充。对应实现方案 `C:\Users\Administrator\.claude\plans\zippy-rolling-lampson.md` 第七、九节。

## 已通过 BscScan 核实的链上地址(2026-07-23 核实)

| 项 | 地址 | 备注 |
|---|---|---|
| ATM | `0x39f29De40cc684f717163f2256489eB999999999` | 转账收税,白名单逻辑在未公开源码的 extension 合约里 |
| DTS | `0x10c878b8933d5a72c76360be42a14e3888888888` | 已开源验证,`contracts/DTS.sol` |
| DTS.owner() | `0x0DEbCF647AD3cF30E764bf282ee4085Ef5304976` | 唯一能调 `setTaxWhitelist` 的地址 |
| USDT(BSC-Peg) | `0x55d398326f99059fF775485246999027B3197955` | 官方地址 |
| PancakeSwap V2 Router | `0x10ED43C718714eb63d5aA57B78B54704E256024E` | ATM/DTS 均用这个 router |
| DTS.liquidityPair()(DTS/ATM 主池) | `0x720e5512CaC106EBa48bD197bcBD7522d011ef9D` | 实际兑换池 |
| DTS.atmUsdtPair()(ATM/USDT 参考池) | `0x5B79972304A96D06D56955e330268A73Cb1675ef` | 金本位展示复用这个池子取价 |
| DTS.buyTaxBps / sellTaxBps | 300 / 300(各3%) | 白名单地址(from或to任一方)完全免税 |
| DTS.isTradingOpen() | `true` | 通过 `startTradeTimestamp`(预约开盘时间戳)机制生效,原始 `tradingEnabled` 开关本身仍是 false |

## 上线前必须确认(阻断项)

- [ ] **ATM 白名单管理入口已确认**:ATM 的税率/白名单设置逻辑在 `extension` 地址(仅 `coldWallet` 可改)delegatecall 出去的独立合约里,不在已验证的主实现中。需要拿到可执行入口或操作流程,否则无法完成下一步。
- [ ] **市值合约地址已加入 ATM 白名单**(不只是资金地址)——通过上一步的入口调用对应的白名单设置函数。
- [ ] **市值合约地址已加入 DTS 白名单**——调用 DTS 合约 `setTaxWhitelist(marketMakerAddress, true)`(owner 权限)。
- [ ] 资金地址已对 ATM 执行 `approve(marketMaker, type(uint256).max)`。
- [ ] 资金地址已对 DTS 执行 `approve(marketMaker, type(uint256).max)`。
- [ ] `DtsAtmMarketMaker` 合约已部署,`setFundWallet`/`setKeeper`/`setRouter`/`setAtmUsdtPair` 均已配置到位。
- [ ] Keeper 私钥已通过 systemd EnvironmentFile(600权限,专用非特权账户)注入,未出现在代码仓库或日志中。
- [ ] Keeper 钱包已充值足量 BNB 作为 gas,并配置余额低于阈值告警。

## 小额实盘试运行(阶段5,观察1~3天)

- [ ] 买卖金额区间设置为极小值(几美元等值)。
- [ ] 核对:gas 花费是否合理、价格冲击是否符合预期、统计数字(Keeper权威口径 vs 合约 `getStats()` 口径)是否一致。
- [ ] 故意制造一次异常(如临时撤销 approve)验证 Keeper 能否优雅处理并正确告警,而不是反复报错重试。
- [ ] 验证 `pause()`/`unpause()` 生效,Keeper 侦测到暂停状态时能优雅跳过而不是持续报错。

## 常态化运营前(逐步放大规模)

- [ ] 买卖金额区间逐步放大到目标规模,持续观察1~2周。
- [ ] 备用 VPS(温备份方案)配置就绪,手动切换 runbook 已写好并演练过一次。
- [ ] BscScan 合约开源验证已完成。

## 已知残余风险(需老大知情确认,不是待办,是必须承担的已知代价)

- 合约层面无单笔/单日硬上限、`minOut` 可为0——这是"完全照抄 safutoken 风险模式"的既定决策,意味着 Keeper 私钥一旦泄露,理论上可导致资金地址当前全部可用余额被一笔恶意交易掏空。**建议资金地址只放日常营运额度,大额储备放独立冷钱包按需分批转入。**
