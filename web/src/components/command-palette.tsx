import type { LucideIcon } from "lucide-react";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Activity,
  ArrowRight,
  BarChart3,
  Globe2,
  LayoutGrid,
  Moon,
  Route,
  Rss,
  Search,
  Server,
  Settings2,
  Sun,
  UserRound,
  Users,
} from "lucide-react";

import { getDashboard } from "@/api";
import { getMembers } from "@/api/members";
import { statusPageUrl, withRecentReads } from "@/api/network";
import { getRoutePolicies } from "@/api/routing-policies";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { useBrandValue } from "@/config/site";
import { useThemeContext } from "@/themes/context";

export interface AdminNavItem {
  path: string;
  label: string;
  shortLabel?: string;
  description: string;
  icon: LucideIcon;
  related?: string[];
}

export interface AdminNavGroup {
  group: string;
  items: AdminNavItem[];
}

export const ADMIN_NAV_GROUPS: AdminNavGroup[] = [
  {
    group: "总览",
    items: [
      {
        path: "/dashboard",
        label: "仪表盘",
        description: "服务器健康总览、待处理告警与全网流量概览",
        icon: LayoutGrid,
      },
    ],
  },
  {
    group: "基础设施",
    items: [
      {
        path: "/node",
        label: "服务器管理",
        shortLabel: "服务器",
        description: "受控服务器资源监控、Agent 与 Xray/sing-box/Snell 内核",
        icon: Server,
        related: ["/monitor", "/panel-sharing"],
      },
      {
        path: "/inbound",
        label: "节点管理",
        shortLabel: "节点",
        description: "托管与导入节点、中转线路、隧道与端口转发",
        icon: Globe2,
        related: ["/relay", "/tunnel", "/forward"],
      },
    ],
  },
  {
    group: "分发与成员",
    items: [
      {
        path: "/policies",
        label: "策略管理",
        shortLabel: "策略",
        description: "按成员配置默认出口、分流规则与域名试算",
        icon: Route,
      },
      {
        path: "/subscription",
        label: "订阅管理",
        shortLabel: "订阅",
        description: "节点组编排、客户端模板与独立凭据订阅分发",
        icon: Rss,
      },
      {
        path: "/users",
        label: "用户管理",
        shortLabel: "用户",
        description: "团队成员账号、订阅绑定与使用状态管理",
        icon: Users,
      },
      {
        path: "/statistics",
        label: "统计",
        shortLabel: "统计",
        description: "按 24 小时 / 30 天 / 12 个月统计上下行流量",
        icon: BarChart3,
      },
    ],
  },
  {
    group: "系统",
    items: [
      {
        path: "/config",
        label: "系统设置",
        shortLabel: "设置",
        description: "品牌外观、公开状态页、告警通知、备份与升级",
        icon: Settings2,
      },
      {
        path: "/profile",
        label: "账号与登录",
        shortLabel: "账号",
        description: "管理员密码、Passkey 通行证密钥与 GitHub 绑定",
        icon: UserRound,
      },
    ],
  },
];

export const ALL_ADMIN_NAV_ITEMS: AdminNavItem[] = ADMIN_NAV_GROUPS.flatMap(
  (g) => g.items,
);

export function findNavLocation(pathname: string): {
  group: string;
  item: AdminNavItem;
} {
  for (const g of ADMIN_NAV_GROUPS) {
    for (const item of g.items) {
      if (item.path === pathname || item.related?.includes(pathname)) {
        return { group: g.group, item };
      }
    }
  }

  return {
    group: ADMIN_NAV_GROUPS[0].group,
    item: ADMIN_NAV_GROUPS[0].items[0],
  };
}

export function isNavItemActive(item: AdminNavItem, pathname: string): boolean {
  return item.path === pathname || Boolean(item.related?.includes(pathname));
}

/** Something of the user's own that the search can open. */
interface Found {
  key: string;
  label: string;
  sub: string;
  icon: LucideIcon;
  path: string;
  state?: object;
}

