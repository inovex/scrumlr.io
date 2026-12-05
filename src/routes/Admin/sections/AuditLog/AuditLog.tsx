import {Navigate, Route, Routes} from "react-router";
import {AdminLiveRegionProvider} from "../../components/AdminLiveRegion";
import {AuditLogList} from "./AuditLogList";
import {AuditLogEntry} from "./AuditLogEntry";
import {AUDIT_LOG_PATH} from "./auditLogModel";
import "./AuditLog.scss";

/**
 * Audit log section: the filtered list of recorded changes (`/admin/audit`) and the page of one entry (`/admin/audit/:id`).
 * Read-only: entries can't be changed or deleted here. Both pages share the one live region of the section.
 */
export const AuditLog = () => (
  <AdminLiveRegionProvider>
    <Routes>
      <Route index element={<AuditLogList />} />
      <Route path=":id" element={<AuditLogEntry />} />
      <Route path="*" element={<Navigate to={AUDIT_LOG_PATH} replace />} />
    </Routes>
  </AdminLiveRegionProvider>
);
