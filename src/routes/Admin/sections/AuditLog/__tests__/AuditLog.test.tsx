import {cleanup, fireEvent, render, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes, useLocation, useNavigate} from "react-router";
import {API} from "api";
import {AdminAuditAPI} from "api/adminAudit";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {AuditEntry, AuditEntryDetail, AuditLogPage, AuditLogQuery} from "types/adminAudit";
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
  },
}));

vi.mock("api/adminAudit", () => ({
  AdminAuditAPI: {
    getAuditLog: vi.fn(),
    getAuditEntry: vi.fn(),
  },
}));

const LIST_PATH = "/admin/audit";
const detailPath = (id: string) => `${LIST_PATH}/${id}`;

const ADMIN_ID = "7b3e1f0a-1111-4c2d-9e8f-000000000001";
const DELETED_ADMIN_ID = "1c2d3e4f-6666-4a5b-8c9d-00000000d00d";
const USER_ID = "9b1e5d2c-3333-4a4b-9c8d-0000000044aa";
const BOARD_ID = "2e3f4a5b-8888-4c6d-9e0f-0000000077bb";
const PROVIDER_ID = "4f5a6b7c-9999-4d8e-af01-00000000cc11";

let entryCounter = 0;
const entryId = () => {
  entryCounter += 1;
  return `6a1d2c3b-7777-4e8f-9a0b-${String(entryCounter).padStart(12, "0")}`;
};

const entry = (overwrite: Partial<AuditEntry> = {}): AuditEntry => ({
  id: entryId(),
  occurredAt: "2026-12-04T14:32:00Z",
  actor: {type: "ADMIN", id: ADMIN_ID, label: "Anna K."},
  action: "admin.granted",
  target: {type: "USER", id: USER_ID, label: "Lena S."},
  outcome: "SUCCESS",
  reasonCode: null,
  ticketRef: null,
  details: {},
  ...overwrite,
});

const pageOf = (entries: AuditEntry[], overwrite: Partial<AuditLogPage> = {}): AuditLogPage => ({entries, nextCursor: null, retentionDays: 365, ...overwrite});

// every action of the audit log with the sentence shown for it
const ACTION_SENTENCES: [string, RegExp][] = [
  ["settings.updated", /^changed setting$/i],
  ["provider.created", /^added sign-in provider$/i],
  ["provider.deleted", /^removed sign-in provider$/i],
  ["provider.enabled", /^enabled sign-in provider$/i],
  ["provider.disabled", /^disabled sign-in provider$/i],
  ["template.created", /^created template$/i],
  ["template.updated", /^edited template$/i],
  ["template.deleted", /^deleted template$/i],
  ["admin.granted", /^added administrator$/i],
  ["admin.revoked", /^removed administrator$/i],
  ["user.searched", /^searched for users$/i],
  ["user.exported", /^exported data of user$/i],
  ["user.deleted", /^deleted user$/i],
  ["board.deleted", /^deleted board$/i],
  ["board.owner_transferred", /^transferred board ownership$/i],
  ["access.denied", /^was denied access to administration$/i],
  ["encryption.mode_changed", /^changed encryption mode$/i],
  ["encryption.migration_started", /^started encryption migration$/i],
  ["encryption.migration_finished", /^finished encryption migration$/i],
  ["encryption.locked", /^set plaintext lock$/i],
  ["encryption.unlocked", /^removed plaintext lock$/i],
  ["encryption.rewrapped", /^rewrapped board keys$/i],
];

// texts of the page; labels may start with a capital letter
const TEXT = {
  title: "Audit log",
  description: /every change made in administration/i,
  retention: (days: number) => new RegExp(`entries are kept for ${days} days\\.`, "i"),
  columns: [/^time$/i, /^actor$/i, /^action$/i, /^target$/i, /^reference$/i],
  details: /^details$/i,
  serverCli: /^server cli$/i,
  deletedUser: (id: string) => new RegExp(`deleted user \\(…${id.slice(-4)}\\)`, "i"),
  deletedTarget: (id: string) => new RegExp(`deleted.*…${id.slice(-4)}`, "i"),
  denied: /^denied$/i,
  filters: /^filters$/i,
  filterToggle: /^filters/i,
  activeFilters: (count: number) => new RegExp(`${count} active`, "i"),
  localTime: /local time/i,
  tooLong: /at most 64 characters/i,
  action: /^action$/i,
  outcome: /^outcome$/i,
  from: /^from$/i,
  to: /^to$/i,
  targetId: /^target id$/i,
  actorId: /^actor id$/i,
  apply: /^apply filters$/i,
  clear: /^clear filters$/i,
  invalidId: /enter a complete id/i,
  invalidDate: /not a valid date/i,
  fromAfterTo: /must be (on or )?before/i,
  invalidFilter: /these filters aren.t valid/i,
  emptyLog: /no changes recorded yet\./i,
  noMatches: /no entries match these filters\./i,
  loadFailed: /couldn.t load the audit log/i,
  retry: /try again/i,
  next: /^next page$/i,
  previous: /^previous page$/i,
  detailTitle: "Audit log entry",
  backToList: /^back to audit log$/i,
  before: /^before$/i,
  after: /^after$/i,
  receipt: /^receipt$/i,
  copy: /^copy text$/i,
  copied: /copied/i,
  copyFailed: /copy failed/i,
  scope: /^scope$/i,
  notFound: /this entry doesn.t exist or is no longer kept\./i,
  detailLoadFailed: /couldn.t load the entry/i,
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

// shows the current address and offers the back button of the browser
const LocationProbe = () => {
  const location = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <p data-testid="location">{`${location.pathname}${location.search}`}</p>
      <button type="button" onClick={() => navigate(-1)}>
        browser back
      </button>
    </>
  );
};

const currentLocation = () => new URL(screen.getByTestId("location").textContent ?? "", "http://localhost");

const renderAuditLog = (path = LIST_PATH) => {
  const store = getTestStore({auth: {user: {id: ADMIN_ID, name: "Current Admin", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}});
  return render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={[path]}>
          <Routes>
            <Route
              path="/admin/*"
              element={
                <>
                  <Admin />
                  <LocationProbe />
                </>
              }
            />
          </Routes>
        </MemoryRouter>
      </Provider>
    </I18nextProvider>
  );
};

const getAuditLog = AdminAuditAPI.getAuditLog as Mock;
const getAuditEntry = AdminAuditAPI.getAuditEntry as Mock;

const respondWithPage = (page: AuditLogPage) => getAuditLog.mockResolvedValue(page);

// the query of a request without unset values, empty lists and the page size
const normalize = (query: AuditLogQuery | undefined) =>
  Object.fromEntries(Object.entries(query ?? {}).filter(([key, value]) => key !== "limit" && value !== undefined && value !== "" && !(Array.isArray(value) && value.length === 0)));
const lastQuery = () => normalize(getAuditLog.mock.calls.at(-1)?.[0] as AuditLogQuery | undefined);
const queries = () => getAuditLog.mock.calls.map(([query]) => normalize(query as AuditLogQuery | undefined));

const auditTable = () => screen.getByRole("table", {name: TEXT.title});
const findAuditTable = () => screen.findByRole("table", {name: TEXT.title});
// rows without the header row
const rows = () => within(auditTable()).getAllByRole("row").slice(1);
const findRows = async () => {
  await findAuditTable();
  return rows();
};
const rowWith = (text: string | RegExp) => rows().find((row) => (typeof text === "string" ? row.textContent?.includes(text) : text.test(row.textContent ?? "")))!;

const filterToggle = () => screen.getByRole("button", {name: TEXT.filterToggle});
// the filters are collapsed until they are opened, as a person would do before using them
const filterForm = () => {
  const toggle = screen.queryByRole("button", {name: TEXT.filterToggle});
  if (toggle?.getAttribute("aria-expanded") === "false") fireEvent.click(toggle);
  return screen.getByRole("form", {name: TEXT.filters});
};
const actionFilter = () => within(filterForm()).getByRole("group", {name: TEXT.action});
const outcomeFilter = () => within(filterForm()).getByRole("combobox", {name: TEXT.outcome});
const fromFilter = () => within(filterForm()).getByLabelText(TEXT.from);
const toFilter = () => within(filterForm()).getByLabelText(TEXT.to);
const targetIdFilter = () => within(filterForm()).getByRole("textbox", {name: TEXT.targetId});
const actorIdFilter = () => within(filterForm()).getByRole("textbox", {name: TEXT.actorId});
const applyFilters = () => userEvent.click(within(filterForm()).getByRole("button", {name: TEXT.apply}));

