import type { JSX } from "react";
import type { InboundApiItem } from "@/api/types";
import type { Dispatch, SetStateAction } from "react";

import { MoreHorizontal } from "lucide-react";

import { type SheetAction } from "@/components/action-sheet";
import { describeInbound } from "@/pages/nodes/presets";
import { Button } from "@/shadcn-bridge/heroui/button";
import { Checkbox } from "@/shadcn-bridge/heroui/checkbox";
import {
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
} from "@/shadcn-bridge/heroui/dropdown";
import { Switch } from "@/shadcn-bridge/heroui/switch";
import { formatTraffic } from "@/utils/traffic";

/** Actions with a button of their own on the row; the others are in 更多. */
const ROW_BUTTONS: Array<{
  key: string;
  label: string;
  flat?: boolean;
  /** Only where there is room for it. */
  wide?: boolean;
}> = [
  { key: "share", label: "分享" },
  { key: "relay", label: "中转", wide: true },
  { key: "edit", label: "编辑", flat: true },
];

export function InboundRow({
  selectMode,
  selected,
  activate,
  item,
  toggleSelect,
  dotClass,
  text,
  badges,
  where,
  latency,
  actions,
  setSheetFor,
  toggling,
  handleToggle,
}: {
  selectMode: boolean;
  selected: boolean;
  activate: () => void;
  item: InboundApiItem;
  toggleSelect: (id: number) => void;
  dotClass: string;
  text: string;
  badges: JSX.Element;
  where: string;
  latency: JSX.Element | null;
  actions: SheetAction[];
  setSheetFor: Dispatch<SetStateAction<number | null>>;
  toggling: number | null;
  handleToggle: (item: InboundApiItem) => Promise<void>;
}) {
  return (
    <div
      aria-pressed={selectMode ? selected : undefined}
      className={`group flex w-full cursor-pointer items-center gap-3 border-b border-divider px-4 py-3.5 text-left transition-colors last:border-b-0 ${selected ? "bg-primary/10" : "hover:bg-default-50/90"}`}
      role="button"
      tabIndex={0}
      onClick={activate}
      onKeyDown={(e) => {
        if (e.target !== e.currentTarget) return;
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          activate();
        }
      }}
    >
      {selectMode && (
        <div
          className="flex shrink-0"
          role="presentation"
          onClick={(e) => e.stopPropagation()}
        >
          <Checkbox
            aria-label={`选择 ${item.name}`}
            isSelected={selected}
            onValueChange={() => toggleSelect(item.id)}
          />
        </div>
      )}
      <span
        className={`h-1.5 w-1.5 shrink-0 rounded-full ${dotClass}`}
        title={text}
      />
      <div className="min-w-0 flex-1">
        {/* Badges wrap under the name rather than squeezing it out. */}
        <div className="flex flex-wrap items-center gap-x-1.5 gap-y-1">
          <span className="min-w-0 max-w-full truncate">{item.name}</span>
          {badges}
        </div>
        <div className="truncate text-xs text-default-400">
          {describeInbound(item)} · {item.port}
          {where ? ` · ${where}` : ""}
          {!item.external && (
            <span className="sm:hidden">
              {" "}
              · 流量 {formatTraffic(item.uploadBytes + item.downloadBytes)}
            </span>
          )}
        </div>
      </div>
      {latency && (
        <div className="flex shrink-0 justify-end sm:w-32">{latency}</div>
      )}
      {!item.external && (
        <div
          className="hidden w-36 shrink-0 text-right text-sm tabular-nums sm:block"
          title={`↑ ${formatTraffic(item.uploadBytes)} · ↓ ${formatTraffic(item.downloadBytes)}`}
        >
          <span className="mr-1.5 text-xs text-default-400">流量</span>
          {formatTraffic(item.uploadBytes + item.downloadBytes)}
        </div>
      )}
      <div
        className={`hidden shrink-0 items-center gap-0.5 ${selectMode ? "" : "md:flex"}`}
        role="presentation"
        onClick={(e) => e.stopPropagation()}
      >
        {ROW_BUTTONS.map(({ key, label, flat, wide }) => (
          <Button
            key={key}
            className={`px-2 ${wide ? "hidden xl:inline-flex" : ""}`}
            color={flat ? "primary" : "default"}
            size="sm"
            variant={flat ? "flat" : "light"}
            onPress={actions.find((a) => a.key === key)?.onPress}
          >
            {label}
          </Button>
        ))}
        <Dropdown placement="bottom-end">
          <DropdownTrigger>
            <Button className="px-2" size="sm" variant="light">
              更多
            </Button>
          </DropdownTrigger>
          <DropdownMenu aria-label={`${item.name} 的操作`}>
            {actions.map((a) => {
              const button = ROW_BUTTONS.find((b) => b.key === a.key);

              return button && !button.wide ? null : (
                <DropdownItem
                  key={a.key}
                  closeOnSelect
                  className={button ? "xl:hidden" : ""}
                  color={a.color === "danger" ? "danger" : "default"}
                  onPress={() => setTimeout(a.onPress, 0)}
                >
                  {a.label}
                </DropdownItem>
              );
            })}
          </DropdownMenu>
        </Dropdown>
      </div>
      <div
        className={`flex shrink-0 items-center gap-1 ${selectMode ? "hidden" : ""}`}
        role="presentation"
        onClick={(e) => e.stopPropagation()}
      >
        <Button
          isIconOnly
          aria-label={`${item.name} 的操作`}
          className="h-8 w-8 md:hidden"
          size="sm"
          variant="light"
          onPress={() => setSheetFor(item.id)}
        >
          <MoreHorizontal size={16} />
        </Button>
        <Switch
          aria-label={`${item.enabled ? "停用" : "启用"} ${item.name}`}
          isDisabled={toggling === item.id}
          isSelected={item.enabled}
          size="sm"
          onValueChange={() => handleToggle(item)}
        />
      </div>
    </div>
  );
}
