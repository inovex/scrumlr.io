import {ServerInfo} from "store/features";
import {AccessPolicy} from "store/features/board/types";
import {BoardDefaults, LoginProvider} from "store/features/view/types";
import {buildUrl} from "./index";

// used when an older server does not send the corresponding fields
const DEFAULT_BOARD_DEFAULTS: BoardDefaults = {accessPolicy: "PUBLIC", showAuthors: true, showNotesOfOtherUsers: true, showNoteReactions: true, allowStacking: true};
const ALL_ACCESS_POLICIES: AccessPolicy[] = ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"];

// type as received from the backend
interface ServerInformationDto {
  anonymousLoginDisabled: boolean;
  authProvider: string[];
  serverTime: string;
  feedbackEnabled: boolean;
  allowAnonymousCustomTemplates: boolean;
  allowAnonymousBoardCreation: boolean;
  allowAnonymousHistory: boolean;
  // optional: not sent by older servers
  allowAnonymousJoin?: boolean;
  boardDefaults?: BoardDefaults;
  allowedAccessPolicies?: AccessPolicy[];
  loginProviders?: LoginProvider[];
}

export const InfoAPI = {
  /**
   * Returns the server configuration and information.
   *
   * The server information can be used to e.g. set the available authentication providers or
   * to calculate the time offset of the client.
   *
   * @returns the server configuration
   */
  getServerInfo: async (): Promise<ServerInfo> => {
    try {
      const url = buildUrl(`./info`);
      const response = await fetch(url);

      if (response.status === 200) {
        const info = (await response.json()) as ServerInformationDto;
        // convert to frontend type, don't ask me why they're different in the first place though
        return {
          serverTime: new Date(info.serverTime).getTime(),
          enabledAuthProvider: info.authProvider,
          anonymousLoginDisabled: info.anonymousLoginDisabled,
          allowAnonymousCustomTemplates: info.allowAnonymousCustomTemplates,
          allowAnonymousBoardCreation: info.allowAnonymousBoardCreation,
          allowAnonymousHistory: info.allowAnonymousHistory,
          feedbackEnabled: info.feedbackEnabled,
          allowAnonymousJoin: info.allowAnonymousJoin ?? true,
          boardDefaults: info.boardDefaults ?? DEFAULT_BOARD_DEFAULTS,
          allowedAccessPolicies: info.allowedAccessPolicies ?? ALL_ACCESS_POLICIES,
          loginProviders: info.loginProviders ?? (info.authProvider ?? []).map((type) => ({id: type.toLowerCase(), type})),
        } as ServerInfo;
      }

      throw new Error(`responded with status code ${response.status}`);
    } catch (error) {
      throw new Error(`unable to fetch server info`, {cause: error});
    }
  },
};
