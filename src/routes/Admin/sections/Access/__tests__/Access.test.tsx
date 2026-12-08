import {cleanup, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {API} from "api";
import {ApiError} from "api/apiError";
import {render} from "testUtils";
import getTestStore from "utils/test/getTestStore";
import {initialInstanceSettingsState} from "store/features/instanceSettings";
import {AdminSettingsDto, InstanceSettings, InstanceSettingsState} from "store/features/instanceSettings/types";
import {Access} from "../Access";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
  },
}));

const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};

const serverSettings: InstanceSettings = {
  anonymousLoginEnabled: true,
  anonymousBoardCreationEnabled: true,
  anonymousJoinEnabled: true,
  anonymousCustomTemplatesEnabled: false,
  anonymousHistoryEnabled: false,
};

// labels may start with a capital letter
const LABELS = {
  anonymousLogin: /^allow anonymous sign-in$/i,
  createBoards: /^create boards$/i,
  joinBoards: /^join boards$/i,
  customTemplates: /^create custom templates$/i,
  history: /^see their board history$/i,
};

const DEPENDENT_LABELS = [LABELS.createBoards, LABELS.joinBoards, LABELS.customTemplates, LABELS.history];

const DEPENDENCY_HINT = /these settings only apply while anonymous sign-in is allowed/i;
const SAVE_ERROR = /couldn.t save the change/i;

const TURN_OFF_DIALOG = /turn off anonymous sign-in\?/i;
const TURN_OFF_ACCEPT = /^turn off anonymous sign-in$/i;

const renderAccess = (settings: InstanceSettings = serverSettings, overwrite: Partial<InstanceSettingsState> = {}) => {
  // the section may (re)load the settings when it is opened; the server returns the same values
  (API.getSettings as Mock).mockResolvedValue({settings});
  const store = getTestStore({
    auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true},
    instanceSettings: {...initialInstanceSettingsState, status: "loaded", settings, ...overwrite},
  });
  render(
    <Provider store={store}>
      <Access />
    </Provider>
  );
  return store;
};

const switchNamed = (name: RegExp) => screen.getByRole("switch", {name});

const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));

// host element of dialogs, provided by index.html in the app
const addPortal = () => {
  const portal = document.createElement("div");
  portal.setAttribute("id", "portal");
  document.body.appendChild(portal);
};

