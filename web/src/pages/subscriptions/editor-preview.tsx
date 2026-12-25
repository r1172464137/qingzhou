import type { SubPreview, SubTemplateSlot } from "@/api";
import type { Dispatch, SetStateAction } from "react";

import { Section, Segmented } from "@/pages/subscriptions/controls";
import {
  TEMPLATE_SLOTS,
  TemplateGroups,
  slotLabel,
} from "@/pages/subscriptions/templates";

export function EditorPreview({
  previewing,
  preview,
  runPreview,
  previewKind,
  setPreviewKind,
}: {
  previewing: boolean;
  preview: SubPreview | null;
  runPreview: () => Promise<void>;
  previewKind: SubTemplateSlot | null;
  setPreviewKind: Dispatch<SetStateAction<SubTemplateSlot | null>>;
}) {
  return (
    <div className="space-y-4">
      <Section title="预览">
        {previewing && !preview && (
          <p className="py-6 text-center text-xs text-default-500">正在生成…</p>
        )}
        {preview && (
          <>
            <p className="text-xs text-default-500">
              共 {preview.items.length} 个节点
              {preview.dropped > 0 && `，过滤掉 ${preview.dropped} 个`}
              <button
                className="ml-2 text-primary"
                type="button"
                onClick={runPreview}
              >
                刷新
              </button>
            </p>
            {preview.inactiveRelays && preview.inactiveRelays.length > 0 && (
              <p className="text-xs text-warning">
                另有 {preview.inactiveRelays.length} 条中转未包含在订阅中：
                {preview.inactiveRelays
                  .map((r) => `${r.name}（${r.reason}）`)
                  .join("、")}
                。在中转页恢复转发后会自动加入
              </p>
            )}
            <div className="max-h-96 overflow-y-auto rounded-lg border border-divider">
              {preview.items.length === 0 ? (
                <p className="p-3 text-xs text-default-500">没有节点</p>
              ) : (
                preview.items.map((p, i) => (
                  <div
                    key={`${p.original}-${i}`}
                    className="flex items-center gap-2 border-b border-divider px-3 py-1.5 text-xs last:border-b-0"
                  >
                    <span className="min-w-0 flex-1 truncate">
                      {p.name}
                      {p.name !== p.original && (
                        <span className="text-default-400">
                          {" "}
                          ← {p.original}
                        </span>
                      )}
                    </span>
                    {p.chain && (
                      <span
                        className={`shrink-0 rounded-full px-1.5 py-0.5 ${p.chain === "landing" ? "bg-warning-100 text-warning-700 dark:bg-warning-500/20" : "bg-secondary-100 text-secondary-700 dark:bg-secondary-500/20"}`}
                      >
                        {p.chain === "landing" ? "落地" : "中转"}
                      </span>
                    )}
                    <span className="shrink-0 text-default-500">
                      {p.line === "relay" ? "中转" : "直连"}
                    </span>
                  </div>
                ))
              )}
            </div>
          </>
        )}
      </Section>
      {preview?.templates &&
        Object.keys(preview.templates).length > 0 &&
        (() => {
          const kinds = TEMPLATE_SLOTS.filter(
            ([k]) => preview.templates?.[k],
          ).map(([k, l]) => [k, l] as [SubTemplateSlot, string]);
          const kind =
            previewKind && preview.templates[previewKind]
              ? previewKind
              : kinds[0][0];
          const view = preview.templates[kind]!;

          return (
            <Section
              hint="按模板里的写法，每个策略组会收到哪些节点；空组在客户端里没有节点可选"
              title="模板策略组"
            >
              {kinds.length > 1 && (
                <Segmented
                  options={kinds}
                  value={kind}
                  onChange={setPreviewKind}
                />
              )}
              <p className="text-xs text-default-500">
                {slotLabel(kind)} · 「{view.name}」
              </p>
              {view.error ? (
                <p className="rounded-lg bg-danger-50 px-3 py-2 text-xs text-danger dark:bg-danger-500/10">
                  模板出错：{view.error}
                </p>
              ) : (
                <TemplateGroups
                  groups={view.groups ?? []}
                  warnings={view.warnings}
                />
              )}
            </Section>
          );
        })()}
    </div>
  );
}
