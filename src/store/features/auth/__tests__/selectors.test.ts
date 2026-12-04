import getTestApplicationState from "utils/test/getTestApplicationState";
import {Auth} from "../types";
import {isInstanceAdmin} from "../selectors";

const stateWithUser = (user: Auth | undefined) => getTestApplicationState({auth: {user, initializationSucceeded: true}});

describe("isInstanceAdmin", () => {
  it("is true for a signed in user with the instance role ADMIN", () => {
    expect(isInstanceAdmin(stateWithUser({id: "u", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}))).toBe(true);
  });

  it("is false for a signed in user with the instance role USER", () => {
    expect(isInstanceAdmin(stateWithUser({id: "u", name: "User", isAnonymous: false, instanceRole: "USER"}))).toBe(false);
  });

  it("is false when the instance role is unknown", () => {
    expect(isInstanceAdmin(stateWithUser({id: "u", name: "User", isAnonymous: false}))).toBe(false);
  });

  it("is false for an anonymous user even if the role says ADMIN", () => {
    expect(isInstanceAdmin(stateWithUser({id: "u", name: "Anonymous", isAnonymous: true, instanceRole: "ADMIN"}))).toBe(false);
  });

  it("is false when nobody is signed in", () => {
    expect(isInstanceAdmin(stateWithUser(undefined))).toBe(false);
  });
});
