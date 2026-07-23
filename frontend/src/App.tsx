import { Header } from "./components/layout/Header";
import { PageShell } from "./components/layout/PageShell";
import { WalletStatusCard } from "./components/WalletStatusCard";
import { StatsPanel } from "./components/StatsPanel";
import { PriceChart } from "./components/chart/PriceChart";
import { ConfigForm } from "./components/ConfigForm";
import { AuthorizationPanel } from "./components/AuthorizationPanel";
import { ExecutionHistory } from "./components/ExecutionHistory";
import { OnboardingTour } from "./components/OnboardingTour";
import { ErrorBanner } from "./components/common/ErrorBanner";
import { RpcSettingsPanel } from "./components/RpcSettingsPanel";
import { useStats } from "./hooks/useStats";
import { useAuth } from "./hooks/useAuth";
import { useIsAuthorized } from "./hooks/useIsAuthorized";
import { useIsKeeperAddress } from "./hooks/useIsKeeperAddress";
import "./App.css";

/** 单页Dashboard:Header -> [钱包状态+合约统计] -> K线图 ->
 * [参数表单+授权管理] -> [节点设置(仅owner可见)] -> 执行历史。
 * 新手引导浮层首次访问自动弹出。 */
function App() {
  const statsQuery = useStats();
  const auth = useAuth();
  const { isOwner, isFundWallet, isAuthorized } = useIsAuthorized(
    statsQuery.data
  );
  const isKeeperAddress = useIsKeeperAddress();

  return (
    <>
      <PageShell header={<Header isLoggedIn={auth.isLoggedIn} onLogout={auth.logout} />}>
        {statsQuery.isError && (
          <ErrorBanner
            message="加载合约统计失败,请稍后重试"
            onRetry={() => statsQuery.refetch()}
          />
        )}
        {auth.error && <ErrorBanner message={auth.error} />}

        <div className="dashboard-row dashboard-row--walletStats">
          <WalletStatusCard
            fundWallet={statsQuery.data?.fundWallet}
            isOwner={isOwner}
            isFundWallet={isFundWallet}
          />
          <StatsPanel
            stats={statsQuery.data}
            isLoading={statsQuery.isLoading}
            isOwner={isOwner}
            isKeeperAddress={isKeeperAddress}
            onRefetch={() => statsQuery.refetch()}
          />
        </div>

        <PriceChart />

        <div className="dashboard-row dashboard-row--configAuth">
          <ConfigForm
            isAuthorized={isAuthorized}
            token={auth.token}
            isLoggingIn={auth.isLoggingIn}
            onRequireLogin={auth.login}
            onUnauthorized={auth.handleUnauthorized}
          />
          <AuthorizationPanel
            fundWallet={statsQuery.data?.fundWallet}
            isFundWallet={isFundWallet}
          />
        </div>

        {/* 节点设置仅 owner 登录后可见,requireOwner 在后端再次强制鉴权 */}
        <RpcSettingsPanel isOwner={isOwner} token={auth.token} />

        <ExecutionHistory />
      </PageShell>
      <OnboardingTour />
    </>
  );
}

export default App;
