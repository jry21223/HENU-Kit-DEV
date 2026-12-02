"use client";

import * as React from "react";
import { createPortal } from "react-dom";
import { cn } from "@/lib/cn";
import { useDialogPopoverHost } from "@/components/ui/dialog";
import {
  computePopoverPosition,
  filterSelectOptions,
  findBoundaryEnabledIndex,
  findNextEnabledIndex,
  type SelectOption,
} from "@/components/ui/select-utils";

export type { SelectOption };

export interface SelectProps {
  id?: string;
  name?: string;
  value: string;
  onValueChange: (value: string) => void;
  options: readonly SelectOption[];
  placeholder?: string;
  disabled?: boolean;
  searchable?: boolean;
  searchPlaceholder?: string;
  emptyMessage?: string;
  variant?: "boxed" | "underline";
  className?: string;
  triggerClassName?: string;
  popoverClassName?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
}

const GAP = 4;
const MARGIN = 8;

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 12 12"
      fill="none"
      className={cn(
        "pointer-events-none size-3 shrink-0 text-ink/70 transition-transform duration-150 motion-reduce:transition-none",
        open && "rotate-180"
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
  );
}

function CheckIcon() {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 12 12"
      fill="none"
      className="size-3 shrink-0"
    >
      <path
        d="M2 6.5L4.75 9.25L10 3.25"
        stroke="currentColor"
        strokeWidth="1.6"
        strokeLinecap="square"
        strokeLinejoin="miter"
      />
    </svg>
  );
}

