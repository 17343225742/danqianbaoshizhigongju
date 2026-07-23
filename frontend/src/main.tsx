import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { WagmiProvider } from "wagmi";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RainbowKitProvider, darkTheme } from "@rainbow-me/rainbowkit";
import "@rainbow-me/rainbowkit/styles.css";

import { wagmiConfig } from "./config/wagmi";
import App from "./App.tsx";
import "./index.css";

// SEC-01: 生产环境缺失关键 env 时打印告警（不 throw，避免整页白屏）
if (import.meta.env.PROD) {
  const required = ["VITE_KEEPER_API_BASE_URL", "VITE_MARKET_MAKER_ADDRESS"];
  const missing = required.filter((k) => !import.meta.env[k]);
  if (missing.length > 0) {
    console.warn(
      `[DTS-ATM] 生产环境缺少以下环境变量，部分功能可能异常：${missing.join(", ")}`
    );
  }
}

const queryClient = new QueryClient();

// 钱包弹窗主题跟随页面的暗色仪表盘风格,accentColor对齐 index.css 的 --accent。
const rainbowKitTheme = darkTheme({
  accentColor: "#aa3bff",
  accentColorForeground: "#f3f4f6",
  borderRadius: "medium",
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <WagmiProvider config={wagmiConfig}>
      <QueryClientProvider client={queryClient}>
        <RainbowKitProvider theme={rainbowKitTheme}>
          <App />
        </RainbowKitProvider>
      </QueryClientProvider>
    </WagmiProvider>
  </StrictMode>
);
