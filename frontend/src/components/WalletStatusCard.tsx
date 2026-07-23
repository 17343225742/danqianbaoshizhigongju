import { useAccount } from "wagmi";
import type { Address } from "viem";
import { Card } from "./common/Card";
import { WalletIcon } from "./common/Icons";
import { StatusBadge } from "./common/StatusBadge";
import { useTokenBalance } from "../hooks/useTokenBalance";
import { formatTokenAmount, shortenAddress } from "../lib/format";
import { CONTRACTS } from "../config/contracts";
import styles from "./WalletStatusCard.module.css";

interface WalletStatusCardProps {
  fundWallet?: string;
  isOwner: boolean;
  isFundWallet: boolean;
}

const ATM_DECIMALS = 18;
const DTS_DECIMALS = 18;

/** 钱包状态卡片:连接地址角色标注 / 资金地址 / 合约地址 / 资金地址 ATM-DTS 余额。
 * 连接地址自身的余额展示在 Header 右上角（点击地址展开），这里只关心资金地址。 */
export function WalletStatusCard({
  fundWallet,
  isOwner,
  isFundWallet,
}: WalletStatusCardProps) {
  const { address, isConnected } = useAccount();
  const fundWalletAddr = fundWallet as Address | undefined;
  const atmBalance = useTokenBalance(CONTRACTS.atm as Address, fundWalletAddr);
  const dtsBalance = useTokenBalance(CONTRACTS.dts as Address, fundWalletAddr);

  return (
    <Card title="钱包状态" icon={<WalletIcon />}>
      <dl className={styles.list}>
        <div className={styles.row}>
          <dt>连接地址</dt>
          <dd>
            {isConnected && address ? (
              <span className={styles.addressWithBadge}>
                <span className="mono">{shortenAddress(address)}</span>
                {isOwner && <StatusBadge tone="success">Owner</StatusBadge>}
                {isFundWallet && (
                  <StatusBadge tone="success">资金地址</StatusBadge>
                )}
              </span>
            ) : (
              <StatusBadge tone="neutral">未连接</StatusBadge>
            )}
          </dd>
        </div>
        <div className={styles.row}>
          <dt>资金地址</dt>
          <dd className="mono">
            {fundWallet ? shortenAddress(fundWallet) : "—"}
          </dd>
        </div>
        <div className={styles.row}>
          <dt>市值合约地址</dt>
          <dd className="mono">
            {CONTRACTS.marketMaker
              ? shortenAddress(CONTRACTS.marketMaker)
              : "尚未部署"}
          </dd>
        </div>
        <div className={styles.divider} />
        <div className={styles.row}>
          <dt>资金地址ATM余额</dt>
          <dd className="mono">
            {atmBalance.data !== undefined
              ? formatTokenAmount(atmBalance.data.toString(), ATM_DECIMALS)
              : "—"}
          </dd>
        </div>
        <div className={styles.row}>
          <dt>资金地址DTS余额</dt>
          <dd className="mono">
            {dtsBalance.data !== undefined
              ? formatTokenAmount(dtsBalance.data.toString(), DTS_DECIMALS)
              : "—"}
          </dd>
        </div>
      </dl>
    </Card>
  );
}
