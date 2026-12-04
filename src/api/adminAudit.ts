import {AuditEntryDetail, AuditLogPage, AuditLogQuery} from "types/adminAudit";

// All functions throw an `ApiError` (see ./apiError) with `status` and the server's `code` on failure.
export const AdminAuditAPI = {
  /** GET /admin/audit-log with the filters and the page as query */
  getAuditLog: (_query: AuditLogQuery = {}): Promise<AuditLogPage> => Promise.reject(new Error("not implemented")),

  /** GET /admin/audit-log/{id} */
  getAuditEntry: (_id: string): Promise<AuditEntryDetail> => Promise.reject(new Error("not implemented")),
};
