import toast from "react-hot-toast";

/** What a request that went through has left undone. */
export const savedWarnings = (data: unknown): string[] =>
  (data as { warnings?: string[] | null } | null)?.warnings ?? [];

export const toastWarnings = (data: unknown) => {
  const warnings = savedWarnings(data);

  if (warnings.length > 0) {
    toast(warnings.join("\n"), { icon: "⚠️", duration: 10000 });
  }
};
