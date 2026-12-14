"use client";

import * as React from "react";
import * as DialogPrimitive from "@radix-ui/react-dialog";
import { cn } from "@/lib/cn";

const Dialog = DialogPrimitive.Root;
const DialogTrigger = DialogPrimitive.Trigger;
const DialogPortal = DialogPrimitive.Portal;
const DialogClose = DialogPrimitive.Close;

const DialogPopoverHostContext = React.createContext<HTMLDivElement | null>(null);

export function useDialogPopoverHost(): HTMLDivElement | null {
  return React.useContext(DialogPopoverHostContext);
}

const DialogOverlay = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Overlay>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Overlay>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Overlay
    ref={ref}
    className={cn(
      "fixed inset-0 z-50 bg-ink/55 backdrop-blur-[2px]",
      className
    )}
    {...props}
  />
));
DialogOverlay.displayName = DialogPrimitive.Overlay.displayName;

export interface DialogContentProps
  extends React.ComponentPropsWithoutRef<typeof DialogPrimitive.Content> {
  bodyClassName?: string;
}

const DialogContent = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Content>,
  DialogContentProps
>(({ className, bodyClassName, children, onEscapeKeyDown, ...props }, ref) => {
  const [popoverHost, setPopoverHost] = React.useState<HTMLDivElement | null>(null);

  return (
    <DialogPortal>
      <DialogOverlay />
      <DialogPrimitive.Content
        ref={ref}
        onEscapeKeyDown={(event) => {
          if (
            typeof document !== "undefined" &&
            document.querySelector('[data-portal-select-popover="true"]')
          ) {
            event.preventDefault();
            return;
          }
          onEscapeKeyDown?.(event);
        }}
        className={cn(
          "fixed top-1/2 left-1/2 z-50 flex max-h-[88vh] w-[min(92vw,34rem)] -translate-x-1/2 -translate-y-1/2 flex-col overflow-visible border border-ink bg-paper text-ink shadow-lg outline-none",
          className,
          "p-0 sm:p-0 md:p-0 lg:p-0"
        )}
        {...props}
      >
        <DialogPopoverHostContext.Provider value={popoverHost}>
          <div
            data-dialog-scroll-body="true"
            className={cn("relative min-h-0 flex-1 overflow-y-auto p-5 sm:p-6", bodyClassName)}
          >
            {children}
            <DialogPrimitive.Close
              aria-label="关闭窗口"
              className="absolute top-3 right-3 inline-flex size-11 items-center justify-center border border-transparent font-mono text-sm text-ink/60 transition-colors hover:border-ink/30 hover:text-ink focus-visible:outline-2 focus-visible:outline-focus-ring"
            >
              ✕
            </DialogPrimitive.Close>
          </div>
        </DialogPopoverHostContext.Provider>
        <div
          ref={setPopoverHost}
          className="pointer-events-none absolute inset-0 z-60 overflow-visible"
        />
      </DialogPrimitive.Content>
    </DialogPortal>
  );
});
DialogContent.displayName = DialogPrimitive.Content.displayName;

function DialogHeader({ className, ...props }: React.HTMLAttributes<HTMLDivElement>) {
  return <div className={cn("pr-10", className)} {...props} />;
}

const DialogTitle = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Title>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Title>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Title
    ref={ref}
    className={cn("font-display text-xl font-bold tracking-tight text-ink", className)}
    {...props}
  />
));
DialogTitle.displayName = DialogPrimitive.Title.displayName;

const DialogDescription = React.forwardRef<
  React.ComponentRef<typeof DialogPrimitive.Description>,
  React.ComponentPropsWithoutRef<typeof DialogPrimitive.Description>
>(({ className, ...props }, ref) => (
  <DialogPrimitive.Description
    ref={ref}
    className={cn("mt-1.5 text-sm leading-6 text-ink/65", className)}
    {...props}
  />
));
DialogDescription.displayName = DialogPrimitive.Description.displayName;

export {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
  DialogTrigger,
};
