import {useTranslation} from "react-i18next";
import {formatLocal, formatUtc} from "./auditLogModel";

/**
 * Time of an entry in the time zone of the reader; the time in UTC is the tooltip
 * and is read by assistive technology, since a tooltip isn't reliably available there.
 */
export const AuditTime = ({iso}: {iso: string}) => {
  const {i18n} = useTranslation();
  const utc = formatUtc(iso);
  return (
    <time dateTime={iso} title={utc} className="admin-audit__time-value">
      <span>{formatLocal(iso, i18n.language)}</span>
      <span className="admin-visually-hidden"> ({utc})</span>
    </time>
  );
};
