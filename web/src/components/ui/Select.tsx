import * as SelectPrimitive from "@radix-ui/react-select";
import { Check, ChevronDown } from "lucide-react";

export interface SelectOption {
  value: string;
  label: string;
  count?: number;
  hint?: string;
}

interface ModernSelectProps {
  value: string;
  onValueChange: (value: string) => void;
  options: SelectOption[];
  placeholder?: string;
  ariaLabel: string;
  size?: "sm" | "md";
  disabled?: boolean;
  className?: string;
}

const EMPTY_SENTINEL = "__all__";

export function ModernSelect({
  value,
  onValueChange,
  options,
  placeholder = "请选择",
  ariaLabel,
  size = "md",
  disabled = false,
  className = "",
}: ModernSelectProps) {
  const internalValue = value === "" ? EMPTY_SENTINEL : value;

  function handleChange(next: string) {
    onValueChange(next === EMPTY_SENTINEL ? "" : next);
  }

  return (
    <SelectPrimitive.Root
      value={internalValue}
      onValueChange={handleChange}
      disabled={disabled}
    >
      <SelectPrimitive.Trigger
        aria-label={ariaLabel}
        className={`ui-select-trigger ${size === "sm" ? "ui-select-sm" : ""} ${className}`}
      >
        <span className="ui-select-value-wrap">
          <SelectPrimitive.Value placeholder={placeholder} />
        </span>
        <SelectPrimitive.Icon className="ui-select-icon">
          <ChevronDown size={14} strokeWidth={1.75} />
        </SelectPrimitive.Icon>
      </SelectPrimitive.Trigger>

      <SelectPrimitive.Portal>
        <SelectPrimitive.Content
          className="ui-select-content"
          position="popper"
          sideOffset={4}
          align="start"
        >
          <SelectPrimitive.Viewport className="ui-select-viewport">
            {options.map((opt) => {
              const itemVal = opt.value === "" ? EMPTY_SENTINEL : opt.value;
              return (
                <SelectPrimitive.Item
                  key={itemVal}
                  value={itemVal}
                  className="ui-select-item"
                >
                  <SelectPrimitive.ItemIndicator className="ui-select-indicator">
                    <Check size={13} strokeWidth={2.2} />
                  </SelectPrimitive.ItemIndicator>
                  <span className="ui-select-item-body">
                    <SelectPrimitive.ItemText>{opt.label}</SelectPrimitive.ItemText>
                    {opt.hint && <span className="ui-select-item-hint">{opt.hint}</span>}
                  </span>
                  {opt.count !== undefined && (
                    <span className="ui-select-item-count tabular">{opt.count}</span>
                  )}
                </SelectPrimitive.Item>
              );
            })}
          </SelectPrimitive.Viewport>
        </SelectPrimitive.Content>
      </SelectPrimitive.Portal>
    </SelectPrimitive.Root>
  );
}
