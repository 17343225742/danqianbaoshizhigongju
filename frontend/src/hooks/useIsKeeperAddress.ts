// 查询当前连接地址是否在市值合约的keeper白名单里——pause()允许keeper或
// owner调用(见合约 onlyKeeperOrOwner 修饰符),不止owner/资金地址两类角色,
// 前端要判断"暂停"按钮是否可点,得单独查这个状态。
import { useAccount, useReadContract } from "wagmi";
import type { Address } from "viem";
import { marketMakerAbi } from "../config/marketMakerAbi";
import { CONTRACTS } from "../config/contracts";

export function useIsKeeperAddress(): boolean {
  const { address } = useAccount();
  const { data } = useReadContract({
    address: CONTRACTS.marketMaker as Address,
    abi: marketMakerAbi,
    functionName: "keepers",
    args: address ? [address] : undefined,
    query: { enabled: !!address && !!CONTRACTS.marketMaker },
  });
  return data === true;
}
