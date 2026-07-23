import { getDefaultConfig } from "@rainbow-me/rainbowkit";
import { bsc } from "wagmi/chains";
import { http } from "wagmi";

// WalletConnect Cloud 项目ID,前端公开信息(不是密钥),仍走环境变量便于按环境切换。
const WALLETCONNECT_PROJECT_ID = import.meta.env.VITE_WALLETCONNECT_PROJECT_ID || "";

// 自有/付费 RPC 优先,留空则退化到 wagmi 默认公共RPC(仅用于本地开发,生产环境务必配置)。
const BSC_RPC_URL = import.meta.env.VITE_BSC_RPC_URL;

export const wagmiConfig = getDefaultConfig({
  appName: "DTS-ATM 市值管理工具",
  projectId: WALLETCONNECT_PROJECT_ID,
  // 只接入 BSC 主网,页面锁定单链,用户切换到其他链时由 RainbowKit 提示切换。
  chains: [bsc],
  transports: {
    [bsc.id]: BSC_RPC_URL ? http(BSC_RPC_URL) : http(),
  },
  ssr: false,
});
