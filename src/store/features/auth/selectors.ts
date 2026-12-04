import {ApplicationState} from "store";

/**
 * Whether the signed in user is an administrator of this scrumlr instance.
 * Anonymous users are never instance administrators.
 */
export const isInstanceAdmin = (state: ApplicationState): boolean => {
  const {user} = state.auth;
  return !!user && !user.isAnonymous && user.instanceRole === "ADMIN";
};