describe("Anonymous access section", () => {
  beforeEach(() => {
    addPortal();
    // the server confirms unchanged values unless a test expects a specific answer
    (API.updateSettings as Mock).mockResolvedValue({settings: serverSettings});
  });

  afterEach(() => {
    document.getElementById("portal")?.remove();
    // also drops queued one-time results of a test that ended early
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
  });

  it("shows the five access switches with the values confirmed by the server", async () => {
    renderAccess();

    expect(await screen.findByRole("heading", {level: 1, name: "Anonymous access"})).toBeInTheDocument();
    expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "true");
    expect(switchNamed(LABELS.createBoards)).toHaveAttribute("aria-checked", "true");
    expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "true");
    expect(switchNamed(LABELS.customTemplates)).toHaveAttribute("aria-checked", "false");
    expect(switchNamed(LABELS.history)).toHaveAttribute("aria-checked", "false");
  });

  it("explains the effect of the settings with description texts", async () => {
    renderAccess();

    expect(await screen.findByText("People can join with just a display name.")).toBeInTheDocument();
    expect(screen.getByText("Sessions already running are not affected.")).toBeInTheDocument();
  });

  it("groups the four anonymous permissions below the main switch", async () => {
    renderAccess();

    const permissions = await screen.findByRole("group", {name: /anonymous users may/i});
    DEPENDENT_LABELS.forEach((label) => {
      expect(within(permissions).getByRole("switch", {name: label})).toBeInTheDocument();
    });
    expect(within(permissions).queryByRole("switch", {name: LABELS.anonymousLogin})).not.toBeInTheDocument();
  });

  it.each([
    [LABELS.createBoards, "anonymousBoardCreationEnabled", false],
    [LABELS.joinBoards, "anonymousJoinEnabled", false],
    [LABELS.customTemplates, "anonymousCustomTemplatesEnabled", true],
    [LABELS.history, "anonymousHistoryEnabled", true],
  ])("clicking '%s' sends only %s with the inverted value", async (label, key, expectedValue) => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, [key]: expectedValue}});
    renderAccess();

    await userEvent.click(switchNamed(label));

    await waitFor(() => expect(API.updateSettings).toHaveBeenCalledTimes(1));
    expect(API.updateSettings).toHaveBeenCalledWith({[key]: expectedValue});
  });

  it("keeps showing the confirmed value and marks the switch busy while saving", async () => {
    const request = deferred<AdminSettingsDto>();
    (API.updateSettings as Mock).mockReturnValue(request.promise);
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));

    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-busy", "true"));
    expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText(/^saving\s?…$/i)).toBeInTheDocument();
    // other switches are not affected by the pending request
    expect(switchNamed(LABELS.createBoards)).not.toHaveAttribute("aria-busy", "true");

    request.resolve({settings: {...serverSettings, anonymousJoinEnabled: false}});
  });

  it("shows the new value and 'Saved' once the server confirmed the change and announces it", async () => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, anonymousJoinEnabled: false}});
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));

    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "false"));
    expect(switchNamed(LABELS.joinBoards)).not.toHaveAttribute("aria-busy", "true");
    expect(screen.getByText(/^saved$/i)).toBeInTheDocument();
    const regions = liveRegions();
    expect(regions).toHaveLength(1);
    expect(regions[0]).toHaveTextContent(/join boards/i);
    expect(regions[0]).toHaveTextContent(/saved/i);
  });

  it("does not send a second update for a switch while its first update is still saving", async () => {
    const request = deferred<AdminSettingsDto>();
    (API.updateSettings as Mock).mockReturnValue(request.promise);
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));
    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-busy", "true"));
    await userEvent.click(switchNamed(LABELS.joinBoards));

    expect(API.updateSettings).toHaveBeenCalledTimes(1);
    request.resolve({settings: {...serverSettings, anonymousJoinEnabled: false}});
  });

  it("keeps the previous value and shows an error message at the switch when saving fails", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 500));
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));

    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAccessibleDescription(SAVE_ERROR));
    expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "true");
    expect(switchNamed(LABELS.joinBoards)).not.toHaveAttribute("aria-busy", "true");
    expect(liveRegions()[0]).toHaveTextContent(SAVE_ERROR);
  });

  it("repeats the failed update when 'Try again' is clicked", async () => {
    (API.updateSettings as Mock).mockRejectedValueOnce(new ApiError("unable to update instance settings", 500));
    (API.updateSettings as Mock).mockResolvedValueOnce({settings: {...serverSettings, anonymousJoinEnabled: false}});
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));
    await userEvent.click(await screen.findByRole("button", {name: /try again/i}));

    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "false"));
    expect(API.updateSettings).toHaveBeenCalledTimes(2);
    expect(API.updateSettings).toHaveBeenNthCalledWith(1, {anonymousJoinEnabled: false});
    expect(API.updateSettings).toHaveBeenNthCalledWith(2, {anonymousJoinEnabled: false});
    expect(switchNamed(LABELS.joinBoards)).not.toHaveAccessibleDescription(SAVE_ERROR);
  });

  it("explains that at least one sign-in method must stay enabled when the server rejects with NO_LOGIN_METHOD", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 422, "NO_LOGIN_METHOD"));
    // joining is off, so turning off anonymous sign-in needs no confirmation
    renderAccess({...serverSettings, anonymousJoinEnabled: false});

    await userEvent.click(switchNamed(LABELS.anonymousLogin));

    await waitFor(() => expect(switchNamed(LABELS.anonymousLogin)).toHaveAccessibleDescription(/at least one sign-in method must stay enabled/i));
    expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "true");
  });

  describe("while anonymous sign-in is off", () => {
    const loginOff = {...serverSettings, anonymousLoginEnabled: false};

    it("locks the four anonymous permissions and keeps their values", async () => {
      renderAccess(loginOff);

      expect((await screen.findAllByText(DEPENDENCY_HINT)).length).toBeGreaterThan(0);
      expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "false");
      expect(switchNamed(LABELS.anonymousLogin)).not.toHaveAttribute("aria-disabled", "true");
      DEPENDENT_LABELS.forEach((label) => {
        expect(switchNamed(label)).toHaveAttribute("aria-disabled", "true");
      });
      // locked switches still show their stored value
      expect(switchNamed(LABELS.createBoards)).toHaveAttribute("aria-checked", "true");
      expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "true");
    });

    it("keeps the locked permissions focusable", async () => {
      renderAccess(loginOff);

      const locked = switchNamed(LABELS.createBoards);
      expect(locked).not.toBeDisabled();
      locked.focus();
      expect(locked).toHaveFocus();
    });

    it("tells screen readers why the anonymous permissions are locked", async () => {
      renderAccess(loginOff);

      await screen.findAllByText(DEPENDENCY_HINT);
      DEPENDENT_LABELS.forEach((label) => {
        expect(switchNamed(label)).toHaveAccessibleDescription(DEPENDENCY_HINT);
      });
      expect(switchNamed(LABELS.anonymousLogin)).not.toHaveAccessibleDescription(DEPENDENCY_HINT);
    });

    it("ignores clicks on the anonymous permissions", async () => {
      renderAccess(loginOff);

      await userEvent.click(switchNamed(LABELS.joinBoards));

      expect(API.updateSettings).not.toHaveBeenCalled();
    });

    it("turns anonymous sign-in on without asking", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...loginOff, anonymousLoginEnabled: true}});
      renderAccess(loginOff);

      await userEvent.click(switchNamed(LABELS.anonymousLogin));

      await waitFor(() => expect(API.updateSettings).toHaveBeenCalledWith({anonymousLoginEnabled: true}));
      expect(screen.queryByRole("dialog", {name: TURN_OFF_DIALOG})).not.toBeInTheDocument();
    });
  });

  it("does not show the dependency hint while anonymous sign-in is allowed", async () => {
    renderAccess();

    await screen.findByRole("heading", {level: 1, name: "Anonymous access"});
    expect(screen.queryByText(DEPENDENCY_HINT)).not.toBeInTheDocument();
    DEPENDENT_LABELS.forEach((label) => {
      expect(switchNamed(label)).not.toHaveAttribute("aria-disabled", "true");
    });
  });

  describe("turning off anonymous sign-in", () => {
    it("asks for confirmation and names the consequences when anonymous users may join boards", async () => {
      renderAccess();

      await userEvent.click(switchNamed(LABELS.anonymousLogin));

      const dialog = await screen.findByRole("dialog", {name: TURN_OFF_DIALOG});
      expect(dialog).toHaveTextContent(/no longer join/i);
      expect(within(dialog).getByRole("button", {name: /^cancel$/i})).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: TURN_OFF_ACCEPT})).toBeInTheDocument();
      expect(API.updateSettings).not.toHaveBeenCalled();
    });

    it("changes nothing when the confirmation is cancelled", async () => {
      renderAccess();

      await userEvent.click(switchNamed(LABELS.anonymousLogin));
      const dialog = await screen.findByRole("dialog", {name: TURN_OFF_DIALOG});
      await userEvent.click(within(dialog).getByRole("button", {name: /^cancel$/i}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: TURN_OFF_DIALOG})).not.toBeInTheDocument());
      expect(API.updateSettings).not.toHaveBeenCalled();
      expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "true");
    });

    it("saves after the confirmation and shows the new value only once the server confirmed it", async () => {
      const request = deferred<AdminSettingsDto>();
      (API.updateSettings as Mock).mockReturnValue(request.promise);
      renderAccess();

      await userEvent.click(switchNamed(LABELS.anonymousLogin));
      const dialog = await screen.findByRole("dialog", {name: TURN_OFF_DIALOG});
      await userEvent.click(within(dialog).getByRole("button", {name: TURN_OFF_ACCEPT}));

      await waitFor(() => expect(API.updateSettings).toHaveBeenCalledTimes(1));
      expect(API.updateSettings).toHaveBeenCalledWith({anonymousLoginEnabled: false});
      expect(screen.queryByRole("dialog", {name: TURN_OFF_DIALOG})).not.toBeInTheDocument();
      expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "true");

      request.resolve({settings: {...serverSettings, anonymousLoginEnabled: false}});

      await waitFor(() => expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "false"));
    });

    it("turns it off without asking when anonymous users may not join boards", async () => {
      (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, anonymousJoinEnabled: false, anonymousLoginEnabled: false}});
      renderAccess({...serverSettings, anonymousJoinEnabled: false});

      await userEvent.click(switchNamed(LABELS.anonymousLogin));

      await waitFor(() => expect(API.updateSettings).toHaveBeenCalledWith({anonymousLoginEnabled: false}));
      expect(screen.queryByRole("dialog", {name: TURN_OFF_DIALOG})).not.toBeInTheDocument();
    });
  });

  it("shows a load error instead of switches and loads again on retry", async () => {
    (API.getSettings as Mock).mockRejectedValue(new ApiError("unable to load instance settings", 500));
    const store = getTestStore({
      auth: {user: {id: "admin-id", name: "Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true},
      instanceSettings: {...initialInstanceSettingsState, status: "error", errorCode: "UNKNOWN"},
    });
    render(
      <Provider store={store}>
        <Access />
      </Provider>
    );

    expect(await screen.findByText(/couldn.t load settings/i)).toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
    const callsBeforeRetry = (API.getSettings as Mock).mock.calls.length;

    await userEvent.click(screen.getByRole("button", {name: /try again/i}));

    await waitFor(() => expect((API.getSettings as Mock).mock.calls.length).toBeGreaterThan(callsBeforeRetry));
  });
});