async function findable(): Promise<Found[]> {
  const [overview, policies, members] = await Promise.all([
    getDashboard(),
    getRoutePolicies(),
    getMembers(),
  ]);
  const { nodes = [], inbounds = [], subscriptions = [] } = overview.data ?? {};

  return [
    ...nodes.map((n) => ({
      key: `server-${n.id}`,
      label: n.name,
      sub: `服务器 · ${n.serverIp}${n.status === 1 ? "" : " · 离线"}`,
      icon: Server,
      path: "/node",
      state: { tab: "nodes", monitor: n.id },
    })),
    ...inbounds.map((i) => ({
      key: `node-${i.id}`,
      label: i.name,
      sub: `节点 · ${i.external ? "外部导入" : i.nodeName}${i.enabled ? "" : " · 已停用"}`,
      icon: Globe2,
      path: "/inbound",
      state: { inbound: i.id },
    })),
    ...subscriptions.map((v) => ({
      key: `subscription-${v.id}`,
      label: v.name,
      sub: `订阅 #${v.id}${v.userName ? ` · ${v.userName}` : " · 未分配"}`,
      icon: Rss,
      path: "/subscription",
      state: { subscription: v.id },
    })),
    ...(policies.data ?? []).map((v) => ({
      key: `policy-${v.id}`,
      label: v.name,
      sub: `策略 · ${v.memberIds?.length ?? 0} 名成员`,
      icon: Route,
      path: "/policies",
      state: { policy: v.id },
    })),
    ...(members.data?.items ?? []).map((m) => ({
      key: `member-${m.id}`,
      label: m.username,
      sub: `${m.roleId === 0 ? "管理员" : "成员"}${m.enabled ? "" : " · 已停用"}`,
      icon: UserRound,
      path: `/users?member=${m.id}`,
    })),
  ];
}

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const navigate = useNavigate();
  const { activeTheme, effectiveMode, setMode } = useThemeContext();
  const statusPageEnabled = useBrandValue("status_page_enabled");
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Found[]>([]);
  const [loading, setLoading] = useState(false);
  /** Enter was pressed before there was anything of the user's own to open. */
  const [chosen, setChosen] = useState(false);
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  const load = useCallback(async (age = 0) => {
    setLoading(true);
    try {
      setFound(await withRecentReads(age, findable));
    } catch {
      // The pages can still be searched.
    } finally {
      setLoading(false);
    }
  }, []);

  // Soon after the page has its own data, so that the first search has these
  // too; again on opening.
  useEffect(() => {
    const timer = window.setTimeout(() => void load(10_000), 2000);

    return () => window.clearTimeout(timer);
  }, [load]);
  useEffect(() => {
    if (open) void load();
  }, [open, load]);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        onOpenChange(!open);
      }
    };

    window.addEventListener("keydown", onKeyDown);

    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onOpenChange]);

  useEffect(() => {
    if (!open) {
      setQuery("");
      setChosen(false);

      return;
    }
    const id = window.requestAnimationFrame(() => inputRef.current?.focus());

    return () => window.cancelAnimationFrame(id);
  }, [open]);

  const commands = useMemo(() => {
    const q = query.trim().toLowerCase();
    const base = ALL_ADMIN_NAV_ITEMS.map((item) => ({
      key: item.path,
      label: `前往 ${item.label}`,
      sub: `${item.path} · ${item.description}`,
      icon: item.icon,
      run: () => {
        navigate(item.path);
        onOpenChange(false);
      },
    }));

    const extras = [
      {
        key: "toggle-theme",
        label:
          effectiveMode === "dark"
            ? "切换到浅色青瓷模式"
            : "切换到深色墨玉模式",
        sub: "实时切换全局浅色 / 深色主题",
        icon: effectiveMode === "dark" ? Sun : Moon,
        run: () => {
          setMode(effectiveMode === "dark" ? "light" : "dark");
          onOpenChange(false);
        },
      },
      {
        key: "status-page",
        label: "打开公开状态页",
        sub: "/status/ · 免登录节点在线率与延迟状态页",
        icon: Activity,
        run: () => {
          window.open(statusPageUrl(), "_blank", "noopener,noreferrer");
          onOpenChange(false);
        },
      },
    ];

    const all = [...base, ...extras].filter(
      ({ key }) =>
        (key !== "status-page" || statusPageEnabled) &&
        (key !== "toggle-theme" || !activeTheme?.fixedMode),
    );

    if (!q) return all;
    const own = found
      .filter((f) => `${f.label} ${f.sub}`.toLowerCase().includes(q))
      .slice(0, 20)
      .map((f) => ({
        ...f,
        run: () => {
          navigate(f.path, { state: f.state });
          onOpenChange(false);
        },
      }));

    return [
      ...own,
      ...all.filter((c) => `${c.label} ${c.sub}`.toLowerCase().includes(q)),
    ];
  }, [
    effectiveMode,
    found,
    navigate,
    onOpenChange,
    query,
    setMode,
    statusPageEnabled,
    activeTheme,
  ]);

  // The lists are still on their way: what matches now may not come first.
  const waiting = loading && !found.length && !!query.trim();

  useEffect(() => {
    if (!chosen || waiting) return;
    setChosen(false);
    commands[0]?.run();
  }, [chosen, waiting, commands]);

  const selected = Math.min(active, commands.length - 1);
  const onKeyDown = (e: React.KeyboardEvent) => {
    // Enter that confirms a word of an input method is not a choice.
    if (e.nativeEvent.isComposing) return;
    if (e.key === "Enter") {
      e.preventDefault();
      if (waiting && active === 0) setChosen(true);
      else commands[selected]?.run();
    }
    if (!commands.length || (e.key !== "ArrowDown" && e.key !== "ArrowUp"))
      return;
    e.preventDefault();
    const step = e.key === "ArrowDown" ? 1 : -1;
    const next = (selected + step + commands.length) % commands.length;

    setActive(next);
    listRef.current?.children[next]?.scrollIntoView({ block: "nearest" });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        aria-describedby={undefined}
        className="!max-w-[480px] overflow-hidden !rounded-2xl !border-border !bg-content1 !p-0"
        showCloseButton={false}
      >
        <DialogTitle className="sr-only">全局快捷命令面板</DialogTitle>
        <div className="flex items-center gap-2.5 border-b border-divider px-4 py-3">
          <Search className="size-4 shrink-0 text-default-400" />
          <input
            ref={inputRef}
            aria-activedescendant={
              commands.length ? `command-${selected}` : undefined
            }
            aria-controls="command-list"
            aria-expanded={commands.length > 0}
            aria-label="搜索页面或快捷操作"
            className="min-w-0 flex-1 bg-transparent text-sm text-foreground outline-none placeholder:text-default-400"
            placeholder="搜索服务器、节点、订阅、成员或页面…"
            role="combobox"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setActive(0);
              setChosen(false);
            }}
            onKeyDown={onKeyDown}
          />
          <kbd className="rounded border border-border bg-default-100 px-1.5 py-0.5 font-mono text-[11px] text-default-500">
            ESC
          </kbd>
        </div>
        <div className="qz-scroll max-h-[340px] overflow-y-auto p-2">
          {waiting && (
            <div className="px-3 py-2.5 text-sm text-default-400" role="status">
              正在读取服务器、节点、订阅和成员…
            </div>
          )}
          {commands.length === 0 ? (
            !waiting && (
              <div className="py-10 text-center text-sm text-default-400">
                没有匹配的内容
              </div>
            )
          ) : (
            <div
              ref={listRef}
              className="flex flex-col gap-0.5"
              id="command-list"
              role="listbox"
            >
              {commands.map((cmd, i) => {
                const Icon = cmd.icon;

                return (
                  <button
                    key={cmd.key}
                    aria-selected={i === selected}
                    className={`group flex w-full items-center gap-3 rounded-[10px] px-3 py-2.5 text-left transition-colors hover:bg-default-100 ${i === selected ? "bg-default-100" : ""}`}
                    id={`command-${i}`}
                    role="option"
                    tabIndex={-1}
                    type="button"
                    onClick={cmd.run}
                  >
                    <span className="grid size-8 shrink-0 place-items-center rounded-lg bg-primary/10 text-primary">
                      <Icon size={15} strokeWidth={1.85} />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="truncate text-[13.5px] font-semibold text-foreground">
                        {cmd.label}
                      </div>
                      <div className="truncate text-xs text-default-400">
                        {cmd.sub}
                      </div>
                    </div>
                    <ArrowRight className="size-3.5 shrink-0 text-default-400 transition-transform group-hover:translate-x-0.5 group-hover:text-primary" />
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
