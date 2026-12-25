import {
  DEFAULT_TUNNEL_QUALITY_INTERVAL_SEC,
  TUNNEL_QUALITY_INTERVAL_CONFIG_KEY,
} from "@/config/tunnel-quality";
import { LATENCY_TARGETS_KEY } from "@/pages/config/latency-card";
import { type BrandAssetKind } from "@/utils/brand-asset";
import { githubCallbackUrl } from "@/utils/github-login";

export interface ConfigItem {
  key: string;
  label: string;
  placeholder?: string;
  description?: string;
  type: "input" | "switch" | "select" | "bg_image";
  options?: { label: string; value: string; description?: string }[];
  dependsOn?: string; // 依赖的配置项key
  dependsValue?: string; // 依赖的配置项值
}

export type BgImageKey =
  | "app_bg_image"
  | "app_bg_image_light"
  | "app_bg_image_dark";

const BRAND_PREVIEW_KEYS = ["app_logo", "app_favicon"] as const;

export type BrandPreviewKey = (typeof BRAND_PREVIEW_KEYS)[number];

export const isBrandPreviewKey = (key: string): key is BrandPreviewKey =>
  BRAND_PREVIEW_KEYS.includes(key as BrandPreviewKey);

export const BRAND_FILE_ACCEPT =
  "image/png,image/jpeg,image/webp,image/svg+xml";

export const toBrandAssetKind = (key: BrandPreviewKey): BrandAssetKind => {
  return key === "app_logo" ? "logo" : "favicon";
};

// 网站配置项定义
export const CONFIG_ITEMS: ConfigItem[] = [
  {
    key: "app_bg_image",
    label: "背景壁纸",
    description: "亮色、暗色可各设一张，没设的用默认背景；保存后随外观模式切换",
    type: "bg_image",
  },
  {
    key: "ip",
    label: "面板后端地址",
    placeholder: "https://panel.example.com",
    description:
      "Agent 连接面板的地址。填写 https:// 可禁止降级到明文连接。只填域名或 IP 和端口时会自动尝试两种协议。",
    type: "input",
  },
  {
    key: "panel_domain",
    label: "面板域名",
    placeholder: "请输入面板域名",
    description: "与其他面板联邦共享时用来验证身份",
    type: "input",
  },
  {
    key: "app_name",
    label: "应用名称",
    placeholder: "请输入应用名称",
    description: "显示在浏览器标签页和导航栏",
    type: "input",
  },
  {
    key: "app_logo",
    label: "导航栏图标",
    description: "页面左上角的图标，建议方形图片，自动转为 96×96 PNG",
    type: "input",
  },
  {
    key: "app_favicon",
    label: "浏览器标签图标",
    description: "浏览器标签页上的小图标，建议方形图片，自动转为 64×64 PNG",
    type: "input",
  },
  {
    key: "hide_footer_brand",
    label: "隐藏页脚品牌",
    description: "隐藏手机上「账号与登录」页底部的「由青舟提供支持」",
    type: "switch",
  },
  {
    key: "forward_compact_mode",
    label: "规则页面精简模式",
    description: "规则不再按隧道分组显示，对所有用户生效",
    type: "switch",
  },
  {
    key: "monitor_tunnel_quality_enabled",
    label: "实时隧道质量检测",
    description: "关闭后前端停止自动刷新，后端停止探测，对所有用户生效",
    type: "switch",
  },
  {
    key: TUNNEL_QUALITY_INTERVAL_CONFIG_KEY,
    label: "隧道质量探测间隔",
    placeholder: String(DEFAULT_TUNNEL_QUALITY_INTERVAL_SEC),
    description: "多久探测一次，1–3600 秒，默认 10 秒",
    type: "input",
    dependsOn: "monitor_tunnel_quality_enabled",
    dependsValue: "true",
  },
  {
    key: "monitor_retention_days",
    label: "监控数据保留天数",
    placeholder: "7",
    description: "服务器指标、隧道流量、服务监控和隧道质量历史，默认 7 天",
    type: "input",
  },
  {
    key: "captcha_enabled",
    label: "启用验证码",
    description: "登录时需要通过 Cloudflare Turnstile 验证",
    type: "switch",
  },
  {
    key: "cloudflare_site_key",
    label: "Turnstile 站点密钥（Site Key）",
    placeholder: "请输入站点密钥",
    description: "在 Cloudflare Turnstile 后台获取",
    type: "input",
    dependsOn: "captcha_enabled",
    dependsValue: "true",
  },
  {
    key: "cloudflare_secret_key",
    label: "Turnstile 私钥（Secret Key）",
    placeholder: "请输入私钥",
    description: "与站点密钥成对使用",
    type: "input",
    dependsOn: "captcha_enabled",
    dependsValue: "true",
  },
  {
    key: "github_login_enabled",
    label: "启用 GitHub 登录",
    description:
      "管理员在「账号与登录」绑定 GitHub 账号后，可用该账号登录面板。",
    type: "switch",
  },
  {
    key: "github_oauth_client_id",
    label: "GitHub OAuth App Client ID",
    placeholder: "Ov23li...",
    description: `在 GitHub → Settings → Developer settings → OAuth Apps 新建，Authorization callback URL 只填这一个：${githubCallbackUrl()}`,
    type: "input",
    dependsOn: "github_login_enabled",
    dependsValue: "true",
  },
  {
    key: "github_oauth_secret",
    label: "GitHub OAuth App Client Secret",
    placeholder: "请输入 Client Secret",
    description: "与 Client ID 成对使用，只有管理员可见",
    type: "input",
    dependsOn: "github_login_enabled",
    dependsValue: "true",
  },
  {
    key: "admin_password_login_disabled",
    label: "禁止管理员使用密码登录",
    description:
      "所有管理员须先绑定 GitHub。开启后管理员只能用 GitHub 或通行证密钥登录，成员仍可使用密码。恢复密码登录时，单容器执行 docker exec qingzhou /app/qingzhou enable-password-login，双容器执行 docker compose exec backend /app/paneld enable-password-login，单文件执行 ./qingzhou enable-password-login。",
    type: "switch",
    dependsOn: "github_login_enabled",
    dependsValue: "true",
  },
  {
    key: "github_proxy_enabled",
    label: "开启 GitHub 加速",
    description:
      "默认直连 GitHub。开启后，服务器安装、升级和内核下载会经过指定的代理。",
    type: "switch",
  },
  {
    key: "github_proxy_url",
    label: "加速地址",
    placeholder: "https://gcode.hostcentral.cc",
    description:
      "选择「面板中转」可经面板缓存公开文件。留空会使用第三方加速站 gcode.hostcentral.cc。",
    type: "input",
    dependsOn: "github_proxy_enabled",
    dependsValue: "true",
  },
  {
    key: "fetch_allow_local",
    label: "拉取订阅可访问内网地址",
    description:
      "订阅源、网址模板和图标库可从 127.0.0.1、10.x、192.168.x 等内网地址下载，例如同机或局域网里的 Sub-Store；默认关闭，避免面板被用来读取内网服务",
    type: "switch",
  },
];

