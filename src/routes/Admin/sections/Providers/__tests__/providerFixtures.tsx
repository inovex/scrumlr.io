import {Mock} from "vitest";
import {Provider} from "react-redux";
import {API} from "api";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import {AdminProviderDto, AdminProvidersDto} from "store/features/instanceSettings/types";
import {Providers} from "../Providers";

export const REDIRECT_URI_BASE = "https://scrumlr.example.com/api/login/";

// the admin is signed in with Google
export const google: AdminProviderDto = {id: "google", type: "GOOGLE", displayName: null, source: "DEPLOYMENT", enabled: true, status: "OK", current: true};

export const github: AdminProviderDto = {id: "github", type: "GITHUB", displayName: null, source: "DEPLOYMENT", enabled: true, status: "OK", current: false};

export const companySso: AdminProviderDto = {
  id: "company-sso",
  type: "OIDC",
  displayName: "Company SSO",
  source: "DATABASE",
  enabled: true,
  status: "ERROR",
  statusMessage: "discovery document unreachable",
  current: false,
  discoveryUrl: "https://sso.example.com/.well-known/openid-configuration",
  clientId: "scrumlr",
  hasClientSecret: true,
};

export const providersResponse = (providers: AdminProviderDto[], customProvidersAvailable = true): AdminProvidersDto => ({
  customProvidersAvailable,
  redirectUriBase: REDIRECT_URI_BASE,
  providers,
});

export const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};

// renders the section; the providers request has to be mocked before
export const renderSection = () => {
  (API.getSettings as Mock).mockResolvedValue({settings: {anonymousLoginEnabled: true}});
  render(
    <Provider store={getTestStore({auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}})}>
      <Providers />
    </Provider>
  );
};

export const renderProviders = (providers: AdminProviderDto[], {customProvidersAvailable = true} = {}) => {
  (API.getProviders as Mock).mockResolvedValue(providersResponse(providers, customProvidersAvailable));
  renderSection();
};

// host element of dialogs, provided by index.html in the app
export const addPortal = () => {
  const portal = document.createElement("div");
  portal.setAttribute("id", "portal");
  document.body.appendChild(portal);
};

export const removePortal = () => document.getElementById("portal")?.remove();
