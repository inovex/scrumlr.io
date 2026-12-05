import {ReactNode} from "react";

/** One row of a description list of an audit log entry: label and value. */
export const AuditField = ({label, children}: {label: string; children: ReactNode}) => (
  <div className="admin-audit-entry__field">
    <dt className="admin-audit-entry__label">{label}</dt>
    <dd className="admin-audit-entry__value">{children}</dd>
  </div>
);
