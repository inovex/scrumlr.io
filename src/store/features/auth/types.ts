import {AvataaarProps} from "types/avatar";

export const ACCOUNT_TYPE_ANONYMOUS = "ANONYMOUS";

export type InstanceRole = "USER" | "ADMIN";

// as retrieved from backend
export interface AuthDto {
  id: string;
  name: string;
  accountType: string;
  avatar?: AvataaarProps;
  // only sent for the current user (GET /users)
  instanceRole?: InstanceRole;
}

// as used in frontend
export interface Auth {
  id: string;
  name: string;
  isAnonymous: boolean;
  avatar?: AvataaarProps;
  // only known for the signed in user; never sent back to the server
  instanceRole?: InstanceRole;
}

export interface AuthState {
  user: Auth | undefined;
  initializationSucceeded: boolean | null;
}
