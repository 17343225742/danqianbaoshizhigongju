// 判断当前连接地址是否是合约owner或资金地址(fundWallet)——只有这两类地址
// 才能编辑调控参数、发起"立即授权"。地址统一转小写比较,避免checksum大小写
// 格式不一致导致误判。
import { useAccount } from "wagmi";
import type { StatsResponse } from "../types/api";

export interface AuthorizationInfo {
  isOwner: boolean;
  isFundWallet: boolean;
  isAuthorized: boolean;
}

export function useIsAuthorized(
  stats: StatsResponse | undefined
): AuthorizationInfo {
  const { address } = useAccount();
  if (!address || !stats) {
    return { isOwner: false, isFundWallet: false, isAuthorized: false };
  }
  const lower = address.toLowerCase();
  const isOwner = lower === stats.owner.toLowerCase();
  const isFundWallet = lower === stats.fundWallet.toLowerCase();
  return { isOwner, isFundWallet, isAuthorized: isOwner || isFundWallet };
}
