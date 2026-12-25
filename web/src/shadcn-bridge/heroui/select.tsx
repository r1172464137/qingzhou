import * as React from "react";
import { ChevronDownIcon } from "lucide-react";

import { FieldContainer, extractText, type FieldMetaProps } from "./shared";

import { Checkbox as BaseCheckbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";

type SelectionMode = "single" | "multiple";

type SelectionValue = Iterable<React.Key> | Set<React.Key> | Array<React.Key>;

interface OptionItem {
  /** Shown in the list of a multiple choice; a native one has text only. */
  content?: React.ReactNode;
  key: string;
  label: string;
}

interface ClassNameMap {
  base?: string;
  trigger?: string;
  [key: string]: string | undefined;
}

export interface SelectProps<T = unknown> extends FieldMetaProps {
  "aria-label"?: string;
  children?: React.ReactNode | ((item: T) => React.ReactNode);
  className?: string;
  classNames?: ClassNameMap;
  disabledKeys?: SelectionValue;
  isDisabled?: boolean;
  items?: Iterable<T>;
  onChange?: (event: React.ChangeEvent<HTMLSelectElement>) => void;
  onClick?: (event: React.MouseEvent<HTMLSelectElement>) => void;
  onSelectionChange?: (keys: Set<React.Key>) => void;
  placeholder?: string;
  selectedKeys?: SelectionValue;
  selectionMode?: SelectionMode;
  size?: "sm" | "md" | "lg";
  variant?: string;
}

export interface SelectItemProps {
  children?: React.ReactNode;
  description?: React.ReactNode;
  textValue?: string;
}

export function SelectItem(_props: SelectItemProps) {
  return null;
}

SelectItem.displayName = "HeroSelectItem";

function toSet(value?: SelectionValue) {
  if (!value) {
    return new Set<string>();
  }

  return new Set(Array.from(value).map((item) => String(item)));
}

function flattenOptionsFromNode(node: React.ReactNode, options: OptionItem[]) {
  React.Children.forEach(node, (child, index) => {
    if (child === null || child === undefined || typeof child === "boolean") {
      return;
    }
    if (Array.isArray(child)) {
      flattenOptionsFromNode(child, options);

      return;
    }
    if (React.isValidElement(child)) {
      if (child.type === React.Fragment) {
        flattenOptionsFromNode(child.props.children, options);

        return;
      }

      if (child.type === SelectItem) {
        const key = child.key ? String(child.key) : String(index);
        const props = child.props as SelectItemProps;

        options.push({
          content: props.children,
          key,
          label: props.textValue ?? extractText(props.children) ?? key,
        });

        return;
      }
    }
  });
}

function getOptions<T>(
  children: React.ReactNode | ((item: T) => React.ReactNode) | undefined,
  items: Iterable<T> | undefined,
) {
  const options: OptionItem[] = [];

  if (typeof children === "function" && items) {
    Array.from(items).forEach((item, index) => {
      const rendered = children(item);

      if (React.isValidElement(rendered) && rendered.type === SelectItem) {
        const key = rendered.key ? String(rendered.key) : String(index);
        const props = rendered.props as SelectItemProps;

        options.push({
          content: props.children,
          key,
          label: props.textValue ?? extractText(props.children) ?? key,
        });
      }
    });

    return options;
  }

  if (typeof children !== "function") {
    flattenOptionsFromNode(children, options);
  }

  return options;
}

function sizeClass(size: SelectProps["size"]) {
  if (size === "sm") {
    return "h-8 text-xs";
  }
  if (size === "lg") {
    return "h-10 text-base";
  }

  return "h-9 text-sm";
}

function textSizeClass(size: SelectProps["size"]) {
  if (size === "sm") {
    return "text-xs";
  }
  if (size === "lg") {
    return "text-base";
  }

  return "text-sm";
}

export function Select<T>({
  "aria-label": ariaLabel,
  children,
  className,
  classNames,
  description,
  disabledKeys,
  errorMessage,
  isDisabled,
  isInvalid,
  isRequired,
  items,
  label,
  onChange,
  onClick,
  onSelectionChange,
  placeholder,
  selectedKeys,
  selectionMode = "single",
  size,
}: SelectProps<T>) {
  const generatedId = React.useId();
  const options = React.useMemo(
    () => getOptions(children, items),
    [children, items],
  );
  const triggerRef = React.useRef<HTMLButtonElement | null>(null);
  const [isExpanded, setIsExpanded] = React.useState(false);
  const selected = React.useMemo(() => toSet(selectedKeys), [selectedKeys]);
  const disabled = React.useMemo(() => toSet(disabledKeys), [disabledKeys]);

  const selectedArray = Array.from(selected);
  const singleValue = selectedArray[0] ?? "";
  const optionLabelMap = React.useMemo(() => {
    return new Map(options.map((option) => [option.key, option.label]));
  }, [options]);
  const resolvedSelectedValues = selectedArray.map((key) => {
    const keyText = String(key);

    return optionLabelMap.get(keyText) ?? keyText;
  });
  const selectedFullText = resolvedSelectedValues.join("、");
  const selectedText =
    selectedArray.length > 0 ? selectedFullText : (placeholder ?? "请选择");

  const toggleOption = (key: string) => {
    const next = new Set(selected);

    if (!next.delete(key)) {
      next.add(key);
    }

    onSelectionChange?.(next);
  };

  const handleChange = (event: React.ChangeEvent<HTMLSelectElement>) => {
    onChange?.(event);

    if (!onSelectionChange) {
      return;
    }

    if (selectionMode === "multiple") {
      const values = Array.from(event.target.selectedOptions).map(
        (option) => option.value,
      );

      onSelectionChange(new Set(values));

      return;
    }

    if (!event.target.value) {
      onSelectionChange(new Set());

      return;
    }

    onSelectionChange(new Set([event.target.value]));
  };

  return (
    <FieldContainer
      className={classNames?.base}
      description={description}
      errorMessage={errorMessage}
      id={generatedId}
      isInvalid={isInvalid}
      isRequired={isRequired}
      label={label}
    >
      {selectionMode === "multiple" ? (
        <DropdownMenu open={isExpanded} onOpenChange={setIsExpanded}>
          <DropdownMenuTrigger asChild>
            <button
              ref={triggerRef}
              aria-haspopup="listbox"
              aria-label={label ? undefined : ariaLabel}
              className={cn(
                "flex w-full min-w-0 items-center gap-2 overflow-hidden rounded-md border border-input bg-background px-3 py-2 text-left focus:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                isDisabled ? "cursor-not-allowed opacity-60" : "",
                classNames?.trigger,
                className,
              )}
              disabled={isDisabled}
              id={generatedId}
              type="button"
              onClick={() => setIsExpanded((open) => !open)}
              onPointerDown={(event) => {
                // The menu would open here already, also for a finger that
                // only wants to scroll the form.
                event.preventDefault();
              }}
            >
              <span
                className={cn(
                  "block min-w-0 flex-1 truncate",
                  textSizeClass(size),
                  selectedArray.length > 0
                    ? "text-foreground"
                    : "text-default-500",
                )}
                title={selectedArray.length > 0 ? selectedFullText : undefined}
              >
                {selectedText}
              </span>
              <ChevronDownIcon
                className={cn(
                  "h-4 w-4 flex-shrink-0 text-default-500 transition-transform",
                  isExpanded ? "rotate-180" : "rotate-0",
                )}
              />
            </button>
          </DropdownMenuTrigger>
          <DropdownMenuContent
            aria-multiselectable
            align="start"
            aria-labelledby={generatedId}
            className="w-(--radix-dropdown-menu-trigger-width) [scrollbar-width:thin]"
            collisionPadding={8}
            role="listbox"
            onPointerDownOutside={(event) => {
              // A click on the field closes the list by itself.
              if (triggerRef.current?.contains(event.target as Node)) {
                event.preventDefault();
              }
            }}
          >
            {options.length === 0 && (
              <div className="px-2 py-1 text-sm text-default-500">
                暂无可选项
              </div>
            )}
            {options.map((option) => (
              <DropdownMenuItem
                key={option.key}
                aria-selected={selected.has(option.key)}
                className="cursor-pointer data-[disabled]:text-default-400 data-[disabled]:opacity-100"
                disabled={disabled.has(option.key)}
                role="option"
                textValue={option.label}
                onSelect={(event) => {
                  event.preventDefault(); // more can be chosen
                  toggleOption(option.key);
                }}
              >
                <BaseCheckbox
                  aria-hidden
                  checked={selected.has(option.key)}
                  className="pointer-events-none"
                  disabled={disabled.has(option.key)}
                  tabIndex={-1}
                />
                <div className="min-w-0 flex-1">
                  {option.content ?? option.label}
                </div>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      ) : (
        <div className="relative w-full">
          <select
            aria-label={label ? undefined : ariaLabel}
            className={cn(
              "w-full appearance-none rounded-md border border-input bg-background py-2 pl-3 pr-9 text-foreground focus:outline-none focus-visible:ring-2 focus-visible:ring-ring dark:[color-scheme:dark]",
              sizeClass(size),
              classNames?.trigger,
              className,
            )}
            disabled={isDisabled}
            id={generatedId}
            required={isRequired}
            value={singleValue}
            onChange={handleChange}
            onClick={onClick}
          >
            {/* Native pickers list every option: the placeholder only stands
              in while nothing is chosen. */}
            {singleValue === "" && !options.some((o) => o.key === "") && (
              <option value="">{placeholder ?? "请选择"}</option>
            )}
            {options.map((option) => (
              <option
                key={option.key}
                className="bg-background text-foreground"
                disabled={disabled.has(option.key)}
                value={option.key}
              >
                {option.label}
              </option>
            ))}
          </select>
          <ChevronDownIcon className="pointer-events-none absolute right-3 top-1/2 h-4 w-4 -translate-y-1/2 text-default-400" />
        </div>
      )}
    </FieldContainer>
  );
}
