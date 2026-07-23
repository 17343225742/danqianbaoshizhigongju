// 走查测试:确认 mock 模式下 UI 各板块正确渲染,捕获因类型/接口变更导致
// 的渲染崩溃(白屏、unhandled error)。不测真实链上行为——那是阶段4联调的职责。
import { test, expect } from "@playwright/test";

test.describe("Dashboard 基本渲染", () => {
  test.beforeEach(async ({ page }) => {
    await page.goto("/");
    await page.waitForLoadState("networkidle");
  });

  test("页面标题和 logo 可见", async ({ page }) => {
    // header 里有多个 SVG（Icons），用 h1 内的 SVG 定位 Logo
    await expect(page.locator("header h1 svg")).toBeVisible();
    await expect(page.locator("header h1")).toContainText("DTS-ATM");
  });

  test("StatsPanel 合约统计面板渲染", async ({ page }) => {
    await expect(page.getByText("合约统计")).toBeVisible();
    // 基准锚点信息带
    await expect(page.getByText("今日基准锚点")).toBeVisible();
    // mock 数据 priceMode="atm_usdt",baselineMode badge 应展示"ATM/USDT · 金本位"
    await expect(page.getByText("ATM/USDT · 金本位")).toBeVisible();
    // 今日涨幅展示(mock: todayUpPct="0.052" → "5.2%")
    await expect(page.getByText("+5.2%")).toBeVisible();
  });

  test("ConfigForm 参数设置面板渲染区间字段", async ({ page }) => {
    await expect(page.getByText("调控参数设置")).toBeVisible();
    await expect(page.getByText("调控间隔")).toBeVisible();
    await expect(page.getByText("每日涨幅区间")).toBeVisible();
    await expect(page.getByText("每日跌幅区间")).toBeVisible();
    await expect(page.getByText("买卖金额区间")).toBeVisible();
    // 价格模式单选按钮用精确文本匹配,避免与 StatsPanel 里同含 ATM/USDT 的文字冲突
    await expect(page.getByText("ATM/USDT（金本位 · 2跳）")).toBeVisible();
  });

  test("WalletStatusCard 钱包状态渲染", async ({ page }) => {
    await expect(page.getByText("钱包状态")).toBeVisible();
    // 未连接钱包时显示"未连接"
    await expect(page.getByText("未连接")).toBeVisible();
  });

  test("RpcSettingsPanel 非owner时隐藏", async ({ page }) => {
    // mock 模式没有连接钱包,isOwner=false,节点设置面板不应渲染
    await expect(page.getByText("节点设置")).not.toBeVisible();
  });

  test("执行历史面板渲染", async ({ page }) => {
    await expect(page.getByText("执行历史")).toBeVisible();
  });

  test("页面无 JS 崩溃错误", async ({ page }) => {
    const errors: string[] = [];
    page.on("pageerror", (err) => errors.push(err.message));
    await page.reload();
    await page.waitForLoadState("networkidle");
    expect(errors).toHaveLength(0);
  });
});
