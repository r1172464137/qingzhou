import type { ReactNode } from "react";

import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { LogOut, Moon, MoreHorizontal, Search, Sun, X } from "lucide-react";

import { BrandLogo } from "@/components/brand-logo";
import {
  ADMIN_NAV_GROUPS,
  ALL_ADMIN_NAV_ITEMS,
  isNavItemActive,
} from "@/components/command-palette";
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogTitle,
} from "@/components/ui/dialog";
import { VersionFooter } from "@/components/version-footer";
import { siteConfig, useBrandValue } from "@/config/site";
import { confirmLeave } from "@/hooks/use-leave-guard";
import { useScrollTopOnPathChange } from "@/hooks/useScrollTopOnPathChange";
import { useThemeContext } from "@/themes/context";
import { safeLogout } from "@/utils/logout";

const PRIMARY_TABS = ALL_ADMIN_NAV_ITEMS.filter((item) =>
  ["/dashboard", "/node", "/inbound", "/subscription"].includes(item.path),
);

export default function H5Layout({
  children,
  menu,
  pageTitle,
  onOpenSearch,
}: {
  children: ReactNode;
  menu?: ReactNode;
  pageTitle?: string;
  onOpenSearch?: () => void;
}) {
  const [moreOpen, setMoreOpen] = useState(false);
  const { pathname, key } = useLocation();
  const appName = useBrandValue("name");
  const { activeTheme, effectiveMode, setMode } = useThemeContext();

  useScrollTopOnPathChange();
  useEffect(() => setMoreOpen(false), [key]);

  const inMore = !PRIMARY_TABS.some((item) => isNavItemActive(item, pathname));

  return (
    <div className="flex min-h-dvh flex-col bg-mesh-gradient text-foreground">
      <header className="safe-top sticky top-0 z-30 flex min-h-[52px] items-center justify-between gap-2 border-b border-divider bg-[var(--bg-topbar)] px-4 backdrop-blur-md">
        <Link className="flex min-w-0 items-center gap-2" to="/dashboard">
          <BrandLogo className="size-6 shrink-0" size={24} />
          <span className="truncate text-[15px] font-semibold text-foreground">
            {pageTitle || appName}
          </span>
        </Link>
        <div className="flex shrink-0 items-center gap-1">
          {onOpenSearch && (
            <button
              aria-label="全局搜索"
              className="grid size-9 place-items-center rounded-lg text-default-500 hover:bg-default-100 hover:text-foreground"
              type="button"
              onClick={onOpenSearch}
            >
              <Search size={17} />
            </button>
          )}
          {!activeTheme?.fixedMode && (
            <button
              aria-label={effectiveMode === "dark" ? "浅色模式" : "深色模式"}
              className="grid size-9 place-items-center rounded-lg text-default-500 hover:bg-default-100 hover:text-foreground"
              type="button"
              onClick={() =>
                setMode(effectiveMode === "dark" ? "light" : "dark")
              }
            >
              {effectiveMode === "dark" ? (
                <Sun size={17} />
              ) : (
                <Moon size={17} />
              )}
            </button>
          )}
        </div>
      </header>

      <main className="min-w-0 flex-1 pb-[calc(4.25rem+var(--safe-area-bottom))]">
        {children}
      </main>

      <nav
        aria-label="底部导航"
        className="safe-bottom fixed inset-x-0 bottom-0 z-30 grid grid-cols-5 border-t border-divider bg-[var(--bg-topbar)] px-1.5 pt-1.5 backdrop-blur-lg"
      >
        {PRIMARY_TABS.map((tab) => {
          const Icon = tab.icon;
          const active = isNavItemActive(tab, pathname);

          return (
            <Link
              key={tab.path}
              className={`flex h-12 flex-col items-center justify-center gap-0.5 rounded-xl text-[11px] transition-colors ${
                active
                  ? "font-semibold text-primary"
                  : "font-medium text-default-400 hover:text-foreground"
              }`}
              to={tab.path}
            >
              <Icon size={18} strokeWidth={active ? 2.1 : 1.75} />
              <span>{tab.shortLabel ?? tab.label}</span>
            </Link>
          );
        })}
        <button
          aria-expanded={moreOpen}
          className={`flex h-12 flex-col items-center justify-center gap-0.5 rounded-xl text-[11px] transition-colors ${
            inMore || moreOpen
              ? "font-semibold text-primary"
              : "font-medium text-default-400 hover:text-foreground"
          }`}
          type="button"
          onClick={() => setMoreOpen(true)}
        >
          <MoreHorizontal size={18} strokeWidth={inMore ? 2.1 : 1.75} />
          <span>全部</span>
        </button>
      </nav>

      <Dialog open={moreOpen} onOpenChange={setMoreOpen}>
        <DialogContent
          aria-describedby={undefined}
          className="!bottom-0 !top-auto !max-w-full !translate-y-0 !rounded-b-none !rounded-t-2xl !border-x-0 !border-b-0 !border-t !border-divider !bg-content1 !p-0"
          showCloseButton={false}
        >
          <DialogTitle className="sr-only">全部菜单</DialogTitle>
          <div className="safe-bottom flex max-h-[82dvh] flex-col">
            <div className="flex items-center justify-between border-b border-divider px-4 py-3.5">
              <div className="flex items-center gap-2">
                <BrandLogo className="size-5" size={20} />
                <span className="text-[15px] font-semibold">全部菜单</span>
              </div>
              <DialogClose
                aria-label="关闭菜单"
                className="grid size-8 place-items-center rounded-lg text-default-500 hover:bg-default-100"
              >
                <X size={17} />
              </DialogClose>
            </div>
            <div className="qz-scroll flex-1 overflow-y-auto px-4 py-3.5">
              {menu ? (
                menu
              ) : (
                <div className="flex flex-col gap-4">
                  {ADMIN_NAV_GROUPS.map((g) => (
                    <div key={g.group}>
                      <div className="mb-2 px-1 text-[11px] font-semibold tracking-wider text-default-400">
                        {g.group}
                      </div>
                      <div className="grid grid-cols-2 gap-2">
                        {g.items.map((item) => {
                          const Icon = item.icon;
                          const active = isNavItemActive(item, pathname);

                          return (
                            <Link
                              key={item.path}
                              className={`flex h-11 items-center gap-2.5 rounded-[10px] border px-3 text-[13px] transition-colors ${
                                active
                                  ? "border-primary/30 bg-primary/10 font-semibold text-primary"
                                  : "border-divider bg-default-50 font-medium text-default-700 hover:bg-default-100"
                              }`}
                              to={item.path}
                              onClick={() => setMoreOpen(false)}
                            >
                              <Icon size={16} strokeWidth={1.85} />
                              <span className="truncate">{item.label}</span>
                            </Link>
                          );
                        })}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
            <div className="flex items-center justify-between border-t border-divider px-4 py-3">
              <VersionFooter
                containerClassName="min-w-0"
                poweredClassName="hidden"
                updateBadgeClassName="ml-1.5 text-primary"
                version={siteConfig.version}
                versionClassName="truncate font-mono text-xs text-default-400"
              />
              <button
                className="inline-flex items-center gap-1.5 rounded-lg bg-danger/10 px-3 py-1.5 text-xs font-medium text-danger"
                type="button"
                onClick={() => {
                  setMoreOpen(false);
                  confirmLeave(safeLogout);
                }}
              >
                <LogOut size={14} />
                退出登录
              </button>
            </div>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
