import { useEffect } from "react";
import type { Address } from "viem";
import { maxUint256 } from "viem";
import {
  useAccount,
  useReadContract,
  useWaitForTransactionReceipt,
  useWriteContract,
} from "wagmi";
import { Card } from "./common/Card";
import { EmptyState } from "./common/EmptyState";
import { ShieldIcon, LockIcon, WalletEmptyIcon } from "./common/Icons";
import { erc20Abi } from "../config/erc20Abi";
import { CONTRACTS } from "../config/contracts";
import styles from "./AuthorizationPanel.module.css";

interface AuthorizationPanelProps {
  fundWallet?: string;
  isFundWallet: boolean;
}

function useAllowance(token: Address, owner?: Address) {
  return useReadContract({
    address: token,
    abi: erc20Abi,
    functionName: "allowance",
    args:
      owner && CONTRACTS.marketMaker
        ? [owner, CONTRACTS.marketMaker as Address]
        : undefined,
    query: { enabled: !!owner && !!CONTRACTS.marketMaker },
  });
}

interface TokenAuthRowProps {
  label: string;
  token: Address;
  isFundWallet: boolean;
  fundWallet?: Address;
}

// 状态展示查的是"资金地址"的授权额度(这是业务上真正关心的指标——市值合约
// 能不能实际动用资金);"立即授权"仅资金地址连接时可点(ERC20 approve只能
// 操作msg.sender自己的授权,只有资金地址自己签才有业务意义);"取消授权"任何
// 连接地址都可点,但操作对象诚实标注为"当前连接地址"——如果当前连接的不是
// 资金地址,点击后不会改变上方"资金地址已授权"的状态,这是真实情况,不弄虚
// 作假掩饰。
function TokenAuthRow({
  label,
  token,
  isFundWallet,
  fundWallet,
}: TokenAuthRowProps) {
  const allowance = useAllowance(token, fundWallet);
  const hasAllowance =
    allowance.data !== undefined && allowance.data > 0n;

  const { writeContract, data: txHash, isPending, error } = useWriteContract();
  const { isSuccess: isConfirmed } = useWaitForTransactionReceipt({
    hash: txHash,
  });

  useEffect(() => {
    if (isConfirmed) {
      allowance.refetch();
    }
    // allowance.refetch 每次渲染都是新引用,不放进依赖数组,只在确认状态变化时触发。
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isConfirmed]);

  function approve() {
    if (!CONTRACTS.marketMaker) return;
    writeContract({
      address: token,
      abi: erc20Abi,
      functionName: "approve",
      args: [CONTRACTS.marketMaker as Address, maxUint256],
    });
  }

  function revoke() {
    if (!CONTRACTS.marketMaker) return;
    writeContract({
      address: token,
      abi: erc20Abi,
      functionName: "approve",
      args: [CONTRACTS.marketMaker as Address, 0n],
    });
  }

  return (
    <div className={styles.tokenRow}>
      <div className={styles.tokenInfo}>
        <span className={styles.tokenLabel}>{label}</span>
        <span className={hasAllowance ? styles.authorized : styles.unauthorized}>
          资金地址{hasAllowance ? "已授权" : "未授权"}
        </span>
      </div>
      <div className={styles.tokenActions}>
        <button
          type="button"
          className={styles.approveButton}
          disabled={!isFundWallet || isPending}
          onClick={approve}
          title={!isFundWallet ? "仅资金地址可操作" : undefined}
        >
          立即授权
        </button>
        <button
          type="button"
          className={styles.revokeButton}
          disabled={isPending}
          onClick={revoke}
          title="撤销当前连接地址对市值合约的授权"
        >
          取消授权
        </button>
      </div>
      {error && <p className={styles.rowError}>{error.message}</p>}
    </div>
  );
}

/** 授权管理区,完全复刻 safutoken 的权限UX:"立即授权"仅资金地址可点
 * (approve(marketMaker, maxUint256)),"取消授权"任何连接地址可点
 * (approve(marketMaker, 0))。 */
export function AuthorizationPanel({
  fundWallet,
  isFundWallet,
}: AuthorizationPanelProps) {
  const { isConnected } = useAccount();

  if (!CONTRACTS.marketMaker) {
    return (
      <Card title="授权管理" icon={<ShieldIcon />}>
        <EmptyState
          icon={<LockIcon size={32} />}
          title="市值合约尚未部署"
          hint="合约部署完成后,这里会显示 ATM/DTS 的授权状态和操作入口"
        />
      </Card>
    );
  }

  return (
    <Card title="授权管理" icon={<ShieldIcon />}>
      <p className={styles.hint}>
        "立即授权"对市值合约给予无限额度,仅资金地址可操作;"取消授权"操作的是
        当前连接地址自己的授权,任何地址均可发起。
      </p>
      {!isConnected ? (
        <EmptyState icon={<WalletEmptyIcon size={32} />} title="请先连接钱包" />
      ) : (
        <div className={styles.list}>
          <TokenAuthRow
            label="ATM"
            token={CONTRACTS.atm as Address}
            isFundWallet={isFundWallet}
            fundWallet={fundWallet as Address | undefined}
          />
          <TokenAuthRow
            label="DTS"
            token={CONTRACTS.dts as Address}
            isFundWallet={isFundWallet}
            fundWallet={fundWallet as Address | undefined}
          />
        </div>
      )}
    </Card>
  );
}
