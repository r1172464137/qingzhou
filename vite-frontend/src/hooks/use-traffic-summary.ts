import type { SubTrafficRange, TrafficSummary } from "@/api";

import { useCallback, useEffect, useState } from "react";

import { getTrafficSummary } from "@/api";

export function useTrafficSummary(range: SubTrafficRange) {
  const [revision, setRevision] = useState(0);
  const [state, setState] = useState<{
    range: SubTrafficRange;
    data?: TrafficSummary;
    error?: string;
  }>();
  const refresh = useCallback(() => setRevision((v) => v + 1), []);

  useEffect(() => {
    let active = true;

    setState((previous) =>
      previous?.range === range && previous.data ? previous : undefined,
    );
    void getTrafficSummary(range).then((res) => {
      if (!active) return;
      setState(
        res.code === 0
          ? { range, data: res.data }
          : { range, error: res.msg || "未能加载统计" },
      );
    });

    return () => {
      active = false;
    };
  }, [range, revision]);

  const current = state?.range === range ? state : undefined;
  const rows = current?.data?.items ?? [];

  return {
    refresh,
    result: current?.data,
    error: current?.error,
    measured: rows.some((row) => row.hasData),
    estimated: rows.some((row) => row.estimated),
    partial: rows.some((row) => !row.hasData || row.coverage),
  };
}
