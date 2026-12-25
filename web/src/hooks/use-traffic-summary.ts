import type { SubTrafficRange, TrafficSummary } from "@/api";

import { useCallback, useEffect, useState } from "react";

import { getTrafficSummary } from "@/api";
import { markPageCached, useCachedState } from "@/hooks/use-cached-state";

const PAGE = "traffic";

/** The subscriptions' traffic; the last figures of each range show at once. */
export function useTrafficSummary(range: SubTrafficRange) {
  const [revision, setRevision] = useState(0);
  const [summaries, setSummaries] = useCachedState<
    Partial<Record<SubTrafficRange, TrafficSummary>>
  >(PAGE, "summaries", {});
  const [error, setError] = useState("");
  const refresh = useCallback(() => setRevision((v) => v + 1), []);

  useEffect(() => {
    let active = true;

    setError("");
    void getTrafficSummary(range).then((res) => {
      if (!active) return;
      if (res.code !== 0) {
        setError(res.msg || "未能加载统计");

        return;
      }
      setSummaries((prev) => ({ ...prev, [range]: res.data }));
      markPageCached(PAGE);
    });

    return () => {
      active = false;
    };
  }, [range, revision]);

  const result = error ? undefined : summaries[range];
  const rows = result?.items ?? [];

  return {
    refresh,
    result,
    error,
    measured: rows.some((row) => row.hasData),
    estimated: rows.some((row) => row.estimated),
    partial: rows.some((row) => !row.hasData || row.coverage),
  };
}
