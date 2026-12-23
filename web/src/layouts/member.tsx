import type { ReactNode } from "react";

import { Link } from "react-router-dom";
import { Moon, Sun } from "lucide-react";

import { BrandLogo } from "@/components/brand-logo";
import { useBrandValue } from "@/config/site";
import { useScrollTopOnPathChange } from "@/hooks/useScrollTopOnPathChange";
import { Button } from "@/shadcn-bridge/heroui/button";
import { useThemeContext } from "@/themes/context";
import { safeLogout } from "@/utils/logout";
import { getSessionName } from "@/utils/session";

export default function MemberLayout({ children }: { children: ReactNode }) {
  useScrollTopOnPathChange();
  const appName = useBrandValue("name");
  const { activeTheme, effectiveMode, setMode } = useThemeContext();
  const memberName = getSessionName() || "成员";

  return (
    <div className="bg-mesh-gradient flex min-h-dvh flex-col bg-background text-foreground">
      <header className="safe-top sticky top-0 z-20 border-b border-divider bg-[var(--bg-topbar)] backdrop-blur-md">
        <nav className="mx-auto flex h-[60px] max-w-[880px] items-center justify-between gap-3 px-4 sm:px-6">
          <Link
            className="flex min-w-0 items-center gap-3"
            to="/my-subscriptions"
          >
            <BrandLogo className="size-7 shrink-0" size={28} />
            <div className="min-w-0">
              <div className="truncate text-[15px] font-bold leading-tight text-foreground">
                {appName} · 我的订阅
              </div>
              <div className="truncate text-xs text-default-400">
                {memberName}
              </div>
            </div>
          </Link>
          <div className="flex shrink-0 items-center gap-1.5">
            {!activeTheme?.fixedMode && (
              <button
                aria-label={effectiveMode === "dark" ? "浅色模式" : "深色模式"}
                className="grid size-8 place-items-center rounded-[9px] text-default-500 transition-colors hover:bg-default-100 hover:text-foreground"
                title={
                  effectiveMode === "dark" ? "切换到浅色青瓷" : "切换到深色墨玉"
                }
                type="button"
                onClick={() =>
                  setMode(effectiveMode === "dark" ? "light" : "dark")
                }
              >
                {effectiveMode === "dark" ? (
                  <Sun size={16} />
                ) : (
                  <Moon size={16} />
                )}
              </button>
            )}
            <Link
              className="inline-flex rounded-[8px] border border-border bg-content1 px-3 py-1.5 text-xs font-medium text-foreground shadow-2xs transition-colors hover:bg-default-100"
              to="/change-password"
            >
              修改账号
            </Link>
            <Button size="sm" variant="light" onPress={safeLogout}>
              退出
            </Button>
          </div>
        </nav>
      </header>
      <main className="flex-1">{children}</main>
    </div>
  );
}
