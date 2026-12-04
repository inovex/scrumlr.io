import {ApplicationState} from "store";

/**
 * Whether the signed in user is an administrator of this scrumlr instance.
 * Anonymous users are never instance administrators.
 */
export const isInstanceAdmin = (_state: ApplicationState): boolean => {
  throw new Error("not implemented");
};
