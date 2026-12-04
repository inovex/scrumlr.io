import {screen, waitFor} from "@testing-library/react";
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

const LABELS = {
  anonymousLogin: "Allow anonymous sign-in",
  createBoards: "create boards",
  joinBoards: "join boards",
  customTemplates: "create custom templates",
  history: "see their board history",
};

const DEPENDENT_LABELS = [LABELS.createBoards, LABELS.joinBoards, LABELS.customTemplates, LABELS.history];

const DEPENDENCY_HINT = /these settings only apply while anonymous sign-in is allowed/i;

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

const switchNamed = (name: string) => screen.getByRole("switch", {name});

describe("Access section", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("shows the five access switches with the values confirmed by the server", async () => {
    renderAccess();

    expect(await screen.findByRole("heading", {level: 2, name: "Access"})).toBeInTheDocument();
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
    expect(screen.getByText(/anonymous users may/i)).toBeInTheDocument();
  });

  it.each([
    [LABELS.anonymousLogin, "anonymousLoginEnabled", false],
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
    // other switches are not affected by the pending request
    expect(switchNamed(LABELS.createBoards)).not.toHaveAttribute("aria-busy", "true");

    request.resolve({settings: {...serverSettings, anonymousJoinEnabled: false}});
  });

  it("shows the new value once the server confirmed the change", async () => {
    (API.updateSettings as Mock).mockResolvedValue({settings: {...serverSettings, anonymousJoinEnabled: false}});
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));

    await waitFor(() => expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "false"));
    expect(switchNamed(LABELS.joinBoards)).not.toHaveAttribute("aria-busy", "true");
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

  it("keeps the previous value and shows an error message when saving fails", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 500));
    renderAccess();

    await userEvent.click(switchNamed(LABELS.joinBoards));

    expect(await screen.findByText(/couldn.t save the change/i)).toBeInTheDocument();
    expect(switchNamed(LABELS.joinBoards)).toHaveAttribute("aria-checked", "true");
    expect(switchNamed(LABELS.joinBoards)).not.toHaveAttribute("aria-busy", "true");
  });

  it("explains that at least one sign-in method must stay enabled when the server rejects with NO_LOGIN_METHOD", async () => {
    (API.updateSettings as Mock).mockRejectedValue(new ApiError("unable to update instance settings", 422, "NO_LOGIN_METHOD"));
    renderAccess();

    await userEvent.click(switchNamed(LABELS.anonymousLogin));

    expect(await screen.findByText(/at least one sign-in method must stay enabled/i)).toBeInTheDocument();
    expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "true");
  });

  it("marks the four anonymous permissions as without effect while anonymous sign-in is off", async () => {
    renderAccess({...serverSettings, anonymousLoginEnabled: false});

    expect(await screen.findByText(DEPENDENCY_HINT)).toBeInTheDocument();
    expect(switchNamed(LABELS.anonymousLogin)).toHaveAttribute("aria-checked", "false");
    expect(switchNamed(LABELS.anonymousLogin)).not.toHaveAttribute("aria-disabled", "true");
    DEPENDENT_LABELS.forEach((label) => {
      expect(switchNamed(label)).toHaveAttribute("aria-disabled", "true");
    });
  });

  it("tells screen readers why the anonymous permissions are without effect while anonymous sign-in is off", async () => {
    renderAccess({...serverSettings, anonymousLoginEnabled: false});

    await screen.findByText(DEPENDENCY_HINT);
    DEPENDENT_LABELS.forEach((label) => {
      expect(switchNamed(label)).toHaveAccessibleDescription(DEPENDENCY_HINT);
    });
    expect(switchNamed(LABELS.anonymousLogin)).not.toHaveAccessibleDescription(DEPENDENCY_HINT);
  });

  it("ignores clicks on the anonymous permissions while anonymous sign-in is off", async () => {
    renderAccess({...serverSettings, anonymousLoginEnabled: false});

    await userEvent.click(switchNamed(LABELS.joinBoards));

    expect(API.updateSettings).not.toHaveBeenCalled();
  });

  it("does not show the dependency hint while anonymous sign-in is allowed", async () => {
    renderAccess();

    await screen.findByRole("heading", {level: 2, name: "Access"});
    expect(screen.queryByText(DEPENDENCY_HINT)).not.toBeInTheDocument();
    DEPENDENT_LABELS.forEach((label) => {
      expect(switchNamed(label)).not.toHaveAttribute("aria-disabled", "true");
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
