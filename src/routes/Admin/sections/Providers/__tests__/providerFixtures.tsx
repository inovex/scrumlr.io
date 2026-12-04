import {Mock} from "vitest";
import {render, screen, within} from "@testing-library/react";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {AdminProviderDto, AdminProvidersDto} from "store/features/instanceSettings/types";
import {Admin} from "../../../Admin";

export const REDIRECT_URI_BASE = "https://scrumlr.example.com/api/login/";

export const PROVIDERS_PATH = "/admin/providers";
export const ADD_PROVIDER_PATH = "/admin/providers/new";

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

type RenderOptions = {
  path?: string;
  anonymousLoginEnabled?: boolean;
};

/**
 * Renders the administration (with top bar, navigation and live region) at the given address; the providers request has to be mocked before.
 * Sign-in providers live at /admin/providers, adding a provider at /admin/providers/new.
 */
export const renderSection = ({path = PROVIDERS_PATH, anonymousLoginEnabled = true}: RenderOptions = {}) => {
  (API.getSettings as Mock).mockResolvedValue({
    settings: {
      anonymousLoginEnabled,
      anonymousBoardCreationEnabled: true,
      anonymousJoinEnabled: true,
      anonymousCustomTemplatesEnabled: false,
      anonymousHistoryEnabled: false,
    },
  });
  return render(
    <I18nextProvider i18n={i18n}>
      <Provider store={getTestStore({auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}})}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/admin/*" element={<Admin />} />
            <Route path="/boards" element={<p>boards overview</p>} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
};

export const renderProviders = (providers: AdminProviderDto[], {customProvidersAvailable = true, ...options}: RenderOptions & {customProvidersAvailable?: boolean} = {}) => {
  (API.getProviders as Mock).mockResolvedValue(providersResponse(providers, customProvidersAvailable));
  return renderSection(options);
};

// the server lists a created provider from then on, so the list shows it when it is loaded again
export const serverCreates = (existing: AdminProviderDto[], created: AdminProviderDto) =>
  (API.createProvider as Mock).mockImplementation(async () => {
    (API.getProviders as Mock).mockResolvedValue(providersResponse([...existing, created]));
    return created;
  });

// primary action in the page header of the sign-in providers
export const addProviderButton = () => screen.findByRole("button", {name: /^add provider$/i});

// the breadcrumb in the top bar of the administration
export const breadcrumb = () => screen.getByRole("navigation", {name: "Breadcrumb"});
export const currentCrumb = () => breadcrumb().querySelector('[aria-current="page"]');

// a row of the provider lists, found by the provider name
export const rowOf = (name: string) => {
  const row = screen.getAllByRole("listitem").find((item) => within(item).queryByText(name) !== null);
  if (!row) throw new Error(`no row for ${name}`);
  return row;
};

// the page announces save results in one polite live region
export const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));

// host element of dialogs, provided by index.html in the app
export const addPortal = () => {
  const portal = document.createElement("div");
  portal.setAttribute("id", "portal");
  document.body.appendChild(portal);
};

export const removePortal = () => document.getElementById("portal")?.remove();
