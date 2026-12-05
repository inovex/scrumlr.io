import type {DeletionPlan, DeletionReceipt} from "types/adminUsers";

/**
 * Error thrown by API functions when the server answers with an unexpected status.
 * `code` is the machine readable error code from the JSON body (`{"status", "error", "code"?}`), if present.
 * Some errors carry additional fields of the body: the current plan of an outdated deletion (409)
 * and the receipt of an earlier deletion (410).
 */
export class ApiError extends Error {
  readonly status: number;

  readonly code?: string;

  currentPlan?: DeletionPlan;

  receipt?: DeletionReceipt;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

/** Close code of a board or session request connection that the server closed because the account was deleted. */
export const ACCOUNT_DELETED_CLOSE_CODE = 4401;

/** Address of the homepage with the hint that the signed in account was deleted. */
export const ACCOUNT_DELETED_PATH = "/?accountDeleted=true";

/**
 * Leaves the current page for the homepage with the hint that the account was deleted.
 * A full page change drops the state of the signed in person; the server already removed the session cookie.
 * Does nothing when the hint is shown already (the homepage keeps the parameter until the signed in user was checked),
 * so loading the user there doesn't redirect in a loop and the page isn't loaded twice.
 *
 * Known limitations: only board and join request connections learn about the deletion right away; other pages notice it
 * with their next request. Unsaved input on the page is lost with the page change.
 */
export const leaveDeletedAccount = () => {
  const {pathname, search} = window.location;
  if (pathname === "/" && new URLSearchParams(search).get("accountDeleted") === "true") {
    return;
  }
  window.location.replace(ACCOUNT_DELETED_PATH);
};

const isObject = (value: unknown): value is Record<string, unknown> => !!value && typeof value === "object" && !Array.isArray(value);

/**
 * Creates an `ApiError` from a non-successful response.
 * Reads `code` and the additional fields `currentPlan`/`receipt` from the JSON body if available;
 * a missing or unparsable body results in an error without code.
 * A 401 with the code `USER_DELETED` means the signed in account was deleted: the person is sent to the homepage.
 *
 * @param response the failed response
 * @param message a description of the failed request
 */
export const toApiError = async (response: Response, message: string): Promise<ApiError> => {
  let body: Record<string, unknown> = {};
  try {
    const parsed = (await response.json()) as unknown;
    if (isObject(parsed)) {
      body = parsed;
    }
  } catch {
    // body is empty or not JSON: the error has no code
  }
  const code = typeof body.code === "string" ? body.code : undefined;
  const error = new ApiError(`${message}: request resulted in status ${response.status}`, response.status, code);
  if (isObject(body.currentPlan)) {
    error.currentPlan = body.currentPlan as DeletionPlan;
  }
  if (isObject(body.receipt)) {
    error.receipt = body.receipt as DeletionReceipt;
  }
  if (response.status === 401 && code === "USER_DELETED") {
    leaveDeletedAccount();
  }
  return error;
};
