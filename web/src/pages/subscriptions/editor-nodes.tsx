import type { NodeGroupItem } from "@/api";

import { ArrowDown, ArrowUp, X } from "lucide-react";

import { Section } from "@/pages/subscriptions/controls";
import { Draft } from "@/pages/subscriptions/draft";
import { groupSourceText } from "@/pages/subscriptions/node-groups";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";

export function EditorNodes({
  pickedGroups,
  moveGroup,
  setGroupIds,
  draft,
  groups,
}: {
  pickedGroups: NodeGroupItem[];
  moveGroup: (i: number, delta: -1 | 1) => void;
  setGroupIds: (groupIds: number[]) => void;
  draft: Draft;
  groups: NodeGroupItem[];
}) {
  return (
    <div className="space-y-4">
      <Section
        hint="订阅按顺序列出所选节点组的节点；筛选、改名在「节点组」里设置，多个订阅可以共用"
        title="节点组"
      >
        {pickedGroups.length > 0 && (
          <div className="divide-y divide-divider rounded-lg border border-divider">
            {pickedGroups.map((g, i) => (
              <div key={g.id} className="flex items-center gap-2 px-3 py-2">
                <span className="w-5 shrink-0 text-xs text-default-400">
                  {i + 1}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm">{g.name}</div>
                  <div className="truncate text-xs text-default-400">
                    {g.nodeCount} 个节点 · {groupSourceText(g)}
                  </div>
                </div>
                <Button
                  isIconOnly
                  aria-label={`上移 ${g.name}`}
                  isDisabled={i === 0}
                  size="sm"
                  variant="light"
                  onPress={() => moveGroup(i, -1)}
                >
                  <ArrowUp className="h-4 w-4" />
                </Button>
                <Button
                  isIconOnly
                  aria-label={`下移 ${g.name}`}
                  isDisabled={i === pickedGroups.length - 1}
                  size="sm"
                  variant="light"
                  onPress={() => moveGroup(i, 1)}
                >
                  <ArrowDown className="h-4 w-4" />
                </Button>
                <Button
                  isIconOnly
                  aria-label={`移除 ${g.name}`}
                  size="sm"
                  variant="light"
                  onPress={() =>
                    setGroupIds(draft.groupIds.filter((x) => x !== g.id))
                  }
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
            ))}
          </div>
        )}
        {groups.length === 0 ? (
          <p className="text-xs text-default-500">
            还没有节点组，先在订阅页上方切到「节点组」新建一个
          </p>
        ) : (
          groups.some((g) => !draft.groupIds.includes(g.id)) && (
            <div className="space-y-1">
              <p className="text-xs text-default-500">
                {pickedGroups.length ? "再加入" : "选择节点组"}
              </p>
              {groups
                .filter((g) => !draft.groupIds.includes(g.id))
                .map((g) => (
                  <Checkbox
                    key={g.id}
                    className="w-full"
                    isSelected={false}
                    onValueChange={() => setGroupIds([...draft.groupIds, g.id])}
                  >
                    <span className="text-sm">{g.name}</span>
                    <span className="ml-1 text-xs text-default-400">
                      {g.nodeCount} 个节点 · {groupSourceText(g)}
                    </span>
                  </Checkbox>
                ))}
            </div>
          )
        )}
        {pickedGroups.length > 1 && (
          <p className="text-xs text-default-500">
            几个组里有同一个节点时它会出现多次，可以在节点组里用筛选区分
          </p>
        )}
      </Section>
    </div>
  );
}
