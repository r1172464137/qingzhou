import {
  Route,
  Routes,
  useLocation,
  useNavigate,
  Navigate,
} from "react-router-dom";
import { lazy, Suspense, useEffect, useState } from "react";

import { withRecentReads } from "@/api/network";
import IndexPage from "@/pages/index";
import AdminLayout from "@/layouts/admin";
import MemberLayout from "@/layouts/member";
import { getCurrentUserRoleId, isAdmin } from "@/utils/auth";
import { siteConfig, updateSiteConfig } from "@/config/site";
import {
  getToken,
  mustChangePassword,
  SESSION_UPDATED_EVENT,
  SESSION_STORAGE_KEYS,
} from "@/utils/session";
import { useThemeContext } from "@/themes/context";
import { PageLoadingState } from "@/components/page-state";
import { ErrorBoundary } from "@/components/error-boundary";

// Pages load on first visit so the login screen does not wait for all of them.
const ChangePasswordPage = lazy(() => import("@/pages/change-password"));
const MySubscriptionsPage = lazy(
  () => import("@/pages/subscriptions/my-subscriptions"),
);
// The pages in the main navigation, preloaded once logged in (see
// preloadPages) so their first visit doesn't wait for the download.
const loadDashboard = () => import("@/pages/dashboard");
const loadServers = () => import("@/pages/servers");
const loadNodes = () => import("@/pages/nodes");
const loadRelay = () => import("@/pages/nodes/relay");
const loadSubscription = () => import("@/pages/subscriptions");
const loadPolicy = () => import("@/pages/policies");
const loadStatistics = () => import("@/pages/statistics");
const loadConfig = () => import("@/pages/config");

const DashboardPage = lazy(loadDashboard);
const MonitorPage = lazy(() => import("@/pages/servers/monitor"));
const ForwardPage = lazy(() => import("@/pages/nodes/forward"));
const TunnelPage = lazy(() => import("@/pages/nodes/tunnel"));
const ServersPage = lazy(loadServers);
const ProfilePage = lazy(() => import("@/pages/profile"));
const NodesPage = lazy(loadNodes);
const RelayPage = lazy(loadRelay);
const SubscriptionPage = lazy(loadSubscription);
const PolicyPage = lazy(() =>
  loadPolicy().then(({ RoutingPolicies }) => ({ default: RoutingPolicies })),
);
const StatisticsPage = lazy(loadStatistics);
const ConfigPage = lazy(loadConfig);
const PanelSharingPage = lazy(() => import("@/pages/servers/panel-sharing"));
const GithubCallbackPage = lazy(() => import("@/pages/github-callback"));

/**
 * Downloads the main pages' code and lists once the browser is idle after
 * login. The service worker caches the code too, but only once it is installed
 * and after the first visit. Skipped when the user asked to save data.
 */
function preloadPages() {
  const connection = (navigator as { connection?: { saveData?: boolean } })
    .connection;

  if (connection?.saveData) return;
  const run = () => {
    if (!isAdmin()) return;
    const pages = [
      loadDashboard,
      loadServers,
      loadNodes,
      loadRelay,
      loadSubscription,
      loadPolicy,
      loadStatistics,
      loadConfig,
    ];

    for (const load of pages) void load().catch(() => {});
    void import("@/pages/preload")
      .then(({ preloadLists }) => withRecentReads(10_000, preloadLists))
      .catch(() => {});
  };
  const timer = window.setTimeout(() => {
    if ("requestIdleCallback" in window) window.requestIdleCallback(run);
    else run();
  }, 2000);

  return () => window.clearTimeout(timer);
}

const ProtectedRoute = ({
  children,
  skipLayout = false,
}: {
  children: React.ReactNode;
  skipLayout?: boolean;
}) => {
  const { pathname } = useLocation();

  if (!isAdmin()) {
    return <Navigate replace to="/" />;
  }
  if (mustChangePassword() && pathname !== "/change-password") {
    return <Navigate replace to="/change-password" />;
  }

  // 如果跳过布局，直接返回子组件
  // Inside the layout, so the menus still work after a page fails; keyed
  // by path, so moving to another page clears the error.
  const page = (
    <ErrorBoundary key={pathname}>
      <Suspense fallback={<PageLoadingState message="正在加载..." />}>
        {children}
      </Suspense>
    </ErrorBoundary>
  );

  if (skipLayout) {
    return page;
  }

  return <AdminLayout>{page}</AdminLayout>;
};

