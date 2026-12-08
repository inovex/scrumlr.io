import {cleanup, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {AdminProviderDto, CreateAuthProviderRequest, DiscoveryTestResult} from "store/features/instanceSettings/types";
import {
  ADD_PROVIDER_PATH,
  addPortal,
  addProviderButton,
  breadcrumb,
  currentCrumb,
  deferred,
  google,
  REDIRECT_URI_BASE,
  removePortal,
  renderProviders,
  rowOf,
  serverCreates,
} from "./providerFixtures";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    setProviderEnabled: vi.fn(),
    createProvider: vi.fn(),
    deleteProvider: vi.fn(),
    testProviderDiscovery: vi.fn(),
    getInstanceTemplates: vi.fn(),
  },
}));

const DISCOVERY_URL = "https://sso.example.com/.well-known/openid-configuration";
const SECRET = "very-secret-value";
const ISSUER = "https://sso.example.com/realms/acme";

const INVALID_ID = /2 to 32 lowercase letters, digits or hyphens/i;
const REQUIRED = /required/i;
const TEST_FIRST = /test the connection/i;

const field = {
  name: () => screen.getByRole("textbox", {name: /name shown on the sign-in page/i}),
  id: () => screen.getByRole("textbox", {name: /identifier/i}),
  discoveryUrl: () => screen.getByRole("textbox", {name: /discovery url/i}),
  clientId: () => screen.getByRole("textbox", {name: /client id/i}),
  clientSecret: () => screen.getByLabelText(/client secret/i),
  scopes: () => screen.getByRole("textbox", {name: /scopes/i}),
  redirectUrl: () => screen.getByRole("textbox", {name: /redirect url/i}),
  showOnSignInPage: () => screen.getByRole("checkbox", {name: /show on sign-in page right away/i}),
};

const pageHeading = () => screen.findByRole("heading", {level: 1, name: /add openid connect provider/i});
const listHeading = () => screen.findByRole("heading", {level: 1, name: "Sign-in providers"});
const saveButton = () => screen.getByRole("button", {name: /^save$/i});
const cancelButton = () => screen.getByRole("button", {name: /^cancel$/i});
const testButton = () => screen.getByRole("button", {name: /test connection/i});
const advancedButton = () => screen.getByRole("button", {name: /advanced/i});
const discardDialog = () => screen.queryByRole("dialog", {name: /discard/i});

// a is placed before b in the reading order of the page
const isBefore = (a: Element, b: Element) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) !== 0;

// the summary of the problems found when saving, at the top of the form
const errorSummary = () => {
  const summary = screen.getAllByRole("alert").find((alert) => /check these fields/i.test(alert.textContent ?? ""));
  if (!summary) throw new Error("no error summary");
  return summary;
};
const queryErrorSummary = () => screen.queryAllByRole("alert").find((alert) => /check these fields/i.test(alert.textContent ?? ""));

const openForm = async (providers: AdminProviderDto[] = [google]) => {
  renderProviders(providers);
  await userEvent.click(await addProviderButton());
  await pageHeading();
};

const fillRequiredFields = async ({name = "Company SSO"} = {}) => {
  await userEvent.type(field.name(), name);
  await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
  await userEvent.type(field.clientId(), "scrumlr");
  await userEvent.type(field.clientSecret(), SECRET);
};

const testConnectionSuccessfully = async () => {
  (API.testProviderDiscovery as Mock).mockResolvedValue({ok: true, issuer: ISSUER} satisfies DiscoveryTestResult);
  await userEvent.click(testButton());
  await screen.findByText(/discovery document found/i);
};

const createdProvider: AdminProviderDto = {
  id: "company-sso",
  type: "OIDC",
  displayName: "Company SSO",
  source: "DATABASE",
  enabled: false,
  status: "OK",
  current: false,
  discoveryUrl: DISCOVERY_URL,
  clientId: "scrumlr",
  hasClientSecret: true,
};

const sentRequest = () => (API.createProvider as Mock).mock.calls[0][0] as CreateAuthProviderRequest;

