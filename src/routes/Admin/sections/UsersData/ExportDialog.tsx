import {FormEvent, useRef, useState} from "react";
import {useTranslation} from "react-i18next";
import classNames from "classnames";
import {AdminUsersAPI} from "api/adminUsers";
import {AdminUserDetail, UserExport} from "types/adminUsers";
import {getColorClassName} from "constants/colors";
import {Portal} from "components/Portal";
import {useAdminAnnounce} from "../../components/AdminLiveRegion";
import {ADMIN_ACCENT_COLOR} from "../../sections";
import {TicketRefField} from "./TicketRefField";
import {errorCodeOf, isTicketRefTooLong, normalizeTicketRef} from "./usersDataModel";

const ID = "admin-user-export";

// saves the file with the name given by the server
const download = ({blob, fileName}: UserExport) => {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  link.style.display = "none";
  document.body.appendChild(link);
  link.click();
  link.remove();
  // after the download has started
  setTimeout(() => URL.revokeObjectURL(url), 0);
};

type ExportDialogProps = {user: AdminUserDetail; onClose: () => void};

/**
 * Dialog to export the data of a person as JSON file: what the file contains, how to pass it on and an optional
 * ticket reference. Errors are shown in the dialog, which stays open.
 */
export const ExportDialog = ({user, onClose}: ExportDialogProps) => {
  const {t} = useTranslation();
  const announce = useAdminAnnounce();
  const [ticketRef, setTicketRef] = useState("");
  const [error, setError] = useState<{field?: string; form?: string}>({});
  const [busy, setBusy] = useState(false);
  // guards against a second export before the state is updated, e.g. on a double click
  const busyRef = useRef(false);

  const onSubmit = (event: FormEvent) => {
    event.preventDefault();
    if (busyRef.current) return;
    if (isTicketRefTooLong(ticketRef)) {
      setError({field: t("Admin.UsersData.ticketRefTooLong")});
      return;
    }
    busyRef.current = true;
    setBusy(true);
    setError({});
    AdminUsersAPI.exportUser(user.id, normalizeTicketRef(ticketRef))
      .then((file) => {
        download(file);
        announce(t("Admin.UsersData.Export.downloaded"));
        onClose();
      })
      .catch((exportError: unknown) => {
        if (errorCodeOf(exportError) === "INVALID_TICKET_REF") {
          setError({field: t("Admin.UsersData.ticketRefTooLong")});
        } else {
          setError({form: t("Admin.UsersData.Export.failed")});
        }
      })
      .finally(() => {
        busyRef.current = false;
        setBusy(false);
      });
  };

  return (
    <Portal onClose={onClose} align="center" backdrop="blur">
      <div role="dialog" aria-modal="true" aria-labelledby={`${ID}-title`} className="admin-users-dialog">
        <form className="admin-users-dialog__form" onSubmit={onSubmit} noValidate>
          <h2 id={`${ID}-title`} className="admin-users-dialog__title">
            {t("Admin.UsersData.Export.title", {name: user.name})}
          </h2>
          <p className="admin-users-dialog__text">{t("Admin.UsersData.Export.contents")}</p>
          <ul className="admin-users-dialog__list">
            <li>{t("Admin.UsersData.Export.profile")}</li>
            <li>{t("Admin.UsersData.Export.notes")}</li>
            <li>{t("Admin.UsersData.Export.votes")}</li>
            <li>{t("Admin.UsersData.Export.reactions")}</li>
            <li>{t("Admin.UsersData.Export.templates")}</li>
            <li>{t("Admin.UsersData.Export.boards")}</li>
          </ul>
          <p className="admin-users-dialog__text admin-users-dialog__text--strong">{t("Admin.UsersData.Export.secureChannel")}</p>
          <p className="admin-users-dialog__text admin-users-dialog__text--muted">{t("Admin.UsersData.Export.audit")}</p>
          <TicketRefField id={`${ID}-ticket`} value={ticketRef} onChange={setTicketRef} error={error.field} />
          {error.form && (
            <p className="admin-users__field-error" role="alert">
              {error.form}
            </p>
          )}
          <div className="admin-users-dialog__buttons">
            <button type="button" className={classNames("button", "button--secondary", getColorClassName(ADMIN_ACCENT_COLOR))} onClick={onClose}>
              {t("Admin.UsersData.cancel")}
            </button>
            <button type="submit" className={classNames("button", "button--primary", getColorClassName(ADMIN_ACCENT_COLOR))} aria-busy={busy || undefined}>
              {t("Admin.UsersData.Export.download")}
            </button>
          </div>
        </form>
      </div>
    </Portal>
  );
};
