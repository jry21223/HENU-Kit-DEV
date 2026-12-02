"use client";

import * as React from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/cn";
import { useDialogPopoverHost } from "@/components/ui/dialog";
import { Select, type SelectOption, type SelectProps } from "@/components/ui/select";
import {
  computePopoverPosition,
  filterSelectOptions,
  findBoundaryEnabledIndex,
  findNextEnabledIndex,
  hasExactOptionMatch,
} from "@/components/ui/select-utils";

export type { SelectOption };

export interface ComboboxProps extends Omit<SelectProps, "searchable"> {
  /**
   * When true, renders an editable paper-ink text input with filtered suggestion popover
   * so users can either pick an existing option or enter a brand-new value (replacing native datalist).
   */
  allowCustomValue?: boolean;
  customValuePrefix?: string;
}

const GAP = 4;
const MARGIN = 8;

function EditableCombobox({
  id,
  name,
  value,
  onValueChange,
  options,
  placeholder,
  disabled = false,
  emptyMessage = "无匹配选项",
  customValuePrefix = "使用新内容：",
  variant = "boxed",
  className,
  triggerClassName,
  popoverClassName,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
}: Omit<ComboboxProps, "allowCustomValue" | "searchPlaceholder">) {
  const reactId = React.useId();
  const listboxId = `${reactId}-listbox`;
  const dialogHost = useDialogPopoverHost();

  const inputRef = React.useRef<HTMLInputElement>(null);
  const popoverRef = React.useRef<HTMLDivElement>(null);

  const [open, setOpen] = React.useState(false);
  const [highlightedIndex, setHighlightedIndex] = React.useState(-1);

  const filteredOptions = React.useMemo(
    () => filterSelectOptions(options, value),
    [options, value]
  );

  const trimmedValue = value.trim();
  const showCustomPrompt =
    trimmedValue.length > 0 && !hasExactOptionMatch(options, trimmedValue);

  const positionPopover = React.useCallback(() => {
    const input = inputRef.current;
    const popover = popoverRef.current;
    if (!input || !popover) return;

    const triggerRect = input.getBoundingClientRect();
    const hostRect = dialogHost ? dialogHost.getBoundingClientRect() : null;
    const placement = computePopoverPosition({
      triggerRect,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
      hostRect,
      preferredMaxHeight: 256,
      minWidth: Math.max(180, triggerRect.width),
      maxWidth: Math.max(320, triggerRect.width),
      gap: GAP,
      margin: MARGIN,
    });

    popover.style.width = `${placement.width}px`;
    popover.style.left = `${placement.left}px`;
    popover.style.maxHeight = `${placement.maxHeight}px`;

    if (placement.placement === "top") {
      const measuredHeight = Math.min(
        popover.scrollHeight || placement.maxHeight,
        placement.maxHeight
      );
      const offsetY = hostRect ? hostRect.top : 0;
      const topViewport = Math.max(MARGIN, triggerRect.top - GAP - measuredHeight);
      popover.style.top = `${Math.round(topViewport - offsetY)}px`;
    } else {
      popover.style.top = `${placement.top}px`;
    }
    popover.style.visibility = "visible";
  }, [dialogHost]);

  const closePopover = React.useCallback(() => {
    setOpen(false);
    setHighlightedIndex(-1);
  }, []);

  React.useLayoutEffect(() => {
    if (!open) return;
    positionPopover();
  }, [open, filteredOptions.length, showCustomPrompt, positionPopover]);

  React.useEffect(() => {
    if (!open) return;

    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (inputRef.current?.contains(target)) return;
      if (popoverRef.current?.contains(target)) return;
      closePopover();
    };

    const handleKeyDownCapture = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        closePopover();
      }
    };

    const handleViewportChange = (event: Event) => {
      if (
        event.type === "scroll" &&
        event.target instanceof Node &&
        popoverRef.current?.contains(event.target)
      ) {
        return;
      }
      positionPopover();
    };

    document.addEventListener("pointerdown", handlePointerDown, true);
    window.addEventListener("keydown", handleKeyDownCapture, true);
    window.addEventListener("resize", handleViewportChange);
    window.addEventListener("scroll", handleViewportChange, true);

    return () => {
      document.removeEventListener("pointerdown", handlePointerDown, true);
      window.removeEventListener("keydown", handleKeyDownCapture, true);
      window.removeEventListener("resize", handleViewportChange);
      window.removeEventListener("scroll", handleViewportChange, true);
    };
  }, [closePopover, open, positionPopover]);

  React.useEffect(() => {
    if (!open || highlightedIndex < 0) return;
    const optionEl = document.getElementById(`${listboxId}-opt-${highlightedIndex}`);
    optionEl?.scrollIntoView?.({ block: "nearest" });
  }, [highlightedIndex, listboxId, open]);

  const selectOption = (nextValue: string) => {
    onValueChange(nextValue);
    closePopover();
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (disabled) return;
    switch (event.key) {
      case "ArrowDown": {
        event.preventDefault();
        if (!open) {
          setOpen(true);
          setHighlightedIndex(findBoundaryEnabledIndex(filteredOptions, "first"));
        } else {
          setHighlightedIndex(findNextEnabledIndex(filteredOptions, highlightedIndex, 1));
        }
        break;
      }
      case "ArrowUp": {
        event.preventDefault();
        if (!open) {
          setOpen(true);
          setHighlightedIndex(findBoundaryEnabledIndex(filteredOptions, "last"));
        } else {
          setHighlightedIndex(findNextEnabledIndex(filteredOptions, highlightedIndex, -1));
        }
        break;
      }
      case "Enter": {
        if (!open) return;
        const activeOption =
          highlightedIndex >= 0 ? filteredOptions[highlightedIndex] : undefined;
        if (activeOption && !activeOption.disabled) {
          event.preventDefault();
          selectOption(activeOption.value);
        } else if (showCustomPrompt) {
          event.preventDefault();
          closePopover();
        }
        break;
      }
      case "Escape": {
        if (!open) return;
        event.preventDefault();
        event.stopPropagation();
        closePopover();
        break;
      }
      case "Tab": {
        if (open) closePopover();
        break;
      }
    }
  };

  const portalTarget =
    dialogHost ?? (typeof document !== "undefined" ? document.body : null);

  const shouldRenderPopover =
    open && !disabled && (options.length > 0 || showCustomPrompt);

  const activeDescendantId =
    shouldRenderPopover && highlightedIndex >= 0 && filteredOptions[highlightedIndex]
      ? `${listboxId}-opt-${highlightedIndex}`
      : undefined;

  return (
    <span className={cn("relative inline-flex w-full items-center", className)}>
      <input
        ref={inputRef}
        id={id}
        name={name}
        type="text"
        role="combobox"
        aria-autocomplete="list"
        aria-expanded={shouldRenderPopover}
        aria-controls={shouldRenderPopover ? listboxId : undefined}
        aria-activedescendant={activeDescendantId}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={ariaDescribedBy}
        autoComplete="off"
        value={value}
        disabled={disabled}
        placeholder={placeholder}
        onFocus={() => {
          if (!disabled) setOpen(true);
        }}
        onClick={() => {
          if (!disabled) setOpen(true);
        }}
        onChange={(event) => {
          onValueChange(event.target.value);
          setHighlightedIndex(-1);
          if (!disabled) setOpen(true);
        }}
        onKeyDown={handleKeyDown}
        className={cn(
          "min-h-11 min-w-11 w-full rounded-none text-sm text-ink outline-none transition-colors placeholder:text-ink/55 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50",
          variant === "underline"
            ? "border-b border-ink/30 bg-paper py-2 pr-8 hover:border-ink focus:border-ink"
            : "border border-line bg-paper pl-3 pr-9 py-2 hover:border-ink/60 focus:border-ink",
          shouldRenderPopover && "border-ink",
          triggerClassName
        )}
      />
      <svg
        aria-hidden="true"
        viewBox="0 0 12 12"
        fill="none"
        className={cn(
          "pointer-events-none absolute right-3 size-3 text-ink/60 transition-transform duration-150 motion-reduce:transition-none",
          shouldRenderPopover && "rotate-180"
        )}
      >
        <path
          d="M2.5 4.25L6 7.75L9.5 4.25"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinecap="square"
          strokeLinejoin="miter"
        />
      </svg>

      {shouldRenderPopover && portalTarget
        ? createPortal(
            <div
              ref={popoverRef}
              data-portal-select-popover="true"
              style={{ visibility: "hidden" }}
              className={cn(
                dialogHost ? "absolute" : "fixed",
                "pointer-events-auto z-60 flex flex-col overflow-hidden rounded-none border border-ink bg-paper text-ink shadow-lg",
                popoverClassName
              )}
            >
              <div
                id={listboxId}
                role="listbox"
                aria-label={ariaLabel ?? placeholder ?? "候选列表"}
                className="min-h-0 flex-1 overflow-y-auto py-1"
              >
                {filteredOptions.map((option, index) => {
                  const isSelected =
                    option.value.trim().toLowerCase() === trimmedValue.toLowerCase();
                  const isHighlighted = index === highlightedIndex;
                  return (
                    <button
                      key={option.value}
                      id={`${listboxId}-opt-${index}`}
                      type="button"
                      role="option"
                      aria-selected={isSelected}
                      disabled={option.disabled}
                      data-active={isHighlighted ? "true" : undefined}
                      onMouseDown={(event) => event.preventDefault()}
                      onMouseEnter={() => {
                        if (!option.disabled) setHighlightedIndex(index);
                      }}
                      onClick={() => {
                        if (!option.disabled) selectOption(option.value);
                      }}
                      className={cn(
                        "flex min-h-11 w-full items-center justify-between gap-2 px-3 py-2 text-left font-mono text-xs transition-colors sm:text-sm",
                        isSelected
                          ? "bg-ink text-paper"
                          : isHighlighted
                            ? "bg-ink/7 text-ink"
                            : "text-ink hover:bg-ink/6"
                      )}
                    >
                      <span className="truncate">{option.label}</span>
                      {option.badge !== undefined ? (
                        <span
                          className={cn(
                            "shrink-0 font-mono text-xs tabular-nums",
                            isSelected ? "text-paper/75" : "text-ink/55"
                          )}
                        >
                          {option.badge}
                        </span>
                      ) : null}
                    </button>
                  );
                })}

                {showCustomPrompt ? (
                  <button
                    type="button"
                    role="option"
                    aria-selected={false}
                    onMouseDown={(event) => event.preventDefault()}
                    onClick={() => selectOption(trimmedValue)}
                    className={cn(
                      "flex min-h-11 w-full items-center gap-2 border-t border-line px-3 py-2 text-left font-mono text-xs text-accent-text transition-colors hover:bg-ink/5",
                      filteredOptions.length === 0 && "border-t-0"
                    )}
                  >
                    <span className="truncate">
                      {customValuePrefix}「{trimmedValue}」
                    </span>
                  </button>
                ) : filteredOptions.length === 0 ? (
                  <p
                    role="status"
                    className="px-3 py-4 text-center font-mono text-xs text-ink/60"
                  >
                    {emptyMessage}
                  </p>
                ) : null}
              </div>
            </div>,
            portalTarget
          )
        : null}
    </span>
  );
}

export function Combobox({
  allowCustomValue = false,
  customValuePrefix,
  searchPlaceholder = "搜索选项…",
  ...props
}: ComboboxProps) {
  if (allowCustomValue) {
    return (
      <EditableCombobox
        customValuePrefix={customValuePrefix}
        {...props}
      />
    );
  }

  return (
    <Select
      searchable
      searchPlaceholder={searchPlaceholder}
      {...props}
    />
  );
}
