import {AuditEntryDetail, AuditLogPage, AuditLogQuery} from "types/adminAudit";
import {toApiError} from "./apiError";
import {buildUrl} from "./index";

type QueryParameter = {key: string; value: string | number | undefined};

const get = async <T>(path: string, message: string, query: QueryParameter[] = []): Promise<T> => {
  const response = await fetch(buildUrl(path, query), {method: "GET", credentials: "include"});
  if (response.status !== 200) {
    throw await toApiError(response, message);
  }
  return (await response.json()) as T;
};

// unset filters and an empty list of actions are left out of the query
const toQueryParameters = ({actions, actorId, targetId, outcome, from, to, cursor, limit}: AuditLogQuery): QueryParameter[] =>
  [
    {key: "action", value: actions && actions.length > 0 ? actions.join(",") : undefined},
    {key: "actorId", value: actorId},
    {key: "targetId", value: targetId},
    {key: "outcome", value: outcome},
    {key: "from", value: from},
    {key: "to", value: to},
    {key: "cursor", value: cursor},
    {key: "limit", value: limit},
  ].filter((parameter) => parameter.value !== undefined && parameter.value !== "");

// All functions throw an `ApiError` (see ./apiError) with `status` and the server's `code` on failure.
export const AdminAuditAPI = {
  /** GET /admin/audit-log with the filters and the page as query */
  getAuditLog: (query: AuditLogQuery = {}): Promise<AuditLogPage> => get("./admin/audit-log", "unable to load audit log", toQueryParameters(query)),

  /** GET /admin/audit-log/{id} */
  getAuditEntry: (id: string): Promise<AuditEntryDetail> => get(`./admin/audit-log/${encodeURIComponent(id)}`, "unable to load audit log entry"),
};