export const BACKUP_TYPE_OPTIONS = [
  { value: "users", label: "管理员与成员账号" },
  { value: "nodes", label: "服务器" },
  { value: "inbounds", label: "节点、订阅与策略" },
  { value: "configs", label: "系统设置" },
  { value: "tunnels", label: "隧道" },
  { value: "forwards", label: "转发规则" },
  { value: "userTunnels", label: "用户隧道授权" },
  { value: "speedLimits", label: "限速设置" },
  { value: "tunnelGroups", label: "隧道组" },
  { value: "userGroups", label: "用户组" },
  { value: "permissions", label: "权限分配" },
] as const;

export const BACKUP_TYPE_VALUES = BACKUP_TYPE_OPTIONS.map(
  (option) => option.value,
);

export type SectionKey =
  | "basic"
  | "appearance"
  | "security"
  | "network"
  | "latency"
  | "notify"
  | "statuspage"
  | "backup"
  | "system";

// The groups in page order, for the desktop nav.
export const SECTIONS: Array<[SectionKey, string]> = [
  ["basic", "基本"],
  ["appearance", "外观"],
  ["security", "安全与登录"],
  ["network", "服务器与监控"],
  ["latency", "延迟测试点"],
  ["notify", "通知"],
  ["statuspage", "状态页"],
  ["backup", "备份与恢复"],
  ["system", "系统与升级"],
];

// 每个分组包含的配置项，用于判断分组是否有未保存的修改
export const SECTION_CONFIG_KEYS: Partial<Record<SectionKey, string[]>> = {
  latency: [LATENCY_TARGETS_KEY],
  basic: [
    "app_name",
    "ip",
    "panel_domain",
    "app_logo",
    "app_favicon",
    "hide_footer_brand",
  ],
  appearance: [
    "app_bg_image",
    "app_bg_image_light",
    "app_bg_image_dark",
    "forward_compact_mode",
  ],
  security: [
    "captcha_enabled",
    "cloudflare_site_key",
    "cloudflare_secret_key",
    "github_login_enabled",
    "github_oauth_client_id",
    "github_oauth_secret",
    "admin_password_login_disabled",
    "fetch_allow_local",
  ],
  network: [
    "monitor_tunnel_quality_enabled",
    TUNNEL_QUALITY_INTERVAL_CONFIG_KEY,
    "monitor_retention_days",
    "github_proxy_enabled",
    "github_proxy_url",
  ],
};

export const describeBackground = (value?: string) => {
  if (!value) return "默认纯色背景";
  if (value === "wallpaper") return "内置壁纸";
  if (value === "theme") return "自适应纯色";
  if (/^(https?:|data:|\/|blob:)/.test(value)) return "自定义图片";

  return `纯色 ${value}`;
};

export const DEFAULT_GITHUB_PROXY = "https://gcode.hostcentral.cc";

/**
 * The panel's GitHub mirror as nodes reach it: 面板后端地址 (what nodes connect
 * to) plus /api/v1/open_api/gh. Without a scheme, port 443 or a page opened
 * over HTTPS on the same address means https.
 */
export function panelMirrorURL(ip: string): string {
  const address = ip.trim();

  if (address.includes("://")) {
    const match = address.match(/^(https?|wss?):\/\/([^/?#\s]+)/i);

    if (!match) return "";
    const protocol = match[1].toLowerCase().replace(/^ws/, "http");

    return `${protocol}://${match[2]}/api/v1/open_api/gh`;
  }
  const raw = address.replace(/\/+$/, "");

  if (!raw) return "";
  const port = raw.match(/:(\d+)$/)?.[1];
  const pageHTTPS = window.location.protocol === "https:";
  const https =
    port === "443" ||
    (port !== "80" && pageHTTPS && raw === window.location.host) ||
    (!port && pageHTTPS);

  return `${https ? "https" : "http"}://${raw}/api/v1/open_api/gh`;
}
