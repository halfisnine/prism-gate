import { useEffect, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import { X } from "lucide-react";

export function PageActions({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<HTMLElement | null>(null);
  useEffect(() => {
    setTarget(document.getElementById("page-actions"));
  }, []);
  return target ? createPortal(children, target) : null;
}

export function PageTitleMeta({ children }: { children: ReactNode }) {
  const [target, setTarget] = useState<HTMLElement | null>(null);
  useEffect(() => {
    setTarget(document.getElementById("page-title-meta"));
  }, []);
  return target ? createPortal(children, target) : null;
}
export function Modal({
  title,
  subtitle,
  heading,
  children,
  onClose,
  drawer = false,
  className = "",
  restoreFocus,
}: {
  title: string;
  subtitle?: ReactNode;
  heading?: ReactNode;
  children: ReactNode;
  onClose: () => void;
  drawer?: boolean;
  className?: string;
  restoreFocus?: HTMLElement | null;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current;
    const previous =
      restoreFocus ??
      (document.activeElement instanceof HTMLElement
        ? document.activeElement
        : null);
    dialog?.showModal();
    return () => {
      dialog?.close();
      queueMicrotask(() => {
        if (previous?.isConnected) previous.focus();
      });
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className={`management-dialog${drawer ? " management-drawer" : ""} ${className}`}
      aria-label={title}
      onClick={(e) => {
        if (e.target === e.currentTarget) {
          const rect = e.currentTarget.getBoundingClientRect();
          if (
            e.clientX < rect.left ||
            e.clientX > rect.right ||
            e.clientY < rect.top ||
            e.clientY > rect.bottom
          )
            onClose();
        }
      }}
      onCancel={(e) => {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }}
    >
      <div className="dialog-heading">
        <div>
          <h2>{heading ?? title}</h2>
          {subtitle && <p className="hint">{subtitle}</p>}
        </div>
        <button
          type="button"
          className="icon-button"
          aria-label="关闭弹窗"
          onClick={onClose}
        >
          <X size={18} />
        </button>
      </div>
      {children}
    </dialog>
  );
}
export const moneyFields = [
  "input_usd_per_million",
  "output_usd_per_million",
  "cache_read_usd_per_million",
  "cache_write_usd_per_million",
  "cache_write_1h_usd_per_million",
  "cache_write_12h_usd_per_million",
  "audio_input_usd_per_million",
  "audio_output_usd_per_million",
] as const;
export const requestField = "usd_per_request";
export const priceLabels: Record<string, string> = {
  input_usd_per_million: "输入",
  output_usd_per_million: "输出",
  cache_read_usd_per_million: "缓存读",
  cache_write_usd_per_million: "缓存写·普通",
  cache_write_1h_usd_per_million: "缓存写·1小时",
  cache_write_12h_usd_per_million: "缓存写·12小时",
  audio_input_usd_per_million: "音频输入",
  audio_output_usd_per_million: "音频输出",
  usd_per_request: "每次",
};
export function validMoney(value: string) {
  if (!/^(0|[1-9]\d*)(\.\d{1,9})?$/.test(value) || value.length > 20)
    return false;
  const [whole, fraction = ""] = value.split(".");
  return (
    BigInt(whole) * 1000000000n + BigInt(fraction.padEnd(9, "0")) <=
    9223372036854775807n
  );
}
export function checkMoney(values: Record<string, string | null | undefined>) {
  for (const v of Object.values(values))
    if (v !== null && v !== undefined && v !== "" && !validMoney(v))
      return "报价请填写非负十进制，最多9位小数，且不超过9223372036.854775807。";
  return "";
}
