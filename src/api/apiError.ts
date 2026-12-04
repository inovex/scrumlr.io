/**
 * Error thrown by API functions when the server answers with an unexpected status.
 * `code` is the machine readable error code from the JSON body (`{"status", "error", "code"?}`), if present.
 */
export class ApiError extends Error {
  readonly status: number;

  readonly code?: string;

  constructor(message: string, status: number, code?: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
  }
}

/**
 * Creates an `ApiError` from a non-successful response.
 * Reads `code` from the JSON body if available; a missing or unparsable body results in an error without code.
 *
 * @param response the failed response
 * @param message a description of the failed request
 */
export const toApiError = async (response: Response, message: string): Promise<ApiError> => {
  let code: string | undefined;
  try {
    const body = (await response.json()) as unknown;
    if (body && typeof body === "object" && "code" in body && typeof body.code === "string") {
      code = body.code;
    }
  } catch {
    // body is empty or not JSON: the error has no code
  }
  return new ApiError(`${message}: request resulted in status ${response.status}`, response.status, code);
};
