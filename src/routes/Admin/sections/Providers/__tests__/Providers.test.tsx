import {screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {AdminProviderDto} from "store/features/instanceSettings/types";
import {addPortal, companySso, deferred, github, google, providersResponse, removePortal, renderProviders, renderSection} from "./providerFixtures";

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

const SIGNED_IN_WITH_THIS = /you are signed in with this/i;
const NO_LOGIN_METHOD = /at least one sign-in method must stay enabled/i;
const SELF_LOCKOUT = /can.t .*provider you are signed in with/i;
const SAVE_FAILED = /couldn.t save the change/i;

const switchNamed = (name: string) => screen.getByRole("switch", {name});

const rowOf = (name: string) => screen.getAllByRole("listitem").find((item) => within(item).queryByText(name) !== null)!;

// the portal around the dialog has an unnamed dialog role of its own, so the confirmation is found by its title
const removeDialog = (name: string) => screen.getByRole("dialog", {name: new RegExp(`remove ${name}`, "i")});

describe("Sign-in providers section", () => {
  beforeEach(() => {
    addPortal();
  });

  afterEach(() => {
    vi.clearAllMocks();
    removePortal();
  });

  describe("list", () => {
    it("loads the providers from the server when the section is opened", async () => {
      renderProviders([google, companySso]);

      expect(screen.getByRole("heading", {level: 1, name: "Sign-in providers"})).toBeInTheDocument();
      expect(await screen.findByText("Google")).toBeInTheDocument();
      expect(screen.getByText("Company SSO")).toBeInTheDocument();
      expect(API.getProviders).toHaveBeenCalledTimes(1);
    });

    it("shows which providers are configured by the deployment", async () => {
      renderProviders([google, companySso]);

      await screen.findByText("Google");
      expect(within(rowOf("Google")).getByText(/configured by deployment/i)).toBeInTheDocument();
      expect(within(rowOf("Company SSO")).queryByText(/configured by deployment/i)).not.toBeInTheDocument();
    });

    it("shows the status message of a provider with an error", async () => {
      renderProviders([google, companySso]);

      await screen.findByText("Company SSO");
      expect(within(rowOf("Company SSO")).getByText(/discovery document unreachable/)).toBeInTheDocument();
    });

    it("lists custom providers in their own group below the built-in providers", async () => {
      renderProviders([google, companySso]);

      expect(await screen.findByRole("heading", {level: 3, name: /custom openid connect providers/i})).toBeInTheDocument();
    });

    it("explains that there are no custom providers yet", async () => {
      renderProviders([google]);

      expect(await screen.findByText(/no custom providers yet/i)).toBeInTheDocument();
    });

    it("shows a loading indicator instead of the list while the providers are loading", () => {
      (API.getProviders as Mock).mockReturnValue(new Promise(() => {}));
      renderSection();

      expect(screen.getByRole("status")).toBeInTheDocument();
      expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    });

    it("shows a load error and loads again on retry", async () => {
      (API.getProviders as Mock).mockRejectedValueOnce(new ApiError("unable to load auth providers", 500)).mockResolvedValueOnce(providersResponse([google]));
      renderSection();

      expect(await screen.findByText(/couldn.t load settings/i)).toBeInTheDocument();
      expect(screen.queryByRole("switch")).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: /try again/i}));

      expect(await screen.findByRole("switch", {name: "Google"})).toBeInTheDocument();
      await waitFor(() => expect(API.getProviders).toHaveBeenCalledTimes(2));
    });
  });

  describe("switching providers on and off", () => {
    it("shows a switch per provider with the state confirmed by the server", async () => {
      const disabledGithub: AdminProviderDto = {...github, enabled: false};
      renderProviders([google, disabledGithub, companySso]);

      expect(await screen.findByRole("switch", {name: "Google"})).toHaveAttribute("aria-checked", "true");
      expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "false");
      expect(switchNamed("Company SSO")).toHaveAttribute("aria-checked", "true");
    });

    it("sends the inverted value for the clicked provider only", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...github, enabled: false});
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      await waitFor(() => expect(API.setProviderEnabled).toHaveBeenCalledTimes(1));
      expect(API.setProviderEnabled).toHaveBeenCalledWith("github", false);
    });

    it("keeps showing the confirmed value and marks the switch busy while saving", async () => {
      const request = deferred<AdminProviderDto>();
      (API.setProviderEnabled as Mock).mockReturnValue(request.promise);
      renderProviders([google, github, companySso]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-busy", "true"));
      expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "true");
      // other providers are not affected by the pending request
      expect(switchNamed("Company SSO")).not.toHaveAttribute("aria-busy", "true");

      request.resolve({...github, enabled: false});
      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "false"));
      expect(switchNamed("GitHub")).not.toHaveAttribute("aria-busy", "true");
    });

    it("does not send a second request for a provider while its first request is still saving", async () => {
      const request = deferred<AdminProviderDto>();
      (API.setProviderEnabled as Mock).mockReturnValue(request.promise);
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));
      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-busy", "true"));
      await userEvent.click(switchNamed("GitHub"));

      expect(API.setProviderEnabled).toHaveBeenCalledTimes(1);
      request.resolve({...github, enabled: false});
    });

    it("cannot switch off the provider the admin is signed in with and says why, without asking", async () => {
      renderProviders([google, github]);

      const ownProvider = await screen.findByRole("switch", {name: "Google"});
      expect(ownProvider).toHaveAttribute("aria-disabled", "true");
      expect(ownProvider).toHaveAccessibleDescription(SIGNED_IN_WITH_THIS);

      await userEvent.click(ownProvider);

      expect(API.setProviderEnabled).not.toHaveBeenCalled();
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
      expect(ownProvider).toHaveAttribute("aria-checked", "true");
    });

    it("marks only the provider the admin is signed in with", async () => {
      renderProviders([google, github, companySso]);

      await screen.findByRole("switch", {name: "Google"});
      expect(switchNamed("GitHub")).not.toHaveAttribute("aria-disabled", "true");
      expect(switchNamed("Company SSO")).not.toHaveAttribute("aria-disabled", "true");
      expect(screen.getAllByText(SIGNED_IN_WITH_THIS)).toHaveLength(1);
    });

    it.each([
      ["NO_LOGIN_METHOD", NO_LOGIN_METHOD],
      ["SELF_LOCKOUT", SELF_LOCKOUT],
      ["without a known code", SAVE_FAILED],
    ])("keeps the previous value and explains the rejection %s at the switch", async (label, message) => {
      const code = label.startsWith("without") ? undefined : label;
      (API.setProviderEnabled as Mock).mockRejectedValue(new ApiError("unable to change auth provider", code ? 422 : 500, code));
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      await waitFor(() => expect(switchNamed("GitHub")).toHaveAccessibleDescription(message));
      expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "true");
      expect(switchNamed("GitHub")).not.toHaveAttribute("aria-busy", "true");
      expect(screen.getByRole("alert")).toHaveTextContent(message);
    });
  });

  describe("removing custom providers", () => {
    const healthySso: AdminProviderDto = {...companySso, status: "OK", statusMessage: undefined};

    it("offers no way to remove providers configured by the deployment", async () => {
      renderProviders([google, github, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(screen.queryByRole("button", {name: /remove google/i})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /remove github/i})).not.toBeInTheDocument();
      expect(screen.getByRole("button", {name: /remove company sso/i})).toBeInTheDocument();
    });

    it("asks for confirmation before removing a custom provider", async () => {
      renderProviders([google, healthySso]);

      await userEvent.click(await screen.findByRole("button", {name: /remove company sso/i}));

      expect(removeDialog("company sso")).toBeInTheDocument();
      expect(within(removeDialog("company sso")).getByText(/can no longer sign in/i)).toBeInTheDocument();
      expect(API.deleteProvider).not.toHaveBeenCalled();
    });

    it("removes the provider after confirming and takes it out of the list", async () => {
      (API.deleteProvider as Mock).mockResolvedValue(undefined);
      renderProviders([google, healthySso]);

      await userEvent.click(await screen.findByRole("button", {name: /remove company sso/i}));
      await userEvent.click(within(removeDialog("company sso")).getByRole("button", {name: /^(yes|remove)$/i}));

      await waitFor(() => expect(API.deleteProvider).toHaveBeenCalledWith("company-sso"));
      await waitFor(() => expect(screen.queryByRole("switch", {name: "Company SSO"})).not.toBeInTheDocument());
      expect(screen.getByRole("switch", {name: "Google"})).toBeInTheDocument();
    });

    it("keeps the provider when the removal is declined", async () => {
      renderProviders([google, healthySso]);

      await userEvent.click(await screen.findByRole("button", {name: /remove company sso/i}));
      await userEvent.click(within(removeDialog("company sso")).getByRole("button", {name: /^(no|cancel)$/i}));

      expect(API.deleteProvider).not.toHaveBeenCalled();
      expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument();
      expect(switchNamed("Company SSO")).toBeInTheDocument();
    });

    it.each([
      ["NO_LOGIN_METHOD", NO_LOGIN_METHOD],
      ["SELF_LOCKOUT", SELF_LOCKOUT],
    ])("keeps the provider and explains the rejection %s when the server refuses the removal", async (code, message) => {
      (API.deleteProvider as Mock).mockRejectedValue(new ApiError("unable to delete auth provider", 422, code));
      renderProviders([google, healthySso]);

      await userEvent.click(await screen.findByRole("button", {name: /remove company sso/i}));
      await userEvent.click(within(removeDialog("company sso")).getByRole("button", {name: /^(yes|remove)$/i}));

      expect(await within(rowOf("Company SSO")).findByText(message)).toBeInTheDocument();
      expect(switchNamed("Company SSO")).toBeInTheDocument();
    });
  });
});
