import type { ExitProblem } from "@/api/types";

/** What is wrong with an exit, short enough for a badge. */
export function exitBadge(problem: ExitProblem): string {
  // The exit runs, but the one behind it does not.
  return problem.reason.startsWith("它的出口")
    ? "出口不可用"
    : `出口${problem.reason}`;
}

/** The whole story, for a tooltip. */
export function exitDetail(problems: ExitProblem[]): string {
  return problems
    .map((p) => `${p.name || "已删除的节点"}：${p.reason}`)
    .join("\n");
}
