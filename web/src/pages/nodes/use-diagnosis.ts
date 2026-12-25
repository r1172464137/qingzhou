import type {
  diagnoseForwardStream,
  DiagnosisStreamProgress,
} from "@/api/diagnosis-stream";
import type { DiagnosisEntry } from "@/pages/nodes/tunnel/diagnosis";

import { useCallback, useEffect, useRef, useState } from "react";
import toast from "react-hot-toast";

type StreamArgs = Parameters<typeof diagnoseForwardStream>;

const progressOf = (p?: DiagnosisStreamProgress) => ({
  total: p?.total ?? 0,
  completed: p?.completed ?? 0,
  success: p?.success ?? 0,
  failed: p?.failed ?? 0,
  timedOut: Boolean(p?.timedOut),
});

const ONE_FAILED = progressOf({
  total: 1,
  completed: 1,
  success: 0,
  failed: 1,
});

/** What the diagnosis of a tunnel and that of a rule do not have in common. */
interface Diagnosis<S, R> {
  subject: S;
  /** The result without any results, with what the panel says at the start. */
  empty: (started: Record<string, unknown>) => R;
  stream: (
    handlers: StreamArgs[1],
    signal: AbortSignal,
  ) => ReturnType<typeof diagnoseForwardStream>;
  /** The same in one answer, where a proxy does not pass the stream on. */
  atOnce: () => Promise<{ code: number; msg: string; data: unknown }>;
  failed: (description: string, message: string) => R;
}

/** Diagnoses a tunnel or a rule and shows each result as it comes. */
export function useDiagnosis<S, R extends { results: DiagnosisEntry[] }>() {
  const [open, setOpen] = useState(false);
  const [loading, setLoading] = useState(false);
  const [subject, setSubject] = useState<S | null>(null);
  const [result, setResult] = useState<R | null>(null);
  const [progress, setProgress] = useState(progressOf);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(
    () => () => {
      abortRef.current?.abort();
      abortRef.current = null;
    },
    [],
  );

  const run = useCallback(async (d: Diagnosis<S, R>) => {
    abortRef.current?.abort();
    const controller = new AbortController();

    abortRef.current = controller;
    setSubject(d.subject);
    setOpen(true);
    setLoading(true);
    setProgress(progressOf());
    setResult(d.empty({}));

    const giveUp = (description: string, message: string) => {
      setResult(d.failed(description, message));
      setProgress(ONE_FAILED);
    };

    try {
      let refusal = "";
      const streamed = await d.stream(
        {
          onStart: (payload) => {
            const total = Number(payload.total);
            const items = Array.isArray(payload.items)
              ? (payload.items as DiagnosisEntry[])
              : [];

            setResult((prev) => ({
              ...d.empty(payload),
              results: items.length > 0 ? items : (prev?.results ?? []),
            }));
            if (Number.isFinite(total) && total >= 0) {
              setProgress((prev) => ({ ...prev, total }));
            }
          },
          onItem: ({ result: item, progress: now }) => {
            const done = { ...item, diagnosing: false };

            setResult((prev) => {
              const base = prev ?? d.empty({});
              const at = base.results.findIndex(
                (r) =>
                  r.description === item.description &&
                  r.nodeId === item.nodeId &&
                  r.targetIp === item.targetIp &&
                  r.targetPort === item.targetPort,
              );

              return {
                ...base,
                timestamp: Date.now(),
                results:
                  at < 0
                    ? [...base.results, done]
                    : base.results.map((r, i) => (i === at ? done : r)),
              };
            });
            setProgress(progressOf(now));
          },
          onDone: (now) => setProgress(progressOf(now)),
          onError: (message) => {
            refusal = message;
          },
        },
        controller.signal,
      );

      if (streamed.fallback) {
        const response = await d.atOnce();

        if (response.code !== 0) {
          toast.error(response.msg || "诊断失败");
          giveUp("诊断失败", response.msg || "诊断过程中发生错误");

          return;
        }
        const all = response.data as R;
        const success = all.results.filter((r) => r.success).length;

        setResult(all);
        setProgress(
          progressOf({
            total: all.results.length,
            completed: all.results.length,
            success,
            failed: all.results.length - success,
          }),
        );

        return;
      }
      if (refusal) toast.error(refusal);
      if (streamed.timedOut) {
        toast.error("诊断超时（单条30秒 / 整体2分钟），已返回当前结果");
      }
    } catch {
      if (controller.signal.aborted) return;
      toast.error("网络错误，请重试");
      giveUp("网络错误", "无法连接到服务器");
    } finally {
      if (abortRef.current === controller) abortRef.current = null;
      setLoading(false);
    }
  }, []);

  return {
    open,
    setOpen,
    loading,
    setLoading,
    subject,
    result,
    progress,
    abortRef,
    run,
  };
}