export function Select({
  id,
  name,
  value,
  onValueChange,
  options,
  placeholder = "请选择",
  disabled = false,
  searchable = false,
  searchPlaceholder = "搜索选项…",
  emptyMessage = "无匹配选项",
  variant = "boxed",
  className,
  triggerClassName,
  popoverClassName,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
}: SelectProps) {
  const reactId = React.useId();
  const listboxId = `${reactId}-listbox`;
  const dialogHost = useDialogPopoverHost();

  const triggerRef = React.useRef<HTMLButtonElement>(null);
  const popoverRef = React.useRef<HTMLDivElement>(null);
  const searchInputRef = React.useRef<HTMLInputElement>(null);

  const [open, setOpen] = React.useState(false);
  const [query, setQuery] = React.useState("");
  const [highlightedIndex, setHighlightedIndex] = React.useState(-1);

  const filteredOptions = React.useMemo(
    () => (searchable ? filterSelectOptions(options, query) : [...options]),
    [options, query, searchable]
  );

  const selectedOption = React.useMemo(
    () => options.find((option) => option.value === value) ?? null,
    [options, value]
  );

  const effectiveHighlightedIndex = React.useMemo(() => {
    if (!open || filteredOptions.length === 0) return -1;
    if (
      highlightedIndex >= 0 &&
      highlightedIndex < filteredOptions.length &&
      !filteredOptions[highlightedIndex]?.disabled
    ) {
      return highlightedIndex;
    }
    const selectedIdx = filteredOptions.findIndex(
      (option) => option.value === value && !option.disabled
    );
    if (selectedIdx >= 0) return selectedIdx;
    return findBoundaryEnabledIndex(filteredOptions, "first");
  }, [filteredOptions, highlightedIndex, open, value]);

  const positionPopover = React.useCallback(() => {
    const trigger = triggerRef.current;
    const popover = popoverRef.current;
    if (!trigger || !popover) return;

    const triggerRect = trigger.getBoundingClientRect();
    const hostRect = dialogHost ? dialogHost.getBoundingClientRect() : null;
    const placement = computePopoverPosition({
      triggerRect,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
      hostRect,
      preferredMaxHeight: searchable ? 312 : 272,
      minWidth: searchable ? 216 : 148,
      maxWidth: Math.max(360, triggerRect.width),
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
  }, [dialogHost, searchable]);

  const closePopover = React.useCallback((returnFocus = false) => {
    setOpen(false);
    setQuery("");
    setHighlightedIndex(-1);
    if (returnFocus) {
      requestAnimationFrame(() => {
        triggerRef.current?.focus();
      });
    }
  }, []);

  const openPopover = React.useCallback(
    (initialDirection?: 1 | -1) => {
      if (disabled) return;
      setQuery("");
      if (initialDirection) {
        const currentSelected = options.findIndex((opt) => opt.value === value);
        setHighlightedIndex(
          currentSelected >= 0
            ? currentSelected
            : findBoundaryEnabledIndex(options, initialDirection === 1 ? "first" : "last")
        );
      } else {
        setHighlightedIndex(-1);
      }
      setOpen(true);
    },
    [disabled, options, value]
  );

  const commitValue = React.useCallback(
    (nextValue: string) => {
      onValueChange(nextValue);
      closePopover(true);
    },
    [closePopover, onValueChange]
  );

  React.useLayoutEffect(() => {
    if (!open) return;
    positionPopover();
  }, [open, filteredOptions.length, positionPopover]);

  React.useEffect(() => {
    if (!open) return;

    if (searchable) {
      const frame = requestAnimationFrame(() => {
        searchInputRef.current?.focus({ preventScroll: true });
      });
      return () => cancelAnimationFrame(frame);
    }
  }, [open, searchable]);

  React.useEffect(() => {
    if (!open) return;

    const handlePointerDown = (event: PointerEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (triggerRef.current?.contains(target)) return;
      if (popoverRef.current?.contains(target)) return;
      closePopover(false);
    };

    const handleKeyDownCapture = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        closePopover(true);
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
    if (!open || effectiveHighlightedIndex < 0) return;
    const optionEl = document.getElementById(`${listboxId}-opt-${effectiveHighlightedIndex}`);
    optionEl?.scrollIntoView?.({ block: "nearest" });
  }, [effectiveHighlightedIndex, listboxId, open]);

  const handleNavigationKeyDown = (event: React.KeyboardEvent<HTMLElement>) => {
    if (disabled) return;

    if (!open) {
      if (
        event.key === "Enter" ||
        event.key === " " ||
        event.key === "ArrowDown" ||
        event.key === "ArrowUp"
      ) {
        event.preventDefault();
        openPopover(event.key === "ArrowUp" ? -1 : 1);
      }
      return;
    }

    switch (event.key) {
      case "ArrowDown": {
        event.preventDefault();
        setHighlightedIndex(
          findNextEnabledIndex(filteredOptions, effectiveHighlightedIndex, 1)
        );
        break;
      }
      case "ArrowUp": {
        event.preventDefault();
        setHighlightedIndex(
          findNextEnabledIndex(filteredOptions, effectiveHighlightedIndex, -1)
        );
        break;
      }
      case "Home": {
        if (!searchable || event.currentTarget === triggerRef.current) {
          event.preventDefault();
          setHighlightedIndex(findBoundaryEnabledIndex(filteredOptions, "first"));
        }
        break;
      }
      case "End": {
        if (!searchable || event.currentTarget === triggerRef.current) {
          event.preventDefault();
          setHighlightedIndex(findBoundaryEnabledIndex(filteredOptions, "last"));
        }
        break;
      }
      case "Enter": {
        event.preventDefault();
        const activeOption = filteredOptions[effectiveHighlightedIndex];
        if (activeOption && !activeOption.disabled) {
          commitValue(activeOption.value);
        }
        break;
      }
      case " ": {
        if (event.currentTarget === triggerRef.current) {
          event.preventDefault();
          const activeOption = filteredOptions[effectiveHighlightedIndex];
          if (activeOption && !activeOption.disabled) {
            commitValue(activeOption.value);
          }
        }
        break;
      }
      case "Tab": {
        closePopover(false);
        break;
      }
      case "Escape": {
        event.preventDefault();
        event.stopPropagation();
        closePopover(true);
        break;
      }
    }
  };

  const portalTarget =
    dialogHost ?? (typeof document !== "undefined" ? document.body : null);

  const activeDescendantId =
    open && effectiveHighlightedIndex >= 0
      ? `${listboxId}-opt-${effectiveHighlightedIndex}`
      : undefined;

  return (
    <span className={cn("relative inline-flex w-full items-center", className)}>
      {name ? <input type="hidden" name={name} value={value} /> : null}
      <button
        ref={triggerRef}
        id={id}
        type="button"
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listboxId : undefined}
        aria-activedescendant={activeDescendantId}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={ariaDescribedBy}
        data-value={value}
        disabled={disabled}
        onClick={() => {
          if (open) {
            closePopover(false);
          } else {
            openPopover();
          }
        }}
        onKeyDown={handleNavigationKeyDown}
        className={cn(
          "inline-flex min-h-11 min-w-11 w-full appearance-none items-center justify-between gap-2 rounded-none text-left font-mono text-sm text-ink outline-none transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-focus-ring disabled:cursor-not-allowed disabled:opacity-50",
          variant === "underline"
            ? "border-b border-ink/30 bg-paper py-2 pr-1 hover:border-ink focus:border-ink"
            : "border border-ink/30 bg-paper-raised px-3 py-2 hover:border-ink focus:border-ink",
          open && "border-ink",
          triggerClassName
        )}
      >
        <span className={cn("min-w-0 flex-1 truncate", !selectedOption && "text-ink/60")}>
          {selectedOption ? selectedOption.label : placeholder}
        </span>
        <ChevronIcon open={open} />
      </button>

      {open && portalTarget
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
              {searchable ? (
                <div className="shrink-0 border-b border-line bg-paper-raised px-2.5">
                  <div className="flex items-center gap-2">
                    <svg
                      aria-hidden="true"
                      viewBox="0 0 14 14"
                      fill="none"
                      className="size-3.5 shrink-0 text-ink/55"
                    >
                      <circle cx="6" cy="6" r="4.25" stroke="currentColor" strokeWidth="1.4" />
                      <path
                        d="M9.25 9.25L12.5 12.5"
                        stroke="currentColor"
                        strokeWidth="1.4"
                        strokeLinecap="square"
                      />
                    </svg>
                    <input
                      ref={searchInputRef}
                      type="search"
                      aria-label={searchPlaceholder}
                      placeholder={searchPlaceholder}
                      value={query}
                      onChange={(event) => {
                        setQuery(event.target.value);
                        setHighlightedIndex(0);
                      }}
                      onKeyDown={handleNavigationKeyDown}
                      className="min-h-11 w-full bg-transparent py-2 font-mono text-base text-ink outline-none placeholder:text-ink/55 md:text-sm"
                    />
                  </div>
                </div>
              ) : null}

              <div
                id={listboxId}
                role="listbox"
                aria-label={ariaLabel ?? placeholder}
                className="min-h-0 flex-1 overflow-y-auto py-1"
              >
                {filteredOptions.length === 0 ? (
                  <p
                    role="status"
                    className="px-3 py-4 text-center font-mono text-xs text-ink/60"
                  >
                    {emptyMessage}
                  </p>
                ) : (
                  filteredOptions.map((option, index) => {
                    const isSelected = option.value === value;
                    const isHighlighted = index === effectiveHighlightedIndex;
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
                          if (!option.disabled) commitValue(option.value);
                        }}
                        className={cn(
                          "flex min-h-11 w-full items-center justify-between gap-2 px-3 py-2 text-left font-mono text-xs transition-colors sm:text-sm",
                          option.disabled && "cursor-not-allowed opacity-45",
                          isSelected
                            ? "bg-ink text-paper"
                            : isHighlighted
                              ? "bg-ink/7 text-ink"
                              : "text-ink hover:bg-ink/6"
                        )}
                      >
                        <span className="flex min-w-0 flex-1 items-center gap-2">
                          <span className="inline-flex size-3 shrink-0 items-center justify-center">
                            {isSelected ? <CheckIcon /> : null}
                          </span>
                          <span className="truncate">{option.label}</span>
                        </span>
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
                  })
                )}
              </div>
            </div>,
            portalTarget
          )
        : null}
    </span>
  );
}
