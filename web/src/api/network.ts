import axios, { AxiosResponse } from "axios";

import {
  extractApiErrorMessage,
  isUnauthorizedError,
} from "@/api/error-message";
import { getPanelAddresses, isWebViewFunc } from "@/utils/panel";
import { clearSession, getToken } from "@/utils/session";

interface PanelAddress {
  name: string;
  address: string;
  inx: boolean;
}

function setAddresses(addresses: PanelAddress[]) {
  const selected = addresses.find((item) => item.inx);

  if (!selected) return;
  baseURL = `${selected.address.replace(/\/+$/, "")}/api/v1/`;
  axios.defaults.baseURL = baseURL;
  window.dispatchEvent(new Event("configUpdated"));
}

function getWebViewPanelAddress() {
  Object.assign(window, { setAddresses });
  getPanelAddresses("setAddresses");
}

let baseURL: string = "";

export const reinitializeBaseURL = () => {
  if (isWebViewFunc()) {
    getWebViewPanelAddress();
  } else {
    baseURL = import.meta.env.VITE_API_BASE
      ? `${import.meta.env.VITE_API_BASE}/api/v1/`
      : "/api/v1/";
    axios.defaults.baseURL = baseURL;
  }
};

reinitializeBaseURL();

/** The panel origin the browser talks to, so links work behind a proxy. */
export function panelOrigin(): string {
  const base = axios.defaults.baseURL || "";

  try {
    return new URL(base, window.location.origin).origin;
  } catch {
    return window.location.origin;
  }
}

/**
 * Where subscription links point: VITE_SUB_ORIGIN when the build sets it (a
 * separate domain for subscriptions), the panel's own address otherwise.
 */
export function subOrigin(): string {
  const custom = (import.meta.env.VITE_SUB_ORIGIN || "")
    .trim()
    .replace(/\/+$/, "");

  return custom || panelOrigin();
}

export const statusPageUrl = () => `${panelOrigin()}/status/`;

interface ApiResponse<T = unknown> {
  code: number;
  msg: string;
  data: T;
}

interface RequestOptions {
  timeout?: number;
}

// 处理token失效的逻辑
function handleTokenExpired(token?: string | null) {
  // A late answer to a sign-in that has ended must not end the next one.
  if (token !== getToken()) return;
  clearSession();

  // 跳转到登录页面
  if (window.location.pathname !== "/") {
    window.location.href = "/";
  }
}

// 检查响应是否为token失效
function isTokenExpired(response: ApiResponse<unknown>) {
  return (
    response &&
    response.code === 401 &&
    (response.msg === "未登录或token已过期" ||
      response.msg === "无效的token或token已过期" ||
      response.msg === "无法获取用户权限信息")
  );
}

function authHeaders(path: string): { Authorization?: string | null } {
  if (
    path.startsWith("/public/") ||
    path.startsWith("/captcha/") ||
    path.startsWith("/open_api/") ||
    path === "/user/login" ||
    /^\/user\/(github|passkey)\/(login\/|status$)/.test(path)
  ) {
    return {};
  }

  return { Authorization: getToken() };
}

function send<T>(
  method: "get" | "post",
  path: string,
  data: unknown,
  options: RequestOptions,
): Promise<ApiResponse<T>> {
  // 如果baseURL是默认值且是WebView环境，说明没有设置面板地址
  if (baseURL === "") {
    return Promise.resolve({
      code: -1,
      msg: " - 请先设置面板地址",
      data: null as T,
    });
  }

  const headers = authHeaders(path);

  return axios
    .request<ApiResponse<T>>({
      method,
      url: path,
      [method === "get" ? "params" : "data"]: data,
      timeout: options.timeout ?? 30000,
      headers:
        method === "get"
          ? headers
          : { ...headers, "Content-Type": "application/json" },
    })
    .then((response: AxiosResponse<ApiResponse<T>>) => {
      // 检查是否token失效
      if (isTokenExpired(response.data)) {
        handleTokenExpired(headers.Authorization);
      }

      return response.data;
    })
    .catch((error: unknown) => {
      // 检查是否是401错误（token失效）
      if (isUnauthorizedError(error)) {
        handleTokenExpired(headers.Authorization);

        return { code: 401, msg: "未登录或token已过期", data: null as T };
      }

      return { code: -1, msg: extractApiErrorMessage(error), data: null as T };
    });
}

/** An answer to a read, or the request for it that is still under way. */
interface Reading {
  change: number;
  answer: Promise<ApiResponse<unknown>>;
  /** When it arrived, 0 until then. */
  at: number;
}

const readings = new Map<string, Reading>();
/** Counts what may have changed something, when it starts and when it ends. */
let change = 0;
let openedAt = 0;
let recentEnough = 0;

/** Another page opens: what it reads first may be a few seconds old. */
export function pageOpened() {
  openedAt = Date.now();
}

/** Lets what `ask` reads at once be up to `age` milliseconds old. */
export function withRecentReads<T>(age: number, ask: () => T): T {
  const before = recentEnough;

  recentEnough = age;
  try {
    return ask();
  } finally {
    recentEnough = before;
  }
}

const Network = {
  get: <T = unknown>(
    path: string,
    data: unknown = {},
    options: RequestOptions = {},
  ) => send<T>("get", path, data, options),

  /**
   * For what changes nothing. Several parts of the panel that want the same at
   * the same time share one request, and a page just opened takes what another
   * has read a moment ago. Everything else, such as polling, gets a new answer,
   * and nobody one from before the last change.
   */
  read: async <T = unknown>(
    path: string,
    data: unknown = {},
    options: RequestOptions = {},
  ): Promise<ApiResponse<T>> => {
    const now = Date.now();
    const age = Math.max(recentEnough, now - openedAt < 1000 ? 5000 : 0);
    const key = JSON.stringify([path, data, getToken()]);

    for (const [k, r] of readings) {
      if (r.change !== change || (r.at && now - r.at > 60_000)) {
        readings.delete(k);
      }
    }
    let reading = readings.get(key);

    if (!reading || (reading.at && now - reading.at > age)) {
      const mine: Reading = {
        change,
        answer: send("post", path, data, options),
        at: 0,
      };

      reading = mine;
      readings.set(key, mine);
      void mine.answer.then((response) => {
        mine.at = Date.now();
        if (response.code !== 0 && readings.get(key) === mine) {
          readings.delete(key);
        }
      });
    }

    // Each gets a copy, as some pages change what they have read.
    return structuredClone(await reading.answer) as ApiResponse<T>;
  },

  /** For what may change something. */
  post: <T = unknown>(
    path: string,
    data: unknown = {},
    options: RequestOptions = {},
  ): Promise<ApiResponse<T>> => {
    change++;

    return send<T>("post", path, data, options).finally(() => {
      change++;
    });
  },
};

export default Network;
