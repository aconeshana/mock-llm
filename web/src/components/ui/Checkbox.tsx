import * as CheckboxPrimitive from "@radix-ui/react-checkbox";
import { Check } from "lucide-react";

interface ModernCheckboxProps {
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  ariaLabel?: string;
  id?: string;
  disabled?: boolean;
}

export function ModernCheckbox({
  checked,
  onCheckedChange,
  ariaLabel,
  id,
  disabled = false,
}: ModernCheckboxProps) {
  return (
    <CheckboxPrimitive.Root
      id={id}
      aria-label={ariaLabel}
      checked={checked}
      disabled={disabled}
      onCheckedChange={(state) => onCheckedChange(state === true)}
      className="ui-checkbox"
    >
      <CheckboxPrimitive.Indicator className="ui-checkbox-indicator">
        <Check size={11} strokeWidth={2.6} />
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}
