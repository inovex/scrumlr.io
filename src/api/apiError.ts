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
export const toApiError = async (_response: Response, _message: string): Promise<ApiError> => {
  throw new Error("not implemented");
};
