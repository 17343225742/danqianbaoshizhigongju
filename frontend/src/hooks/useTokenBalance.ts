// 直连链上查询ERC20余额,BSC主网真实数据(ATM/DTS地址在config/contracts.ts
// 里已经是写死的真实地址),不走mock——即使marketMaker合约还没部署,ATM/DTS
// 本身已经真实存在于主网,余额查询天然可用;只有 account 为空(还没拿到
// fundWallet)时才不发起查询。
import { useReadContract } from "wagmi";
import { bsc } from "wagmi/chains";
import type { Address } from "viem";
import { erc20Abi } from "../config/erc20Abi";

export function useTokenBalance(token: Address, account?: Address) {
  return useReadContract({
    address: token,
    abi: erc20Abi,
    functionName: "balanceOf",
    args: account ? [account] : undefined,
    chainId: bsc.id,
    query: { enabled: !!account },
  });
}
