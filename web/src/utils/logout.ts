import { logout } from "@/api";
import { clearSession, getToken } from "@/utils/session";

/**
 * 安全退出登录函数
 * 让面板不再接受这次登录，并清除本地的登录数据
 */
export const safeLogout = () => {
  // The request takes the token along; the page does not wait for the answer.
  if (getToken()) void logout();
  clearSession();
};

/** Signs out after a while, unless somebody has signed in again by then. */
export const logoutIn = (ms: number) => {
  const token = getToken();

  window.setTimeout(() => {
    if (token === getToken()) safeLogout();
  }, ms);
};
