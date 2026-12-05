import {useTranslation} from "react-i18next";

type TicketRefFieldProps = {
  id: string;
  value: string;
  onChange: (value: string) => void;
  // explanation of an invalid reference, e.g. a too long one
  error?: string;
};

/** Optional reference of the ticket of a request, which is written to the audit log and the receipt; never names. */
export const TicketRefField = ({id, value, onChange, error}: TicketRefFieldProps) => {
  const {t} = useTranslation();
  return (
    <div className="admin-users__field">
      <label htmlFor={id} className="admin-users__label">
        {t("Admin.UsersData.ticketRef")}
      </label>
      <input
        id={id}
        type="text"
        className="admin-users__input admin-users__input--short"
        value={value}
        onChange={(event) => onChange(event.target.value)}
        autoComplete="off"
        spellCheck={false}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error ${id}-hint` : `${id}-hint`}
      />
      <p id={`${id}-hint`} className="admin-users__hint">
        {t("Admin.UsersData.ticketRefHint")}
      </p>
      {error && (
        <p id={`${id}-error`} className="admin-users__field-error" role="alert">
          {error}
        </p>
      )}
    </div>
  );
};
