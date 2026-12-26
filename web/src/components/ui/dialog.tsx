import { X } from "lucide-react";
import { AlertDialog as Alert, Dialog as Primitive } from "radix-ui";
import type { ReactNode } from "react";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";
import { Button } from "./button";

const overlay =
  "fixed inset-0 z-50 bg-overlay backdrop-blur-[2px] data-[state=closed]:animate-fade-out data-[state=open]:animate-fade-in";
const panel =
  "fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] -translate-x-1/2 -translate-y-1/2 flex-col rounded-card border bg-card shadow-float outline-none data-[state=closed]:animate-pop-out data-[state=open]:animate-pop-in";

interface DialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  description: ReactNode;
  children: ReactNode;
  className?: string;
}

function CloseButton() {
  const { t } = useI18n();
  return (
    <Primitive.Close asChild>
      <Button variant="ghost" size="icon" aria-label={t.common.close} className="-mt-1 -mr-1.5">
        <X />
      </Button>
    </Primitive.Close>
  );
}

export function Dialog({ open, onOpenChange, title, description, children, className }: DialogProps) {
  return (
    <Primitive.Root open={open} onOpenChange={onOpenChange}>
      <Primitive.Portal>
        <Primitive.Overlay className={overlay} />
        <Primitive.Content className={cn(panel, "max-w-lg", className)}>
          <div className="flex items-start justify-between gap-4 px-5 pt-4.5 pb-3">
            <div>
              <Primitive.Title className="text-base font-semibold tracking-[-0.01em]">{title}</Primitive.Title>
              <Primitive.Description className="mt-0.5 text-xs text-muted-foreground">{description}</Primitive.Description>
            </div>
            <CloseButton />
          </div>
          {children}
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  );
}

interface SheetProps extends Omit<DialogProps, "description" | "className"> {
  description: string;
  header?: ReactNode;
}

export function Sheet({ open, onOpenChange, title, description, header, children }: SheetProps) {
  return (
    <Primitive.Root open={open} onOpenChange={onOpenChange}>
      <Primitive.Portal>
        <Primitive.Overlay className={overlay} />
        <Primitive.Content className="fixed inset-y-0 right-0 z-50 flex w-full max-w-[41rem] flex-col border-l bg-card shadow-float outline-none data-[state=closed]:animate-sheet-out data-[state=open]:animate-sheet-in">
          <div className="flex items-start justify-between gap-4 px-4 pt-4 pb-3 sm:px-5">
            <div className="min-w-0">
              <Primitive.Title className="text-lg leading-6 font-semibold tracking-[-0.015em] break-all">{title}</Primitive.Title>
              <Primitive.Description className="sr-only">{description}</Primitive.Description>
              {header}
            </div>
            <CloseButton />
          </div>
          {children}
        </Primitive.Content>
      </Primitive.Portal>
    </Primitive.Root>
  );
}

interface ConfirmProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: ReactNode;
  body: ReactNode;
  confirm: ReactNode;
  onConfirm: () => void;
  busy?: boolean;
  disabled?: boolean;
  children?: ReactNode;
}

/** Destructive confirmation. The caller closes it once the action settles. */
export function ConfirmDialog(props: ConfirmProps) {
  const { t } = useI18n();
  const { open, onOpenChange, title, body, confirm, onConfirm, busy, disabled, children } = props;
  return (
    <Alert.Root open={open} onOpenChange={onOpenChange}>
      <Alert.Portal>
        <Alert.Overlay className={overlay} />
        <Alert.Content className={cn(panel, "max-w-md gap-4 overflow-y-auto p-5")}>
          <div>
            <Alert.Title className="text-base font-semibold tracking-[-0.01em] break-words">{title}</Alert.Title>
            <Alert.Description className="mt-1.5 text-sm text-muted-foreground">{body}</Alert.Description>
          </div>
          {children}
          <div className="flex justify-end gap-2">
            <Alert.Cancel asChild>
              <Button variant="outline">{t.common.cancel}</Button>
            </Alert.Cancel>
            <Button variant="danger" onClick={onConfirm} busy={busy} disabled={disabled}>
              {confirm}
            </Button>
          </div>
        </Alert.Content>
      </Alert.Portal>
    </Alert.Root>
  );
}
