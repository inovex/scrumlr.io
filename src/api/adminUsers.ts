import {AdminUserDetail, DeletionPlan, DeletionReceipt, PageRequest, UserBoardsPage, UserDeletionRequest, UserExport, UserSearchResult} from "types/adminUsers";
import {toApiError} from "./apiError";
import {buildUrl} from "./index";

type QueryParameter = {key: string; value: string | number | undefined};

const send = async (path: string, message: string, init: RequestInit = {}, query: QueryParameter[] = []): Promise<Response> => {
  const response = await fetch(buildUrl(path, query), {method: "GET", credentials: "include", ...init});
  if (response.status !== 200) {
    throw await toApiError(response, message);
  }
  return response;
};

const json = async <T>(path: string, message: string, init: RequestInit = {}, query: QueryParameter[] = []): Promise<T> =>
  (await (await send(path, message, init, query)).json()) as T;

// unset values are left out of the query
const present = (parameters: QueryParameter[]) => parameters.filter((parameter) => parameter.value !== undefined && parameter.value !== "");

const userPath = (id: string) => `./admin/users/${encodeURIComponent(id)}`;

// file name of `Content-Disposition: attachment; filename="…"` (or the RFC 5987 form `filename*=UTF-8''…`)
const fileNameOf = (contentDisposition: string | null): string | undefined => {
  if (!contentDisposition) return undefined;
  const encoded = /filename\*\s*=\s*(?:UTF-8'')?([^;]+)/i.exec(contentDisposition);
  if (encoded) {
    try {
      return decodeURIComponent(encoded[1].trim().replace(/^"|"$/g, ""));
    } catch {
      // not encoded correctly: use the plain file name
    }
  }
  const plain = /filename\s*=\s*("([^"]*)"|[^;]+)/i.exec(contentDisposition);
  const name = plain ? (plain[2] ?? plain[1]).trim() : undefined;
  return name || undefined;
};

// All functions throw an `ApiError` (see ./apiError) with `status`, the server's `code` and, for 409/410, `currentPlan`/`receipt` on failure.
export const AdminUsersAPI = {
  /** GET /admin/users?query=&accountType= */
  searchUsers: (query: string, accountType?: string): Promise<UserSearchResult> =>
    json(
      "./admin/users",
      "unable to search users",
      {},
      present([
        {key: "query", value: query},
        {key: "accountType", value: accountType},
      ])
    ),

  /** GET /admin/users/{id} */
  getUser: (id: string): Promise<AdminUserDetail> => json(userPath(id), "unable to load user"),

  /** GET /admin/users/{id}/boards?cursor=&limit= */
  getUserBoards: (id: string, page: PageRequest = {}): Promise<UserBoardsPage> =>
    json(
      `${userPath(id)}/boards`,
      "unable to load boards of user",
      {},
      present([
        {key: "cursor", value: page.cursor},
        {key: "limit", value: page.limit},
      ])
    ),

  /** GET /admin/users/{id}/export?ticketRef= as file with the name from the server */
  exportUser: async (id: string, ticketRef?: string): Promise<UserExport> => {
    const response = await send(`${userPath(id)}/export`, "unable to export user", {}, present([{key: "ticketRef", value: ticketRef?.trim()}]));
    const blob = await response.blob();
    return {blob, fileName: fileNameOf(response.headers.get("Content-Disposition")) ?? `scrumlr-user-${id}.json`};
  },

  /** POST /admin/users/{id}/deletion-preview with mode DELETE */
  getDeletionPreview: (id: string): Promise<DeletionPlan> =>
    json(`${userPath(id)}/deletion-preview`, "unable to load deletion preview", {method: "POST", body: JSON.stringify({mode: "DELETE"})}),

  /** DELETE /admin/users/{id} with mode DELETE */
  deleteUser: (id: string, {planVersion, boards, reasonCode, ticketRef}: UserDeletionRequest): Promise<DeletionReceipt> =>
    json(userPath(id), "unable to delete user", {
      method: "DELETE",
      body: JSON.stringify({mode: "DELETE", planVersion, boards, reasonCode, ...(ticketRef ? {ticketRef} : {})}),
    }),
};
