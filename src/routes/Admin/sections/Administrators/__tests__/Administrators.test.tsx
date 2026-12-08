import {cleanup, render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes} from "react-router";
import {API} from "api";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {AdminUserPreviewDto, InstanceAdminDto} from "store/features/instanceSettings/types";
import translationEn from "i18n/en/translation.json";
import translationDe from "i18n/de/translation.json";
import translationFr from "i18n/fr/translation.json";
import translationEs from "i18n/es/translation.json";
import {Admin} from "../../../Admin";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getInstanceTemplates: vi.fn(),
    getInstanceAdmins: vi.fn(),
    getAdminUserPreview: vi.fn(),
    addInstanceAdmin: vi.fn(),
    removeInstanceAdmin: vi.fn(),
  },
}));

const LIST_PATH = "/admin/administrators";
const ADD_PATH = "/admin/administrators/new";

const ME: InstanceAdminDto = {id: "7b3e1f0a-1111-4c2d-9e8f-000000000001", name: "Manuel B.", accountType: "OIDC", current: true};
const ANNA: InstanceAdminDto = {id: "3f2a9c1e-2222-4b3c-8d9e-000000000e81", name: "Anna K.", accountType: "GOOGLE", current: false};
const BEN: InstanceAdminDto = {id: "5c4d3e2f-4444-4d5e-8f90-0000000000b3", name: "Ben L.", accountType: "GITHUB", current: false};
const LENA: InstanceAdminDto = {id: "9b1e5d2c-3333-4a4b-9c8d-0000000044aa", name: "Lena S.", accountType: "GOOGLE", current: false};

const LENA_PREVIEW: AdminUserPreviewDto = {id: LENA.id, name: LENA.name, accountType: "GOOGLE", instanceRole: "USER", boardCount: 14};
const OTHER_ID = "0d9c8b7a-5555-4e6f-a0b1-00000000c0de";
const OTHER_PREVIEW: AdminUserPreviewDto = {id: OTHER_ID, name: "Omar T.", accountType: "OIDC", instanceRole: "USER", boardCount: 1};

// texts of the page; labels may start with a capital letter
const TEXT = {
  title: "Administrators",
  description: /people who can change settings of this instance/i,
  addTitle: "Add administrator",
  add: /^add administrator$/i,
  you: /^you$/i,
  remove: /^remove/i,
  selfReason: /you can.t remove yourself\. ask another administrator\./i,
  lastReason: /the last administrator can.t be removed\. add another administrator first\./i,
  removeDialogName: (name: string) => new RegExp(`remove ${name.replace(".", "\\.")} as administrator\\?`, "i"),
  removeAccept: /^remove administrator$/i,
  cancel: /^cancel$/i,
  removed: (name: string) => new RegExp(`${name.replace(".", "\\.")} is no longer an administrator`, "i"),
  notAnAdmin: (name: string) => new RegExp(`${name.replace(".", "\\.")} (is no longer|isn.t) an administrator`, "i"),
  removeFailed: /couldn.t remove/i,
  loadFailed: /couldn.t load/i,
  retry: /try again/i,
  empty: /no administrators/i,
  userIdField: /^user id$/i,
  userIdHint: /profile/i,
  lookUp: /^look up$/i,
  invalidId: /this doesn.t look like a user id\. it has the form 8-4-4-4-12 characters\./i,
  notFound: /no account with this id on this instance\./i,
  anonymous: /guests who joined without an account can.t become administrators\./i,
  alreadyAdmin: /already an administrator/i,
  lookUpFailed: /couldn.t look up/i,
  confirmCheck: /i (have )?confirmed with (the|this) person that this is their account/i,
  makeAdmin: (name: string) => new RegExp(`^make ${name.replace(".", "\\.")} administrator$`, "i"),
  anyMakeAdmin: /^make .* administrator$/i,
  added: (name: string) => new RegExp(`${name.replace(".", "\\.")} is now an administrator`, "i"),
  addFailed: /couldn.t add/i,
  adding: /^adding/i,
};

