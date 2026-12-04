import {SettingsButton} from "components/SettingsDialog/Components/SettingsButton";
import {Toggle} from "components/Toggle";
import {ValidationError} from "components/ValidationError";

type AdminSwitchProps = {
  id: string;
  label: string;
  hint?: string;
  // value confirmed by the server
  checked: boolean;
  // a change is being saved; further clicks are ignored
  pending: boolean;
  // the setting has no effect at the moment; it stays focusable but cannot be changed
  inactive?: boolean;
  error?: string;
  // id of a text elsewhere that explains the switch, e.g. why it is inactive
  describedById?: string;
  onToggle: (value: boolean) => void;
};

/**
 * A setting switch that saves pessimistically: it shows the confirmed value until the server answered.
 * Unavailable switches are marked with `aria-disabled` instead of `disabled`, so they stay focusable.
 */
export const AdminSwitch = ({id, label, hint, checked, pending, inactive = false, error, describedById, onToggle}: AdminSwitchProps) => {
  const locked = pending || inactive;
  const hintId = hint ? `${id}-hint` : undefined;
  const errorId = error ? `${id}-error` : undefined;
  const describedBy = [describedById, hintId, errorId].filter(Boolean).join(" ") || undefined;

  return (
    <div>
      <SettingsButton
        id={id}
        label={label}
        role="switch"
        aria-checked={checked}
        aria-busy={pending || undefined}
        aria-disabled={locked || undefined}
        aria-describedby={describedBy}
        onClick={() => {
          if (!locked) onToggle(!checked);
        }}
      >
        <Toggle active={checked} disabled={locked} />
      </SettingsButton>
      {hint && (
        <p id={hintId} className="admin-section__option-hint">
          {hint}
        </p>
      )}
      {error && (
        <span id={errorId} className="admin-section__error">
          <ValidationError>{error}</ValidationError>
        </span>
      )}
    </div>
  );
};
