import { useState } from "react";
import styles from "./OnboardingTour.module.css";

const STORAGE_KEY = "dts-atm-onboarding-seen";

const STEPS = [
  {
    title: "👋 欢迎使用 DTS-ATM 市值管理工具",
    body: "这是一个自动化市值管理面板:Go Keeper 在链下按预设策略自动买卖 ATM/DTS,把价格维持在目标区间内。下面几步快速介绍各板块。",
  },
  {
    title: "💼 钱包状态 & 📈 合约统计",
    body: "顶部展示你的连接地址、资金地址和市值合约地址;统计面板实时反映累计买卖金额、当前价格和调控状态,每20秒自动刷新。",
  },
  {
    title: "📉 价格走势K线",
    body: "K线图展示 DTS/ATM 历史价格曲线,可切换 1分钟~1天 多个周期,数据由 Keeper 服务端预聚合。",
  },
  {
    title: "⚙️ 调控参数 & 🔑 授权管理",
    body: "只有 owner 或资金地址登录(钱包签名,免Gas)后才能修改调控参数;\"立即授权\"仅资金地址可操作,\"取消授权\"任何连接地址可撤销自己的授权。",
  },
];

/** 首次访问分步引导。用简单的居中弹窗+步骤文案实现,不引入额外的元素高亮
 * 定位库(超出当前规模需要,KISS)。localStorage 记录"已读",不会重复打扰。 */
export function OnboardingTour() {
  const [visible, setVisible] = useState(() => {
    if (typeof window === "undefined") return false;
    return localStorage.getItem(STORAGE_KEY) !== "1";
  });
  const [step, setStep] = useState(0);

  if (!visible) return null;

  function dismiss() {
    localStorage.setItem(STORAGE_KEY, "1");
    setVisible(false);
  }

  const isLast = step === STEPS.length - 1;
  const current = STEPS[step];

  return (
    <div className={styles.overlay}>
      <div className={styles.dialog}>
        <h3>{current.title}</h3>
        <p>{current.body}</p>
        <div className={styles.footer}>
          <span className={styles.progress}>
            {step + 1} / {STEPS.length}
          </span>
          <div className={styles.actions}>
            <button type="button" className={styles.skipButton} onClick={dismiss}>
              跳过
            </button>
            <button
              type="button"
              className={styles.nextButton}
              onClick={() => (isLast ? dismiss() : setStep((s) => s + 1))}
            >
              {isLast ? "开始使用" : "下一步 →"}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
