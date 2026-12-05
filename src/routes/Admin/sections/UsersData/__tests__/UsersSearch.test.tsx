import {screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import i18n from "i18nTest";
import translationEn from "i18n/en/translation.json";
import translationDe from "i18n/de/translation.json";
import translationFr from "i18n/fr/translation.json";
import translationEs from "i18n/es/translation.json";
import {
  BOARD_ID,
  GUEST_ID,
  MAX_ID,
  MAX_TWIN_ID,
  SEARCH_PATH,
  apiError,
  boardsPage,
  currentPath,
  deferred,
  detailPath,
  findShownText,
  hit,
  liveRegionText,
  mocked,
  renderUsersData,
  result,
  setUpAdministration,
  tearDownAdministration,
  userDetail,
} from "./usersDataTestUtils";

vi.mock("api", () => ({
  API: {
    getSettings: vi.fn(),
    updateSettings: vi.fn(),
    getProviders: vi.fn(),
    getInstanceTemplates: vi.fn(),
    getInstanceAdmins: vi.fn(),
  },
}));

// whether the page of a board in the administration exists, switched per test
const boardPageFlag = vi.hoisted(() => ({available: false}));
vi.mock("../adminBoardPage", () => ({
  get ADMIN_BOARD_PAGE_AVAILABLE() {
    return boardPageFlag.available;
  },
}));

vi.mock("api/adminUsers", () => ({
  AdminUsersAPI: {
    searchUsers: vi.fn(),
    getUser: vi.fn(),
    getUserBoards: vi.fn(),
    exportUser: vi.fn(),
    getDeletionPreview: vi.fn(),
    deleteUser: vi.fn(),
  },
}));

const TEXT = {
  title: "Users & data",
  description: /find a person to answer an access or deletion request/i,
  search: /^search$/i,
  noEmail: /email addresses aren.t stored/i,
  tooShort: /at least 3 characters/i,
  invalidQuery: /characters that aren.t allowed/i,
  boardId: /this is a board id/i,
  openBoard: /open board/i,
  ambiguous: /several people share this name\. confirm with the user id before acting\./i,
  truncated: /refine your search/i,
  results: /matches/i,
  noMatches: /no person matches/i,
  searchFailed: /couldn.t search/i,
  retry: /try again/i,
  guest: /guest/i,
  matchedByName: /matched by name/i,
  matchedBySubject: /matched by provider account id/i,
  matchedByBoard: /matched by board/i,
  open: (name: string) => new RegExp(`open ${name.replace(".", "\\.")}`, "i"),
};

// the search field may be a search box or a text box
const searchField = () => screen.queryByRole("searchbox") ?? screen.getByRole("textbox", {name: /search|user id/i});
const searchButton = () => screen.getByRole("button", {name: TEXT.search});
const search = async (term: string) => {
  await userEvent.clear(searchField());
  if (term) await userEvent.type(searchField(), term);
  await userEvent.click(searchButton());
};
const resultList = () => screen.findByRole("list", {name: TEXT.results});
const resultItems = async () => within(await resultList()).getAllByRole("listitem");

const flattenKeys = (value: unknown, prefix = ""): string[] =>
  value === undefined
    ? []
    : value && typeof value === "object"
      ? Object.entries(value as Record<string, unknown>).flatMap(([key, child]) => flattenKeys(child, prefix ? `${prefix}.${key}` : key))
      : [prefix];

describe("Users & data search", () => {
  beforeEach(() => {
    setUpAdministration();
    mocked.searchUsers().mockResolvedValue(result([hit()]));
    mocked.getUser().mockResolvedValue(userDetail());
    mocked.getUserBoards().mockResolvedValue(boardsPage([]));
  });

  afterEach(() => {
    boardPageFlag.available = false;
    tearDownAdministration();
  });

  describe("navigation", () => {
    it("lists 'Users & data' in the 'Management' group between 'Administrators' and 'Audit log'", async () => {
      renderUsersData();

      const navigation = screen.getByRole("navigation", {name: "Administration"});
      const management = within(navigation).getByRole("group", {name: "Management"});
      const hrefs = within(management)
        .getAllByRole("link")
        .map((link) => link.getAttribute("href"));
      expect(hrefs).toContain(SEARCH_PATH);
      expect(hrefs.indexOf(SEARCH_PATH)).toBeGreaterThan(hrefs.indexOf("/admin/administrators"));
      expect(hrefs.indexOf(SEARCH_PATH)).toBeLessThan(hrefs.indexOf("/admin/audit"));
      const link = within(management).getByRole("link", {name: /users & data/i});
      expect(link).toHaveAttribute("aria-current", "page");
    });

    it("shows the page as current page in the breadcrumb", async () => {
      renderUsersData();

      await screen.findByRole("heading", {level: 1, name: TEXT.title});
      const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
      expect(breadcrumb.querySelector('[aria-current="page"]')).toHaveTextContent(TEXT.title);
    });
  });

  describe("page", () => {
    it("shows the title as the only top level heading, the description and one search field", async () => {
      renderUsersData();

      expect(await screen.findByRole("heading", {level: 1, name: TEXT.title})).toBeInTheDocument();
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(screen.getByText(TEXT.description)).toBeInTheDocument();
      expect(searchField()).toBeInTheDocument();
    });

    it("explains that email addresses aren't stored and how to find a person instead", async () => {
      renderUsersData();

      expect(await screen.findByText(TEXT.noEmail)).toBeInTheDocument();
    });

    it("lists nobody before a search, there is no list of all users", async () => {
      renderUsersData();

      await screen.findByRole("heading", {level: 1, name: TEXT.title});
      expect(mocked.searchUsers()).not.toHaveBeenCalled();
      expect(screen.queryByRole("list", {name: TEXT.results})).not.toBeInTheDocument();
    });
  });

  describe("searching", () => {
    it("searches for the term without surrounding spaces", async () => {
      renderUsersData();

      await search("  Max  ");

      await waitFor(() => expect(mocked.searchUsers()).toHaveBeenCalledOnce());
      expect(mocked.searchUsers().mock.calls[0][0]).toBe("Max");
    });

    it("searches by pressing Enter in the field", async () => {
      renderUsersData();

      await userEvent.type(searchField(), "Max{Enter}");

      await waitFor(() => expect(mocked.searchUsers()).toHaveBeenCalledOnce());
    });

    it("doesn't search for an empty term", async () => {
      renderUsersData();

      await search("   ");

      expect(mocked.searchUsers()).not.toHaveBeenCalled();
    });

    it("explains the minimum length of a name before asking the server", async () => {
      renderUsersData();

      await search("Ma");

      expect(await screen.findByText(TEXT.tooShort)).toBeInTheDocument();
      expect(mocked.searchUsers()).not.toHaveBeenCalled();
    });

    it("explains the minimum length when the server finds the term too short, e.g. an empty provider account id", async () => {
      mocked.searchUsers().mockRejectedValue(apiError(400, "QUERY_TOO_SHORT"));
      renderUsersData();

      await search("sub:");

      expect(await screen.findByText(TEXT.tooShort)).toBeInTheDocument();
    });

    it("explains a term with characters the server doesn't allow", async () => {
      mocked.searchUsers().mockRejectedValue(apiError(400, "INVALID_QUERY"));
      renderUsersData();

      await search("Max\\u0007");

      expect(await screen.findByText(TEXT.invalidQuery)).toBeInTheDocument();
    });

    it("searches by a whole user id even though it isn't a name", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({matchedBy: "id"})]));
      renderUsersData();

      await search(MAX_ID);

      await waitFor(() => expect(mocked.searchUsers()).toHaveBeenCalledOnce());
      expect(mocked.searchUsers().mock.calls[0][0]).toBe(MAX_ID);
    });

    it("opens the person right away when the user id matches", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({matchedBy: "id"})]));
      renderUsersData();

      await search(MAX_ID);

      await waitFor(() => expect(currentPath()).toBe(detailPath(MAX_ID)));
    });

    it("lists a person found by name instead of opening them, even if there is only one", async () => {
      renderUsersData();

      await search("Max");

      expect(await resultItems()).toHaveLength(1);
      expect(currentPath()).toBe(SEARCH_PATH);
    });

    it("tells and announces that a searched id belongs to a board", async () => {
      mocked.searchUsers().mockResolvedValue(result([], {boardMatch: {id: BOARD_ID, name: "Team Retro Q3"}}));
      renderUsersData();

      await search(`https://scrumlr.example.com/board/${BOARD_ID}`);

      expect(await findShownText(TEXT.boardId)).toBeInTheDocument();
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.boardId));
      expect(screen.queryByText(TEXT.noMatches)).not.toBeInTheDocument();
    });

    it("links to the page of the board once that page exists", async () => {
      boardPageFlag.available = true;
      mocked.searchUsers().mockResolvedValue(result([], {boardMatch: {id: BOARD_ID, name: "Team Retro Q3"}}));
      renderUsersData();

      await search(BOARD_ID);

      expect(await screen.findByRole("link", {name: TEXT.openBoard})).toHaveAttribute("href", `/admin/boards/${BOARD_ID}`);
    });

    it("offers no link to the page of a board while that page doesn't exist", async () => {
      mocked.searchUsers().mockResolvedValue(result([], {boardMatch: {id: BOARD_ID, name: "Team Retro Q3"}}));
      renderUsersData();

      await search(BOARD_ID);

      await findShownText(TEXT.boardId);
      expect(screen.queryByRole("link", {name: TEXT.openBoard})).not.toBeInTheDocument();
    });

    it("sends a board link as typed, the server finds the board in it", async () => {
      mocked.searchUsers().mockResolvedValue(result([], {boardMatch: {id: BOARD_ID, name: null}}));
      renderUsersData();

      await search(`https://scrumlr.example.com/board/${BOARD_ID}`);

      await waitFor(() => expect(mocked.searchUsers()).toHaveBeenCalledOnce());
      expect(mocked.searchUsers().mock.calls[0][0]).toBe(`https://scrumlr.example.com/board/${BOARD_ID}`);
    });

    it("tells that nobody matches", async () => {
      mocked.searchUsers().mockResolvedValue(result([]));
      renderUsersData();

      await search("Zacharias");

      expect(await findShownText(TEXT.noMatches)).toBeInTheDocument();
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.noMatches));
    });

    it("shows the searched term as typed, without escaping", async () => {
      mocked.searchUsers().mockResolvedValue(result([]));
      renderUsersData();

      await search("O'Brien & Co/2");

      expect(await findShownText("No person matches “O'Brien & Co/2”.")).toBeInTheDocument();
    });

    it("shows an error when the search fails and searches again on retry", async () => {
      mocked
        .searchUsers()
        .mockRejectedValueOnce(apiError(500))
        .mockResolvedValueOnce(result([hit()]));
      renderUsersData();

      await search("Max");
      expect(await screen.findByText(TEXT.searchFailed)).toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await resultItems()).toHaveLength(1);
      expect(mocked.searchUsers()).toHaveBeenCalledTimes(2);
    });

    it("ignores the answer of an earlier search that arrives after a later one", async () => {
      const first = deferred<ReturnType<typeof result>>();
      mocked
        .searchUsers()
        .mockReturnValueOnce(first.promise)
        .mockResolvedValueOnce(result([hit({id: GUEST_ID, name: "Lena S.", providerName: null, accountType: "ANONYMOUS"})]));
      renderUsersData();

      await search("Max");
      await search("Lena");
      await screen.findByText("Lena S.");
      first.resolve(result([hit()]));

      await waitFor(() => expect(screen.queryByText("Max M.")).not.toBeInTheDocument());
      expect(screen.getByText("Lena S.")).toBeInTheDocument();
    });
  });

  describe("results", () => {
    it("shows name, provider, creation date, number of boards and why the person was found", async () => {
      renderUsersData();

      await search("Max");

      const [item] = await resultItems();
      expect(within(item).getByText("Max M.")).toBeInTheDocument();
      expect(item).toHaveTextContent("company-sso");
      expect(item).toHaveTextContent(/2025/);
      expect(item).toHaveTextContent(/9 boards/i);
      expect(item).toHaveTextContent(TEXT.matchedByName);
    });

    it("uses the singular for a person with one board", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({boardCount: 1})]));
      renderUsersData();

      await search("Max");

      const [item] = await resultItems();
      expect(item).toHaveTextContent(/1 board\b/i);
    });

    it("shows a guest without provider as guest", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({id: GUEST_ID, name: "Max", accountType: "ANONYMOUS", providerName: null})]));
      renderUsersData();

      await search("Max");

      const [item] = await resultItems();
      expect(item).toHaveTextContent(TEXT.guest);
    });

    it("tells that a person was found by the account id of the sign-in provider", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({matchedBy: "providerSubject"})]));
      renderUsersData();

      await search("sub:10987654321");

      const [item] = await resultItems();
      expect(item).toHaveTextContent(TEXT.matchedBySubject);
    });

    it("opens the details of a person from the result", async () => {
      renderUsersData();

      await search("Max");

      const [item] = await resultItems();
      const open = within(item).getByRole("link", {name: TEXT.open("Max M.")});
      expect(open).toHaveAttribute("href", detailPath(MAX_ID));
      await userEvent.click(open);
      await waitFor(() => expect(currentPath()).toBe(detailPath(MAX_ID)));
    });

    it("warns that several people share a name and tells them apart by provider, creation date and boards", async () => {
      mocked
        .searchUsers()
        .mockResolvedValue(result([hit(), hit({id: MAX_TWIN_ID, accountType: "GOOGLE", providerName: "google", createdAt: "2026-01-20T09:00:00Z", boardCount: 1})]));
      renderUsersData();

      await search("Max M.");

      expect(await findShownText(TEXT.ambiguous)).toBeInTheDocument();
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.ambiguous));
      const items = await resultItems();
      expect(items).toHaveLength(2);
      expect(items[0]).toHaveTextContent("company-sso");
      expect(items[1]).toHaveTextContent("google");
      expect(items[1]).toHaveTextContent(/2026/);
    });

    it("doesn't warn when the people found have different names", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit(), hit({id: MAX_TWIN_ID, name: "Maximilian"})]));
      renderUsersData();

      await search("Max");

      expect(await resultItems()).toHaveLength(2);
      expect(screen.queryByText(TEXT.ambiguous)).not.toBeInTheDocument();
    });

    it("asks to refine the search when the server left out further people", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit()], {truncated: true}));
      renderUsersData();

      await search("Max");

      expect(await findShownText(TEXT.truncated)).toBeInTheDocument();
    });

    it("doesn't ask to refine the search when every person is shown", async () => {
      renderUsersData();

      await search("Max");

      await resultItems();
      expect(screen.queryByText(TEXT.truncated)).not.toBeInTheDocument();
    });

    it("shows the result again when coming back from a person, without searching again", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit(), hit({id: MAX_TWIN_ID, name: "Maximilian"})]));
      renderUsersData();

      await search("Max");
      const [item] = await resultItems();
      await userEvent.click(within(item).getByRole("link", {name: TEXT.open("Max M.")}));
      await waitFor(() => expect(currentPath()).toBe(detailPath(MAX_ID)));
      await userEvent.click(screen.getByRole("button", {name: "browser back"}));

      expect(await resultItems()).toHaveLength(2);
      expect(searchField()).toHaveValue("Max");
      expect(mocked.searchUsers()).toHaveBeenCalledOnce();
    });

    it("announces the number of matches", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit(), hit({id: MAX_TWIN_ID})]));
      renderUsersData();

      await search("Max");

      await waitFor(() => expect(liveRegionText()).toMatch(/2 matches/i));
    });
  });

  describe("texts", () => {
    it("provides the texts of the section in English, German, French and Spanish", () => {
      const english = flattenKeys((translationEn.Admin as Record<string, unknown>).UsersData);
      expect(english.length).toBeGreaterThan(0);

      [translationDe, translationFr, translationEs].forEach((translation) => {
        const keys = flattenKeys((translation.Admin as Record<string, unknown>).UsersData);
        // plural forms differ between languages, so they are compared by their base key
        const baseKeys = (list: string[]) => [...new Set(list.map((key) => key.replace(/_(zero|one|two|few|many|other)$/, "")))].sort();
        expect(baseKeys(keys)).toEqual(baseKeys(english));
      });
    });

    it.each(["en", "de", "fr", "es"])("provides both backup notices sent by the server in %s", (language) => {
      // the server sends the keys `Admin.UsersData.backupNotice.general` and `Admin.UsersData.backupNotice.withDays`
      const general = i18n.getResource(language, "translation", "Admin.UsersData.backupNotice.general") as unknown;
      // keys sent by the server are not known to the typed translation function
      const translate = i18n.getFixedT(language) as unknown as (key: string, options: Record<string, unknown>) => string;
      const withDays = translate("Admin.UsersData.backupNotice.withDays", {count: 30, days: 30});
      expect(withDays).not.toBe("Admin.UsersData.backupNotice.withDays");
      expect(typeof general).toBe("string");
      expect(withDays).toMatch(/30/);
    });
  });
});
