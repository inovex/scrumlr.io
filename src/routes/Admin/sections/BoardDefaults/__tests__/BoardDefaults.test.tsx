import {cleanup, render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import {Toast} from "utils/Toast";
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
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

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

const DEFAULT_LOCKED_REASON = /default access cannot be disallowed/i;
const NOT_ALLOWED_REASON = /only allowed access options can be the default/i;
const SAVE_ERROR = /couldn.t save the change/i;
const LEAVE_DIALOG = /discard unsaved changes/i;

const renderBoardDefaults = (settings: InstanceSettings = serverSettings, overwrite: Partial<InstanceSettingsState> = {}) => {
  (API.getSettings as Mock).mockResolvedValue({settings});
  // the navigation of the page loads the providers to warn about providers that don't work
  (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
  (API.getInstanceTemplates as Mock).mockResolvedValue([]);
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

// the card "Access policies" is one form: a table with the columns Policy, Allowed and Default plus Save/Discard in its footer
const policiesForm = () => screen.getByRole("form", {name: /access policies/i});
const policiesTable = () => within(policiesForm()).getByRole("table");
const policyRow = (policy: AccessPolicy) => {
  const row = within(policiesTable())
    .getAllByRole("row")
    .find((candidate) => within(candidate).queryByText(POLICY_LABELS[policy]));
  if (!row) throw new Error(`no row for ${policy}`);
  return row;
};
// "Allowed" may be a checkbox or a switch; both report their state via checked/aria-checked
const allowedControl = (policy: AccessPolicy) => within(policyRow(policy)).queryByRole("checkbox") ?? within(policyRow(policy)).getByRole("switch");
const defaultRadio = (policy: AccessPolicy) => within(policyRow(policy)).getByRole("radio");
const saveButton = () => within(policiesForm()).getByRole("button", {name: /^save$/i});
const discardButton = () => within(policiesForm()).getByRole("button", {name: /^discard changes$/i});

// controls that can't be used are either disabled or marked with aria-disabled (and then stay focusable)
const isUnavailable = (element: HTMLElement) => (element as HTMLButtonElement).disabled === true || element.getAttribute("aria-disabled") === "true";

const newBoardsCard = () => screen.getByRole("group", {name: /new boards/i});
const flagSwitch = (label: string) => within(newBoardsCard()).getByRole("switch", {name: label});

const liveRegion = () => document.querySelector('[aria-live="polite"]');

// the request body of the single save of the access policies
const sentPolicies = () => {
  expect(API.updateSettings).toHaveBeenCalledTimes(1);
  const patch = (API.updateSettings as Mock).mock.calls[0][0] as InstanceSettings;
  return {
    keys: Object.keys(patch).sort(),
    defaultPolicy: patch.boardDefaultAccessPolicy,
    // the order of the allowed policies is not part of the contract
    allowed: [...((patch.allowedAccessPolicies as string[] | undefined) ?? [])].sort(),
  };
};

describe("Board defaults section", () => {
  beforeEach(() => {
    // host element of dialogs, provided by index.html in the app
    const portal = document.createElement("div");
    portal.setAttribute("id", "portal");
    document.body.appendChild(portal);
  });

  afterEach(() => {
    document.getElementById("portal")?.remove();
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
  });

  it("explains that existing and imported boards keep their settings", async () => {
    renderBoardDefaults();

    expect(await screen.findByText(/existing and imported boards keep their settings/i)).toBeInTheDocument();
  });

  describe("access policies", () => {
    it("shows every access policy as a row of one table with the columns policy, allowed and default", async () => {
      renderBoardDefaults({...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]});

      expect(await screen.findByRole("heading", {level: 1, name: "Board defaults"})).toBeInTheDocument();
      expect(within(policiesTable()).getByRole("columnheader", {name: /policy/i})).toBeInTheDocument();
      expect(within(policiesTable()).getByRole("columnheader", {name: /allowed/i})).toBeInTheDocument();
      expect(within(policiesTable()).getByRole("columnheader", {name: /default/i})).toBeInTheDocument();

      expect(allowedControl("PUBLIC")).toBeChecked();
      expect(allowedControl("BY_INVITE")).toBeChecked();
      expect(allowedControl("BY_PASSPHRASE")).not.toBeChecked();
      expect(defaultRadio("PUBLIC")).toBeChecked();
      expect(defaultRadio("BY_INVITE")).not.toBeChecked();
      // a policy that is not allowed keeps its row and its radio, it just can't be chosen
      expect(defaultRadio("BY_PASSPHRASE")).not.toBeChecked();
    });

    it("names the table after the card and heads each row with its policy", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      const table = within(policiesForm()).getByRole("table", {name: /access policies/i});
      for (const policy of ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"] as AccessPolicy[]) {
        expect(within(table).getByRole("rowheader", {name: new RegExp(`^${POLICY_LABELS[policy]}`)})).toBeInTheDocument();
      }
    });

    it("offers to discard only while there are changes", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(within(policiesForm()).queryByRole("button", {name: /^discard changes$/i})).not.toBeInTheDocument();

      await userEvent.click(allowedControl("BY_INVITE"));
      expect(discardButton()).toBeInTheDocument();

      await userEvent.click(allowedControl("BY_INVITE"));
      expect(within(policiesForm()).queryByRole("button", {name: /^discard changes$/i})).not.toBeInTheDocument();
    });

    it("offers no save while nothing was changed", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(isUnavailable(saveButton())).toBe(true);
    });

    it("does not save when the allowed policies or the default are changed, but offers to save", async () => {
      renderBoardDefaults();

      await userEvent.click(allowedControl("BY_INVITE"));
      await userEvent.click(defaultRadio("BY_PASSPHRASE"));

      expect(allowedControl("BY_INVITE")).not.toBeChecked();
      expect(defaultRadio("BY_PASSPHRASE")).toBeChecked();
      expect(defaultRadio("PUBLIC")).not.toBeChecked();
      expect(API.updateSettings).not.toHaveBeenCalled();
      expect(isUnavailable(saveButton())).toBe(false);
    });

    it("offers no save again when a change is undone by hand", async () => {
      renderBoardDefaults();

      await userEvent.click(allowedControl("BY_INVITE"));
      expect(isUnavailable(saveButton())).toBe(false);
      await userEvent.click(allowedControl("BY_INVITE"));

      expect(isUnavailable(saveButton())).toBe(true);
    });

    it("does not let a policy that is not allowed become the default and tells why", async () => {
      renderBoardDefaults({...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_INVITE"]});

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(isUnavailable(defaultRadio("BY_PASSPHRASE"))).toBe(true);
      expect(defaultRadio("BY_PASSPHRASE")).toHaveAccessibleDescription(NOT_ALLOWED_REASON);
      expect(isUnavailable(defaultRadio("BY_INVITE"))).toBe(false);

      await userEvent.click(defaultRadio("BY_PASSPHRASE"));

      expect(defaultRadio("BY_PASSPHRASE")).not.toBeChecked();
      expect(defaultRadio("PUBLIC")).toBeChecked();
    });

    it("makes a policy unavailable as default as soon as it is disallowed", async () => {
      renderBoardDefaults();

      await userEvent.click(allowedControl("BY_INVITE"));

      expect(isUnavailable(defaultRadio("BY_INVITE"))).toBe(true);
      expect(defaultRadio("BY_INVITE")).toHaveAccessibleDescription(NOT_ALLOWED_REASON);
    });

    it("does not let the default be disallowed, keeps it shown as allowed and tells why", async () => {
      renderBoardDefaults({...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"});

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(isUnavailable(allowedControl("BY_INVITE"))).toBe(true);
      expect(allowedControl("BY_INVITE")).toBeChecked();
      expect(allowedControl("BY_INVITE")).toHaveAccessibleDescription(DEFAULT_LOCKED_REASON);
      expect(isUnavailable(allowedControl("PUBLIC"))).toBe(false);

      await userEvent.click(allowedControl("BY_INVITE"));

      expect(allowedControl("BY_INVITE")).toBeChecked();
      expect(isUnavailable(saveButton())).toBe(true);
    });

    it("keeps the locked allowed control of the default focusable", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      const locked = allowedControl("PUBLIC");
      expect(locked).not.toBeDisabled();
      locked.focus();
      expect(locked).toHaveFocus();
    });

    it("moves the lock to the newly chosen default before saving", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));

      expect(isUnavailable(allowedControl("BY_INVITE"))).toBe(true);
      expect(isUnavailable(allowedControl("PUBLIC"))).toBe(false);
    });

    it("saves a new default together with disallowing the old default in one request", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, boardDefaultAccessPolicy: "BY_INVITE", allowedAccessPolicies: ["BY_INVITE", "BY_PASSPHRASE"]}});
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(allowedControl("PUBLIC"));
      await userEvent.click(saveButton());

      await waitFor(() => expect(API.updateSettings).toHaveBeenCalled());
      expect(sentPolicies()).toEqual({
        keys: ["allowedAccessPolicies", "boardDefaultAccessPolicy"],
        defaultPolicy: "BY_INVITE",
        allowed: ["BY_INVITE", "BY_PASSPHRASE"],
      });
    });

    it("sends the default together with the allowed policies even if only the allowed policies changed", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, allowedAccessPolicies: ["PUBLIC", "BY_PASSPHRASE"]}});
      renderBoardDefaults();

      await userEvent.click(allowedControl("BY_INVITE"));
      await userEvent.click(saveButton());

      await waitFor(() => expect(API.updateSettings).toHaveBeenCalled());
      expect(sentPolicies()).toEqual({keys: ["allowedAccessPolicies", "boardDefaultAccessPolicy"], defaultPolicy: "PUBLIC", allowed: ["BY_PASSPHRASE", "PUBLIC"]});
    });

    it("shows the values confirmed by the server after saving, offers no further save and announces it without a toast", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"}});
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(saveButton());

      await waitFor(() => expect(isUnavailable(saveButton())).toBe(true));
      expect(defaultRadio("BY_INVITE")).toBeChecked();
      expect(within(policiesForm()).getByText(/^saved$/i)).toBeInTheDocument();
      expect(liveRegion()).toHaveTextContent(/access policies/i);
      expect(liveRegion()).toHaveTextContent(/saved/i);
      expect(Toast.success).not.toHaveBeenCalled();
    });

    it("sends the changes only once while saving", async () => {
      const request = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockReturnValue(request.promise);
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(saveButton());
      await waitFor(() => expect(saveButton()).toHaveAttribute("aria-busy", "true"));
      await userEvent.click(saveButton());

      expect(API.updateSettings).toHaveBeenCalledTimes(1);
      request.resolve({settings: {...serverSettings, boardDefaultAccessPolicy: "BY_INVITE"}});
      await waitFor(() => expect(saveButton()).not.toHaveAttribute("aria-busy", "true"));
    });

    it("discarding restores the values of the server without saving", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(allowedControl("PUBLIC"));
      await userEvent.click(discardButton());

      expect(defaultRadio("PUBLIC")).toBeChecked();
      expect(defaultRadio("BY_INVITE")).not.toBeChecked();
      expect(allowedControl("PUBLIC")).toBeChecked();
      expect(isUnavailable(saveButton())).toBe(true);
      expect(API.updateSettings).not.toHaveBeenCalled();
    });

    it.each([
      ["DEFAULT_POLICY_NOT_ALLOWED", /the default access must stay allowed/i],
      ["NO_ALLOWED_POLICY", /at least one access option must stay allowed/i],
      [undefined, SAVE_ERROR],
    ])("explains a rejected save with code %s in the card and keeps the changes to fix them", async (code, message) => {
      (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", code ? 422 : 500, code));
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(saveButton());

      expect(await within(policiesForm()).findByText(message)).toBeInTheDocument();
      expect(defaultRadio("BY_INVITE")).toBeChecked();
      expect(isUnavailable(saveButton())).toBe(false);
      expect(Toast.error).not.toHaveBeenCalled();
    });

    it("contains no switches that save immediately", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      for (const policy of ["PUBLIC", "BY_INVITE", "BY_PASSPHRASE"] as AccessPolicy[]) {
        if (!isUnavailable(allowedControl(policy))) await userEvent.click(allowedControl(policy));
      }
      expect(API.updateSettings).not.toHaveBeenCalled();
    });
  });

  describe("leaving with unsaved access policies", () => {
    const templatesLink = () => within(screen.getByRole("navigation", {name: "Administration"})).getByRole("link", {name: /^templates/i});

    it("leaves without asking when nothing was changed", async () => {
      renderBoardDefaults();

      await userEvent.click(templatesLink());

      expect(await screen.findByRole("heading", {level: 1, name: "Templates"})).toBeInTheDocument();
      expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument();
    });

    it("asks before leaving and stays with the changes when editing is continued", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(templatesLink());

      const dialog = await screen.findByRole("dialog", {name: LEAVE_DIALOG});
      await userEvent.click(within(dialog).getByRole("button", {name: /^keep editing$/i}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument());
      expect(screen.getByRole("heading", {level: 1, name: "Board defaults"})).toBeInTheDocument();
      expect(defaultRadio("BY_INVITE")).toBeChecked();
      expect(API.updateSettings).not.toHaveBeenCalled();
    });

    it("leaves without saving when the changes are discarded", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(templatesLink());
      const dialog = await screen.findByRole("dialog", {name: LEAVE_DIALOG});
      await userEvent.click(within(dialog).getByRole("button", {name: /^discard changes$/i}));

      expect(await screen.findByRole("heading", {level: 1, name: "Templates"})).toBeInTheDocument();
      expect(API.updateSettings).not.toHaveBeenCalled();
    });

    it("lets a link be opened elsewhere with a modifier key without asking", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      const user = userEvent.setup();
      await user.keyboard("{Control>}");
      await user.click(templatesLink());
      await user.keyboard("{/Control}");

      expect(screen.queryByRole("dialog", {name: LEAVE_DIALOG})).not.toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: "Board defaults"})).toBeInTheDocument();
      expect(defaultRadio("BY_INVITE")).toBeChecked();
    });

    it("asks before leaving via the breadcrumb", async () => {
      renderBoardDefaults();

      await userEvent.click(defaultRadio("BY_INVITE"));
      await userEvent.click(within(screen.getByRole("navigation", {name: "Breadcrumb"})).getByRole("link", {name: "Administration"}));

      expect(await screen.findByRole("dialog", {name: LEAVE_DIALOG})).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: "Board defaults"})).toBeInTheDocument();
    });

    it("asks the browser to confirm closing the page only while there are unsaved changes", async () => {
      renderBoardDefaults();
      await screen.findByRole("heading", {level: 1, name: "Board defaults"});

      const clean = new Event("beforeunload", {cancelable: true});
      window.dispatchEvent(clean);
      expect(clean.defaultPrevented).toBe(false);

      await userEvent.click(defaultRadio("BY_INVITE"));
      const dirty = new Event("beforeunload", {cancelable: true});
      window.dispatchEvent(dirty);
      expect(dirty.defaultPrevented).toBe(true);
    });
  });

  describe("new boards", () => {
    it("shows the defaults for new boards confirmed by the server", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "true");
      expect(flagSwitch(FLAG_LABELS.showNotesOfOtherUsers)).toHaveAttribute("aria-checked", "true");
      expect(flagSwitch(FLAG_LABELS.showNoteReactions)).toHaveAttribute("aria-checked", "false");
      expect(flagSwitch(FLAG_LABELS.allowStacking)).toHaveAttribute("aria-checked", "true");
    });

    it("has no save button, because its switches save immediately", async () => {
      renderBoardDefaults();

      await screen.findByRole("heading", {level: 1, name: "Board defaults"});
      expect(within(newBoardsCard()).queryByRole("button", {name: /^save$/i})).not.toBeInTheDocument();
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

    it("shows 'Saved' at the switch once the server confirmed the change, without a toast", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, boardDefaultShowAuthors: false}});
      renderBoardDefaults();

      await userEvent.click(flagSwitch(FLAG_LABELS.showAuthors));

      await waitFor(() => expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "false"));
      expect(within(newBoardsCard()).getByText(/^saved$/i)).toBeInTheDocument();
      expect(liveRegion()).toHaveTextContent(/show authors of notes/i);
      expect(Toast.success).not.toHaveBeenCalled();
    });

    it("keeps the previous value, explains the error at the switch and repeats the change on 'Try again'", async () => {
      (API.updateSettings as Mock).mockRejectedValueOnce(new ApiError("unable to update instance settings", 500));
      (API.updateSettings as Mock).mockResolvedValueOnce({settings: {...serverSettings, boardDefaultShowAuthors: false}});
      renderBoardDefaults();

      await userEvent.click(flagSwitch(FLAG_LABELS.showAuthors));

      await waitFor(() => expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAccessibleDescription(SAVE_ERROR));
      expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "true");

      await userEvent.click(within(newBoardsCard()).getByRole("button", {name: /try again/i}));

      await waitFor(() => expect(flagSwitch(FLAG_LABELS.showAuthors)).toHaveAttribute("aria-checked", "false"));
      expect(API.updateSettings).toHaveBeenNthCalledWith(2, {boardDefaultShowAuthors: false});
    });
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
