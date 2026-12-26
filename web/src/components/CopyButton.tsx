import { Check, Copy } from "lucide-react";
import { useEffect, useState } from "react";
import { Button } from "@/components/ui/button";
import { toast } from "@/components/ui/toast";
import { useI18n } from "@/i18n";

export function CopyButton({ text, label }: { text: string; label: string }) {
  const { t } = useI18n();
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (!copied) return;
    const timer = setTimeout(() => setCopied(false), 2000);
    return () => clearTimeout(timer);
  }, [copied]);

  async function copy() {
    try {
      // Undefined on plain-HTTP installs; the text stays selectable there.
      await navigator.clipboard.writeText(text);
      setCopied(true);
    } catch {
      toast.error(t.errors.unknown!);
    }
  }

  return (
    <Button variant="outline" size="icon" aria-label={copied ? t.common.copied : label} title={label} onClick={copy}>
      {copied ? <Check className="text-ok" /> : <Copy />}
    </Button>
  );
}
