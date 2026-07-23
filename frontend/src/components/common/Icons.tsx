// 项目统一 SVG 图标库，18×18 viewBox，stroke-based，继承 currentColor。
// 风格对齐 Lucide 图标规范：strokeWidth 1.5，round cap/join，fill=none。
import type { SVGProps } from "react";

type IconProps = SVGProps<SVGSVGElement> & { size?: number };

function Icon({ size = 18, children, ...props }: IconProps) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 18 18"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      {...props}
    >
      {children}
    </svg>
  );
}

/** 💼 → 钱包状态 */
export function WalletIcon(p: IconProps) {
  return (
    <Icon {...p}>
      {/* 卡片主体 */}
      <rect x="2" y="5" width="14" height="10" rx="1.5" />
      {/* 卡口凹槽 */}
      <path d="M2 8h14" />
      {/* 芯片/按钮圆点 */}
      <circle cx="13" cy="11.5" r="1" fill="currentColor" stroke="none" />
    </Icon>
  );
}

/** 📈 → 合约统计 */
export function ChartBarIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <rect x="2"  y="10" width="3" height="6" rx="0.5" />
      <rect x="7"  y="6"  width="3" height="10" rx="0.5" />
      <rect x="12" y="2"  width="3" height="14" rx="0.5" />
      <line x1="1" y1="17" x2="17" y2="17" strokeWidth="1.2" />
    </Icon>
  );
}

/** 📉 → 价格走势（折线图） */
export function LineChartIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <polyline points="2,13 6,8 10,11 14,5" />
      {/* 箭头 */}
      <polyline points="12,5 14,5 14,7" />
      {/* X 轴 */}
      <line x1="1" y1="16" x2="17" y2="16" strokeWidth="1.2" />
    </Icon>
  );
}

/** ⚙️ → 调控参数（滑块图标，比齿轮更直观） */
export function SlidersIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <line x1="3" y1="5"  x2="15" y2="5"  />
      <line x1="3" y1="9"  x2="15" y2="9"  />
      <line x1="3" y1="13" x2="15" y2="13" />
      <circle cx="7"  cy="5"  r="1.8" fill="var(--bg-card)" />
      <circle cx="11" cy="9"  r="1.8" fill="var(--bg-card)" />
      <circle cx="6"  cy="13" r="1.8" fill="var(--bg-card)" />
    </Icon>
  );
}

/** 🔑 → 授权管理（盾牌+锁） */
export function ShieldIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <path d="M9 2 L15.5 4.5 V9 C15.5 13 9 16 9 16 C9 16 2.5 13 2.5 9 V4.5 Z" />
      <path d="M6.5 9 L8.2 10.8 L11.5 7.5" />
    </Icon>
  );
}

/** 📜 → 执行历史（时钟带箭头） */
export function HistoryIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <circle cx="9" cy="9" r="6.5" />
      <polyline points="9,5.5 9,9 11.5,11" />
      {/* 刷新箭头暗示"历史回溯" */}
      <path d="M2.5 6 A7 7 0 0 1 4.5 3.5" strokeWidth="1.3" />
      <polyline points="2,3.5 2.5,6 5,5.5" strokeWidth="1.3" />
    </Icon>
  );
}

/** 🔌 → 节点设置（服务器堆叠） */
export function ServerIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <rect x="2" y="3"  width="14" height="5" rx="1" />
      <rect x="2" y="10" width="14" height="5" rx="1" />
      <circle cx="14" cy="5.5"  r="0.9" fill="currentColor" stroke="none" />
      <circle cx="14" cy="12.5" r="0.9" fill="currentColor" stroke="none" />
      <circle cx="11" cy="5.5"  r="0.9" fill="currentColor" stroke="none" />
      <circle cx="11" cy="12.5" r="0.9" fill="currentColor" stroke="none" />
    </Icon>
  );
}

/** 🔒 → EmptyState: 合约未部署 */
export function LockIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <rect x="4" y="8" width="10" height="8" rx="1.5" />
      <path d="M6 8 V6 A3 3 0 0 1 12 6 V8" />
      <circle cx="9" cy="12" r="1.2" fill="currentColor" stroke="none" />
    </Icon>
  );
}

/** 👛 → EmptyState: 未连接钱包 */
export function WalletEmptyIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <path d="M3 6 C3 4.9 3.9 4 5 4 H14 A1 1 0 0 1 15 5 V14 A1 1 0 0 1 14 15 H5 A2 2 0 0 1 3 13 Z" />
      <path d="M12 10 A1 1 0 1 0 12 10.01" strokeWidth="1" />
      <line x1="3" y1="7.5" x2="15" y2="7.5" />
    </Icon>
  );
}

/** 📭 → EmptyState: 暂无记录 */
export function InboxEmptyIcon(p: IconProps) {
  return (
    <Icon {...p}>
      <path d="M2 10 L4.5 4 H13.5 L16 10 V14 A1 1 0 0 1 15 15 H3 A1 1 0 0 1 2 14 Z" />
      <line x1="2" y1="10" x2="16" y2="10" />
      <path d="M6.5 12.5 H11.5" strokeWidth="1.3" />
    </Icon>
  );
}
