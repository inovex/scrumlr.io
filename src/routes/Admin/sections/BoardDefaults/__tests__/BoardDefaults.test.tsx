import {render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {initialInstanceSettingsState} from "store/features/instanceSettings";
import {AdminSettingsDto, InstanceSettings, InstanceSettingsState} from "store/features/instanceSettings/types";
import {AccessPolicy} from "store/features";
import {Admin} from "../../../Admin";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getInstanceTemplates: vi.fn(),
  },
}));

const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((res) => {
    resolve = res;
  });
  return {promise, resolve};
};

const serverSettings: InstanceSettings = {
  anonymousLoginEnabled: true,
  anonymousBoardCreationEnabled: true,
  anonymousJoinEnabled: true,
  anonymousCustomTemplatesEnabled: false,
  anonymousHistoryEnabled: false,
  boardDefaultAccessPolicy: "PUBLIC",
  allowedAccessPolicies: ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"],
  boardDefaultShowAuthors: true,
  boardDefaultShowNotesOfOtherUsers: true,
  boardDefaultShowNoteReactions: false,
  boardDefaultAllowStacking: true,
};

const POLICY_LABELS: Record<AccessPolicy, string> = {
  PUBLIC: "Open",
  BY_INVITE: "With Approval",
  BY_PASSPHRASE: "Password Protected",
};

const FLAG_LABELS = {
  showAuthors: "Show authors of notes",
  showNotesOfOtherUsers: "Show notes of other users",
  showNoteReactions: "Show note reactions",
  allowStacking: "Allow note repositioning",
};

const renderBoardDefaults = (settings: InstanceSettings = serverSettings, overwrite: Partial<InstanceSettingsState> = {}) => {
  (API.getSettings as Mock).mockResolvedValue({settings});
  // the navigation of the page loads the providers to warn about providers that don't work
  (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
  const store = getTestStore({
    auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true},
    instanceSettings: {...initialInstanceSettingsState, status: "loaded", settings, ...overwrite},
  });
  render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={["/admin/board-defaults"]}>
          <Routes>
            <Route path="/admin/*" element={<Admin />} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
  return store;
};

const defaultAccessGroup = () => screen.getByRole("radiogroup", {name: /default access/i});
const allowedAccessGroup = () => screen.getByRole("group", {name: /allowed access/i});
const defaultRadio = (policy: AccessPolicy) => within(defaultAccessGroup()).queryByRole("radio", {name: new RegExp(`^${POLICY_LABELS[policy]}`)});
const allowedSwitch = (policy: AccessPolicy) => within(allowedAccessGroup()).getByRole("switch", {name: new RegExp(`^${POLICY_LABELS[policy]}`)});
const flagSwitch = (label: string) => screen.getByRole("switch", {name: label});

// the order of the allowed policies is not part of the contract
const sentAllowedPolicies = () => {
  expect(API.updateSettings).toHaveBeenCalledTimes(1);
  const patch = (API.updateSettings as Mock).mock.calls[0][0] as InstanceSettings;
  expect(Object.keys(patch)).toEqual(["allowedAccessPolicies"]);
  return [...(patch.allowedAccessPolicies as string[])].sort();
};

