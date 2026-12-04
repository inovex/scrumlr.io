import {ReactElement, useEffect, useRef, useState} from "react";
import classNames from "classnames";
import {useTranslation} from "react-i18next";
import {Toggle} from "components/Toggle";
import {CheckDoneIcon, LockClosedIcon, WarningIcon} from "components/Icon";
import {useAdminAnnounce} from "./AdminLiveRegion";
import "./AdminSettingRow.scss";

export type AdminSettingRowProps = {
  id: string;
  label: string;
  description?: string;
  // value confirmed by the server
  checked: boolean;
  // a change is being saved
  pending: boolean;
  // translated message of the last failed save
  error?: string;
  // the value can't be changed here at the moment; the switch stays focusable and explains why
  lockedReason?: string;
  // id of a visible text elsewhere (e.g. above a group of rows) that already shows the locked reason; the row then only references it
  lockedReasonId?: string;
  onToggle: (value: boolean) => void;
};

// how long "Saved" stays visible after a successful save
const SAVED_VISIBLE_MS = 2000;

// labels are escaped by React
const UNESCAPED = {interpolation: {escapeValue: false}};

/**
 * A setting with a label (and description) on the left and a switch on the right, saved pessimistically:
 * the switch shows the value confirmed by the server, "Saving …" while a change is in flight and "Saved" afterwards.
 * Errors are shown inline with a way to repeat the change; results are announced in the live region of the page.
 */
export const AdminSettingRow = ({id, label, description, checked, pending, error, lockedReason, lockedReasonId, onToggle}: AdminSettingRowProps): ReactElement => {
  const {t} = useTranslation();
  const announce = useAdminAnnounce();
  const [saved, setSaved] = useState(false);
  const wasPending = useRef(pending);
  // the value of the last requested change, repeated by "Try again"
  const lastRequested = useRef<boolean | null>(null);

  const locked = !!lockedReason;
  const labelId = `${id}-label`;
  const descriptionId = description ? `${id}-description` : undefined;
  const ownReasonId = locked && !lockedReasonId ? `${id}-locked-reason` : undefined;
  const reasonId = locked ? (lockedReasonId ?? ownReasonId) : undefined;
  const errorId = error && !pending ? `${id}-error` : undefined;
  const describedBy = [descriptionId, reasonId, errorId].filter(Boolean).join(" ") || undefined;

  useEffect(() => {
    if (pending) {
      setSaved(false);
    } else if (wasPending.current) {
      if (error) {
        announce(t("Admin.Status.failed", {label, error, ...UNESCAPED}));
      } else {
        setSaved(true);
        announce(t(checked ? "Admin.Status.savedOn" : "Admin.Status.savedOff", {label, ...UNESCAPED}));
      }
    }
    wasPending.current = pending;
  }, [pending, error, checked, label, announce, t]);

  useEffect(() => {
    if (!saved) return undefined;
    const timeout = setTimeout(() => setSaved(false), SAVED_VISIBLE_MS);
    return () => clearTimeout(timeout);
  }, [saved]);

  const requestChange = (value: boolean) => {
    lastRequested.current = value;
    onToggle(value);
  };

  const renderStatus = () => {
    if (pending) {
      return (
        <span className="admin-setting-row__status">
          <span className="admin-setting-row__spinner" aria-hidden />
          {t("Admin.Status.saving")}
        </span>
      );
    }
    if (saved && !error) {
      return (
        <span className="admin-setting-row__status admin-setting-row__status--saved">
          <CheckDoneIcon className="admin-setting-row__status-icon" aria-hidden />
          {t("Admin.Status.saved")}
        </span>
      );
    }
    return null;
  };

  return (
    <div className={classNames("admin-setting-row", {"admin-setting-row--locked": locked})}>
      <div className="admin-setting-row__text">
        <span id={labelId} className="admin-setting-row__label">
          {label}
        </span>
        {description && (
          <p id={descriptionId} className="admin-setting-row__description">
            {description}
          </p>
        )}
        {ownReasonId && (
          <p id={ownReasonId} className="admin-setting-row__locked-reason">
            <LockClosedIcon className="admin-setting-row__inline-icon" aria-hidden />
            {lockedReason}
          </p>
        )}
        {errorId && (
          <div className="admin-setting-row__error">
            <p id={errorId} className="admin-setting-row__error-text">
              <WarningIcon className="admin-setting-row__inline-icon" aria-hidden />
              {error}
            </p>
            <button type="button" className="admin-setting-row__retry" onClick={() => requestChange(lastRequested.current ?? !checked)}>
              {t("Admin.Error.retry")}
            </button>
          </div>
        )}
      </div>
      <div className="admin-setting-row__control">
        {renderStatus()}
        {locked && <LockClosedIcon className="admin-setting-row__lock" aria-hidden />}
        <button
          id={id}
          type="button"
          role="switch"
          className="admin-setting-row__switch"
          aria-checked={checked}
          aria-labelledby={labelId}
          aria-describedby={describedBy}
          aria-busy={pending || undefined}
          aria-disabled={locked || undefined}
          onClick={() => {
            if (!locked && !pending) requestChange(!checked);
          }}
        >
          <Toggle active={checked} disabled={locked} />
        </button>
      </div>
    </div>
  );
};
