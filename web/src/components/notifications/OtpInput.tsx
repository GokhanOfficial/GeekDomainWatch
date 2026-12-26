import { useRef, type ClipboardEvent, type KeyboardEvent } from "react";
import { useI18n } from "@/i18n";
import { cn } from "@/lib/utils";

export const OTP_LENGTH = 6;

interface Props {
  /** Digits typed so far; a space marks an empty box. */
  value: string;
  onChange: (value: string) => void;
  onComplete: (code: string) => void;
  invalid?: boolean;
  disabled?: boolean;
}

export function OtpInput({ value, onChange, onComplete, invalid, disabled }: Props) {
  const { t } = useI18n();
  const boxes = useRef<Array<HTMLInputElement | null>>([]);
  const digits = value.padEnd(OTP_LENGTH, " ").split("");

  function fill(from: number, text: string) {
    const typed = text.replace(/\D/g, "").slice(0, OTP_LENGTH - from);
    if (!typed) return;
    const next = [...digits];
    [...typed].forEach((digit, offset) => {
      next[from + offset] = digit;
    });
    const code = next.join("");
    onChange(code);
    boxes.current[Math.min(from + typed.length, OTP_LENGTH - 1)]?.focus();
    if (/^\d{6}$/.test(code)) onComplete(code);
  }

  function handleKey(index: number, event: KeyboardEvent) {
    if (event.key === "ArrowLeft") boxes.current[index - 1]?.focus();
    if (event.key === "ArrowRight") boxes.current[index + 1]?.focus();
    if (event.key !== "Backspace") return;
    event.preventDefault();
    const target = digits[index] === " " ? index - 1 : index;
    if (target < 0) return;
    const next = [...digits];
    next[target] = " ";
    onChange(next.join(""));
    boxes.current[target]?.focus();
  }

  function handlePaste(event: ClipboardEvent) {
    event.preventDefault();
    fill(0, event.clipboardData.getData("text"));
  }

  return (
    <div role="group" aria-label={t.mail.code} className="flex gap-1.5">
      {digits.map((digit, index) => (
        <input
          key={index}
          ref={(node) => {
            boxes.current[index] = node;
          }}
          value={digit.trim()}
          disabled={disabled}
          inputMode="numeric"
          autoComplete={index === 0 ? "one-time-code" : "off"}
          aria-label={t.mail.digit(index + 1)}
          aria-invalid={invalid || undefined}
          onFocus={(event) => event.target.select()}
          // Phones autofill the whole code into the first box, so accept several digits.
          onChange={(event) => fill(index, event.target.value.replace(digit, "") || event.target.value)}
          onKeyDown={(event) => handleKey(index, event)}
          onPaste={handlePaste}
          className={cn(
            "h-10.5 w-9 rounded-md border border-border-strong bg-card text-center font-mono text-base font-semibold outline-none focus-visible:border-brand focus-visible:ring-3 focus-visible:ring-ring disabled:opacity-60",
            index === 3 && "ml-2",
            invalid && "border-crit",
          )}
        />
      ))}
    </div>
  );
}
