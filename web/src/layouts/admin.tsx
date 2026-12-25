import type { ReactNode } from "react";

import { useEffect, useRef, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import {
  ChevronsLeft,
  ChevronsRight,
  LogOut,
  Moon,
  Search,
  Sun,
} from "lucide-react";

import H5Layout from "./h5";

import { BrandLogo } from "@/components/brand-logo";
import {
  ADMIN_NAV_GROUPS,
  CommandPalette,
  findNavLocation,
  isNavItemActive,
  type AdminNavItem,
} from "@/components/command-palette";
import { VersionFooter } from "@/components/version-footer";
import { siteConfig, useBrandValue } from "@/config/site";
import { confirmLeave } from "@/hooks/use-leave-guard";
import { useH5Mode } from "@/hooks/useH5Mode";
import { useThemeContext } from "@/themes/context";
import { safeLogout } from "@/utils/logout";
import { getSessionName } from "@/utils/session";

export default function AdminLayout({ children }: { children: ReactNode }) {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const mobile = useH5Mode();
  const appName = useBrandValue("name");
  const { activeTheme, effectiveMode, setMode } = useThemeContext();
  const [compact, setCompact] = useState(
    () => localStorage.getItem("sidebar_collapsed") === "true",
  );
  const [cmdOpen, setCmdOpen] = useState(false);
  const collapsed = !mobile && compact;
  const main = useRef<HTMLElement>(null);
  const currentLoc = findNavLocation(pathname);
  const sessionName = getSessionName() || "管理员";
  const initialChar = sessionName.trim().slice(0, 1).toUpperCase() || "管";

  useEffect(() => {
    main.current?.scrollTo(0, 0);
  }, [pathname]);

  const toggleTheme = () =>
    setMode(effectiveMode === "dark" ? "light" : "dark");

  const renderNavLink = (item: AdminNavItem) => {
    const Icon = item.icon;
    const current = isNavItemActive(item, pathname);

    return (
      <Link
        key={item.path}
        aria-current={current ? "page" : undefined}
        aria-label={item.label}
        className={`group relative flex h-[36px] items-center rounded-[9px] text-[13px] transition-all ${
          collapsed ? "justify-center px-0" : "gap-2.5 px-3"
        } ${
          current
            ? "bg-primary/10 font-semibold text-primary before:absolute before:left-0 before:top-2 before:bottom-2 before:w-[3px] before:rounded-r before:bg-primary"
            : "font-medium text-default-600 hover:bg-default-200/60 hover:text-foreground"
        }`}
        title={collapsed ? item.label : undefined}
        to={item.path}
      >
        <Icon
          className="size-[17px] shrink-0"
          strokeWidth={current ? 2 : 1.75}
        />
        {!collapsed && <span className="truncate">{item.label}</span>}
      </Link>
    );
  };

  if (mobile) {
    return (
      <>
        <H5Layout
          pageTitle={currentLoc.item.label}
          onOpenSearch={() => setCmdOpen(true)}
        >
          {children}
        </H5Layout>
        <CommandPalette open={cmdOpen} onOpenChange={setCmdOpen} />
      </>
    );
  }

  return (
    <div className="bg-mesh-gradient flex h-dvh w-full overflow-hidden text-foreground">
      <aside
        className={`flex h-full shrink-0 flex-col border-r border-divider bg-sidebar transition-[width] duration-200 ${
          collapsed ? "w-[68px]" : "w-[236px]"
        }`}
      >
        <Link
          aria-label={appName}
          className={`flex h-[58px] shrink-0 items-center gap-3 overflow-hidden border-b border-divider ${
            collapsed ? "justify-center px-0" : "px-4"
          }`}
          to="/dashboard"
        >
          <BrandLogo className="size-7 shrink-0 object-contain" size={28} />
          {!collapsed && (
            <div className="min-w-0">
              <div className="truncate text-[15.5px] font-bold tracking-wide leading-tight text-foreground">
                {appName}
              </div>
              <div className="truncate text-[11px] text-default-400">
                Qingzhou Panel
              </div>
            </div>
          )}
        </Link>

        <nav
          aria-label="主导航"
          className="qz-scroll flex flex-1 flex-col gap-3.5 overflow-y-auto px-2.5 py-3"
        >
          {ADMIN_NAV_GROUPS.map((group) => (
            <div key={group.group}>
              {!collapsed && (
                <div className="px-2.5 pb-1.5 text-[11px] font-semibold tracking-wider text-default-400">
                  {group.group}
                </div>
              )}
              <div className="flex flex-col gap-0.5">
                {group.items.map(renderNavLink)}
              </div>
            </div>
          ))}
        </nav>

        <div className="border-t border-divider px-2.5 py-2.5">
          {!collapsed && (
            <div className="mb-1.5 px-2">
              <VersionFooter
                containerClassName="min-w-0"
                poweredClassName="hidden"
                updateBadgeClassName="ml-1.5 text-primary"
                version={siteConfig.version}
                versionClassName="truncate font-mono text-[11.5px] text-default-400"
              />
            </div>
          )}
          <div
            className={`flex items-center gap-1 ${
              collapsed ? "flex-col justify-center" : "justify-between"
            }`}
          >
            <button
              aria-label="退出登录"
              className={`flex h-8 items-center rounded-lg text-[13px] text-default-500 transition-colors hover:bg-danger/10 hover:text-danger ${
                collapsed ? "w-8 justify-center" : "flex-1 gap-2 px-2.5"
              }`}
              title="退出登录"
              type="button"
              onClick={() => confirmLeave(safeLogout)}
            >
              <LogOut className="size-[15px] shrink-0" strokeWidth={1.8} />
              {!collapsed && <span>退出登录</span>}
            </button>
            <button
              aria-label={collapsed ? "展开菜单" : "收起菜单"}
              className="grid size-8 shrink-0 place-items-center rounded-lg text-default-500 transition-colors hover:bg-default-200/70 hover:text-foreground"
              title={collapsed ? "展开侧栏" : "收起侧栏"}
              type="button"
              onClick={() => {
                setCompact(!compact);
                localStorage.setItem("sidebar_collapsed", String(!compact));
              }}
            >
              {collapsed ? (
                <ChevronsRight size={16} />
              ) : (
                <ChevronsLeft size={16} />
              )}
            </button>
          </div>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="z-20 flex h-[58px] shrink-0 items-center justify-between gap-3 border-b border-divider bg-[var(--bg-topbar)] px-6 backdrop-blur-md">
          <div className="flex min-w-0 items-center gap-2 text-[13.5px]">
            <span className="truncate text-default-400">
              {currentLoc.group}
            </span>
            <span className="text-default-300">/</span>
            <strong className="truncate font-semibold text-foreground">
              {currentLoc.item.label}
            </strong>
          </div>

          <div className="flex shrink-0 items-center gap-2">
            <button
              aria-label="打开快捷搜索"
              className="flex h-[34px] w-48 items-center gap-2 rounded-[9px] border border-border bg-content1 px-2.5 text-xs text-default-400 transition-colors hover:border-default-300 hover:text-default-600 lg:w-60"
              type="button"
              onClick={() => setCmdOpen(true)}
            >
              <Search className="size-3.5 shrink-0" />
              <span className="truncate">快速搜索或跳转…</span>
              <kbd className="ml-auto rounded border border-border bg-default-100 px-1.5 py-0.5 font-mono text-[10.5px] text-default-500">
                ⌘K
              </kbd>
            </button>

            {!activeTheme?.fixedMode && (
              <button
                aria-label={
                  effectiveMode === "dark" ? "切换到浅色模式" : "切换到深色模式"
                }
                className="grid size-[34px] place-items-center rounded-[9px] text-default-500 transition-colors hover:bg-default-100 hover:text-foreground"
                title={
                  effectiveMode === "dark" ? "浅色青瓷模式" : "深色墨玉模式"
                }
                type="button"
                onClick={toggleTheme}
              >
                {effectiveMode === "dark" ? (
                  <Sun size={16} />
                ) : (
                  <Moon size={16} />
                )}
              </button>
            )}

            <button
              className="flex items-center gap-2 rounded-full border border-divider bg-content1 py-1 pl-1 pr-3 transition-colors hover:border-border"
              title="前往账号与登录"
              type="button"
              onClick={() => navigate("/profile")}
            >
              <span className="grid size-6 place-items-center rounded-full bg-primary/15 text-xs font-bold text-primary">
                {initialChar}
              </span>
              <span className="max-w-28 truncate text-xs font-semibold text-foreground">
                {sessionName}
              </span>
            </button>
          </div>
        </header>

        <main ref={main} className="qz-scroll min-w-0 flex-1 overflow-y-auto">
          <div className="mx-auto min-h-full w-full max-w-[1280px]">
            {children}
          </div>
        </main>
      </div>

      <CommandPalette open={cmdOpen} onOpenChange={setCmdOpen} />
    </div>
  );
}
