// DtsAtmMarketMaker 合约的最小化ABI,只包含前端需要的紧急暂停/恢复操作
// (pause/unpause)和keeper白名单查询(keepers映射的自动getter)。不引入
// 完整合约ABI(执行买卖等函数是Keeper后端专属权限,前端用不到)。
export const marketMakerAbi = [
  {
    type: "function",
    name: "pause",
    stateMutability: "nonpayable",
    inputs: [],
    outputs: [],
  },
  {
    type: "function",
    name: "unpause",
    stateMutability: "nonpayable",
    inputs: [],
    outputs: [],
  },
  {
    type: "function",
    name: "keepers",
    stateMutability: "view",
    inputs: [{ name: "", type: "address" }],
    outputs: [{ name: "", type: "bool" }],
  },
] as const;
