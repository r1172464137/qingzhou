import type { LoginMethods } from "@/api";

import { useSyncExternalStore } from "react";

import { version } from "../../package.json";

import { getPublicBootstrap } from "@/api";

// 缓存相关常量
const CACHE_PREFIX = "vite_config_";
const APP_VERSION = import.meta.env.VITE_APP_VERSION || version;

export const DEFAULT_APP_NAME = "青舟";
export const APP_TITLE = "青舟 · Qingzhou";
const isStatusTheme = import.meta.env.BASE_URL === "/status/";

export const DEFAULT_FAVICON = isStatusTheme
  ? new URL("../../public/favicon.svg", import.meta.url).href
  : `${import.meta.env.BASE_URL}favicon.svg`;
const FAVICON_LINK_ID = "app-favicon";
/**
 * What the panel tells everybody, needed before anyone has signed in. Only
 * these are kept in the browser: other settings hold tokens and addresses
 * that are nothing for the next person who uses it.
 */
const PUBLIC_BRAND_CONFIG_KEYS = [
  "app_name",
  "app_logo",
  "app_favicon",
  "app_bg_image",
  "app_bg_image_light",
  "app_bg_image_dark",
  "hide_footer_brand",
  "status_page_enabled",
] as const;
const GITHUB_REPO =
  import.meta.env.VITE_GITHUB_REPO || "https://github.com/r1172464137/qingzhou";

const cachedConfig = (key: (typeof PUBLIC_BRAND_CONFIG_KEYS)[number]) =>
  localStorage.getItem(CACHE_PREFIX + key);

/** Earlier versions kept every setting. */
const purgeOtherConfigs = () => {
  const kept = PUBLIC_BRAND_CONFIG_KEYS.map((key) => CACHE_PREFIX + key);

  Object.keys(localStorage)
    .filter((name) => name.startsWith(CACHE_PREFIX) && !kept.includes(name))
    .forEach((name) => localStorage.removeItem(name));
};

const LOGIN_METHODS_KEY = "login_methods";

/** At first the last answer, so that the login page need not wait. */
let loginMethods: LoginMethods | "unavailable" | null = JSON.parse(
  localStorage.getItem(LOGIN_METHODS_KEY) ?? "null",
);

export const useLoginMethods = () =>
  useSyncExternalStore(subscribeBrand, () => loginMethods);

const fetchPublicBrandConfigs = async (): Promise<Record<string, string>> => {
  const response = await getPublicBootstrap();

  if (response.code !== 0) {
    loginMethods ??= "unavailable";

    return {};
  }

  loginMethods = response.data.methods;
  localStorage.setItem(
    LOGIN_METHODS_KEY,
    JSON.stringify({ ...loginMethods, captcha: undefined }),
  );

  return response.data.brand;
};

const getInitialConfig = () => {
  if (typeof window === "undefined") {
    return {
      name: DEFAULT_APP_NAME,
      version: APP_VERSION,
      app_version: APP_VERSION,
      github_repo: GITHUB_REPO,
      app_logo: "",
      app_favicon: "",
      app_bg_image: "",
      app_bg_image_light: "",
      app_bg_image_dark: "",
      hide_footer_brand: false,
      status_page_enabled: false,
    };
  }

  purgeOtherConfigs();

  return {
    name: cachedConfig("app_name") || DEFAULT_APP_NAME,
    version: APP_VERSION,
    app_version: APP_VERSION,
    github_repo: GITHUB_REPO,
    app_logo: cachedConfig("app_logo") || "",
    app_favicon: cachedConfig("app_favicon") || "",
    app_bg_image: cachedConfig("app_bg_image") || "",
    app_bg_image_light: cachedConfig("app_bg_image_light") || "",
    app_bg_image_dark: cachedConfig("app_bg_image_dark") || "",
    hide_footer_brand: cachedConfig("hide_footer_brand") === "true",
    status_page_enabled: false,
  };
};

export const siteConfig = getInitialConfig();

function subscribeBrand(onChange: () => void) {
  window.addEventListener("site-config-updated", onChange);

  return () => window.removeEventListener("site-config-updated", onChange);
}

export function useBrandValue<
  K extends "name" | "app_logo" | "hide_footer_brand" | "status_page_enabled",
>(key: K) {
  return useSyncExternalStore(subscribeBrand, () => siteConfig[key]);
}

