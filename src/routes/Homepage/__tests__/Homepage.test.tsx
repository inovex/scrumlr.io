import {act, render, screen, waitFor} from "@testing-library/react";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter} from "react-router";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {Toast} from "utils/Toast";
import {AuthAPI} from "api/auth";
import {userCheckCompleted} from "store/features/auth/actions";
import {Homepage} from "../Homepage";

// decorative images would be loaded from a server that doesn't run in tests
vi.mock("components/HeroIllustration", () => ({HeroIllustration: () => null}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

const ACCOUNT_DELETED = /your account was deleted by the operator of this instance\./i;

// the homepage may read the address from the router or from the window, so both are set
const renderHomepageAt = (path: string) => {
  window.history.replaceState({}, "", path);
  const store = getTestStore({auth: {user: undefined, initializationSucceeded: true}});
  return render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={[path]}>
          <Homepage />
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
};

describe("Homepage after the account was deleted", () => {
  afterEach(async () => {
    window.history.replaceState({}, "", "/");
    await i18n.changeLanguage("en");
    vi.clearAllMocks();
  });

  it("tells the person that the operator deleted the account", async () => {
    renderHomepageAt("/?accountDeleted=true");

    expect(await screen.findByText(ACCOUNT_DELETED)).toBeInTheDocument();
  });

  it("announces the hint to assistive technology", async () => {
    renderHomepageAt("/?accountDeleted=true");

    const hint = await screen.findByText(ACCOUNT_DELETED);
    expect(hint.closest('[role="status"], [role="alert"], [aria-live]')).not.toBeNull();
  });

  it("doesn't show the hint as an error toast", async () => {
    renderHomepageAt("/?accountDeleted=true");

    await screen.findByText(ACCOUNT_DELETED);
    expect(Toast.error).not.toHaveBeenCalled();
  });

  it("shows no hint without the parameter", () => {
    renderHomepageAt("/");

    expect(screen.queryByText(ACCOUNT_DELETED)).not.toBeInTheDocument();
  });

  it("doesn't mistake a deleted board for a deleted account", () => {
    renderHomepageAt("/?boardDeleted=true");

    expect(screen.queryByText(ACCOUNT_DELETED)).not.toBeInTheDocument();
  });

  it("shows the hint in German", async () => {
    await i18n.changeLanguage("de");
    renderHomepageAt("/?accountDeleted=true");

    expect(await screen.findByText(/dein konto wurde von den betreibern dieser instanz gelöscht\./i)).toBeInTheDocument();
  });

  it.each(["de", "fr", "es"])("provides the hint in %s", (language) => {
    const english = i18n.getResource("en", "translation", "Homepage.accountDeleted") as unknown;
    const translated = i18n.getResource(language, "translation", "Homepage.accountDeleted") as unknown;

    expect(typeof english).toBe("string");
    expect(typeof translated).toBe("string");
    expect(translated).not.toBe(english);
  });
});

describe("Homepage while the signed in user is checked after the account was deleted", () => {
  afterEach(() => {
    window.history.replaceState({}, "", "/");
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it("keeps the hint in the address until the check is done, so the failing check doesn't load the page again", async () => {
    const replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response(JSON.stringify({status: "Unauthorized.", error: "user does not exist", code: "USER_DELETED"}), {status: 401})));
    window.history.replaceState({}, "", "/?accountDeleted=true");
    const store = getTestStore({auth: {user: undefined, initializationSucceeded: null}});
    render(
      <I18nextProvider i18n={i18n}>
        <Provider store={store}>
          <MemoryRouter initialEntries={["/?accountDeleted=true"]}>
            <Homepage />
          </MemoryRouter>
        </Provider>
      </I18nextProvider>
    );
    await screen.findByText(ACCOUNT_DELETED);
    await Promise.resolve();

    // the check of the signed in user runs while the page is shown
    await expect(AuthAPI.getCurrentUser()).resolves.toBeUndefined();
    expect(replace).not.toHaveBeenCalled();
    expect(window.location.search).toBe("?accountDeleted=true");

    act(() => {
      store.dispatch(userCheckCompleted(false));
    });
    await waitFor(() => expect(window.location.search).toBe(""));
    expect(screen.getByText(ACCOUNT_DELETED)).toBeInTheDocument();
  });
});