const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};

const renderAdministrators = (path = LIST_PATH) => {
  const store = getTestStore({auth: {user: {id: ME.id, name: ME.name, isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}});
  render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route path="/admin/*" element={<Admin />} />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
  return store;
};

const respondWithAdmins = (...admins: InstanceAdminDto[]) => (API.getInstanceAdmins as Mock).mockResolvedValue({admins});

const adminList = () => screen.getByRole("list", {name: TEXT.title});
const findAdminList = () => screen.findByRole("list", {name: TEXT.title});
const rows = () => within(adminList()).getAllByRole("listitem");
const rowOf = (name: string) => rows().find((row) => within(row).queryByText(name) !== null)!;
const findRowOf = async (name: string) => {
  await findAdminList();
  await waitFor(() => expect(rowOf(name)).toBeDefined());
  return rowOf(name);
};
const removeButtonOf = (row: HTMLElement) => within(row).getByRole("button", {name: TEXT.remove});

// the portal around the dialog has an unnamed dialog role of its own, so the confirmation is found by its title
const removeDialog = (name: string) => screen.findByRole("dialog", {name: TEXT.removeDialogName(name)});

const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));

const userIdField = () => screen.getByRole("textbox", {name: TEXT.userIdField});
const lookUpButton = () => screen.getByRole("button", {name: TEXT.lookUp});
const confirmCheckbox = () => screen.getByRole("checkbox", {name: TEXT.confirmCheck});

// a control that can't be used, either natively disabled or locked with aria-disabled
const expectUnavailable = (element: HTMLElement) => {
  const disabled = element.hasAttribute("disabled") || element.getAttribute("aria-disabled") === "true";
  expect(disabled).toBe(true);
};

const lookUp = async (userId: string) => {
  await userEvent.clear(userIdField());
  if (userId) {
    await userEvent.type(userIdField(), userId);
  }
  await userEvent.click(lookUpButton());
};

const flattenKeys = (value: unknown, prefix = ""): string[] =>
  value === undefined
    ? []
    : value && typeof value === "object"
      ? Object.entries(value as Record<string, unknown>).flatMap(([key, child]) => flattenKeys(child, prefix ? `${prefix}.${key}` : key))
      : [prefix];

