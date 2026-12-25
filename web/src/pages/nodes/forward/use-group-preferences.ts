import type {
  ForwardGroupCollapsedMap,
  ForwardGroupOrderMap,
} from "@/pages/nodes/forward/types";

import { useEffect, useState } from "react";
import toast from "react-hot-toast";

import { getConfigByName, updateConfig } from "@/api";
import { pageCached, useCachedState } from "@/hooks/use-cached-state";
import {
  FORWARD_GROUP_COLLAPSED_CONFIG_KEY,
  FORWARD_GROUP_ORDER_CONFIG_KEY,
  buildForwardGroupCollapsedLocalKey,
  buildForwardGroupOrderLocalKey,
  parseGroupCollapsedMap,
  parseGroupOrderMap,
  parsePreferenceMap,
} from "@/pages/nodes/forward/grouping";

const saveHere = (key: string, value: unknown) => {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // Then it lasts until the page is closed.
  }
};

const readHere = (key: string) => {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
};

/** A setting of the panel that holds a value for each administrator. */
const readAll = async <T>(name: string): Promise<Record<string, T>> => {
  const res = await getConfigByName(name);

  return (
    parsePreferenceMap<T>(
      res.code === 0 && typeof res.data?.value === "string"
        ? res.data.value
        : null,
    ) || {}
  );
};

const saveInPanel = async (
  name: string,
  userId: number,
  value: object,
  what: string,
) => {
  try {
    const all = await readAll<unknown>(name);
    const res = await updateConfig(
      name,
      JSON.stringify({ ...all, [userId]: value }),
    );

    if (res.code !== 0) toast.error(res.msg || `保存${what}失败`);
  } catch {
    toast.error(`保存${what}失败`);
  }
};

const isMap = (value: unknown): value is object =>
  Boolean(value) && typeof value === "object" && !Array.isArray(value);

/**
 * How a user has arranged the groups of rules: their order, and which are
 * folded. Kept in the browser, for administrators in the panel as well.
 */
export function useGroupPreferences(
  page: string,
  userId: number | null,
  isAdmin: boolean,
) {
  const [order, setOrder] = useCachedState<ForwardGroupOrderMap>(
    page,
    "groupOrderMap",
    {},
  );
  const [collapsed, setCollapsed] = useCachedState<ForwardGroupCollapsedMap>(
    page,
    "collapsedGroups",
    {},
  );
  // A revisit keeps the cached grouping on screen while it reloads.
  const [ready, setReady] = useState(() => pageCached(page));

  useEffect(() => {
    let cancelled = false;

    const load = async () => {
      if (userId === null) {
        setOrder({});
        setCollapsed({});
        setReady(true);

        return;
      }
      const orderKey = buildForwardGroupOrderLocalKey(userId);
      const collapsedKey = buildForwardGroupCollapsedLocalKey(userId);
      let nextOrder = parseGroupOrderMap(readHere(orderKey));
      let nextCollapsed = parseGroupCollapsedMap(readHere(collapsedKey));

      if (isAdmin) {
        try {
          const [orders, folded] = await Promise.all([
            readAll<ForwardGroupOrderMap>(FORWARD_GROUP_ORDER_CONFIG_KEY),
            readAll<ForwardGroupCollapsedMap>(
              FORWARD_GROUP_COLLAPSED_CONFIG_KEY,
            ),
          ]);
          const mine = orders[userId];
          const mineFolded = folded[userId];

          if (isMap(mine)) nextOrder = parseGroupOrderMap(JSON.stringify(mine));
          if (isMap(mineFolded)) {
            nextCollapsed = parseGroupCollapsedMap(JSON.stringify(mineFolded));
          }
        } catch {
          // What this browser remembers is used.
        }
      }
      if (cancelled) return;
      setOrder(nextOrder);
      setCollapsed(nextCollapsed);
      saveHere(orderKey, nextOrder);
      saveHere(collapsedKey, nextCollapsed);
      setReady(true);
    };

    if (!pageCached(page)) setReady(false);
    void load();

    return () => {
      cancelled = true;
    };
  }, [userId, isAdmin]);

  const saveOrder = (next: ForwardGroupOrderMap) => {
    setOrder(next);
    if (userId === null) return;
    saveHere(buildForwardGroupOrderLocalKey(userId), next);
    if (!isAdmin) return;
    void saveInPanel(FORWARD_GROUP_ORDER_CONFIG_KEY, userId, next, "分组排序");
  };

  const saveCollapsed = (next: ForwardGroupCollapsedMap) => {
    setCollapsed(next);
    if (userId === null) return;
    saveHere(buildForwardGroupCollapsedLocalKey(userId), next);
    if (!isAdmin) return;
    void saveInPanel(
      FORWARD_GROUP_COLLAPSED_CONFIG_KEY,
      userId,
      next,
      "分组折叠状态",
    );
  };

  return { order, collapsed, ready, saveOrder, saveCollapsed };
}
