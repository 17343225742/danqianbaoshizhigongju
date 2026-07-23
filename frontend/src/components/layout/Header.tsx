import { useEffect, useRef, useState } from "react";
import { ConnectButton } from "@rainbow-me/rainbowkit";
import { useAccount, useBalance, useDisconnect } from "wagmi";
import { bsc } from "wagmi/chains";
import type { Address } from "viem";
import { useTokenBalance } from "../../hooks/useTokenBalance";
import { formatTokenAmount, shortenAddress } from "../../lib/format";
import { CONTRACTS } from "../../config/contracts";
import styles from "./Header.module.css";

/** DTS-ATM 品牌 Logo — 简约版 SVG:六边形轮廓 + 内部折线象征 K 线行情。 */
function DtsAtmLogo() {
  return (
    <svg
      width="36"
      height="36"
      viewBox="0 0 36 36"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-label="DTS-ATM Logo"
      style={{ flexShrink: 0 }}
    >
      <polygon
        points="18,2 32,10 32,26 18,34 4,26 4,10"
        fill="none"
        stroke="#3b82f6"
        strokeWidth="1.5"
        strokeLinejoin="round"
      />
      <polyline
        points="8,24 13,17 18,20 23,12 28,15"
        fill="none"
        stroke="#3b82f6"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <circle cx="23" cy="12" r="1.8" fill="#60a5fa" />
    </svg>
  );
}

const ATM_DECIMALS = 18;
const DTS_DECIMALS = 18;

/** 右上角钱包区域:已连接时展示地址按钮,点击弹出含 BNB/ATM/DTS 余额的下拉面板。
 * 使用 ConnectButton.Custom 完全自定义渲染,保留 RainbowKit 的链切换/签名底层能力。 */
function WalletButton({ isLoggedIn, onLogout }: { isLoggedIn: boolean; onLogout: () => void }) {
  const [open, setOpen] = useState(false);
  const dropdownRef = useRef<HTMLDivElement>(null);
  const { address } = useAccount();
  const { disconnect } = useDisconnect();

  // 三种余额只在下拉打开后才查询,避免无谓的 RPC 调用
  const enabled = open && !!address;
  const bnb = useBalance({
    address: enabled ? address : undefined,
    chainId: bsc.id,
    query: { enabled },
  });
  const atm = useTokenBalance(
    CONTRACTS.atm as Address,
    enabled ? address : undefined
  );
  const dts = useTokenBalance(
    CONTRACTS.dts as Address,
    enabled ? address : undefined
  );

  // 点击面板外部 / 按 Esc 关闭
  useEffect(() => {
    if (!open) return;
    function handleClick(e: MouseEvent) {
      if (dropdownRef.current && !dropdownRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    function handleKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape") setOpen(false);
    }
    document.addEventListener("mousedown", handleClick);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handleClick);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [open]);

  return (
    <ConnectButton.Custom>
      {({
        account,
        chain,
        openChainModal,
        openConnectModal,
        authenticationStatus,
        mounted,
      }) => {
        const ready = mounted && authenticationStatus !== "loading";
        const connected =
          ready &&
          account &&
          chain &&
          (!authenticationStatus || authenticationStatus === "authenticated");

        if (!ready) return <div aria-hidden="true" style={{ opacity: 0 }} />;

        if (!connected) {
          return (
            <button
              type="button"
              className={styles.connectBtn}
              onClick={openConnectModal}
            >
              连接钱包
            </button>
          );
        }

        if (chain.unsupported) {
          return (
            <button
              type="button"
              className={styles.wrongChainBtn}
              onClick={openChainModal}
            >
              ⚠️ 切换到 BSC
            </button>
          );
        }

        return (
          <div className={styles.walletArea} ref={dropdownRef}>
            <div className={styles.connected}>
              {/* 链图标按钮 */}
              <button
                type="button"
                className={styles.chainBtn}
                onClick={openChainModal}
                title={chain.name}
              >
                {chain.hasIcon && chain.iconUrl && (
                  <img src={chain.iconUrl} alt={chain.name} />
                )}
              </button>

              {/* 地址按钮:点击展开余额 */}
              <button
                type="button"
                className={styles.addrBtn}
                onClick={() => setOpen((v) => !v)}
              >
                {account.ensAvatar ? (
                  <img
                    className={styles.avatar}
                    src={account.ensAvatar}
                    alt="avatar"
                  />
                ) : (
                  <span className={styles.avatarFallback} />
                )}
                {shortenAddress(account.address)}
                <span className={styles.chevron}>{open ? "▲" : "▼"}</span>
              </button>
            </div>

            {/* 余额下拉面板 */}
            {open && (
              <div className={styles.dropdown}>
                <span className={styles.dropdownTitle}>当前连接地址余额</span>

                <div className={styles.balanceRow}>
                  <span className={styles.balanceSymbol}>BNB</span>
                  <span className={styles.balanceValue}>
                    {bnb.data
                      ? parseFloat(bnb.data.formatted).toFixed(4)
                      : "—"}
                  </span>
                </div>
                <div className={styles.balanceRow}>
                  <span className={styles.balanceSymbol}>ATM</span>
                  <span className={styles.balanceValue}>
                    {atm.data !== undefined
                      ? formatTokenAmount(atm.data.toString(), ATM_DECIMALS)
                      : "—"}
                  </span>
                </div>
                <div className={styles.balanceRow}>
                  <span className={styles.balanceSymbol}>DTS</span>
                  <span className={styles.balanceValue}>
                    {dts.data !== undefined
                      ? formatTokenAmount(dts.data.toString(), DTS_DECIMALS)
                      : "—"}
                  </span>
                </div>

                <div className={styles.dropdownDivider} />

                {/* 退出Keeper登录（token）——与断开钱包是两个独立操作 */}
                {isLoggedIn && (
                  <button
                    type="button"
                    className={styles.logoutBtn}
                    onClick={() => {
                      setOpen(false);
                      onLogout();
                    }}
                  >
                    退出登录
                  </button>
                )}

                <button
                  type="button"
                  className={styles.disconnectBtn}
                  onClick={() => {
                    setOpen(false);
                    disconnect();
                  }}
                >
                  断开连接
                </button>
              </div>
            )}
          </div>
        );
      }}
    </ConnectButton.Custom>
  );
}

interface HeaderProps {
  isLoggedIn: boolean;
  onLogout: () => void;
}

/** 顶部 Header:Logo + 标题 + 自定义钱包按钮（点击地址展开余额）。 */
export function Header({ isLoggedIn, onLogout }: HeaderProps) {
  return (
    <header className="app-header">
      <h1>
        <DtsAtmLogo />
        DTS-ATM
        <span className="app-header__subtitle"> 市值管理工具</span>
      </h1>
      <WalletButton isLoggedIn={isLoggedIn} onLogout={onLogout} />
    </header>
  );
}
