import {screen, waitFor} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {AdminProviderDto, CreateAuthProviderRequest, DiscoveryTestResult} from "store/features/instanceSettings/types";
import {addPortal, deferred, google, REDIRECT_URI_BASE, removePortal, renderProviders} from "./providerFixtures";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    getProviders: vi.fn(),
    setProviderEnabled: vi.fn(),
    createProvider: vi.fn(),
    deleteProvider: vi.fn(),
    testProviderDiscovery: vi.fn(),
  },
}));

const DISCOVERY_URL = "https://sso.example.com/.well-known/openid-configuration";
const SECRET = "very-secret-value";

const INVALID_ID = /2 to 32 lowercase letters, digits or hyphens/i;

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

const addButton = () => screen.findByRole("button", {name: /add openid connect provider/i});
const saveButton = () => screen.getByRole("button", {name: /^save$/i});
const testButton = () => screen.getByRole("button", {name: /test connection/i});

const openForm = async (providers: AdminProviderDto[] = [google]) => {
  renderProviders(providers);
  await userEvent.click(await addButton());
};

const fillRequiredFields = async ({name = "Company SSO"} = {}) => {
  await userEvent.type(field.name(), name);
  await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);
  await userEvent.type(field.clientId(), "scrumlr");
  await userEvent.type(field.clientSecret(), SECRET);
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
    vi.clearAllMocks();
    removePortal();
  });

  describe("availability", () => {
    it("explains why custom providers cannot be added when the deployment has no encryption key", async () => {
      renderProviders([google], {customProvidersAvailable: false});

      expect(await screen.findByText(/encryption key/i)).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /add openid connect provider/i})).not.toBeInTheDocument();
    });

    it("opens the form inline and moves the focus to its first field", async () => {
      await openForm();

      expect(field.name()).toHaveFocus();
      expect(field.discoveryUrl()).toBeInTheDocument();
      expect(field.clientId()).toBeInTheDocument();
      expect(field.scopes()).toBeInTheDocument();
    });

    it("hides the typed client secret", async () => {
      await openForm();

      expect(field.clientSecret()).toHaveAttribute("type", "password");
    });

    it("does not show a new provider on the sign-in page by default", async () => {
      await openForm();

      expect(field.showOnSignInPage()).not.toBeChecked();
    });

    it("closes the form on cancel without saving and returns the focus to the add button", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");

      await userEvent.click(screen.getByRole("button", {name: /^cancel$/i}));

      expect(screen.queryByRole("textbox", {name: /name shown on the sign-in page/i})).not.toBeInTheDocument();
      expect(await addButton()).toHaveFocus();
      expect(API.createProvider).not.toHaveBeenCalled();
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

    it("copies the redirect URL", async () => {
      const user = userEvent.setup();
      renderProviders([google]);
      await user.click(await addButton());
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
      (API.createProvider as Mock).mockResolvedValue({...createdProvider, id: validId});
      await openForm();
      await fillRequiredFields();
      await userEvent.clear(field.id());
      await userEvent.type(field.id(), validId);

      expect(field.id()).not.toHaveAttribute("aria-invalid", "true");
      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest().id).toBe(validId);
    });
  });

  describe("testing the connection", () => {
    it("tests the discovery URL and shows the issuer that was found", async () => {
      (API.testProviderDiscovery as Mock).mockResolvedValue({ok: true, issuer: "https://sso.example.com/realms/acme"} satisfies DiscoveryTestResult);
      await openForm();
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(testButton());

      expect(API.testProviderDiscovery).toHaveBeenCalledWith(DISCOVERY_URL);
      expect(await screen.findByText(/discovery document found/i)).toBeInTheDocument();
      expect(screen.getByText(/https:\/\/sso\.example\.com\/realms\/acme/)).toBeInTheDocument();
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

    it("does not require a successful test before saving", async () => {
      (API.createProvider as Mock).mockResolvedValue(createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(API.testProviderDiscovery).not.toHaveBeenCalled();
    });
  });

  describe("saving", () => {
    it("does not save while required fields are empty", async () => {
      await openForm();
      await userEvent.type(field.name(), "Company SSO");
      await userEvent.type(field.discoveryUrl(), DISCOVERY_URL);

      await userEvent.click(saveButton());

      expect(API.createProvider).not.toHaveBeenCalled();
    });

    it("sends the entered values, disabled by default", async () => {
      (API.createProvider as Mock).mockResolvedValue(createdProvider);
      await openForm();
      await fillRequiredFields();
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

    it("enables the provider right away when the admin chose so", async () => {
      (API.createProvider as Mock).mockResolvedValue({...createdProvider, enabled: true});
      await openForm();
      await fillRequiredFields();
      await userEvent.click(field.showOnSignInPage());

      await userEvent.click(saveButton());

      await waitFor(() => expect(API.createProvider).toHaveBeenCalledTimes(1));
      expect(sentRequest().enabled).toBe(true);
    });

    it("adds the saved provider to the list and closes the form", async () => {
      (API.createProvider as Mock).mockResolvedValue(createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());

      expect(await screen.findByRole("switch", {name: "Company SSO"})).toHaveAttribute("aria-checked", "false");
      expect(screen.queryByRole("textbox", {name: /name shown on the sign-in page/i})).not.toBeInTheDocument();
    });

    it("never shows the client secret again after saving", async () => {
      (API.createProvider as Mock).mockResolvedValue(createdProvider);
      await openForm();
      await fillRequiredFields();

      await userEvent.click(saveButton());
      await screen.findByRole("switch", {name: "Company SSO"});

      expect(screen.queryByDisplayValue(SECRET)).not.toBeInTheDocument();
      expect(screen.queryByText(SECRET)).not.toBeInTheDocument();

      await userEvent.click(await addButton());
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
      await screen.findByRole("switch", {name: "Company SSO"});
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