describe("Administrators section", () => {
  beforeEach(() => {
    // host element of dialogs, provided by index.html in the app
    const portal = document.createElement("div");
    portal.setAttribute("id", "portal");
    document.body.appendChild(portal);
    // other sections are not part of these tests, but the page may load their data
    (API.getSettings as Mock).mockResolvedValue({settings: {}});
    (API.getInstanceTemplates as Mock).mockResolvedValue([]);
    // the navigation of the page loads the providers to warn about providers that don't work
    (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
    respondWithAdmins(ANNA, ME);
  });

  afterEach(() => {
    document.getElementById("portal")?.remove();
    // also drops queued one-time results of a test that ended early
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
  });

  describe("list", () => {
    it("shows the title, the description and the primary action to add an administrator", async () => {
      renderAdministrators();

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(screen.getByText(TEXT.description)).toBeInTheDocument();
      expect(screen.getByRole("link", {name: TEXT.add})).toHaveAttribute("href", ADD_PATH);
    });

    it("lists every administrator from the server with name and account type", async () => {
      renderAdministrators();

      const anna = await findRowOf("Anna K.");
      expect(within(anna).getByText("Google")).toBeInTheDocument();
      expect(within(rowOf("Manuel B.")).getByText("OpenID Connect")).toBeInTheDocument();
      expect(rows()).toHaveLength(2);
      expect(API.getInstanceAdmins).toHaveBeenCalled();
    });

    it("shows how many administrators there are", async () => {
      renderAdministrators();

      expect(await screen.findByText(/2 administrators/i)).toBeInTheDocument();
    });

    it("marks the own row with 'You' and no other row", async () => {
      renderAdministrators();

      const me = await findRowOf("Manuel B.");
      expect(within(me).getByText(TEXT.you)).toBeInTheDocument();
      expect(within(rowOf("Anna K.")).queryByText(TEXT.you)).not.toBeInTheDocument();
    });

    it("shows a loading indicator instead of the list while the administrators are loading", async () => {
      (API.getInstanceAdmins as Mock).mockReturnValue(new Promise(() => {}));
      renderAdministrators();

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(within(screen.getByRole("main")).getByRole("status")).toBeInTheDocument();
      expect(screen.queryByRole("list", {name: TEXT.title})).not.toBeInTheDocument();
    });

    it("shows a load error instead of the list and loads again on retry", async () => {
      (API.getInstanceAdmins as Mock).mockRejectedValueOnce(new ApiError("unable to load instance admins", 500)).mockResolvedValueOnce({admins: [ANNA, ME]});
      renderAdministrators();

      expect(await screen.findByText(TEXT.loadFailed)).toBeInTheDocument();
      expect(screen.queryByRole("list", {name: TEXT.title})).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await findRowOf("Anna K.")).toBeInTheDocument();
      expect(API.getInstanceAdmins).toHaveBeenCalledTimes(2);
    });

    it("explains an empty list and still offers to add an administrator", async () => {
      respondWithAdmins();
      renderAdministrators();

      expect(await screen.findByText(TEXT.empty)).toBeInTheDocument();
      expect(screen.getByRole("link", {name: TEXT.add})).toBeInTheDocument();
    });
  });

  describe("locked removal", () => {
    it("locks 'Remove' in the own row, keeps it focusable and tells why", async () => {
      renderAdministrators();

      const me = await findRowOf("Manuel B.");
      const remove = removeButtonOf(me);
      expect(remove).toHaveAttribute("aria-disabled", "true");
      expect(remove).not.toBeDisabled();
      expect(remove).toHaveAccessibleDescription(TEXT.selfReason);
      expect(within(me).getByText(TEXT.selfReason)).toBeVisible();
    });

    it("lets the other administrators be removed", async () => {
      renderAdministrators();

      const remove = removeButtonOf(await findRowOf("Anna K."));
      expect(remove).not.toHaveAttribute("aria-disabled", "true");
      expect(remove).not.toHaveAccessibleDescription(TEXT.selfReason);
    });

    it("does nothing when the locked 'Remove' in the own row is clicked", async () => {
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Manuel B.")));

      expect(screen.queryByRole("dialog", {name: TEXT.removeDialogName("Manuel B.")})).not.toBeInTheDocument();
      expect(API.removeInstanceAdmin).not.toHaveBeenCalled();
    });

    it("locks 'Remove' of the only administrator and points to adding another one first", async () => {
      respondWithAdmins(ME);
      renderAdministrators();

      const me = await findRowOf("Manuel B.");
      const remove = removeButtonOf(me);
      expect(remove).toHaveAttribute("aria-disabled", "true");
      expect(remove).toHaveAccessibleDescription(TEXT.lastReason);
      expect(within(me).getByText(TEXT.lastReason)).toBeVisible();
      expect(screen.getByText(/1 administrator\b/i)).toBeInTheDocument();
    });

    it("locks 'Remove' of the last administrator even if it is not the own row", async () => {
      respondWithAdmins({...ANNA});
      renderAdministrators();

      const remove = removeButtonOf(await findRowOf("Anna K."));
      expect(remove).toHaveAttribute("aria-disabled", "true");
      expect(remove).toHaveAccessibleDescription(TEXT.lastReason);

      await userEvent.click(remove);

      expect(screen.queryByRole("dialog", {name: TEXT.removeDialogName("Anna K.")})).not.toBeInTheDocument();
      expect(API.removeInstanceAdmin).not.toHaveBeenCalled();
    });
  });

  describe("removing an administrator", () => {
    it("asks for confirmation with the name, the consequence and a concrete action", async () => {
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));

      const dialog = await removeDialog("Anna K.");
      expect(dialog).toHaveTextContent(/keeps .*account and boards/i);
      expect(dialog).toHaveTextContent(/can no longer open administration/i);
      expect(within(dialog).getByRole("button", {name: TEXT.cancel})).toBeInTheDocument();
      expect(within(dialog).getByRole("button", {name: TEXT.removeAccept})).toBeInTheDocument();
      expect(API.removeInstanceAdmin).not.toHaveBeenCalled();
    });

    it("focuses 'Cancel' when the confirmation opens", async () => {
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));

      const dialog = await removeDialog("Anna K.");
      await waitFor(() => expect(within(dialog).getByRole("button", {name: TEXT.cancel})).toHaveFocus());
    });

    it("changes nothing when the confirmation is cancelled", async () => {
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
      await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.cancel}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: TEXT.removeDialogName("Anna K.")})).not.toBeInTheDocument());
      expect(API.removeInstanceAdmin).not.toHaveBeenCalled();
      expect(rowOf("Anna K.")).toBeInTheDocument();
    });

    it("removes the administrator by id after the confirmation and announces the result", async () => {
      (API.removeInstanceAdmin as Mock).mockResolvedValue(undefined);
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
      // the server no longer lists the removed administrator
      respondWithAdmins(ME);
      await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

      await waitFor(() => expect(within(adminList()).queryByText("Anna K.")).not.toBeInTheDocument());
      expect(API.removeInstanceAdmin).toHaveBeenCalledTimes(1);
      expect(API.removeInstanceAdmin).toHaveBeenCalledWith(ANNA.id);
      const regions = liveRegions();
      expect(regions).toHaveLength(1);
      expect(regions[0]).toHaveTextContent(TEXT.removed("Anna K."));
      expect(screen.getByText(/1 administrator\b/i)).toBeInTheDocument();
    });

    it("moves the focus to the next row after removing an administrator", async () => {
      (API.removeInstanceAdmin as Mock).mockResolvedValue(undefined);
      respondWithAdmins(ANNA, BEN, ME);
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
      respondWithAdmins(BEN, ME);
      await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

      await waitFor(() => expect(within(adminList()).queryByText("Anna K.")).not.toBeInTheDocument());
      await waitFor(() => expect(rowOf("Ben L.").contains(document.activeElement)).toBe(true));
    });

    it("moves the focus to the heading after removing the administrator in the last row", async () => {
      (API.removeInstanceAdmin as Mock).mockResolvedValue(undefined);
      respondWithAdmins(ME, BEN);
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Ben L.")));
      respondWithAdmins(ME);
      await userEvent.click(within(await removeDialog("Ben L.")).getByRole("button", {name: TEXT.removeAccept}));

      await waitFor(() => expect(within(adminList()).queryByText("Ben L.")).not.toBeInTheDocument());
      await waitFor(() => expect(screen.getByRole("heading", {level: 1, name: TEXT.title})).toHaveFocus());
    });

    it("sends only one request when the confirmation is clicked twice", async () => {
      const request = deferred<void>();
      (API.removeInstanceAdmin as Mock).mockReturnValue(request.promise);
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
      await userEvent.dblClick(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

      expect(API.removeInstanceAdmin).toHaveBeenCalledTimes(1);
      request.resolve();
    });

    it("does not start a second removal of the same administrator while the first is running", async () => {
      const request = deferred<void>();
      (API.removeInstanceAdmin as Mock).mockReturnValue(request.promise);
      renderAdministrators();

      await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
      await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));
      await waitFor(() => expect(screen.queryByRole("dialog", {name: TEXT.removeDialogName("Anna K.")})).not.toBeInTheDocument());

      await userEvent.click(removeButtonOf(rowOf("Anna K.")));
      const secondDialog = screen.queryByRole("dialog", {name: TEXT.removeDialogName("Anna K.")});
      if (secondDialog) {
        await userEvent.click(within(secondDialog).getByRole("button", {name: TEXT.removeAccept}));
      }

      expect(API.removeInstanceAdmin).toHaveBeenCalledTimes(1);
      request.resolve();
    });

    describe("rejected by the server", () => {
      it("explains in the row that the last administrator can't be removed and reloads the list, although two were shown", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 422, "LAST_ADMIN"));
        respondWithAdmins(ANNA, {...ME, current: false});
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
        const callsBefore = (API.getInstanceAdmins as Mock).mock.calls.length;
        await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(rowOf("Anna K.")).getByText(TEXT.lastReason)).toBeInTheDocument());
        await waitFor(() => expect((API.getInstanceAdmins as Mock).mock.calls.length).toBeGreaterThan(callsBefore));
        expect(liveRegions()[0]).toHaveTextContent(TEXT.lastReason);
      });

      it("explains in the row that the own account can't be removed", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 422, "SELF_DEMOTION"));
        // the list did not mark the own row, e.g. because it was loaded in another session
        respondWithAdmins(ANNA, {...ME, current: false});
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Manuel B.")));
        const callsBefore = (API.getInstanceAdmins as Mock).mock.calls.length;
        await userEvent.click(within(await removeDialog("Manuel B.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(rowOf("Manuel B.")).getByText(TEXT.selfReason)).toBeInTheDocument());
        await waitFor(() => expect((API.getInstanceAdmins as Mock).mock.calls.length).toBeGreaterThan(callsBefore));
      });

      it("explains that the person is no administrator anymore and shows the updated list", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 404, "NOT_AN_ADMIN"));
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
        // someone else removed Anna in the meantime
        respondWithAdmins(ME);
        await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(adminList()).queryByText("Anna K.")).not.toBeInTheDocument());
        // visible on the page, not only in the live region
        expect(screen.getAllByText(TEXT.notAnAdmin("Anna K.")).filter((element) => !element.hasAttribute("aria-live")).length).toBeGreaterThan(0);
        expect(liveRegions()[0]).toHaveTextContent(TEXT.notAnAdmin("Anna K."));
      });

      it("moves the focus to the next row when the person was no administrator anymore", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 404, "NOT_AN_ADMIN"));
        respondWithAdmins(ANNA, BEN, ME);
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
        respondWithAdmins(BEN, ME);
        await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(adminList()).queryByText("Anna K.")).not.toBeInTheDocument());
        await waitFor(() => expect(rowOf("Ben L.").contains(document.activeElement)).toBe(true));
      });

      it("moves the focus to the heading when the person in the last row was no administrator anymore", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 404, "NOT_AN_ADMIN"));
        respondWithAdmins(ME, BEN);
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Ben L.")));
        respondWithAdmins(ME);
        await userEvent.click(within(await removeDialog("Ben L.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(adminList()).queryByText("Ben L.")).not.toBeInTheDocument());
        await waitFor(() => expect(screen.getByRole("heading", {level: 1, name: TEXT.title})).toHaveFocus());
      });

      it("keeps the row and shows an error in it when removing fails for another reason", async () => {
        (API.removeInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to remove instance admin", 500));
        renderAdministrators();

        await userEvent.click(removeButtonOf(await findRowOf("Anna K.")));
        await userEvent.click(within(await removeDialog("Anna K.")).getByRole("button", {name: TEXT.removeAccept}));

        await waitFor(() => expect(within(rowOf("Anna K.")).getByText(TEXT.removeFailed)).toBeInTheDocument());
        expect(removeButtonOf(rowOf("Anna K."))).not.toHaveAttribute("aria-disabled", "true");
      });
    });
  });

  describe("adding an administrator", () => {
    beforeEach(() => {
      (API.getAdminUserPreview as Mock).mockResolvedValue(LENA_PREVIEW);
    });

    it("opens a page of its own from the primary action of the list", async () => {
      renderAdministrators();

      await userEvent.click(await screen.findByRole("link", {name: TEXT.add}));

      const heading = await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      await waitFor(() => expect(heading).toHaveFocus());
      expect(userIdField()).toBeInTheDocument();
    });

    it("shows the page in the breadcrumb below the administrators", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
      expect(within(breadcrumb).getByRole("link", {name: TEXT.title})).toHaveAttribute("href", LIST_PATH);
      expect(breadcrumb.querySelector('[aria-current="page"]')).toHaveTextContent(TEXT.addTitle);
    });

    it("marks 'Administrators' as current section in the navigation", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      const navigation = screen.getByRole("navigation", {name: "Administration"});
      expect(within(navigation).getByRole("link", {name: /^administrators/i})).toHaveAttribute("href", LIST_PATH);
    });

    it("tells where the person finds the user ID", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      expect(userIdField()).toHaveAccessibleDescription(TEXT.userIdHint);
    });

    it("offers no way to make someone an administrator before a preview was looked up", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it.each([
      ["a text that is no user id", "not-a-user-id"],
      ["a user id with a missing character", LENA.id.slice(0, -1)],
      ["a user id with a character that is not hexadecimal", `${LENA.id.slice(0, -1)}x`],
    ])("rejects %s at the field without asking the server", async (_name, input) => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(input);

      await waitFor(() => expect(userIdField()).toHaveAccessibleDescription(TEXT.invalidId));
      expect(userIdField()).toHaveAttribute("aria-invalid", "true");
      expect(API.getAdminUserPreview).not.toHaveBeenCalled();
    });

    it.each([
      ["an invalid user id", "not-a-user-id"],
      ["an empty user id", "   "],
    ])("moves the focus into the field after looking up %s", async (_name, input) => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(input);

      await waitFor(() => expect(userIdField()).toHaveFocus());
      expect(userIdField()).toHaveAttribute("aria-invalid", "true");
    });

    it("does not ask the server when the user id is empty", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp("   ");

      expect(API.getAdminUserPreview).not.toHaveBeenCalled();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it("looks up the user id without surrounding spaces", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(`  ${LENA.id}  `);

      await waitFor(() => expect(API.getAdminUserPreview).toHaveBeenCalledWith(LENA.id));
      expect(userIdField()).not.toHaveAttribute("aria-invalid", "true");
    });

    it("previews the person with name, account type and number of boards", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);

      expect(await screen.findByText("Lena S.")).toBeInTheDocument();
      expect(screen.getByText("Google")).toBeInTheDocument();
      expect(screen.getByText(/14 boards/i)).toBeInTheDocument();
      expect(API.getAdminUserPreview).toHaveBeenCalledTimes(1);
    });

    it("uses the singular for a person with one board", async () => {
      (API.getAdminUserPreview as Mock).mockResolvedValue(OTHER_PREVIEW);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(OTHER_ID);

      expect(await screen.findByText(/\b1 board\b/i)).toBeInTheDocument();
      expect(screen.getByText("OpenID Connect")).toBeInTheDocument();
    });

    it("requires the confirmation that the account belongs to the person", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      const makeAdmin = await screen.findByRole("button", {name: TEXT.makeAdmin("Lena S.")});

      expect(confirmCheckbox()).not.toBeChecked();
      expectUnavailable(makeAdmin);
      await userEvent.click(makeAdmin);
      expect(API.addInstanceAdmin).not.toHaveBeenCalled();

      await userEvent.click(confirmCheckbox());

      expect(makeAdmin).not.toBeDisabled();
      expect(makeAdmin).not.toHaveAttribute("aria-disabled", "true");
    });

    it("explains that there is no account with the id and offers no way to continue", async () => {
      (API.getAdminUserPreview as Mock).mockRejectedValue(new ApiError("unable to load user", 404, "USER_NOT_FOUND"));
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);

      expect(await screen.findByText(TEXT.notFound)).toBeInTheDocument();
      expect(screen.queryByRole("checkbox", {name: TEXT.confirmCheck})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it("explains that guests can't become administrators and offers no way to continue", async () => {
      (API.getAdminUserPreview as Mock).mockResolvedValue({...LENA_PREVIEW, name: "Guest 42", accountType: "ANONYMOUS"});
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);

      expect(await screen.findByText(TEXT.anonymous)).toBeInTheDocument();
      expect(screen.queryByRole("checkbox", {name: TEXT.confirmCheck})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it("tells that the person already is an administrator instead of offering the action", async () => {
      (API.getAdminUserPreview as Mock).mockResolvedValue({...LENA_PREVIEW, instanceRole: "ADMIN"});
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);

      expect(await screen.findByText(TEXT.alreadyAdmin)).toBeInTheDocument();
      expect(screen.getByText("Lena S.")).toBeInTheDocument();
      expect(screen.queryByRole("checkbox", {name: TEXT.confirmCheck})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it("shows an error when the lookup fails for another reason", async () => {
      (API.getAdminUserPreview as Mock).mockRejectedValue(new ApiError("unable to load user", 500));
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);

      expect(await screen.findByText(TEXT.lookUpFailed)).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
    });

    it("drops the preview and the confirmation as soon as the user id is changed", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await screen.findByText("Lena S.");
      await userEvent.click(confirmCheckbox());

      await userEvent.type(userIdField(), "0");

      expect(screen.queryByText("Lena S.")).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.anyMakeAdmin})).not.toBeInTheDocument();
      expect(screen.queryByRole("checkbox", {name: TEXT.confirmCheck})).not.toBeInTheDocument();
    });

    it("asks for a new confirmation after looking up another person", async () => {
      (API.getAdminUserPreview as Mock).mockResolvedValueOnce(LENA_PREVIEW).mockResolvedValueOnce(OTHER_PREVIEW);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await screen.findByText("Lena S.");
      await userEvent.click(confirmCheckbox());

      await lookUp(OTHER_ID);

      const makeAdmin = await screen.findByRole("button", {name: TEXT.makeAdmin("Omar T.")});
      expect(confirmCheckbox()).not.toBeChecked();
      expectUnavailable(makeAdmin);
    });

    it("ignores the answer of an earlier lookup that arrives after a later one", async () => {
      const slowLookup = deferred<AdminUserPreviewDto>();
      (API.getAdminUserPreview as Mock).mockReturnValueOnce(slowLookup.promise).mockResolvedValueOnce(OTHER_PREVIEW);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await lookUp(OTHER_ID);
      expect(await screen.findByText("Omar T.")).toBeInTheDocument();

      slowLookup.resolve(LENA_PREVIEW);

      await waitFor(() => expect(screen.queryByText("Lena S.")).not.toBeInTheDocument());
      expect(screen.getByText("Omar T.")).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.makeAdmin("Lena S.")})).not.toBeInTheDocument();
    });

    it("makes the previewed person an administrator, returns to the list, focuses the new row and announces it", async () => {
      (API.addInstanceAdmin as Mock).mockResolvedValue(LENA);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(` ${LENA.id} `);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      respondWithAdmins(ANNA, LENA, ME);
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(API.addInstanceAdmin).toHaveBeenCalledTimes(1);
      expect(API.addInstanceAdmin).toHaveBeenCalledWith(LENA.id);
      const lena = await findRowOf("Lena S.");
      await waitFor(() => expect(lena.contains(document.activeElement)).toBe(true));
      const regions = liveRegions();
      expect(regions).toHaveLength(1);
      expect(regions[0]).toHaveTextContent(TEXT.added("Lena S."));
    });

    it("sends only one request when the action is clicked twice", async () => {
      const request = deferred<InstanceAdminDto>();
      (API.addInstanceAdmin as Mock).mockReturnValue(request.promise);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.dblClick(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(API.addInstanceAdmin).toHaveBeenCalledTimes(1);
      request.resolve(LENA);
    });

    it("shows that adding is in progress while the request is running", async () => {
      const request = deferred<InstanceAdminDto>();
      (API.addInstanceAdmin as Mock).mockReturnValue(request.promise);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      const busy = await screen.findByRole("button", {name: TEXT.adding});
      expect(busy).toHaveAttribute("aria-busy", "true");
      expectUnavailable(busy);
      request.resolve(LENA);
    });

    it("drops the answer of adding when the user id was changed in the meantime", async () => {
      const request = deferred<InstanceAdminDto>();
      (API.addInstanceAdmin as Mock).mockReturnValue(request.promise);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));
      await userEvent.type(userIdField(), "0");

      request.reject(new ApiError("unable to add instance admin", 500));

      // give the rejected request a chance to show its error
      await new Promise((resolve) => {
        setTimeout(resolve, 0);
      });
      expect(screen.queryByText(TEXT.addFailed)).not.toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: TEXT.addTitle})).toBeInTheDocument();
    });

    it("stays on the page and explains when the person turned out to be a guest", async () => {
      (API.addInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to add instance admin", 422, "ANONYMOUS_USER"));
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(await screen.findByText(TEXT.anonymous)).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: TEXT.addTitle})).toBeInTheDocument();
    });

    it("stays on the page and explains when the account no longer exists", async () => {
      (API.addInstanceAdmin as Mock).mockRejectedValue(new ApiError("unable to add instance admin", 404, "USER_NOT_FOUND"));
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(await screen.findByText(TEXT.notFound)).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: TEXT.addTitle})).toBeInTheDocument();
    });

    it("stays on the page with an error and allows to try again when adding fails for another reason", async () => {
      (API.addInstanceAdmin as Mock).mockRejectedValueOnce(new ApiError("unable to add instance admin", 500)).mockResolvedValueOnce(LENA);
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await userEvent.click(await screen.findByRole("checkbox", {name: TEXT.confirmCheck}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(await screen.findByText(TEXT.addFailed)).toBeInTheDocument();
      expect(screen.getByRole("heading", {level: 1, name: TEXT.addTitle})).toBeInTheDocument();

      respondWithAdmins(ANNA, LENA, ME);
      await userEvent.click(screen.getByRole("button", {name: TEXT.makeAdmin("Lena S.")}));

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(API.addInstanceAdmin).toHaveBeenCalledTimes(2);
    });

    it("returns to the list without changes on cancel", async () => {
      renderAdministrators(ADD_PATH);

      await screen.findByRole("heading", {level: 1, name: TEXT.addTitle});
      await lookUp(LENA.id);
      await screen.findByText("Lena S.");
      // leaving the page may be a link or a button
      await userEvent.click(screen.queryByRole("link", {name: TEXT.cancel}) ?? screen.getByRole("button", {name: TEXT.cancel}));

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(API.addInstanceAdmin).not.toHaveBeenCalled();
    });
  });

  it("opens the list for an unknown page below the administrators", async () => {
    renderAdministrators(`${LIST_PATH}/unknown`);

    expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
    const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
    expect(breadcrumb.querySelector('[aria-current="page"]')).toHaveTextContent(TEXT.title);
    expect(within(breadcrumb).queryByText(TEXT.addTitle)).not.toBeInTheDocument();
  });

  it("provides the texts of the page in English, German, French and Spanish", () => {
    const english = flattenKeys((translationEn.Admin as Record<string, unknown>).Administrators);
    expect(english.length).toBeGreaterThan(0);

    [translationDe, translationFr, translationEs].forEach((translation) => {
      const keys = flattenKeys((translation.Admin as Record<string, unknown>).Administrators);
      // plural forms differ between languages, so they are compared by their base key
      const baseKeys = (list: string[]) => [...new Set(list.map((key) => key.replace(/_(zero|one|two|few|many|other)$/, "")))].sort();
      expect(baseKeys(keys)).toEqual(baseKeys(english));
    });
  });
});