// the one live region of the page
const liveRegions = () => Array.from(document.querySelectorAll('[aria-live="polite"]'));
const pagination = () => screen.getByRole("navigation", {name: /pages/i});

const setDate = (field: HTMLElement, value: string) => fireEvent.change(field, {target: {value}});

// start of a local day as sent to the server
const startOfLocalDay = (year: number, month: number, day: number) => new Date(year, month - 1, day).toISOString();

const expectUnavailable = (element: HTMLElement | null) => {
  if (element === null) return;
  const disabled = element.hasAttribute("disabled") || element.getAttribute("aria-disabled") === "true";
  expect(disabled).toBe(true);
};

// the value next to a label of the details of an entry
const fieldValue = (label: RegExp) => {
  const term = screen.getByText(label, {selector: "dt"});
  return term.nextElementSibling as HTMLElement;
};

const flattenKeys = (value: unknown, prefix = ""): string[] =>
  value === undefined
    ? []
    : value && typeof value === "object"
      ? Object.entries(value as Record<string, unknown>).flatMap(([key, child]) => flattenKeys(child, prefix ? `${prefix}.${key}` : key))
      : [prefix];

describe("Audit log section", () => {
  beforeEach(() => {
    const portal = document.createElement("div");
    portal.setAttribute("id", "portal");
    document.body.appendChild(portal);
    // other sections are not part of these tests, but the page may load their data
    (API.getSettings as Mock).mockResolvedValue({settings: {}});
    (API.getInstanceTemplates as Mock).mockResolvedValue([]);
    (API.getInstanceAdmins as Mock).mockResolvedValue({admins: []});
    (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
    respondWithPage(pageOf([entry()]));
  });

  afterEach(() => {
    document.getElementById("portal")?.remove();
    // unmount first: effects of a still mounted page must not reach the reset mocks
    cleanup();
    vi.resetAllMocks();
  });

  describe("navigation", () => {
    it("lists 'Audit log' after 'Administrators' and 'Users & data' in the 'Management' group", async () => {
      renderAuditLog();

      const navigation = screen.getByRole("navigation", {name: "Administration"});
      const management = within(navigation).getByRole("group", {name: "Management"});
      const links = within(management).getAllByRole("link");
      expect(links.map((link) => link.getAttribute("href"))).toEqual(["/admin/administrators", "/admin/users", LIST_PATH]);
      expect(links[2]).toHaveAccessibleName(/^audit log/i);
      expect(links[2]).toHaveAttribute("aria-current", "page");
    });

    it("shows the audit log as current page in the breadcrumb", async () => {
      renderAuditLog();

      await screen.findByRole("heading", {level: 1, name: TEXT.title});
      const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
      expect(breadcrumb.querySelector('[aria-current="page"]')).toHaveTextContent(TEXT.title);
    });
  });

  describe("list", () => {
    it("shows the title as the only top level heading and the description", async () => {
      renderAuditLog();

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(screen.getByText(TEXT.description)).toBeInTheDocument();
    });

    it("tells how long entries are kept, as configured on the server", async () => {
      respondWithPage(pageOf([entry()], {retentionDays: 90}));
      renderAuditLog();

      expect(await screen.findByText(TEXT.retention(90))).toBeInTheDocument();
    });

    it("loads the newest entries without filters when opened without query", async () => {
      renderAuditLog();

      await findRows();
      expect(getAuditLog).toHaveBeenCalledTimes(1);
      expect(lastQuery()).toEqual({});
    });

    it("shows a table with time, actor, action, target and reference", async () => {
      renderAuditLog();

      const table = await findAuditTable();
      const headers = within(table).getAllByRole("columnheader");
      TEXT.columns.forEach((column) => expect(headers.some((header) => column.test(header.textContent?.trim() ?? ""))).toBe(true));
    });

    it("shows one row per entry in the order of the server", async () => {
      respondWithPage(pageOf([entry({actor: {type: "ADMIN", id: ADMIN_ID, label: "Anna K."}}), entry({actor: {type: "ADMIN", id: ADMIN_ID, label: "Manuel B."}})]));
      renderAuditLog();

      const shown = await findRows();
      expect(shown).toHaveLength(2);
      expect(shown[0]).toHaveTextContent("Anna K.");
      expect(shown[1]).toHaveTextContent("Manuel B.");
    });

    it("shows the actor, the action as sentence, the target with type and name and the reference", async () => {
      respondWithPage(pageOf([entry({ticketRef: "DSR-118"})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText("Anna K.")).toBeInTheDocument();
      expect(within(row).getByText(/^added administrator$/i)).toBeInTheDocument();
      expect(within(row).getByText(/Lena S\./)).toBeInTheDocument();
      expect(row).toHaveTextContent(/user/i);
      expect(within(row).getByText(/DSR-118/)).toBeInTheDocument();
    });

    it("shows the time in UTC as tooltip and as text for assistive technology", async () => {
      respondWithPage(pageOf([entry({occurredAt: "2026-12-04T14:32:00Z"})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByTitle(/2026-12-04 14:32(:00)? UTC/)).toBeInTheDocument();
      expect(within(row).getByText(/2026-12-04 14:32(:00)? UTC/)).toBeInTheDocument();
    });

    it("links every row to the details of its entry", async () => {
      const shown = entry();
      respondWithPage(pageOf([shown]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByRole("link", {name: TEXT.details})).toHaveAttribute("href", detailPath(shown.id));
    });

    it.each(ACTION_SENTENCES)("describes the action %s as a sentence", async (action, sentence) => {
      respondWithPage(pageOf([entry({action})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(sentence)).toBeInTheDocument();
      expect(within(row).queryByText(action)).not.toBeInTheDocument();
    });

    it("shows an action unknown to the page as it is, next to the known ones", async () => {
      respondWithPage(pageOf([entry({action: "user.anonymized", target: {type: "USER", id: USER_ID, label: null}}), entry({action: "user.deleted"})]));
      renderAuditLog();

      await findRows();
      expect(within(rowWith("user.anonymized")).getByText("user.anonymized")).toBeInTheDocument();
      expect(within(rows()[1]).getByText(/^deleted user$/i)).toBeInTheDocument();
    });

    it("shows the Server CLI as actor of command line actions", async () => {
      respondWithPage(pageOf([entry({actor: {type: "CLI", id: null, label: null}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(TEXT.serverCli)).toBeInTheDocument();
    });

    it("shows an actor who doesn't exist anymore as deleted user with the end of the id", async () => {
      respondWithPage(pageOf([entry({actor: {type: "ADMIN", id: DELETED_ADMIN_ID, label: null}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent(TEXT.deletedUser(DELETED_ADMIN_ID));
      expect(row).not.toHaveTextContent(DELETED_ADMIN_ID);
    });

    it("shows a target user who doesn't exist anymore as deleted with the end of the id", async () => {
      respondWithPage(pageOf([entry({action: "user.deleted", target: {type: "USER", id: USER_ID, label: null}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent(TEXT.deletedUser(USER_ID));
      expect(row).not.toHaveTextContent(USER_ID);
    });

    it("shows a target board that doesn't exist anymore as deleted with the end of the id", async () => {
      respondWithPage(pageOf([entry({action: "board.deleted", target: {type: "BOARD", id: BOARD_ID, label: null}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent(TEXT.deletedTarget(BOARD_ID));
      expect(row).toHaveTextContent(/board/i);
      expect(row).not.toHaveTextContent(BOARD_ID);
    });

    it("tells deleted actor and deleted target apart by the end of their ids", async () => {
      respondWithPage(pageOf([entry({actor: {type: "ADMIN", id: DELETED_ADMIN_ID, label: null}, action: "user.deleted", target: {type: "USER", id: USER_ID, label: null}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent(TEXT.deletedUser(DELETED_ADMIN_ID));
      expect(row).toHaveTextContent(TEXT.deletedUser(USER_ID));
    });

    it("shows an entry without target, e.g. a search, without a deleted target", async () => {
      respondWithPage(pageOf([entry({action: "user.searched", target: null, details: {matchedBy: ["name"], resultCount: 3}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(/^searched for users$/i)).toBeInTheDocument();
      expect(row).not.toHaveTextContent(/deleted/i);
    });

    it("marks a denied access and names the signed in user who was denied", async () => {
      respondWithPage(
        pageOf([
          entry({actor: {type: "USER", id: USER_ID, label: "Tom P."}, action: "access.denied", target: null, outcome: "DENIED", details: {method: "GET", route: "/admin/users"}}),
        ])
      );
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(TEXT.denied)).toBeInTheDocument();
      expect(within(row).getByText("Tom P.")).toBeInTheDocument();
    });

    it("doesn't mark successful entries as denied", async () => {
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).queryByText(TEXT.denied)).not.toBeInTheDocument();
    });

    it("names a known setting as on its page", async () => {
      respondWithPage(pageOf([entry({action: "settings.updated", target: {type: "SETTING", id: "anonymousJoinEnabled", label: "anonymousJoinEnabled"}})]));
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent(/anonymous access/i);
      expect(row).toHaveTextContent(/join boards/i);
      expect(row).not.toHaveTextContent("anonymousJoinEnabled");
    });

    it("names the content encryption mode as setting, changed by the system", async () => {
      respondWithPage(
        pageOf([
          entry({
            actor: {type: "SYSTEM", id: null, label: null},
            action: "encryption.mode_changed",
            target: {type: "SETTING", id: "contentEncryptionMode", label: null},
            details: {from: "decrypt", to: "on", instance: "scrumlr-7f9c"},
          }),
        ])
      );
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(/^changed encryption mode$/i)).toBeInTheDocument();
      expect(row).toHaveTextContent(/system/i);
      expect(row).toHaveTextContent(/content encryption mode/i);
      expect(row).not.toHaveTextContent("contentEncryptionMode");
      expect(row).not.toHaveTextContent(/deleted/i);
    });

    it("shows command line actions of the encryption without target", async () => {
      respondWithPage(
        pageOf([entry({actor: {type: "CLI", id: null, label: null}, action: "encryption.locked", target: null, details: {constraint: "notes_text_must_be_encrypted"}})])
      );
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).getByText(TEXT.serverCli)).toBeInTheDocument();
      expect(within(row).getByText(/^set plaintext lock$/i)).toBeInTheDocument();
      expect(row).not.toHaveTextContent("notes_text_must_be_encrypted");
      expect(row).not.toHaveTextContent(/deleted/i);
    });

    it("never shows the details of an entry in the list, e.g. values of settings", async () => {
      respondWithPage(
        pageOf([
          entry({
            action: "settings.updated",
            target: {type: "SETTING", id: "defaultAccessPolicy", label: "defaultAccessPolicy"},
            details: {key: "defaultAccessPolicy", oldValue: "PUBLIC", newValue: "BY_INVITE"},
          }),
        ])
      );
      renderAuditLog();

      const [row] = await findRows();
      expect(row).toHaveTextContent("defaultAccessPolicy");
      expect(row).not.toHaveTextContent("BY_INVITE");
    });

    it("shows a loading indicator instead of the table while the entries are loading", async () => {
      getAuditLog.mockReturnValue(new Promise(() => {}));
      renderAuditLog();

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(within(screen.getByRole("main")).getByRole("status")).toBeInTheDocument();
      expect(screen.queryByRole("table", {name: TEXT.title})).not.toBeInTheDocument();
    });

    it("shows a load error instead of the table and loads again on retry", async () => {
      getAuditLog.mockRejectedValueOnce(new ApiError("unable to load audit log", 500)).mockResolvedValueOnce(pageOf([entry()]));
      renderAuditLog();

      expect(await screen.findByText(TEXT.loadFailed)).toBeInTheDocument();
      expect(screen.queryByRole("table", {name: TEXT.title})).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await findRows()).toHaveLength(1);
      expect(getAuditLog).toHaveBeenCalledTimes(2);
    });

    it("tells that nothing was recorded yet when the log is empty without filters", async () => {
      respondWithPage(pageOf([]));
      renderAuditLog();

      expect(await screen.findByText(TEXT.emptyLog)).toBeInTheDocument();
      expect(screen.queryByText(TEXT.noMatches)).not.toBeInTheDocument();
      expect(screen.queryByRole("table", {name: TEXT.title})).not.toBeInTheDocument();
    });

    it("offers no way to change or delete entries", async () => {
      renderAuditLog();

      const [row] = await findRows();
      expect(within(row).queryByRole("button", {name: /delete|remove|edit/i})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: /export/i})).not.toBeInTheDocument();
    });
  });

  describe("pages", () => {
    it("loads the next page with the cursor of the server", async () => {
      respondWithPage(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();

      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-2"})]));
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      await waitFor(() => expect(rows()[0]).toHaveTextContent("PAGE-2"));
      expect(lastQuery()).toEqual({cursor: "cursor-2"});
      expect(screen.queryByText("PAGE-1")).not.toBeInTheDocument();
    });

    it("offers no next page on the last page", async () => {
      respondWithPage(pageOf([entry()], {nextCursor: null}));
      renderAuditLog();
      await findRows();

      expectUnavailable(screen.queryByRole("button", {name: TEXT.next}));
    });

    it("offers no previous page on the first page", async () => {
      respondWithPage(pageOf([entry()], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();

      expectUnavailable(screen.queryByRole("button", {name: TEXT.previous}));
    });

    it("returns to the previous pages with the remembered cursors", async () => {
      getAuditLog
        .mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}))
        .mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-2"})], {nextCursor: "cursor-3"}))
        .mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-3"})], {nextCursor: null}));
      renderAuditLog();
      await findRows();

      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));
      await screen.findByText("PAGE-2");
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));
      await screen.findByText("PAGE-3");

      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-2"})], {nextCursor: "cursor-3"}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.previous}));
      expect(await screen.findByText("PAGE-2")).toBeInTheDocument();

      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.previous}));
      expect(await screen.findByText("PAGE-1")).toBeInTheDocument();

      // a page that is loaded again uses the cursor it was loaded with first
      const cursors = queries().map((query) => query.cursor);
      expect(cursors.slice(0, 3)).toEqual([undefined, "cursor-2", "cursor-3"]);
      expect(cursors.slice(3).every((cursor) => cursor === undefined || cursor === "cursor-2")).toBe(true);
      expectUnavailable(screen.queryByRole("button", {name: TEXT.previous}));
    });

    it("keeps the focus in the pages when returning to the first page", async () => {
      respondWithPage(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();
      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-2"})]));
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));
      await screen.findByText("PAGE-2");

      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}));
      await userEvent.click(screen.getByRole("button", {name: TEXT.previous}));

      expect(await screen.findByText("PAGE-1")).toBeInTheDocument();
      expect(pagination()).toContainElement(document.activeElement as HTMLElement);
    });

    it("keeps the shown entries, marked as busy, while another page is loading", async () => {
      respondWithPage(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();

      const next = deferred<AuditLogPage>();
      getAuditLog.mockReturnValueOnce(next.promise);
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      expect(screen.getByText("PAGE-1")).toBeInTheDocument();
      expect(auditTable().closest('[aria-busy="true"]')).not.toBeNull();
      expect(pagination()).toContainElement(document.activeElement as HTMLElement);

      next.resolve(pageOf([entry({ticketRef: "PAGE-2"})]));
      expect(await screen.findByText("PAGE-2")).toBeInTheDocument();
      expect(auditTable().closest('[aria-busy="true"]')).toBeNull();
    });

    it("keeps the filters when loading the next page", async () => {
      respondWithPage(pageOf([entry({action: "user.deleted"})], {nextCursor: "cursor-2"}));
      renderAuditLog(`${LIST_PATH}?action=user.deleted&outcome=SUCCESS`);
      await findRows();

      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      await waitFor(() => expect(lastQuery()).toEqual({actions: ["user.deleted"], outcome: "SUCCESS", cursor: "cursor-2"}));
    });

    it("starts at the first page again when the filters change", async () => {
      respondWithPage(pageOf([entry()], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));
      await waitFor(() => expect(lastQuery()).toEqual({cursor: "cursor-2"}));

      await userEvent.selectOptions(outcomeFilter(), "DENIED");
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({outcome: "DENIED"}));
      expectUnavailable(screen.queryByRole("button", {name: TEXT.previous}));
    });

    it("shows a load error when the next page can't be loaded and keeps the way back", async () => {
      respondWithPage(pageOf([entry()], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();

      getAuditLog.mockRejectedValueOnce(new ApiError("unable to load audit log", 400, "INVALID_CURSOR"));
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      expect(await screen.findByText(TEXT.loadFailed)).toBeInTheDocument();
    });
  });

  describe("returning", () => {
    const openSecondPageAndItsEntry = async () => {
      const shown = entry({ticketRef: "PAGE-2"});
      getAuditLog.mockResolvedValueOnce(pageOf([entry({ticketRef: "PAGE-1"})], {nextCursor: "cursor-2"})).mockResolvedValueOnce(pageOf([shown], {nextCursor: "cursor-3"}));
      getAuditEntry.mockResolvedValue({...shown});
      renderAuditLog();
      await findRows();
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));
      await screen.findByText("PAGE-2");
      await userEvent.click(within(rowWith("PAGE-2")).getByRole("link", {name: TEXT.details}));
      await screen.findByRole("heading", {level: 1, name: TEXT.detailTitle});
      getAuditLog.mockClear();
      getAuditLog.mockResolvedValue(pageOf([shown], {nextCursor: "cursor-3"}));
    };

    it("returns to the same page from the details of an entry with 'Back to audit log'", async () => {
      await openSecondPageAndItsEntry();

      await userEvent.click(screen.getByRole("link", {name: TEXT.backToList}));

      expect(await screen.findByText("PAGE-2")).toBeInTheDocument();
      expect(lastQuery()).toEqual({cursor: "cursor-2"});
      expect(screen.getByRole("button", {name: TEXT.previous})).not.toHaveAttribute("aria-disabled", "true");
    });

    it("returns to the same page from the details of an entry with the back button of the browser", async () => {
      await openSecondPageAndItsEntry();

      await userEvent.click(screen.getByRole("button", {name: "browser back"}));

      expect(await screen.findByText("PAGE-2")).toBeInTheDocument();
      expect(lastQuery()).toEqual({cursor: "cursor-2"});
    });
  });

  describe("announcements", () => {
    it("announces the number of entries and the page once they are loaded", async () => {
      respondWithPage(pageOf([entry(), entry()], {nextCursor: "cursor-2"}));
      renderAuditLog();
      await findRows();

      await waitFor(() => expect(liveRegions()[0]).toHaveTextContent(/2 entries.*page 1/i));

      getAuditLog.mockResolvedValueOnce(pageOf([entry()]));
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      await waitFor(() => expect(liveRegions()[0]).toHaveTextContent(/1 entry.*page 2/i));
      expect(liveRegions()).toHaveLength(1);
    });

    it("announces when no entry matches the filters", async () => {
      respondWithPage(pageOf([]));
      renderAuditLog(`${LIST_PATH}?outcome=DENIED`);

      await screen.findByText(TEXT.noMatches);
      await waitFor(() => expect(liveRegions()[0]).toHaveTextContent(/no (matching )?entries/i));
    });

    it("announces a load error", async () => {
      getAuditLog.mockRejectedValue(new ApiError("unable to load audit log", 500));
      renderAuditLog();

      await screen.findByText(TEXT.loadFailed);
      await waitFor(() => expect(liveRegions()[0]).toHaveTextContent(/fail|couldn.t/i));
    });
  });

  describe("filters", () => {
    it("offers filters for action, outcome, time range, target id and actor id", async () => {
      renderAuditLog();
      await findRows();

      expect(actionFilter()).toBeInTheDocument();
      expect(outcomeFilter()).toBeInTheDocument();
      expect(fromFilter()).toBeInTheDocument();
      expect(toFilter()).toBeInTheDocument();
      expect(targetIdFilter()).toBeInTheDocument();
      expect(actorIdFilter()).toBeInTheDocument();
    });

    it("offers every action as option of the action filter, described as sentence", async () => {
      renderAuditLog();
      await findRows();

      ACTION_SENTENCES.forEach(([, sentence]) => expect(within(actionFilter()).getByRole("checkbox", {name: sentence})).toBeInTheDocument());
    });

    it("offers all, successful and denied entries in the outcome filter", async () => {
      renderAuditLog();
      await findRows();

      const options = within(outcomeFilter()).getAllByRole("option");
      expect(options.map((option) => (option as HTMLOptionElement).value).sort()).toEqual(["", "DENIED", "SUCCESS"]);
      expect(within(outcomeFilter()).getByRole("option", {name: TEXT.denied})).toBeInTheDocument();
    });

    it("filters by several actions at once", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.click(within(actionFilter()).getByRole("checkbox", {name: /^deleted user$/i}));
      await userEvent.click(within(actionFilter()).getByRole("checkbox", {name: /^deleted board$/i}));
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({actions: expect.arrayContaining(["user.deleted", "board.deleted"])}));
      expect((lastQuery().actions as string[]).length).toBe(2);
    });

    it("filters by denied entries", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.selectOptions(outcomeFilter(), "DENIED");
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({outcome: "DENIED"}));
    });

    it("filters by whole local days, including the day of 'To'", async () => {
      renderAuditLog();
      await findRows();

      setDate(fromFilter(), "2026-12-01");
      setDate(toFilter(), "2026-12-04");
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({from: startOfLocalDay(2026, 12, 1), to: startOfLocalDay(2026, 12, 5)}));
    });

    it("filters by one day when 'From' and 'To' are the same day", async () => {
      renderAuditLog();
      await findRows();

      setDate(fromFilter(), "2026-12-04");
      setDate(toFilter(), "2026-12-04");
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({from: startOfLocalDay(2026, 12, 4), to: startOfLocalDay(2026, 12, 5)}));
    });

    it("filters by target id and actor id without surrounding spaces", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.type(targetIdFilter(), ` ${USER_ID} `);
      await userEvent.type(actorIdFilter(), ADMIN_ID);
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({targetId: USER_ID, actorId: ADMIN_ID}));
    });

    it("explains an incomplete actor id at its field and doesn't load", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.type(actorIdFilter(), "9b1e5d2c");
      await applyFilters();

      expect(actorIdFilter()).toHaveAccessibleDescription(TEXT.invalidId);
      expect(getAuditLog).toHaveBeenCalledTimes(1);
      expect(currentLocation().search).toBe("");
    });

    it("explains a 'From' after 'To' at the field and doesn't load", async () => {
      renderAuditLog();
      await findRows();

      setDate(fromFilter(), "2026-12-05");
      setDate(toFilter(), "2026-12-01");
      await applyFilters();

      expect(screen.getByText(TEXT.fromAfterTo)).toBeInTheDocument();
      expect(getAuditLog).toHaveBeenCalledTimes(1);
    });

    it("writes the filters to the address and loads the same entries when the address is opened again", async () => {
      const {unmount} = renderAuditLog();
      await findRows();

      await userEvent.click(within(actionFilter()).getByRole("checkbox", {name: /^deleted user$/i}));
      await userEvent.selectOptions(outcomeFilter(), "SUCCESS");
      setDate(fromFilter(), "2026-12-01");
      await userEvent.type(targetIdFilter(), USER_ID);
      await applyFilters();
      await waitFor(() => expect(getAuditLog).toHaveBeenCalledTimes(2));

      const shared = currentLocation();
      const query = lastQuery();
      expect(shared.pathname).toBe(LIST_PATH);
      expect(shared.searchParams.get("outcome")).toBe("SUCCESS");
      expect(shared.searchParams.get("targetId")).toBe(USER_ID);

      // the shared address shows the same entries for someone else
      unmount();
      getAuditLog.mockClear();
      renderAuditLog(`${shared.pathname}${shared.search}`);
      await findRows();
      expect(lastQuery()).toEqual(query);
    });

    it("loads the filtered entries and shows the filters when opened with filters in the address", async () => {
      renderAuditLog(`${LIST_PATH}?action=user.deleted,board.deleted&outcome=DENIED&from=2026-12-01&to=2026-12-04&targetId=${USER_ID}&actorId=${ADMIN_ID}`);
      await findRows();

      expect(lastQuery()).toEqual({
        actions: ["user.deleted", "board.deleted"],
        outcome: "DENIED",
        from: startOfLocalDay(2026, 12, 1),
        to: startOfLocalDay(2026, 12, 5),
        targetId: USER_ID,
        actorId: ADMIN_ID,
      });
      expect(within(actionFilter()).getByRole("checkbox", {name: /^deleted user$/i})).toBeChecked();
      expect(within(actionFilter()).getByRole("checkbox", {name: /^deleted board$/i})).toBeChecked();
      expect(within(actionFilter()).getByRole("checkbox", {name: /^added administrator$/i})).not.toBeChecked();
      expect(outcomeFilter()).toHaveValue("DENIED");
      expect(fromFilter()).toHaveValue("2026-12-01");
      expect(toFilter()).toHaveValue("2026-12-04");
      expect(targetIdFilter()).toHaveValue(USER_ID);
      expect(actorIdFilter()).toHaveValue(ADMIN_ID);
    });

    it("shows the previous filters and entries again with the back button of the browser", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.selectOptions(outcomeFilter(), "DENIED");
      await applyFilters();
      await waitFor(() => expect(lastQuery()).toEqual({outcome: "DENIED"}));

      await userEvent.click(screen.getByRole("button", {name: "browser back"}));

      await waitFor(() => expect(lastQuery()).toEqual({}));
      expect(currentLocation().search).toBe("");
      expect(outcomeFilter()).toHaveValue("");
    });

    it("doesn't load with an invalid date in the address, explains it at the field and offers to clear the filters", async () => {
      renderAuditLog(`${LIST_PATH}?from=2026-13-45&outcome=DENIED`);

      expect(await within(filterForm()).findByText(TEXT.invalidFilter)).toBeInTheDocument();
      expect(fromFilter()).toHaveAccessibleDescription(TEXT.invalidDate);
      expect(getAuditLog).not.toHaveBeenCalled();
      expect(screen.queryByRole("table", {name: TEXT.title})).not.toBeInTheDocument();
      expect(screen.getAllByRole("button", {name: TEXT.clear}).length).toBeGreaterThan(0);
    });

    it("doesn't load with an invalid actor id in the address and explains it at the field", async () => {
      renderAuditLog(`${LIST_PATH}?actorId=not-an-id`);

      expect(await within(filterForm()).findByText(TEXT.invalidFilter)).toBeInTheDocument();
      expect(actorIdFilter()).toHaveAccessibleDescription(TEXT.invalidId);
      expect(getAuditLog).not.toHaveBeenCalled();
    });

    it("doesn't load with an action unknown to the page in the address and leaves it out on 'Apply filters'", async () => {
      renderAuditLog(`${LIST_PATH}?action=user.anonymized&outcome=DENIED`);

      expect(await within(filterForm()).findByText(TEXT.invalidFilter)).toBeInTheDocument();
      expect(getAuditLog).not.toHaveBeenCalled();

      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({outcome: "DENIED"}));
      expect(currentLocation().searchParams.get("action")).toBeNull();
      expect(await findRows()).toHaveLength(1);
    });

    it("keeps the filters when loading again after a load error", async () => {
      getAuditLog.mockRejectedValueOnce(new ApiError("unable to load audit log", 500)).mockResolvedValueOnce(pageOf([entry()]));
      renderAuditLog(`${LIST_PATH}?outcome=DENIED`);

      await userEvent.click(await screen.findByRole("button", {name: TEXT.retry}));

      expect(await findRows()).toHaveLength(1);
      expect(getAuditLog).toHaveBeenCalledTimes(2);
      expect(lastQuery()).toEqual({outcome: "DENIED"});
    });

    it("filters by a target that is no id, e.g. the key of a setting, without surrounding spaces", async () => {
      renderAuditLog();
      await findRows();

      await userEvent.type(targetIdFilter(), " boardDefaultAccessPolicy ");
      await applyFilters();

      await waitFor(() => expect(lastQuery()).toEqual({targetId: "boardDefaultAccessPolicy"}));
    });

    it("explains a target longer than 64 characters at its field and doesn't load", async () => {
      renderAuditLog();
      await findRows();

      fireEvent.change(targetIdFilter(), {target: {value: "x".repeat(65)}});
      await applyFilters();

      expect(targetIdFilter()).toHaveAccessibleDescription(TEXT.tooLong);
      expect(getAuditLog).toHaveBeenCalledTimes(1);
    });

    it("tells that the days of the time range are local days", async () => {
      renderAuditLog();
      await findRows();

      expect(fromFilter()).toHaveAccessibleDescription(TEXT.localTime);
      expect(toFilter()).toHaveAccessibleDescription(TEXT.localTime);
    });

    it("keeps the filters closed until they are opened", async () => {
      renderAuditLog();
      await findRows();

      expect(filterToggle()).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByRole("form", {name: TEXT.filters})).not.toBeInTheDocument();

      await userEvent.click(filterToggle());

      expect(filterToggle()).toHaveAttribute("aria-expanded", "true");
      expect(screen.getByRole("form", {name: TEXT.filters})).toBeInTheDocument();
    });

    it("shows the filters of the address opened, with the number of active filters at the button", async () => {
      renderAuditLog(`${LIST_PATH}?action=user.deleted,board.deleted&outcome=DENIED`);
      await findRows();

      expect(filterToggle()).toHaveAttribute("aria-expanded", "true");
      expect(filterToggle()).toHaveAccessibleName(TEXT.activeFilters(2));
      expect(screen.getByRole("form", {name: TEXT.filters})).toBeInTheDocument();
    });

    it("tells when no entry matches the filters and clears them on request", async () => {
      respondWithPage(pageOf([]));
      renderAuditLog(`${LIST_PATH}?outcome=DENIED`);

      expect(await screen.findByText(TEXT.noMatches)).toBeInTheDocument();
      expect(screen.queryByText(TEXT.emptyLog)).not.toBeInTheDocument();

      respondWithPage(pageOf([entry()]));
      await userEvent.click(screen.getAllByRole("button", {name: TEXT.clear})[0]);

      await waitFor(() => expect(lastQuery()).toEqual({}));
      expect(currentLocation().search).toBe("");
      expect(await findRows()).toHaveLength(1);
      expect(outcomeFilter()).toHaveValue("");
    });

    it.each(["INVALID_FILTER", "INVALID_ID"])("explains filters rejected with %s at the filters instead of a load error", async (code) => {
      getAuditLog.mockRejectedValue(new ApiError("unable to load audit log", 400, code));
      renderAuditLog(`${LIST_PATH}?actorId=${ADMIN_ID}`);

      const hint = await within(filterForm()).findByText(TEXT.invalidFilter);
      expect(hint).toBeInTheDocument();
      expect(screen.queryByText(TEXT.loadFailed)).not.toBeInTheDocument();
      expect(screen.queryByRole("table", {name: TEXT.title})).not.toBeInTheDocument();
      expect(screen.getAllByRole("button", {name: TEXT.clear}).length).toBeGreaterThan(0);
    });

    it("ignores the answer of an earlier request that arrives after a later one", async () => {
      const first = deferred<AuditLogPage>();
      getAuditLog.mockReturnValueOnce(first.promise).mockResolvedValueOnce(pageOf([entry({ticketRef: "DENIED-ONLY"})]));
      renderAuditLog();

      await userEvent.selectOptions(outcomeFilter(), "DENIED");
      await applyFilters();
      await screen.findByText("DENIED-ONLY");

      first.resolve(pageOf([entry({ticketRef: "UNFILTERED"})]));
      await new Promise((resolve) => setTimeout(resolve, 0));

      expect(screen.queryByText("UNFILTERED")).not.toBeInTheDocument();
      expect(screen.getByText("DENIED-ONLY")).toBeInTheDocument();
    });
  });

  describe("details", () => {
    const detail = (overwrite: Partial<AuditEntryDetail> = {}): AuditEntryDetail => ({...entry(), ...overwrite});

    it("opens a page of its own from 'Details', focuses its heading and keeps 'Audit log' current in the navigation", async () => {
      const shown = entry({ticketRef: "DSR-118"});
      respondWithPage(pageOf([shown]));
      getAuditEntry.mockResolvedValue({...shown});
      renderAuditLog();

      const [row] = await findRows();
      await userEvent.click(within(row).getByRole("link", {name: TEXT.details}));

      const heading = await screen.findByRole("heading", {level: 1, name: TEXT.detailTitle});
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      await waitFor(() => expect(heading).toHaveFocus());
      expect(getAuditEntry).toHaveBeenCalledWith(shown.id);
      const navigation = screen.getByRole("navigation", {name: "Administration"});
      expect(within(navigation).getByRole("link", {name: /^audit log/i})).toHaveAttribute("aria-current", "page");
    });

    it("offers the way back to the audit log", async () => {
      const shown = detail();
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      await screen.findByRole("heading", {level: 1, name: TEXT.detailTitle});
      expect(screen.getByRole("link", {name: TEXT.backToList})).toHaveAttribute("href", expect.stringMatching(/^\/admin\/audit(\?.*)?$/));
    });

    it("shows the entry below the audit log in the breadcrumb", async () => {
      const shown = detail();
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      await screen.findByRole("heading", {level: 1, name: TEXT.detailTitle});
      const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
      expect(within(breadcrumb).getByRole("link", {name: TEXT.title})).toHaveAttribute("href", LIST_PATH);
      expect(breadcrumb.querySelector('[aria-current="page"]')).toHaveTextContent(TEXT.detailTitle);
    });

    it("shows time, actor, action, target, reference and reason of the entry", async () => {
      const shown = detail({
        action: "board.owner_transferred",
        target: {type: "BOARD", id: BOARD_ID, label: "Retro Q4"},
        reasonCode: "ABANDONED",
        ticketRef: "OPS-7",
        details: {newOwnerId: USER_ID, previousOwnerId: null, previousOwner: null, causedByUser: null},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(/^transferred board ownership$/i)).toBeInTheDocument();
      expect(screen.getByText("Anna K.")).toBeInTheDocument();
      expect(screen.getByText(/Retro Q4/)).toBeInTheDocument();
      expect(screen.getByText(/OPS-7/)).toBeInTheDocument();
      expect(screen.getByText(/abandoned board/i)).toBeInTheDocument();
      expect(screen.getAllByText(/2026-12-04 14:32(:00)? UTC/).length).toBeGreaterThan(0);
    });

    it("shows the value before and after a change of a setting", async () => {
      const shown = detail({
        action: "settings.updated",
        target: {type: "SETTING", id: "defaultAccessPolicy", label: "defaultAccessPolicy"},
        details: {key: "defaultAccessPolicy", oldValue: "PUBLIC", newValue: "BY_INVITE"},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(TEXT.before)).toBeInTheDocument();
      expect(screen.getByText(TEXT.after)).toBeInTheDocument();
      expect(screen.getByText(/PUBLIC/)).toBeInTheDocument();
      expect(screen.getByText(/BY_INVITE/)).toBeInTheDocument();
    });

    it("names a known setting as on its page and shows access policies by their names", async () => {
      const shown = detail({
        action: "settings.updated",
        target: {type: "SETTING", id: "allowedAccessPolicies", label: "allowedAccessPolicies"},
        details: {key: "allowedAccessPolicies", oldValue: ["PUBLIC", "BY_INVITE"], newValue: ["PUBLIC"]},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(TEXT.before)).toBeInTheDocument();
      expect(screen.getByText(/access policies/i)).toBeInTheDocument();
      const items = within(screen.getByRole("main"))
        .getAllByRole("listitem")
        .map((item) => item.textContent);
      expect(items).toEqual(["Open", "With Approval", "Open"]);
      expect(document.body).not.toHaveTextContent("allowedAccessPolicies");
      expect(document.body).not.toHaveTextContent("BY_INVITE");
    });

    it("shows the default access policy by its name", async () => {
      const shown = detail({
        action: "settings.updated",
        target: {type: "SETTING", id: "boardDefaultAccessPolicy", label: "boardDefaultAccessPolicy"},
        details: {key: "boardDefaultAccessPolicy", oldValue: "PUBLIC", newValue: "BY_PASSPHRASE"},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText("Open")).toBeInTheDocument();
      expect(screen.getByText("Password Protected")).toBeInTheDocument();
      expect(document.body).not.toHaveTextContent("BY_PASSPHRASE");
    });

    it("shows values of settings that are no text, e.g. a switch that was turned on", async () => {
      const shown = detail({
        action: "settings.updated",
        target: {type: "SETTING", id: "anonymousLoginEnabled", label: "anonymousLoginEnabled"},
        details: {key: "anonymousLoginEnabled", oldValue: false, newValue: true},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(TEXT.before)).toBeInTheDocument();
      expect(screen.getByText(/^(false|off)$/i)).toBeInTheDocument();
      expect(screen.getByText(/^(true|on)$/i)).toBeInTheDocument();
    });

    it("never shows secrets or other fields of a provider entry that are not meant to be shown", async () => {
      const shown = detail({
        action: "provider.created",
        target: {type: "PROVIDER", id: PROVIDER_ID, label: "Company SSO"},
        details: {slug: "company-sso", type: "OIDC", clientId: "client-id-4711", clientSecret: "s3cr3t-value", discoveryResponse: {issuer: "https://idp.example.com"}},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(/^added sign-in provider$/i)).toBeInTheDocument();
      expect(screen.getByText(/company-sso/)).toBeInTheDocument();
      expect(document.body).not.toHaveTextContent("s3cr3t-value");
      expect(document.body).not.toHaveTextContent("client-id-4711");
      expect(document.body).not.toHaveTextContent("idp.example.com");
    });

    it("shows the number of results of a search but never a search term", async () => {
      const shown = detail({action: "user.searched", target: null, details: {matchedBy: ["name"], resultCount: 3, query: "Maximilian"}});
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(/3 results/i)).toBeInTheDocument();
      expect(document.body).not.toHaveTextContent("Maximilian");
    });

    it("shows method and route of a denied access", async () => {
      const shown = detail({
        actor: {type: "USER", id: USER_ID, label: "Tom P."},
        action: "access.denied",
        target: null,
        outcome: "DENIED",
        details: {method: "GET", route: "/admin/users"},
      });
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(/^was denied access to administration$/i)).toBeInTheDocument();
      expect(screen.getByText(TEXT.denied)).toBeInTheDocument();
      expect(screen.getByText(/GET \/admin\/users/)).toBeInTheDocument();
    });

    it("shows an entry with an action unknown to the page with the action as it is", async () => {
      const shown = detail({action: "user.anonymized", details: {something: "hidden-value"}});
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText("user.anonymized")).toBeInTheDocument();
      expect(document.body).not.toHaveTextContent("hidden-value");
    });

    describe("encryption", () => {
      const CLI = {type: "CLI" as const, id: null, label: null};
      const finished = (details: Record<string, unknown>) =>
        detail({
          actor: CLI,
          action: "encryption.migration_finished",
          target: null,
          details: {
            direction: "encrypt",
            completed: true,
            boards: 12,
            lockedBoards: 1,
            deletedBoards: 2,
            notes: 340,
            changed: 4,
            failed: 0,
            remaining: 0,
            boardKeysDeleted: 0,
            ...details,
          },
        });

      it("shows the encryption mode before and after a change and the server instance", async () => {
        const shown = detail({
          actor: {type: "SYSTEM", id: null, label: null},
          action: "encryption.mode_changed",
          target: {type: "SETTING", id: "contentEncryptionMode", label: null},
          details: {from: "decrypt", to: "on", instance: "scrumlr-7f9c"},
        });
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(TEXT.before)).toBeInTheDocument();
        expect(fieldValue(TEXT.before)).toHaveTextContent(/transition/i);
        expect(fieldValue(TEXT.after)).toHaveTextContent(/^on/i);
        expect(fieldValue(/^server instance$/i)).toHaveTextContent("scrumlr-7f9c");
        expect(screen.getAllByText(/content encryption mode/i).length).toBeGreaterThan(0);
      });

      it("shows an encryption mode unknown to the page as it is", async () => {
        const shown = detail({
          actor: {type: "SYSTEM", id: null, label: null},
          action: "encryption.mode_changed",
          target: {type: "SETTING", id: "contentEncryptionMode", label: null},
          details: {from: "off", to: "hybrid", instance: "scrumlr-7f9c"},
        });
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(TEXT.after)).toBeInTheDocument();
        expect(fieldValue(TEXT.before)).toHaveTextContent(/^off/i);
        expect(fieldValue(TEXT.after)).toHaveTextContent("hybrid");
      });

      it("shows direction, workers and rate limit of a started migration", async () => {
        const shown = detail({actor: CLI, action: "encryption.migration_started", target: null, details: {direction: "decrypt", workers: 4, maxRowsPerSecond: 200}});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^started encryption migration$/i)).toBeInTheDocument();
        expect(fieldValue(/^direction$/i)).toHaveTextContent(/decrypt notes/i);
        expect(fieldValue(/^workers$/i)).toHaveTextContent("4");
        expect(fieldValue(/^rate limit$/i)).toHaveTextContent(/200 notes per second/i);
      });

      it("shows a started migration without rate limit as unlimited", async () => {
        const shown = detail({actor: CLI, action: "encryption.migration_started", target: null, details: {direction: "encrypt", workers: 1}});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^direction$/i)).toBeInTheDocument();
        expect(fieldValue(/^direction$/i)).toHaveTextContent(/encrypt notes/i);
        expect(fieldValue(/^rate limit$/i)).toHaveTextContent(/no limit/i);
      });

      it("shows the counters of a completed migration", async () => {
        const shown = finished({});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^finished encryption migration$/i)).toBeInTheDocument();
        expect(fieldValue(/^result$/i)).toHaveTextContent(/^completed$/i);
        expect(fieldValue(/^converted notes$/i)).toHaveTextContent("340");
        expect(fieldValue(/^boards with converted notes$/i)).toHaveTextContent("12");
        expect(fieldValue(/^notes that could not be converted$/i)).toHaveTextContent("0");
        expect(fieldValue(/^notes not yet converted$/i)).toHaveTextContent("0");
        expect(fieldValue(/changed during the run/i)).toHaveTextContent("4");
        expect(fieldValue(/held by another run/i)).toHaveTextContent("1");
        expect(fieldValue(/deleted during the run/i)).toHaveTextContent("2");
        // board keys are only deleted when decrypting
        expect(screen.queryByText(/^deleted board keys$/i)).not.toBeInTheDocument();
      });

      it("shows the deleted board keys of a decryption", async () => {
        const shown = finished({direction: "decrypt", boardKeysDeleted: 12});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^deleted board keys$/i)).toBeInTheDocument();
        expect(fieldValue(/^direction$/i)).toHaveTextContent(/decrypt notes/i);
        expect(fieldValue(/^deleted board keys$/i)).toHaveTextContent("12");
      });

      it("tells that a migration was interrupted and that the counters show the work done so far", async () => {
        const shown = finished({completed: false, stoppedBy: "interrupt", notes: 120, remaining: 220});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^result$/i)).toBeInTheDocument();
        expect(fieldValue(/^result$/i)).toHaveTextContent(/not completed/i);
        expect(fieldValue(/^result$/i)).toHaveTextContent(/interrupted/i);
        expect(fieldValue(/^notes not yet converted$/i)).toHaveTextContent("220");
        expect(screen.getByText(/work done until the run stopped/i)).toBeInTheDocument();
      });

      it("tells that a migration stopped by an error and leaves out the notes not determined after it", async () => {
        const shown = finished({completed: false, stoppedBy: "error", notes: 80});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^result$/i)).toBeInTheDocument();
        expect(fieldValue(/^result$/i)).toHaveTextContent(/not completed/i);
        expect(fieldValue(/^result$/i)).toHaveTextContent(/error/i);
        expect(screen.queryByText(/^notes not yet converted$/i)).not.toBeInTheDocument();
        expect(fieldValue(/^converted notes$/i)).toHaveTextContent("80");
      });

      it("tells that a migration is not completed because notes could not be converted", async () => {
        const shown = finished({completed: false, failed: 3, remaining: 3});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^result$/i)).toBeInTheDocument();
        expect(fieldValue(/^result$/i)).toHaveTextContent(/not completed/i);
        expect(fieldValue(/^result$/i)).toHaveTextContent(/could not be converted/i);
        expect(fieldValue(/^notes that could not be converted$/i)).toHaveTextContent("3");
      });

      it.each([
        ["encryption.locked", /^set plaintext lock$/i, /refuses notes stored as plaintext/i],
        ["encryption.unlocked", /^removed plaintext lock$/i, /accepts notes stored as plaintext again/i],
      ])("shows the constraint of %s and explains it", async (action, sentence, explanation) => {
        const shown = detail({actor: CLI, action, target: null, details: {constraint: "notes_text_must_be_encrypted"}});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(sentence)).toBeInTheDocument();
        expect(fieldValue(/^database constraint$/i)).toHaveTextContent("notes_text_must_be_encrypted");
        expect(screen.getByText(explanation)).toBeInTheDocument();
      });

      it("shows the active key version and the counters of a rewrap", async () => {
        const shown = detail({actor: CLI, action: "encryption.rewrapped", target: null, details: {activeVersion: 3, completed: false, rewrapped: 118, skipped: 2, remaining: 40}});
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^rewrapped board keys$/i)).toBeInTheDocument();
        expect(fieldValue(/^active key version$/i)).toHaveTextContent("3");
        expect(fieldValue(/^result$/i)).toHaveTextContent(/not completed/i);
        expect(fieldValue(/^board keys wrapped with the active key$/i)).toHaveTextContent("118");
        expect(fieldValue(/changed or deleted during the run/i)).toHaveTextContent("2");
        expect(fieldValue(/^board keys not yet wrapped with the active key$/i)).toHaveTextContent("40");
      });

      it("never shows fields of encryption entries that are not meant to be shown", async () => {
        const shown = detail({
          actor: CLI,
          action: "encryption.rewrapped",
          target: null,
          details: {activeVersion: 2, completed: true, rewrapped: 5, skipped: 0, remaining: 0, kek: "hidden-key-material"},
        });
        getAuditEntry.mockResolvedValue(shown);
        renderAuditLog(detailPath(shown.id));

        expect(await screen.findByText(/^active key version$/i)).toBeInTheDocument();
        expect(fieldValue(/^result$/i)).toHaveTextContent(/^completed$/i);
        expect(document.body).not.toHaveTextContent("hidden-key-material");
      });
    });

    describe("receipt of a deleted user", () => {
      const deletion = () =>
        detail({
          action: "user.deleted",
          target: {type: "USER", id: USER_ID, label: null},
          reasonCode: "DATA_SUBJECT_REQUEST",
          ticketRef: "DSR-118",
          receipt: {
            auditId: "6a1d2c3b-7777-4e8f-9a0b-0000000000ff",
            userId: USER_ID,
            accountType: "OIDC",
            providerName: "company-sso",
            deletedAt: "2026-12-04T14:32:00Z",
            actorLabel: "Anna K.",
            reasonCode: "DATA_SUBJECT_REQUEST",
            ticketRef: "DSR-118",
            counts: {notes: 212, votes: 340, reactions: 57, templates: 2, foreignVotesOnNotes: 41, foreignReactionsOnNotes: 9},
            boardsDeleted: [BOARD_ID],
            boardsTransferred: [],
            boardsLeft: 11,
            backupNotice: {key: "Admin.UsersData.backupNotice.general", days: null},
          },
        });

      it("shows the receipt with scope, reason, reference and who deleted the user", async () => {
        getAuditEntry.mockResolvedValue(deletion());
        renderAuditLog(detailPath(deletion().id));

        const receipt = await screen.findByRole("region", {name: TEXT.receipt});
        expect(within(receipt).getByText(/212 notes/i)).toBeInTheDocument();
        expect(within(receipt).getByText(/340 votes/i)).toBeInTheDocument();
        expect(within(receipt).getByText(/57 reactions/i)).toBeInTheDocument();
        expect(within(receipt).getByText(/deletion request/i)).toBeInTheDocument();
        expect(within(receipt).getAllByText(/DSR-118/).length).toBeGreaterThan(0);
        expect(within(receipt).getAllByText(/Anna K\./).length).toBeGreaterThan(0);
        expect(receipt).toHaveTextContent(USER_ID);
        expect(within(receipt).getByText(TEXT.scope)).toBeInTheDocument();
      });

      it("explains a failed copy and keeps the receipt", async () => {
        const user = userEvent.setup();
        vi.spyOn(navigator.clipboard, "writeText").mockRejectedValue(new Error("not allowed"));
        getAuditEntry.mockResolvedValue(deletion());
        renderAuditLog(detailPath(deletion().id));

        const receipt = await screen.findByRole("region", {name: TEXT.receipt});
        await user.click(within(receipt).getByRole("button", {name: TEXT.copy}));

        expect(await within(receipt).findByText(TEXT.copyFailed)).toBeInTheDocument();
        expect(screen.getByRole("region", {name: TEXT.receipt})).toHaveTextContent(USER_ID);
      });

      it("explains that copying isn't possible without a clipboard and keeps the receipt", async () => {
        const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
        Object.defineProperty(navigator, "clipboard", {value: undefined, configurable: true});
        try {
          getAuditEntry.mockResolvedValue(deletion());
          renderAuditLog(detailPath(deletion().id));

          const receipt = await screen.findByRole("region", {name: TEXT.receipt});
          fireEvent.click(within(receipt).getByRole("button", {name: TEXT.copy}));

          expect(await within(receipt).findByText(TEXT.copyFailed)).toBeInTheDocument();
          expect(screen.getByRole("region", {name: TEXT.receipt})).toHaveTextContent(USER_ID);
        } finally {
          if (original) Object.defineProperty(navigator, "clipboard", original);
          else delete (navigator as {clipboard?: unknown}).clipboard;
        }
      });

      it("copies the receipt as text", async () => {
        const user = userEvent.setup();
        getAuditEntry.mockResolvedValue(deletion());
        renderAuditLog(detailPath(deletion().id));

        const receipt = await screen.findByRole("region", {name: TEXT.receipt});
        await user.click(within(receipt).getByRole("button", {name: TEXT.copy}));

        const copied = await navigator.clipboard.readText();
        expect(copied).toContain(USER_ID);
        expect(copied).toContain("DSR-118");
        expect(copied).toContain("212");
        expect(copied).toMatch(/deletion request/i);
        expect(copied).toMatch(/2026-12-04/);
        expect(await screen.findByText(TEXT.copied)).toBeInTheDocument();
      });
    });

    describe("receipt of a deleted board", () => {
      const deletion = () =>
        detail({
          action: "board.deleted",
          target: {type: "BOARD", id: BOARD_ID, label: null},
          reasonCode: "ABUSE",
          ticketRef: null,
          details: {causedByUser: null},
          receipt: {
            auditId: "6a1d2c3b-7777-4e8f-9a0b-0000000000fe",
            boardId: BOARD_ID,
            deletedAt: "2026-12-03T09:02:00Z",
            actorLabel: "Manuel B.",
            reasonCode: "ABUSE",
            ticketRef: null,
            counts: {notes: 48, participants: 6},
            backupNotice: {key: "Admin.UsersData.backupNotice.withDays", days: 30},
          },
        });

      it("shows the receipt with scope and reason and offers to copy it", async () => {
        const user = userEvent.setup();
        getAuditEntry.mockResolvedValue(deletion());
        renderAuditLog(detailPath(deletion().id));

        const receipt = await screen.findByRole("region", {name: TEXT.receipt});
        expect(within(receipt).getByText(/48 notes/i)).toBeInTheDocument();
        expect(within(receipt).getByText(/6 participants/i)).toBeInTheDocument();
        expect(within(receipt).getByText(/reported content/i)).toBeInTheDocument();
        expect(receipt).toHaveTextContent(BOARD_ID);

        await user.click(within(receipt).getByRole("button", {name: TEXT.copy}));
        const copied = await navigator.clipboard.readText();
        expect(copied).toContain(BOARD_ID);
        expect(copied).toContain("48");
      });
    });

    it("shows no receipt for entries that are no deletion", async () => {
      const shown = detail();
      getAuditEntry.mockResolvedValue(shown);
      renderAuditLog(detailPath(shown.id));

      await screen.findByText(/^added administrator$/i);
      expect(screen.queryByRole("region", {name: TEXT.receipt})).not.toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.copy})).not.toBeInTheDocument();
    });

    it("shows a loading indicator while the entry is loading", async () => {
      getAuditEntry.mockReturnValue(new Promise(() => {}));
      renderAuditLog(detailPath(entryId()));

      await screen.findByRole("heading", {level: 1, name: TEXT.detailTitle});
      expect(within(screen.getByRole("main")).getByRole("status")).toBeInTheDocument();
    });

    it.each([
      ["AUDIT_ENTRY_NOT_FOUND", 404, entryId()],
      ["INVALID_ID", 400, "not-an-id"],
    ])("explains that the entry doesn't exist on %s and offers the way back", async (code, status, id) => {
      getAuditEntry.mockRejectedValue(new ApiError("unable to load audit entry", status, code));
      renderAuditLog(detailPath(id));

      expect(await screen.findByText(TEXT.notFound)).toBeInTheDocument();
      expect(screen.getByRole("link", {name: TEXT.backToList})).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.retry})).not.toBeInTheDocument();
    });

    it("shows a load error for other errors and loads again on retry", async () => {
      const shown = detail();
      getAuditEntry.mockRejectedValueOnce(new ApiError("unable to load audit entry", 500)).mockResolvedValueOnce(shown);
      renderAuditLog(detailPath(shown.id));

      expect(await screen.findByText(TEXT.detailLoadFailed)).toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await screen.findByText(/^added administrator$/i)).toBeInTheDocument();
      expect(getAuditEntry).toHaveBeenCalledTimes(2);
    });
  });

  describe("texts", () => {
    it("provides the texts of the page in English, German, French and Spanish", () => {
      const english = flattenKeys((translationEn.Admin as Record<string, unknown>).AuditLog);
      expect(english.length).toBeGreaterThan(0);

      [translationDe, translationFr, translationEs].forEach((translation) => {
        const keys = flattenKeys((translation.Admin as Record<string, unknown>).AuditLog);
        // plural forms differ between languages, so they are compared by their base key
        const baseKeys = (list: string[]) => [...new Set(list.map((key) => key.replace(/_(zero|one|two|few|many|other)$/, "")))].sort();
        expect(baseKeys(keys)).toEqual(baseKeys(english));
      });
    });

    it.each(["en", "de", "fr", "es"])("describes every action of the audit log in %s", (language) => {
      ACTION_SENTENCES.forEach(([action]) => {
        // the action is part of the key, e.g. `Admin.AuditLog.actions.user.deleted`
        const sentence: unknown = i18n.getResource(language, "translation", `Admin.AuditLog.actions.${action}`);
        expect(typeof sentence, action).toBe("string");
        expect(sentence).not.toBe(action);
        expect((sentence as string).length).toBeGreaterThan(0);
      });
    });
  });
});