describe("Board defaults section", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("shows the default access, the allowed access and the defaults for new boards confirmed by the server", async () => {
    renderBoardDefaults();

    expect(await screen.findByRole("heading", {level: 1, name: "Board defaults"})).toBeInTheDocument();
    expect(defaultRadio("PUBLIC")).toHaveAttribute("aria-checked", "true");
    expect(defaultRadio("BY_INVITE")).toHaveAttribute("aria-checked", "false");
    expect(allowedSwitch("PUBLIC")).toHaveAttribute("aria-checked", "true");
    expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-checked", "true");
    expect(allowedSwitch("BY_PASSPHRASE")).toHaveAttribute("aria-checked", "true");
    expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "true");
    expect(flagSwitch(FLAG_LABELS.showNotesOfOtherUsers)).toHaveAttribute("aria-checked", "true");
    expect(flagSwitch(FLAG_LABELS.showNoteReactions)).toHaveAttribute("aria-checked", "false");
    expect(flagSwitch(FLAG_LABELS.allowStacking)).toHaveAttribute("aria-checked", "true");
  });

  it("explains that existing and imported boards keep their settings", async () => {
    renderBoardDefaults();

    expect(await screen.findByText(/existing and imported boards keep their settings/i)).toBeInTheDocument();
  });

  it("offers only allowed access options as default", async () => {
    renderBoardDefaults({...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]});

    await screen.findByRole("heading", {level: 1, name: "Board defaults"});
    expect(defaultRadio("PUBLIC")).toBeInTheDocument();
    expect(defaultRadio("BY_INVITE")).toBeInTheDocument();
    expect(defaultRadio("BY_PASSPHRASE")).not.toBeInTheDocument();
    expect(allowedSwitch("BY_PASSPHRASE")).toHaveAttribute("aria-checked", "false");
  });

  it("choosing another default access sends only the new default", async () => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"}});
    renderBoardDefaults();

    await userEvent.click(defaultRadio("BY_INVITE")!);

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalledTimes(1));
    expect(API.updateSettings).toHaveBeenCalledWith({boardDefaultAccessPolicy: "BY_INVITE"});
    await waitFor(() => expect(defaultRadio("BY_INVITE")).toHaveAttribute("aria-checked", "true"));
    expect(defaultRadio("PUBLIC")).toHaveAttribute("aria-checked", "false");
  });

  it("keeps the confirmed default selected while the new default is saving", async () => {
    const request = deferred<AdminSettingsDto>();
    (API.updateSettings as Mock).mockReturnValue(request.promise);
    renderBoardDefaults();

    await userEvent.click(defaultRadio("BY_INVITE")!);

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalledTimes(1));
    expect(defaultRadio("PUBLIC")).toHaveAttribute("aria-checked", "true");
    expect(defaultRadio("BY_INVITE")).toHaveAttribute("aria-checked", "false");

    request.resolve({settings: {...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"}});
    await waitFor(() => expect(defaultRadio("BY_INVITE")).toHaveAttribute("aria-checked", "true"));
  });

  it.each([
    [FLAG_LABELS.showAuthors, "boardDefaultShowAuthors", false],
    [FLAG_LABELS.showNotesOfOtherUsers, "boardDefaultShowNotesOfOtherUsers", false],
    [FLAG_LABELS.showNoteReactions, "boardDefaultShowNoteReactions", true],
    [FLAG_LABELS.allowStacking, "boardDefaultAllowStacking", false],
  ])("clicking '%s' sends only %s with the inverted value", async (label, key, expectedValue) => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, [key]: expectedValue}});
    renderBoardDefaults();

    await userEvent.click(flagSwitch(label));

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalledTimes(1));
    expect(API.updateSettings).toHaveBeenCalledWith({[key]: expectedValue});
    await waitFor(() => expect(flagSwitch(label)).toHaveAttribute("aria-checked", String(expectedValue)));
  });

  it("keeps the previous value of a default and shows an error when saving fails", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 500));
    renderBoardDefaults();

    await userEvent.click(flagSwitch(FLAG_LABELS.showAuthors));

    expect(await screen.findByText(/couldn.t save the change/i)).toBeInTheDocument();
    expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "true");
  });

  it("allowing another access option sends the extended list of allowed options", async () => {
    const settings = {...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]};
    (API.updateSettings as Mock).mockResolvedValue({settings: {...settings, allowedAccessPolicies: ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"]}});
    renderBoardDefaults(settings);

    await userEvent.click(allowedSwitch("BY_PASSPHRASE"));

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalled());
    expect(sentAllowedPolicies()).toEqual(["BY_INVITE", "BY_PASSPHRASE", "PUBLIC"]);
    await waitFor(() => expect(allowedSwitch("BY_PASSPHRASE")).toHaveAttribute("aria-checked", "true"));
  });

  it("disallowing an access option sends the list without it", async () => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_PASSPHRASE"]}});
    renderBoardDefaults();

    await userEvent.click(allowedSwitch("BY_INVITE"));

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalled());
    expect(sentAllowedPolicies()).toEqual(["BY_PASSPHRASE", "PUBLIC"]);
    await waitFor(() => expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-checked", "false"));
  });

  it("does not let the default access option be disallowed", async () => {
    renderBoardDefaults({...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"});

    await screen.findByRole("heading", {level: 1, name: "Board defaults"});
    expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-disabled", "true");
    expect(allowedSwitch("PUBLIC")).not.toHaveAttribute("aria-disabled", "true");

    await userEvent.click(allowedSwitch("BY_INVITE"));

    expect(API.updateSettings).not.toHaveBeenCalled();
    expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-checked", "true");
  });

  it("with only one allowed access option it stays allowed and is the only default choice", async () => {
    renderBoardDefaults({...serverSettings, boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["BY_INVITE"]});

    await screen.findByRole("heading", {level: 1, name: "Board defaults"});
    expect(within(defaultAccessGroup()).getAllByRole("radio")).toHaveLength(1);
    expect(defaultRadio("BY_INVITE")).toHaveAttribute("aria-checked", "true");
    expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-disabled", "true");

    await userEvent.click(allowedSwitch("BY_INVITE"));

    expect(API.updateSettings).not.toHaveBeenCalled();
  });

  it("explains that the default access must stay allowed when the server rejects with DEFAULT_POLICY_NOT_ALLOWED", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 422, "DEFAULT_POLICY_NOT_ALLOWED"));
    renderBoardDefaults();

    await userEvent.click(allowedSwitch("BY_INVITE"));

    expect(await screen.findByText(/the default access must stay allowed/i)).toBeInTheDocument();
    expect(allowedSwitch("BY_INVITE")).toHaveAttribute("aria-checked", "true");
  });

  it("explains that one access option must stay allowed when the server rejects with NO_ALLOWED_POLICY", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 422, "NO_ALLOWED_POLICY"));
    renderBoardDefaults();

    await userEvent.click(allowedSwitch("BY_PASSPHRASE"));

    expect(await screen.findByText(/at least one access option must stay allowed/i)).toBeInTheDocument();
    expect(allowedSwitch("BY_PASSPHRASE")).toHaveAttribute("aria-checked", "true");
  });

  it("shows a load error instead of the settings and loads again on retry", async () => {
    renderBoardDefaults({}, {status: "error", errorCode: "UNKNOWN"});
    (API.getSettings as Mock).mockRejectedValue(new ApiError("unable to load instance settings", 500));

    expect(await screen.findByText(/couldn.t load settings/i)).toBeInTheDocument();
    expect(screen.queryByRole("radio")).not.toBeInTheDocument();
    const callsBeforeRetry = (API.getSettings as Mock).mock.calls.length;

    await userEvent.click(screen.getByRole("button", {name: /try again/i}));

    await waitFor(() => expect((API.getSettings as Mock).mock.calls.length).toBeGreaterThan(callsBeforeRetry));
  });
});