const updateDocumentFavicon = (faviconUrl: string) => {
  if (typeof document === "undefined") {
    return;
  }

  const normalized = faviconUrl.trim() || DEFAULT_FAVICON;

  let iconLink = document.head.querySelector<HTMLLinkElement>(
    `link#${FAVICON_LINK_ID}`,
  );

  if (!iconLink) {
    iconLink = document.createElement("link");
    iconLink.id = FAVICON_LINK_ID;
    iconLink.rel = "icon";
    document.head.appendChild(iconLink);
  }

  iconLink.rel = "icon";
  iconLink.href = normalized;
  if (normalized.startsWith("data:image/png")) {
    iconLink.type = "image/png";
  } else {
    iconLink.removeAttribute("type");
  }

  let shortcutIconLink = document.head.querySelector<HTMLLinkElement>(
    'link[rel="shortcut icon"]',
  );

  if (!shortcutIconLink) {
    shortcutIconLink = document.createElement("link");
    shortcutIconLink.rel = "shortcut icon";
    document.head.appendChild(shortcutIconLink);
  }

  shortcutIconLink.href = normalized;
  if (normalized.startsWith("data:image/png")) {
    shortcutIconLink.type = "image/png";
  } else {
    shortcutIconLink.removeAttribute("type");
  }

  const duplicatedIcons = Array.from(
    document.head.querySelectorAll<HTMLLinkElement>('link[rel="icon"]'),
  ).filter((link) => link !== iconLink);

  duplicatedIcons.forEach((link) => link.remove());
};

// 动态更新网站配置
export const updateSiteConfig = async (configMap?: Record<string, string>) => {
  const resolvedConfigMap = configMap ?? (await fetchPublicBrandConfigs());

  PUBLIC_BRAND_CONFIG_KEYS.forEach((key) => {
    if (key in resolvedConfigMap) {
      localStorage.setItem(CACHE_PREFIX + key, resolvedConfigMap[key]);
    }
  });

  const hasAppName = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_name",
  );
  const hasAppLogo = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_logo",
  );
  const hasAppFavicon = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_favicon",
  );
  const hasAppBgImage = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image",
  );
  const hasAppBgImageLight = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image_light",
  );
  const hasAppBgImageDark = Object.prototype.hasOwnProperty.call(
    resolvedConfigMap,
    "app_bg_image_dark",
  );

  const appName = hasAppName
    ? String(resolvedConfigMap.app_name || "").trim()
    : siteConfig.name;
  const appLogo = hasAppLogo
    ? String(resolvedConfigMap.app_logo || "").trim()
    : (siteConfig.app_logo || "").trim();
  const appFavicon = hasAppFavicon
    ? String(resolvedConfigMap.app_favicon || "").trim()
    : (siteConfig.app_favicon || "").trim();
  const appBgImage = hasAppBgImage
    ? String(resolvedConfigMap.app_bg_image || "").trim()
    : (siteConfig.app_bg_image || "").trim();
  const appBgImageLight = hasAppBgImageLight
    ? String(resolvedConfigMap.app_bg_image_light || "").trim()
    : (siteConfig.app_bg_image_light || "").trim();
  const appBgImageDark = hasAppBgImageDark
    ? String(resolvedConfigMap.app_bg_image_dark || "").trim()
    : (siteConfig.app_bg_image_dark || "").trim();

  siteConfig.name = appName || DEFAULT_APP_NAME;
  siteConfig.app_logo = appLogo;
  siteConfig.app_favicon = appFavicon;
  siteConfig.app_bg_image = appBgImage;
  siteConfig.app_bg_image_light = appBgImageLight;
  siteConfig.app_bg_image_dark = appBgImageDark;
  if ("status_page_enabled" in resolvedConfigMap) {
    siteConfig.status_page_enabled =
      resolvedConfigMap.status_page_enabled === "true";
  }
  if (
    Object.prototype.hasOwnProperty.call(resolvedConfigMap, "hide_footer_brand")
  ) {
    siteConfig.hide_footer_brand =
      resolvedConfigMap.hide_footer_brand === "true";
  }

  if (typeof document !== "undefined") {
    if (!isStatusTheme) document.title = siteConfig.name;
    window.dispatchEvent(new Event("site-config-updated"));
  }
  updateDocumentFavicon(siteConfig.app_favicon);
};

// 在页面加载时异步更新配置（如果有更新的话）
if (typeof window !== "undefined") {
  if (typeof document !== "undefined") {
    if (!isStatusTheme) document.title = siteConfig.name;
  }
  updateDocumentFavicon(siteConfig.app_favicon);

  if (isStatusTheme) void updateSiteConfig();
}