function App() {
  const location = useLocation();
  const navigate = useNavigate();
  const { effectiveMode } = useThemeContext();
  const [token, setToken] = useState(getToken);
  const roleId = getCurrentUserRoleId();

  useEffect(() => {
    if (roleId === 0) return preloadPages();
  }, [roleId]);

  // 全局登录状态监听，当检测到未登录且不在首页时，跳转到首页
  useEffect(() => {
    const handleSessionUpdate = () => {
      setToken(getToken());
      if (getCurrentUserRoleId() === null && location.pathname !== "/") {
        navigate("/", { replace: true });
      }
    };

    const handleStorage = (event: StorageEvent) => {
      if (event.key === SESSION_STORAGE_KEYS.token || event.key === null)
        handleSessionUpdate();
    };

    window.addEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);
    window.addEventListener("storage", handleStorage);

    return () => {
      window.removeEventListener(SESSION_UPDATED_EVENT, handleSessionUpdate);
      window.removeEventListener("storage", handleStorage);
    };
  }, [location.pathname, navigate]);

  // 处理自定义背景图片
  useEffect(() => {
    const updateBg = () => {
      const dark = effectiveMode === "dark";
      const customBg =
        (dark ? siteConfig.app_bg_image_dark : siteConfig.app_bg_image_light) ||
        // White, chosen for both modes, would swallow the light text.
        (dark && siteConfig.app_bg_image === "#ffffff"
          ? ""
          : siteConfig.app_bg_image);

      const root = document.documentElement;
      const isImage =
        customBg.startsWith("http") ||
        customBg.startsWith("data:") ||
        customBg.startsWith("/") ||
        customBg.startsWith("blob:");
      // "" and "theme" are the default plain background; "wallpaper" is
      // the built-in picture; anything else is an image URL or a colour.
      const mode =
        !customBg || customBg === "theme"
          ? "plain"
          : customBg === "wallpaper"
            ? "wallpaper"
            : "custom";

      root.classList.toggle("has-wallpaper-bg", mode === "wallpaper");
      root.classList.toggle("has-custom-bg", mode === "custom");
      root.classList.remove("has-theme-bg");
      if (mode === "custom") {
        root.style.setProperty(
          "--custom-bg-image",
          isImage ? `url(${customBg})` : "none",
        );
        root.style.setProperty(
          "--custom-bg-color",
          isImage ? "transparent" : customBg,
        );
      } else {
        root.style.removeProperty("--custom-bg-image");
        root.style.removeProperty("--custom-bg-color");
      }
    };

    updateBg();
    window.addEventListener("site-config-updated", updateBg);

    return () => {
      window.removeEventListener("site-config-updated", updateBg);
    };
  }, [effectiveMode]);

  // 立即设置页面标题（使用已从缓存读取的配置）
  useEffect(() => {
    document.title = siteConfig.name;

    void updateSiteConfig();

    const handleConfigUpdate = () => {
      void updateSiteConfig();
    };

    window.addEventListener("configUpdated", handleConfigUpdate);

    return () => {
      window.removeEventListener("configUpdated", handleConfigUpdate);
    };
  }, [roleId]);

  if (roleId === 2) {
    return (
      <MemberLayout key={token}>
        <ErrorBoundary key={location.pathname}>
          <Suspense fallback={<PageLoadingState message="正在加载..." />}>
            <Routes location={location}>
              <Route
                element={<MySubscriptionsPage />}
                path="/my-subscriptions"
              />
              <Route
                element={<ChangePasswordPage voluntary />}
                path="/change-password"
              />
              <Route
                element={<Navigate replace to="/my-subscriptions" />}
                path="*"
              />
            </Routes>
          </Suspense>
        </ErrorBoundary>
      </MemberLayout>
    );
  }

  // No key and no exit animation: the layout stays mounted across pages
  // and the next page mounts (and starts loading) right away, instead of
  // after the old one has animated out.
  return (
    <Routes location={location}>
      <Route
        element={
          roleId === 0 ? <Navigate replace to="/dashboard" /> : <IndexPage />
        }
        path="/"
      />
      <Route
        element={
          <Suspense fallback={<PageLoadingState message="正在加载..." />}>
            <GithubCallbackPage />
          </Suspense>
        }
        path="/github-callback"
      />
      <Route
        element={
          <ProtectedRoute skipLayout={true}>
            <ChangePasswordPage />
          </ProtectedRoute>
        }
        path="/change-password"
      />
      <Route
        element={
          <ProtectedRoute>
            <DashboardPage />
          </ProtectedRoute>
        }
        path="/dashboard"
      />
      <Route
        element={
          <ProtectedRoute>
            <MonitorPage />
          </ProtectedRoute>
        }
        path="/monitor"
      />
      <Route
        element={
          <ProtectedRoute>
            <ForwardPage />
          </ProtectedRoute>
        }
        path="/forward"
      />
      <Route
        element={
          <ProtectedRoute>
            <TunnelPage />
          </ProtectedRoute>
        }
        path="/tunnel"
      />
      <Route
        element={
          <ProtectedRoute>
            <ServersPage />
          </ProtectedRoute>
        }
        path="/node"
      />
      <Route
        element={
          <ProtectedRoute>
            <ProfilePage />
          </ProtectedRoute>
        }
        path="/profile"
      />
      <Route
        element={
          <ProtectedRoute>
            <NodesPage />
          </ProtectedRoute>
        }
        path="/inbound"
      />
      <Route
        element={
          <ProtectedRoute>
            <RelayPage />
          </ProtectedRoute>
        }
        path="/relay"
      />
      <Route
        element={
          <ProtectedRoute>
            <SubscriptionPage />
          </ProtectedRoute>
        }
        path="/subscription"
      />
      <Route
        element={
          <ProtectedRoute>
            <PolicyPage />
          </ProtectedRoute>
        }
        path="/policies"
      />
      <Route
        element={
          <ProtectedRoute>
            <SubscriptionPage membersOnly />
          </ProtectedRoute>
        }
        path="/users"
      />
      <Route
        element={
          <ProtectedRoute>
            <StatisticsPage />
          </ProtectedRoute>
        }
        path="/statistics"
      />
      <Route
        element={
          <ProtectedRoute>
            <ConfigPage />
          </ProtectedRoute>
        }
        path="/config"
      />
      <Route
        element={
          <ProtectedRoute>
            <PanelSharingPage />
          </ProtectedRoute>
        }
        path="/panel-sharing"
      />
      <Route
        element={<Navigate replace to={roleId === 0 ? "/dashboard" : "/"} />}
        path="*"
      />
    </Routes>
  );
}

export default App;