describe("Adding a custom OpenID Connect provider", () => {
  beforeEach(() => {
    addPortal();
  });

  afterEach(() => {
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
    removePortal();
  });

  describe("page", () => {
    it("is a page of its own below the sign-in providers with a breadcrumb", async () => {
      await openForm();

      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(within(breadcrumb()).getByRole("link", {name: "Administration"})).toBeInTheDocument();
      expect(within(breadcrumb()).getByRole("link", {name: "Sign-in providers"})).toHaveAttribute("href", "/admin/providers");
      expect(currentCrumb()).toHaveTextContent(/^add provider$/i);
      expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    });

    it("can be opened via its address", async () => {
      renderProviders([google], {path: ADD_PROVIDER_PATH});

      expect(await pageHeading()).toBeInTheDocument();
      expect(field.name()).toBeInTheDocument();
    });

    it("explains why no provider can be added and links back to the list when opened via its address without an encryption key", async () => {
      renderProviders([google], {path: ADD_PROVIDER_PATH, customProvidersAvailable: false});

      expect(await screen.findByText(/encryption key/i)).toBeInTheDocument();
      expect(await pageHeading()).toBeInTheDocument();
      expect(screen.getByRole("link", {name: /back to sign-in providers/i})).toHaveAttribute("href", "/admin/providers");
      expect(screen.queryByRole("textbox", {name: /name shown on the sign-in page/i})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /^save$/i})).not.toBeInTheDocument();
    });

    it("shows the redirect URL to copy at the top, before the other fields", async () => {
      await openForm();

      expect(isBefore(field.redirectUrl(), field.name())).toBe(true);
      expect(isBefore(field.redirectUrl(), field.discoveryUrl())).toBe(true);
    });

    it("groups the fields into display and connection", async () => {
      await openForm();

      const display = screen.getByRole("group", {name: /display/i});
      expect(within(display).getByRole("textbox", {name: /name shown on the sign-in page/i})).toBeInTheDocument();
      expect(within(display).getByRole("textbox", {name: /identifier/i})).toBeInTheDocument();

      const connection = screen.getByRole("group", {name: /connection/i});
      expect(within(connection).getByRole("textbox", {name: /discovery url/i})).toBeInTheDocument();
      expect(within(connection).getByRole("textbox", {name: /client id/i})).toBeInTheDocument();
      expect(within(connection).getByLabelText(/client secret/i)).toBeInTheDocument();
    });

    it("hides the typed client secret", async () => {
      await openForm();

      expect(field.clientSecret()).toHaveAttribute("type", "password");
    });

    it("keeps the scopes collapsed below 'Advanced' until they are opened", async () => {
      await openForm();

      expect(advancedButton()).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByRole("textbox", {name: /scopes/i})).not.toBeInTheDocument();

      await userEvent.click(advancedButton());

      expect(advancedButton()).toHaveAttribute("aria-expanded", "true");
      expect(field.scopes()).toBeInTheDocument();
    });

    it("does not show a new provider on the sign-in page by default", async () => {
      await openForm();

      expect(field.showOnSignInPage()).not.toBeChecked();
    });
  });

  describe("leaving the page", () => {
    it("returns to the list without asking when nothing was entered and focuses 'Add provider'", async () => {
      await openForm();

      await userEvent.click(cancelButton());

      expect(await listHeading()).toBeInTheDocument();
      expect(discardDialog()).not.toBeInTheDocument();
      await waitFor(async () => expect(await addProviderButton()).toHaveFocus());
      expect(API.createProvider).not.toHaveBeenCalled();
    });

    it("asks whether to discard the entries when cancelling after something was entered", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");

      await userEvent.click(cancelButton());

      const dialog = await screen.findByRole("dialog", {name: /discard/i});
      expect(within(dialog).getByRole("button", {name: /^keep editing$/i})).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: /^discard$/i})).toBeInTheDocument();
      expect(field.name()).toHaveValue("Company SSO");
    });

    it("keeps the entries when the admin wants to keep editing", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.click(cancelButton());

      await userEvent.click(within(await screen.findByRole("dialog", {name: /discard/i})).getByRole("button", {name: /^keep editing$/i}));

      await waitFor(() => expect(discardDialog()).not.toBeInTheDocument());
      expect(await pageHeading()).toBeInTheDocument();
      expect(field.name()).toHaveValue("Company SSO");
    });

    it("discards the entries and returns to the list with the focus on 'Add provider'", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.click(cancelButton());

      await userEvent.click(within(await screen.findByRole("dialog", {name: /discard/i})).getByRole("button", {name: /^discard$/i}));

      expect(await listHeading()).toBeInTheDocument();
      await waitFor(async () => expect(await addProviderButton()).toHaveFocus());
      expect(API.createProvider).not.toHaveBeenCalled();

      await userEvent.click(await addProviderButton());
      expect(field.name()).toHaveValue("");
    });

    it("asks before leaving via the breadcrumb while something was entered", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");

      await userEvent.click(within(breadcrumb()).getByRole("link", {name: "Sign-in providers"}));

      expect(await screen.findByRole("dialog", {name: /discard unsaved changes/i})).toBeInTheDocument();
      expect(await pageHeading()).toBeInTheDocument();
      expect(field.name()).toHaveValue("Company SSO");
    });

    it("leaves via the breadcrumb without asking when nothing was entered", async () => {
      await openForm();

      await userEvent.click(within(breadcrumb()).getByRole("link", {name: "Sign-in providers"}));

      expect(await listHeading()).toBeInTheDocument();
      expect(screen.queryByRole("dialog", {name: /discard unsaved changes/i})).not.toBeInTheDocument();
    });

    it("asks the browser to confirm leaving the page while something was entered", async () => {
      await openForm();

      const untouched = new Event("beforeunload", {cancelable: true});
      window.dispatchEvent(untouched);
      expect(untouched.defaultPrevented).toBe(false);

      await userEvent.type(field.clientId(), "scrumlr");

      const withEntries = new Event("beforeunload", {cancelable: true});
      window.dispatchEvent(withEntries);
      expect(withEntries.defaultPrevented).toBe(true);
    });
  });

  describe("identifier", () => {
    it.each([
      ["Company SSO", "company-sso"],
      ["Büro Süd", "buero-sued"],
      ["Größe Straße", "groesse-strasse"],
      ["  ACME   Login!! ", "acme-login"],
      ["Keycloak (EU) 2", "keycloak-eu-2"],
    ])("derives the identifier from the name %j as %j", async (name, expectedId) => {
      await openForm();

      await userEvent.type(field.name(), name);

      expect(field.id()).toHaveValue(expectedId);
    });

    it("keeps an identifier typed by the admin when the name changes afterwards", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");

      await userEvent.clear(field.id());
      await userEvent.type(field.id(), "corp");
      await userEvent.type(field.name(), " EU");

      expect(field.id()).toHaveValue("corp");
    });

    it("shows the redirect URL for the current identifier while typing", async () => {
      await openForm();

      await userEvent.type(field.name(), "Company SSO");
      expect(field.redirectUrl()).toHaveValue(`${REDIRECT_URI_BASE}company-sso/callback`);
      expect(field.redirectUrl()).toHaveAttribute("readonly");

      await userEvent.clear(field.id());
      await userEvent.type(field.id(), "corp");
      expect(field.redirectUrl()).toHaveValue(`${REDIRECT_URI_BASE}corp/callback`);
    });

    it("shows where the identifier goes in the redirect URL and offers no copy before there is one", async () => {
      await openForm();

      expect(field.redirectUrl()).toHaveValue("");
      expect(field.redirectUrl()).toHaveAttribute("placeholder", `${REDIRECT_URI_BASE}<identifier>/callback`);
      expect(field.redirectUrl()).toHaveAccessibleDescription(/enter an identifier first/i);
      expect(screen.getByRole("button", {name: /copy redirect url/i})).toBeDisabled();

      await userEvent.type(field.name(), "Company SSO");

      expect(field.redirectUrl()).not.toHaveAccessibleDescription(/enter an identifier first/i);
      expect(screen.getByRole("button", {name: /copy redirect url/i})).toBeEnabled();
    });

    it("copies the redirect URL", async () => {
      const user = userEvent.setup();
      renderProviders([google]);
      await user.click(await addProviderButton());
      await pageHeading();
      await user.type(field.name(), "Company SSO");

      await user.click(screen.getByRole("button", {name: /copy redirect url/i}));

      await expect(navigator.clipboard.readText()).resolves.toBe(`${REDIRECT_URI_BASE}company-sso/callback`);
    });

    it.each(["a", "1acme", "acme_sso", "Acme", "acme sso", "-acme"])("rejects the invalid identifier %j at the field without saving", async (invalidId) => {
      await openForm();
      await fillRequiredFields();
      await userEvent.clear(field.id());
      await userEvent.type(field.id(), invalidId);

      await userEvent.click(saveButton());

      expect(field.id()).toHaveAttribute("aria-invalid", "true");
      expect(field.id()).toHaveAccessibleDescription(INVALID_ID);
      expect(API.createProvider).not.toHaveBeenCalled();
    });

    it.each(["ab", "acme-sso-2", `a${"b".repeat(31)}`])("accepts the valid identifier %j", async (validId) => {
      serverCreates([google], {...createdProvider, id: validId});
      await openForm();
      await fillRequiredFields();
      await userEvent.clear(field.id());
      await userEvent.type(field.id(), validId);

      expect(field.id()).not.toHaveAttribute("aria-invalid", "true");
      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest().id).toBe(validId);
      await listHeading();
    });
  });

  describe("testing the connection", () => {
    it("offers the test directly at the discovery URL, before the client credentials", async () => {
      await openForm();

      const connection = screen.getByRole("group", {name: /connection/i});
      expect(within(connection).getByRole("button", {name: /test connection/i})).toBeInTheDocument();
      expect(isBefore(field.discoveryUrl(), testButton())).toBe(true);
      expect(isBefore(testButton(), field.clientId())).toBe(true);
    });

    it("tests the discovery URL and shows the issuer that was found next to the field", async () => {
      (API.testProviderDiscovery as Mock).mockResolvedValue({ok: true, issuer: ISSUER} satisfies DiscoveryTestResult);
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(testButton());

      expect(API.testProviderDiscovery).toHaveBeenCalledWith(DISCOVERY_URL);
      const connection = screen.getByRole("group", {name: /connection/i});
      expect(await within(connection).findByText(/discovery document found/i)).toBeInTheDocument();
      expect(within(connection).getByText(/https:\/\/sso\.example\.com\/realms\/acme/)).toBeInTheDocument();
    });

    it("says that client ID and secret are only checked on the first sign-in", async () => {
      await openForm();

      expect(screen.getByText(/client id and secret are checked on the first sign-in/i)).toBeInTheDocument();
    });

    it("shows the reason when the discovery document could not be loaded", async () => {
      (API.testProviderDiscovery as Mock).mockResolvedValue({ok: false, error: "connection refused"} satisfies DiscoveryTestResult);
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(testButton());

      expect(await screen.findByText(/couldn.t load the discovery document: connection refused/i)).toBeInTheDocument();
      expect(screen.queryByText(/discovery document found/i)).not.toBeInTheDocument();
    });

    it("shows a failed test when the test request itself fails", async () => {
      (API.testProviderDiscovery as Mock).mockRejectedValue(new ApiError("unable to test auth provider discovery", 500));
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(testButton());

      expect(await screen.findByText(/couldn.t load the discovery document/i)).toBeInTheDocument();
      expect(screen.queryByText(/discovery document found/i)).not.toBeInTheDocument();
    });

    it("hides the result of a test once the discovery URL changes", async () => {
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
      await testConnectionSuccessfully();

      await userEvent.type(field.discoveryUrl(), "x");

      expect(screen.queryByText(/discovery document found/i)).not.toBeInTheDocument();
      expect(screen.queryByText(ISSUER)).not.toBeInTheDocument();
    });

    it("does not require a successful test before saving", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(API.testProviderDiscovery).not.toHaveBeenCalled();
    });
  });

  describe("showing the provider on the sign-in page right away", () => {
    it("cannot be chosen before the connection was tested successfully and says why", async () => {
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      expect(field.showOnSignInPage()).toHaveAccessibleDescription(TEST_FIRST);
      await userEvent.click(field.showOnSignInPage());

      expect(field.showOnSignInPage()).not.toBeChecked();
    });

    it("can be chosen after a successful test", async () => {
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
      await testConnectionSuccessfully();

      await userEvent.click(field.showOnSignInPage());

      expect(field.showOnSignInPage()).toBeChecked();
      expect(field.showOnSignInPage()).not.toHaveAccessibleDescription(TEST_FIRST);
    });

    it("stays unavailable after a failed test", async () => {
      (API.testProviderDiscovery as Mock).mockResolvedValue({ok: false, error: "connection refused"} satisfies DiscoveryTestResult);
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
      await userEvent.click(testButton());
      await screen.findByText(/connection refused/i);

      await userEvent.click(field.showOnSignInPage());

      expect(field.showOnSignInPage()).not.toBeChecked();
      expect(field.showOnSignInPage()).toHaveAccessibleDescription(TEST_FIRST);
    });

    it("becomes unavailable and unchecked again when the tested discovery URL changes", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();
      await testConnectionSuccessfully();
      await userEvent.click(field.showOnSignInPage());

      await userEvent.type(field.discoveryUrl(), "x");

      expect(field.showOnSignInPage()).not.toBeChecked();
      expect(field.showOnSignInPage()).toHaveAccessibleDescription(TEST_FIRST);

      await userEvent.click(saveButton());
      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest().enabled ?? false).toBe(false);
    });

    it("enables the provider right away when the admin chose so after a successful test", async () => {
      serverCreates([google], {...createdProvider, enabled: true});
      await openForm();
      await fillRequiredFields();
      await testConnectionSuccessfully();
      await userEvent.click(field.showOnSignInPage());

      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest().enabled).toBe(true);
      await listHeading();
    });
  });

  describe("saving", () => {
    it("does not save while required fields are empty and marks them at the field", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(saveButton());

      expect(API.createProvider).not.toHaveBeenCalled();
      expect(field.clientId()).toHaveAttribute("aria-invalid", "true");
      expect(field.clientId()).toHaveAccessibleDescription(REQUIRED);
      expect(field.clientSecret()).toHaveAttribute("aria-invalid", "true");
      expect(field.name()).not.toHaveAttribute("aria-invalid", "true");
    });

    it("summarizes the missing fields at the top of the form", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(saveButton());

      const summary = errorSummary();
      expect(summary).toHaveTextContent(/client id/i);
      expect(summary).toHaveTextContent(/client secret/i);
      expect(summary).not.toHaveTextContent(/discovery url/i);
      expect(summary).not.toHaveTextContent(/scopes/i);
      expect(isBefore(summary, field.name())).toBe(true);
    });

    it("moves the focus to a field when it is chosen in the summary", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
      await userEvent.click(saveButton());

      const summary = errorSummary();
      const entry = within(summary).queryByRole("link", {name: /client secret/i}) ?? within(summary).getByRole("button", {name: /client secret/i});
      await userEvent.click(entry);

      expect(field.clientSecret()).toHaveFocus();
    });

    it("shows no summary before the admin tried to save", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");

      expect(queryErrorSummary()).toBeUndefined();
    });

    it("never marks the optional scopes as invalid", async () => {
      await openForm();
      await userEvent.click(advancedButton());

      await userEvent.click(saveButton());

      expect(field.clientId()).toHaveAttribute("aria-invalid", "true");
      expect(field.scopes()).not.toHaveAttribute("aria-invalid", "true");
      expect(field.scopes()).not.toHaveAccessibleDescription(REQUIRED);
    });

    it("sends the entered values, disabled by default", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();
      await userEvent.click(advancedButton());
      await userEvent.type(field.scopes(), "openid profile email");

      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest()).toEqual(
        expect.objectContaining({
          id: "company-sso",
          displayName: "Company SSO",
          discoveryUrl: DISCOVERY_URL,
          clientId: "scrumlr",
          clientSecret: SECRET,
          scopes: "openid profile email",
        })
      );
      expect(sentRequest().enabled ?? false).toBe(false);
    });

    it("returns to the list after saving, shows the new provider and focuses its row", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      expect(await listHeading()).toBeInTheDocument();
      expect(await screen.findByRole("switch", {name: "Company SSO"})).toHaveAttribute("aria-checked", "false");
      expect(screen.queryByRole("textbox", {name: /name shown on the sign-in page/i})).not.toBeInTheDocument();
      await waitFor(() => expect(rowOf("Company SSO")).toContainElement(document.activeElement as HTMLElement));
    });

    it("does not ask to discard the entries after saving", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      await screen.findByRole("switch", {name: "Company SSO"});
      expect(discardDialog()).not.toBeInTheDocument();
    });

    it("never shows the client secret again after saving", async () => {
      serverCreates([google], createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());
      await screen.findByRole("switch", {name: "Company SSO"});

      expect(screen.queryByDisplayValue(SECRET)).not.toBeInTheDocument();
      expect(screen.queryByText(SECRET)).not.toBeInTheDocument();

      await userEvent.click(await addProviderButton());
      await pageHeading();
      expect(field.clientSecret()).toHaveValue("");
      expect(field.name()).toHaveValue("");
    });

    it("does not send the form twice while it is saving", async () => {
      const request = deferred<AdminProviderDto>();
      (API.createProvider as Mock).mockReturnValue(request.promise);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());
      await userEvent.click(saveButton());

      expect(API.createProvider).toHaveBeenCalledTimes(1);
      request.resolve(createdProvider);
      await listHeading();
    });

    it("shows that it is saving at the save button", async () => {
      const request = deferred<AdminProviderDto>();
      (API.createProvider as Mock).mockReturnValue(request.promise);
      await openForm();
      await fillRequiredFields();

      expect(saveButton()).not.toHaveAttribute("aria-busy", "true");
      await userEvent.click(saveButton());

      expect(saveButton()).toHaveAttribute("aria-busy", "true");
      expect(screen.getByText(/^saving\s?…$/i)).toBeInTheDocument();
      request.resolve(createdProvider);
      await listHeading();
    });

    it.each([
      ["PROVIDER_ID_INVALID", "id", INVALID_ID],
      ["PROVIDER_ID_TAKEN", "id", /already used by another provider/i],
      ["PROVIDER_ID_RESERVED", "id", /reserved/i],
      ["DISCOVERY_FAILED", "discoveryUrl", /couldn.t load the discovery document/i],
    ] as const)("shows the rejection %s at the %s field and keeps the entered values", async (code, fieldName, message) => {
      (API.createProvider as Mock).mockRejectedValue(new ApiError("unable to create auth provider", code === "DISCOVERY_FAILED" ? 422 : 400, code));
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      await waitFor(() => expect(field[fieldName]()).toHaveAttribute("aria-invalid", "true"));
      expect(field[fieldName]()).toHaveAccessibleDescription(message);
      expect(field.name()).toHaveValue("Company SSO");
      expect(field.discoveryUrl()).toHaveValue(DISCOVERY_URL);
      expect(screen.queryByRole("switch", {name: "Company SSO"})).not.toBeInTheDocument();
    });

    it("lists a field rejected by the server in the summary at the top", async () => {
      (API.createProvider as Mock).mockRejectedValue(new ApiError("unable to create auth provider", 400, "PROVIDER_ID_TAKEN"));
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      await waitFor(() => expect(errorSummary()).toHaveTextContent(/identifier/i));
      expect(errorSummary()).not.toHaveTextContent(/client secret/i);
    });

    it("explains that custom providers are not available when the server says so", async () => {
      (API.createProvider as Mock).mockRejectedValue(new ApiError("unable to create auth provider", 409, "CUSTOM_PROVIDERS_UNAVAILABLE"));
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      expect(await screen.findByRole("alert")).toHaveTextContent(/encryption key/i);
    });

    it("shows a general error when saving fails without a known code", async () => {
      (API.createProvider as Mock).mockRejectedValue(new ApiError("unable to create auth provider", 500));
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      expect(await screen.findByRole("alert")).toHaveTextContent(/couldn.t save the change/i);
      expect(field.name()).toHaveValue("Company SSO");
    });
  });
});
