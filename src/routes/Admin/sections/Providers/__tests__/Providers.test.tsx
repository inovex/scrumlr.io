import {cleanup, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {AdminProviderDto} from "store/features/instanceSettings/types";
import {
  addPortal,
  addProviderButton,
  companySso,
  currentCrumb,
  deferred,
  github,
  google,
  liveRegions,
  providersResponse,
  removePortal,
  renderProviders,
  renderSection,
  rowOf,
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

const SIGNED_IN_WITH_THIS = /you are signed in with this/i;
const NO_LOGIN_METHOD = /at least one sign-in method must stay enabled/i;
const SELF_LOCKOUT = /can.t .*provider you are signed in with/i;
const SAVE_FAILED = /couldn.t save the change/i;
const CANNOT_REMOVE_OWN = /can.t remove the provider you are signed in with/i;

const ONLY_ONE_METHOD = /only one sign-in method is active/i;
const NOT_WORKING = (name: string) => new RegExp(`${name} doesn.t work`, "i");

const SAVED = /^saved$/i;

const healthySso: AdminProviderDto = {...companySso, status: "OK", statusMessage: undefined};

const switchNamed = (name: string) => screen.getByRole("switch", {name});

const card = (name: RegExp) => screen.getByRole("group", {name});

// the portal around the dialog has an unnamed dialog role of its own, so the confirmation is found by its title
const removeDialog = (name: string) => screen.getByRole("dialog", {name: new RegExp(`remove ${name}`, "i")});

const openRemoveDialog = async (name: string) => {
  await userEvent.click(await screen.findByRole("button", {name: new RegExp(`remove ${name}`, "i")}));
  return removeDialog(name);
};

describe("Sign-in providers section", () => {
  beforeEach(() => {
    addPortal();
  });

  afterEach(() => {
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
    removePortal();
  });

  describe("page header", () => {
    it("shows the title, a description and the primary action 'Add provider'", async () => {
      renderProviders([google, healthySso]);

      expect(screen.getByRole("heading", {level: 1, name: "Sign-in providers"})).toBeInTheDocument();
      expect(screen.getByText("Ways people can sign in to this instance.")).toBeInTheDocument();
      expect(await addProviderButton()).toBeInTheDocument();
    });

    it("opens the page to add a provider from the primary action", async () => {
      renderProviders([google]);

      await userEvent.click(await addProviderButton());

      expect(await screen.findByRole("heading", {level: 1, name: /add openid connect provider/i})).toBeInTheDocument();
      expect(currentCrumb()).toHaveTextContent(/^add provider$/i);
    });

    it("explains why providers cannot be added instead of offering the action when the deployment has no encryption key", async () => {
      renderProviders([google], {customProvidersAvailable: false});

      expect(await screen.findByText(/encryption key/i)).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /add provider/i})).not.toBeInTheDocument();
    });

    it.each([
      [[google, {...github, enabled: false}, healthySso], /2 of 3 providers active/i],
      [[google, github, healthySso], /3 of 3 providers active/i],
      [[google, {...github, enabled: false}], /1 of 2 providers active/i],
    ])("summarizes how many providers are active from the loaded data (%#)", async (providers, summary) => {
      renderProviders(providers);

      expect(await screen.findByText(summary)).toBeInTheDocument();
    });

    it("updates the summary once the server confirmed that a provider was switched off", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...github, enabled: false});
      renderProviders([google, github, healthySso]);

      await screen.findByText(/3 of 3 providers active/i);
      await userEvent.click(switchNamed("GitHub"));

      expect(await screen.findByText(/2 of 3 providers active/i)).toBeInTheDocument();
    });
  });

  describe("warning", () => {
    it("warns when only one sign-in method is left", async () => {
      renderProviders([google, {...github, enabled: false}], {anonymousLoginEnabled: false});

      expect(await screen.findByText(ONLY_ONE_METHOD)).toBeInTheDocument();
    });

    it("counts anonymous sign-in as a sign-in method", async () => {
      renderProviders([google, {...github, enabled: false}], {anonymousLoginEnabled: true});

      await screen.findByRole("switch", {name: "GitHub"});
      await waitFor(() => rowOf("Anonymous sign-in"));
      expect(screen.queryByText(ONLY_ONE_METHOD)).not.toBeInTheDocument();
    });

    it("does not count an enabled provider that does not work as a sign-in method", async () => {
      renderProviders([google, companySso], {anonymousLoginEnabled: false});

      expect(await screen.findByText(ONLY_ONE_METHOD)).toBeInTheDocument();
      expect(screen.getByText(NOT_WORKING("Company SSO"))).toBeInTheDocument();
    });

    it("does not warn while several sign-in methods are active", async () => {
      renderProviders([google, github, healthySso], {anonymousLoginEnabled: false});

      await screen.findByRole("switch", {name: "GitHub"});
      expect(screen.queryByText(ONLY_ONE_METHOD)).not.toBeInTheDocument();
      expect(screen.queryByText(/doesn.t work/i)).not.toBeInTheDocument();
    });

    it("warns when an enabled provider does not work", async () => {
      renderProviders([google, github, companySso]);

      expect(await screen.findByText(NOT_WORKING("Company SSO"))).toBeInTheDocument();
    });

    it("does not warn about a disabled provider that does not work", async () => {
      renderProviders([google, github, {...companySso, enabled: false}]);

      await screen.findByRole("switch", {name: "Company SSO"});
      expect(screen.queryByText(/doesn.t work/i)).not.toBeInTheDocument();
    });
  });

  describe("list", () => {
    it("loads the providers from the server when the section is opened", async () => {
      renderProviders([google, companySso]);

      expect(screen.getByRole("heading", {level: 1, name: "Sign-in providers"})).toBeInTheDocument();
      expect(await screen.findByText("Google")).toBeInTheDocument();
      expect(screen.getByText("Company SSO")).toBeInTheDocument();
      expect(API.getProviders).toHaveBeenCalledTimes(1);
    });

    it("shows built-in and custom providers in a card each", async () => {
      renderProviders([google, github, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      const builtIn = card(/^built-in/i);
      const custom = card(/custom openid connect/i);
      expect(within(builtIn).getByRole("heading", {level: 2})).toBeInTheDocument();
      expect(within(custom).getByRole("heading", {level: 2})).toBeInTheDocument();
      expect(within(builtIn).getByText("Google")).toBeInTheDocument();
      expect(within(builtIn).getByRole("switch", {name: "GitHub"})).toBeInTheDocument();
      expect(within(custom).getByRole("switch", {name: "Company SSO"})).toBeInTheDocument();
      expect(within(builtIn).queryByText("Company SSO")).not.toBeInTheDocument();
      expect(within(custom).queryByText("GitHub")).not.toBeInTheDocument();
    });

    it("marks providers configured by the deployment with a badge", async () => {
      renderProviders([google, github, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(within(rowOf("GitHub")).getByText(/^deployment$/i)).toBeInTheDocument();
      expect(within(rowOf("Google")).getByText(/^deployment$/i)).toBeInTheDocument();
      expect(within(rowOf("Company SSO")).queryByText(/^deployment$/i)).not.toBeInTheDocument();
    });

    it("shows whether a provider is active or disabled as text", async () => {
      renderProviders([google, {...github, enabled: false}, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(within(rowOf("GitHub")).getByText(/^disabled$/i)).toBeInTheDocument();
      expect(within(rowOf("GitHub")).queryByText(/^active$/i)).not.toBeInTheDocument();
      expect(within(rowOf("Company SSO")).getByText(/^active$/i)).toBeInTheDocument();
      expect(within(rowOf("Google")).getByText(/^active$/i)).toBeInTheDocument();
    });

    it("shows an error badge with the status message of a provider that does not work", async () => {
      renderProviders([google, companySso]);

      await screen.findByText("Company SSO");
      expect(within(rowOf("Company SSO")).getByText(/^error$/i)).toBeInTheDocument();
      expect(within(rowOf("Company SSO")).getByText(/discovery document unreachable/)).toBeInTheDocument();
      expect(within(rowOf("Google")).queryByText(/^error$/i)).not.toBeInTheDocument();
    });

    it("explains that there are no custom providers yet", async () => {
      renderProviders([google]);

      expect(await screen.findByText(/no custom providers yet/i)).toBeInTheDocument();
    });

    it("lists anonymous sign-in with a link to the anonymous access section", async () => {
      renderProviders([google]);

      const anonymousRow = await waitFor(() => rowOf("Anonymous sign-in"));
      expect(within(anonymousRow).getByRole("link", {name: /anonymous access/i})).toHaveAttribute("href", "/admin/access");
    });

    it("shows a loading indicator instead of the list while the providers are loading", () => {
      (API.getProviders as Mock).mockReturnValue(new Promise(() => {}));
      renderSection();

      expect(screen.getByRole("status", {name: /loading/i})).toBeInTheDocument();
      expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    });

    it("shows a load error and loads again on retry", async () => {
      (API.getProviders as Mock).mockRejectedValueOnce(new ApiError("unable to load auth providers", 500)).mockResolvedValue(providersResponse([google, github]));
      renderSection();

      expect(await screen.findByText(/couldn.t load settings/i)).toBeInTheDocument();
      expect(screen.queryByRole("switch")).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: /try again/i}));

      expect(await screen.findByRole("switch", {name: "GitHub"})).toBeInTheDocument();
      await waitFor(() => expect(API.getProviders).toHaveBeenCalledTimes(2));
    });
  });

  describe("switching providers on and off", () => {
    it("shows a switch per provider with the state confirmed by the server", async () => {
      renderProviders([google, {...github, enabled: false}, companySso]);

      expect(await screen.findByRole("switch", {name: "GitHub"})).toHaveAttribute("aria-checked", "false");
      expect(switchNamed("Company SSO")).toHaveAttribute("aria-checked", "true");
    });

    it("sends the inverted value for the clicked provider only", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...github, enabled: false});
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      await waitFor(() => expect(API.setProviderEnabled).toHaveBeenCalledTimes(1));
      expect(API.setProviderEnabled).toHaveBeenCalledWith("github", false);
    });

    it("keeps showing the confirmed value and shows 'Saving …' at the switch while saving", async () => {
      const request = deferred<AdminProviderDto>();
      (API.setProviderEnabled as Mock).mockReturnValue(request.promise);
      renderProviders([google, github, companySso]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-busy", "true"));
      expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "true");
      expect(within(rowOf("GitHub")).getByText(/^saving\s?…$/i)).toBeInTheDocument();
      // other providers are not affected by the pending request
      expect(switchNamed("Company SSO")).not.toHaveAttribute("aria-busy", "true");

      request.resolve({...github, enabled: false});
      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "false"));
      expect(switchNamed("GitHub")).not.toHaveAttribute("aria-busy", "true");
    });

    it("shows 'Saved' at the switch and announces the change once the server confirmed it", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...github, enabled: false});
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));

      expect(await within(rowOf("GitHub")).findByText(SAVED)).toBeInTheDocument();
      const regions = liveRegions();
      expect(regions).toHaveLength(1);
      expect(regions[0]).toHaveTextContent(/github/i);
      expect(regions[0]).toHaveTextContent(/saved/i);
    });

    it("uses one live region for all providers of the page", async () => {
      renderProviders([google, github, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(liveRegions()).toHaveLength(1);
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

    it("offers no switch for the provider the admin is signed in with and marks it with a badge", async () => {
      renderProviders([google, github]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(screen.queryByRole("switch", {name: "Google"})).not.toBeInTheDocument();
      expect(within(rowOf("Google")).getByText(SIGNED_IN_WITH_THIS)).toBeInTheDocument();
      expect(API.setProviderEnabled).not.toHaveBeenCalled();
    });

    it("marks only the provider the admin is signed in with", async () => {
      renderProviders([google, github, companySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(switchNamed("GitHub")).not.toHaveAttribute("aria-disabled", "true");
      expect(switchNamed("Company SSO")).not.toHaveAttribute("aria-disabled", "true");
      expect(screen.getAllByText(SIGNED_IN_WITH_THIS)).toHaveLength(1);
      expect(within(rowOf("GitHub")).queryByText(SIGNED_IN_WITH_THIS)).not.toBeInTheDocument();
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
      expect(within(rowOf("GitHub")).getByText(message)).toBeInTheDocument();
      expect(liveRegions()[0]).toHaveTextContent(message);
    });

    it("repeats the failed change when 'Try again' is clicked at the row", async () => {
      (API.setProviderEnabled as Mock).mockRejectedValueOnce(new ApiError("unable to change auth provider", 500)).mockResolvedValueOnce({...github, enabled: false});
      renderProviders([google, github]);

      await userEvent.click(await screen.findByRole("switch", {name: "GitHub"}));
      await userEvent.click(await within(rowOf("GitHub")).findByRole("button", {name: /try again/i}));

      await waitFor(() => expect(switchNamed("GitHub")).toHaveAttribute("aria-checked", "false"));
      expect(API.setProviderEnabled).toHaveBeenCalledTimes(2);
      expect(API.setProviderEnabled).toHaveBeenNthCalledWith(2, "github", false);
    });
  });

  describe("removing custom providers", () => {
    it("offers no way to remove providers configured by the deployment", async () => {
      renderProviders([google, github, healthySso]);

      await screen.findByRole("switch", {name: "GitHub"});
      expect(screen.queryByRole("button", {name: /remove google/i})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /remove github/i})).not.toBeInTheDocument();
      expect(within(rowOf("Company SSO")).getByRole("button", {name: /remove company sso/i})).toHaveTextContent(/^remove$/i);
    });

    it("locks the removal of the custom provider the admin is signed in with and says why", async () => {
      renderProviders([github, {...healthySso, current: true}]);

      const remove = await screen.findByRole("button", {name: /remove company sso/i});
      expect(remove).toHaveAttribute("aria-disabled", "true");
      expect(remove).toHaveAccessibleDescription(CANNOT_REMOVE_OWN);
      expect(within(rowOf("Company SSO")).getByText(CANNOT_REMOVE_OWN)).toBeInTheDocument();

      await userEvent.click(remove);

      expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument();
      expect(API.deleteProvider).not.toHaveBeenCalled();
    });

    it("asks for confirmation, names the provider and the consequences", async () => {
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");

      expect(dialog).toHaveAccessibleName(/remove company sso/i);
      expect(within(dialog).getByText(/can no longer sign in/i)).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: /^cancel$/i})).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: /^remove provider$/i})).toBeInTheDocument();
      expect(API.deleteProvider).not.toHaveBeenCalled();
    });

    it("offers to disable an active provider instead of removing it", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...healthySso, enabled: false});
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^disable instead$/i}));

      await waitFor(() => expect(API.setProviderEnabled).toHaveBeenCalledWith("company-sso", false));
      expect(API.deleteProvider).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument());
      await waitFor(() => expect(switchNamed("Company SSO")).toHaveAttribute("aria-checked", "false"));
    });

    it("does not offer to disable a provider that is already disabled", async () => {
      renderProviders([google, {...healthySso, enabled: false}]);

      const dialog = await openRemoveDialog("company sso");

      expect(within(dialog).queryByRole("button", {name: /disable instead/i})).not.toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: /^remove provider$/i})).toBeInTheDocument();
    });

    it("does not switch a provider while its removal is running", async () => {
      const request = deferred<void>();
      (API.deleteProvider as Mock).mockReturnValue(request.promise);
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^remove provider$/i}));
      await waitFor(() => expect(API.deleteProvider).toHaveBeenCalledTimes(1));

      expect(switchNamed("Company SSO")).toHaveAttribute("aria-disabled", "true");
      await userEvent.click(switchNamed("Company SSO"));

      expect(API.setProviderEnabled).not.toHaveBeenCalled();
      expect(switchNamed("Company SSO")).toHaveAttribute("aria-checked", "true");
      expect(screen.getByRole("button", {name: /remove company sso/i})).toHaveAttribute("aria-disabled", "true");
      request.resolve();
    });

    it("moves the focus to the switch of the provider after disabling it instead", async () => {
      (API.setProviderEnabled as Mock).mockResolvedValue({...healthySso, enabled: false});
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^disable instead$/i}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument());
      await waitFor(() => expect(switchNamed("Company SSO")).toHaveFocus());
    });

    it("returns the focus to 'Remove' when the removal is cancelled", async () => {
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^cancel$/i}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument());
      await waitFor(() => expect(screen.getByRole("button", {name: /remove company sso/i})).toHaveFocus());
    });

    it("moves the focus to the page title after the provider was removed", async () => {
      (API.deleteProvider as Mock).mockResolvedValue(undefined);
      renderProviders([google, github, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^remove provider$/i}));

      await waitFor(() => expect(screen.queryByRole("switch", {name: "Company SSO"})).not.toBeInTheDocument());
      await waitFor(() => expect(screen.getByRole("heading", {level: 1, name: "Sign-in providers"})).toHaveFocus());
    });

    it("removes the provider after confirming and takes it out of the list", async () => {
      (API.deleteProvider as Mock).mockResolvedValue(undefined);
      renderProviders([google, github, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^remove provider$/i}));

      await waitFor(() => expect(API.deleteProvider).toHaveBeenCalledWith("company-sso"));
      await waitFor(() => expect(screen.queryByRole("switch", {name: "Company SSO"})).not.toBeInTheDocument());
      expect(switchNamed("GitHub")).toBeInTheDocument();
    });

    it("keeps the provider when the removal is cancelled", async () => {
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^cancel$/i}));

      expect(API.deleteProvider).not.toHaveBeenCalled();
      expect(API.setProviderEnabled).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.queryByRole("dialog", {name: /remove company sso/i})).not.toBeInTheDocument());
      expect(switchNamed("Company SSO")).toBeInTheDocument();
    });

    it.each([
      ["NO_LOGIN_METHOD", NO_LOGIN_METHOD],
      ["SELF_LOCKOUT", SELF_LOCKOUT],
    ])("keeps the provider and explains the rejection %s when the server refuses the removal", async (code, message) => {
      (API.deleteProvider as Mock).mockRejectedValue(new ApiError("unable to delete auth provider", 422, code));
      renderProviders([google, healthySso]);

      const dialog = await openRemoveDialog("company sso");
      await userEvent.click(within(dialog).getByRole("button", {name: /^remove provider$/i}));

      expect(await within(rowOf("Company SSO")).findByText(message)).toBeInTheDocument();
      expect(switchNamed("Company SSO")).toBeInTheDocument();
    });
  });
});
