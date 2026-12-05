import {fireEvent, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  BOARD_ID,
  MAX_ID,
  SEARCH_PATH,
  SPRINT_BOARD_ID,
  actionNamed,
  apiError,
  boardsPage,
  currentPath,
  deferred,
  deletePath,
  detailPath,
  expectUnavailable,
  liveRegionText,
  mocked,
  renderUsersData,
  setUpAdministration,
  tearDownAdministration,
  userBoard,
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
  copyId: /copy user id/i,
  copied: /copied/i,
  dataHeld: /data held/i,
  boards: /^boards$/i,
  owner: /^owner$/i,
  moderator: /^moderator$/i,
  participant: /^participant$/i,
  onlyOwner: /only owner/i,
  openBoard: /open board/i,
  unnamedBoard: /unnamed board/i,
  noBoards: /no boards/i,
  next: /^next page$/i,
  previous: /^previous page$/i,
  deleteUser: /^delete user/i,
  yourAccount: /this is your account/i,
  ownAccountReason: /use profile/i,
  adminReason: /remove administrator rights first/i,
  notFound: /no account with this id on this instance\./i,
  backToSearch: /back to users & data/i,
  loadFailed: /couldn.t load/i,
  retry: /try again/i,
  exportData: /^export data$/i,
  exportDialog: /export data of max m\./i,
  secureChannel: /send it only to the person over a secure channel/i,
  ticketRef: /ticket reference/i,
  ticketHint: /ticket number only, no names/i,
  tooLong: /at most 64 characters/i,
  download: /^download export$/i,
  cancel: /^cancel$/i,
  exportFailed: /couldn.t export/i,
  exported: /export (was )?downloaded/i,
};

const exportDialog = () => screen.findByRole("dialog", {name: TEXT.exportDialog});
const openExportDialog = async () => {
  await userEvent.click(await screen.findByRole("button", {name: TEXT.exportData}));
  return exportDialog();
};

describe("Users & data person", () => {
  beforeEach(() => {
    setUpAdministration();
    mocked.getUser().mockResolvedValue(userDetail());
    mocked
      .getUserBoards()
      .mockResolvedValue(
        boardsPage([
          userBoard(),
          userBoard({id: SPRINT_BOARD_ID, name: "Sprint 41", role: "MODERATOR", soleOwner: false, participantCount: 8}),
          userBoard({id: "0a1b2c3d-0000-4e8f-9a0b-0000000000c3", name: null, role: "PARTICIPANT", soleOwner: false, participantCount: 3}),
        ])
      );
  });

  afterEach(() => {
    boardPageFlag.available = false;
    tearDownAdministration();
  });

  describe("header", () => {
    it("loads the person of the address and shows the name as the only top level heading", async () => {
      renderUsersData(detailPath(MAX_ID));

      expect(await screen.findByRole("heading", {level: 1, name: "Max M."})).toBeInTheDocument();
      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(mocked.getUser()).toHaveBeenCalledWith(MAX_ID);
    });

    it("shows provider, creation date and the shortened user id", async () => {
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      const main = screen.getByRole("main");
      expect(main).toHaveTextContent("company-sso");
      expect(main).toHaveTextContent(/2025/);
      expect(main).toHaveTextContent(/9b1e…44aa|9b1e5d…44aa/);
    });

    it("shows only the masked account id of the sign-in provider", async () => {
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      expect(screen.getByRole("main")).toHaveTextContent("…a1f3");
    });

    it("copies the whole user id and confirms it in the live region", async () => {
      renderUsersData(detailPath(MAX_ID));
      Object.defineProperty(navigator, "clipboard", {value: {writeText: vi.fn().mockResolvedValue(undefined)}, configurable: true});

      // fireEvent instead of userEvent: userEvent replaces navigator.clipboard with its own stub
      fireEvent.click(await screen.findByRole("button", {name: TEXT.copyId}));

      await waitFor(() => expect(navigator.clipboard.writeText).toHaveBeenCalledWith(MAX_ID));
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.copied));
    });

    it("shows the person below 'Users & data' in the breadcrumb", async () => {
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      const breadcrumb = screen.getByRole("navigation", {name: "Breadcrumb"});
      expect(within(breadcrumb).getByRole("link", {name: /users & data/i})).toHaveAttribute("href", SEARCH_PATH);
      expect(breadcrumb.querySelector('[aria-current="page"]')).not.toBeNull();
    });
  });

  describe("data held", () => {
    it("shows the numbers of boards, notes, votes, reactions and own templates", async () => {
      renderUsersData(detailPath(MAX_ID));

      const region = await screen.findByRole("region", {name: TEXT.dataHeld});
      expect(region).toHaveTextContent(/9 boards/i);
      expect(region).toHaveTextContent(/212 notes/i);
      expect(region).toHaveTextContent(/340 votes/i);
      expect(region).toHaveTextContent(/57 reactions/i);
      expect(region).toHaveTextContent(/2 templates/i);
    });

    it("uses the singular for single items", async () => {
      mocked.getUser().mockResolvedValue(userDetail({boardCount: 1, counts: {notes: 1, votes: 1, reactions: 1, templates: 1, soleOwnerBoards: 0}}));
      renderUsersData(detailPath(MAX_ID));

      const region = await screen.findByRole("region", {name: TEXT.dataHeld});
      expect(region).toHaveTextContent(/1 board\b/i);
      expect(region).toHaveTextContent(/1 note\b/i);
      expect(region).toHaveTextContent(/1 vote\b/i);
      expect(region).toHaveTextContent(/1 reaction\b/i);
      expect(region).toHaveTextContent(/1 template\b/i);
    });
  });

  describe("boards", () => {
    const boardList = () => screen.findByRole("list", {name: TEXT.boards});
    const boardItem = async (name: string | RegExp) =>
      within(await boardList())
        .getAllByRole("listitem")
        .find((item) => within(item).queryByText(name) !== null)!;

    it("lists the boards of the person with role and number of participants", async () => {
      renderUsersData(detailPath(MAX_ID));

      const items = within(await boardList()).getAllByRole("listitem");
      expect(items).toHaveLength(3);
      const sprint = await boardItem("Sprint 41");
      expect(within(sprint).getByText(TEXT.moderator)).toBeInTheDocument();
      expect(sprint).toHaveTextContent(/8 participants/i);
    });

    it("marks boards where the person is the only owner", async () => {
      renderUsersData(detailPath(MAX_ID));

      const retro = await boardItem("Team Retro Q3");
      expect(within(retro).getByText(TEXT.owner)).toBeInTheDocument();
      expect(retro).toHaveTextContent(TEXT.onlyOwner);
      expect(await boardItem("Sprint 41")).not.toHaveTextContent(TEXT.onlyOwner);
    });

    it("links every board to its page in the administration, not into the board, once that page exists", async () => {
      boardPageFlag.available = true;
      renderUsersData(detailPath(MAX_ID));

      const retro = await boardItem("Team Retro Q3");
      expect(within(retro).getByRole("link", {name: TEXT.openBoard})).toHaveAttribute("href", `/admin/boards/${BOARD_ID}`);
    });

    it("offers no links to the pages of boards while that page doesn't exist", async () => {
      renderUsersData(detailPath(MAX_ID));

      await boardItem("Team Retro Q3");
      expect(screen.queryByRole("link", {name: TEXT.openBoard})).not.toBeInTheDocument();
    });

    it("keeps the shown boards marked as busy while the next page loads and focuses the list afterwards", async () => {
      const nextPage = deferred<ReturnType<typeof boardsPage>>();
      mocked
        .getUserBoards()
        .mockResolvedValueOnce(boardsPage([userBoard()], "cursor-2"))
        .mockReturnValueOnce(nextPage.promise);
      renderUsersData(detailPath(MAX_ID));

      await screen.findByText("Team Retro Q3");
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      const list = await boardList();
      expect(list).toHaveAttribute("aria-busy", "true");
      expect(within(list).getByText("Team Retro Q3")).toBeInTheDocument();
      nextPage.resolve(boardsPage([userBoard({id: SPRINT_BOARD_ID, name: "Sprint 41", role: "MODERATOR", soleOwner: false})]));

      expect(await screen.findByText("Sprint 41")).toBeInTheDocument();
      expect(await boardList()).not.toHaveAttribute("aria-busy");
      await waitFor(() => expect(screen.getByRole("list", {name: TEXT.boards})).toHaveFocus());
    });

    it("shows a board without name as unnamed board", async () => {
      renderUsersData(detailPath(MAX_ID));

      const unnamed = await boardItem(TEXT.unnamedBoard);
      expect(within(unnamed).getByText(TEXT.participant)).toBeInTheDocument();
    });

    it("tells when the person has no boards", async () => {
      mocked.getUserBoards().mockResolvedValue(boardsPage([]));
      renderUsersData(detailPath(MAX_ID));

      expect(await screen.findByText(TEXT.noBoards)).toBeInTheDocument();
    });

    it("loads the next page of boards with the cursor of the server and returns to the first page", async () => {
      mocked
        .getUserBoards()
        .mockResolvedValueOnce(boardsPage([userBoard()], "cursor-2"))
        .mockResolvedValueOnce(boardsPage([userBoard({id: SPRINT_BOARD_ID, name: "Sprint 41", role: "MODERATOR", soleOwner: false})]))
        .mockResolvedValueOnce(boardsPage([userBoard()], "cursor-2"));
      renderUsersData(detailPath(MAX_ID));

      await screen.findByText("Team Retro Q3");
      expect(screen.queryByRole("button", {name: TEXT.previous})).not.toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", {name: TEXT.next}));

      expect(await screen.findByText("Sprint 41")).toBeInTheDocument();
      expect(screen.queryByText("Team Retro Q3")).not.toBeInTheDocument();
      expect(mocked.getUserBoards().mock.calls[1]).toEqual([MAX_ID, expect.objectContaining({cursor: "cursor-2"})]);
      expect(screen.queryByRole("button", {name: TEXT.next})).not.toBeInTheDocument();

      await userEvent.click(screen.getByRole("button", {name: TEXT.previous}));
      expect(await screen.findByText("Team Retro Q3")).toBeInTheDocument();
    });

    it("offers no next page on the last page", async () => {
      renderUsersData(detailPath(MAX_ID));

      await screen.findByText("Team Retro Q3");
      expect(screen.queryByRole("button", {name: TEXT.next})).not.toBeInTheDocument();
    });
  });

  describe("deleting", () => {
    it("leads to the deletion page of the person", async () => {
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      await userEvent.click(actionNamed(TEXT.deleteUser));

      await waitFor(() => expect(currentPath()).toBe(deletePath(MAX_ID)));
    });

    it("locks deleting the own account, tells why and points to the profile", async () => {
      mocked.getUser().mockResolvedValue(userDetail({current: true, instanceRole: "ADMIN"}));
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      expect(screen.getByText(TEXT.yourAccount)).toBeInTheDocument();
      const deleteControl = actionNamed(TEXT.deleteUser);
      expectUnavailable(deleteControl);
      expect(deleteControl).toHaveAccessibleDescription(TEXT.ownAccountReason);

      await userEvent.click(deleteControl);
      expect(currentPath()).toBe(detailPath(MAX_ID));
    });

    it("locks deleting an administrator and links to the administrators to remove the rights first", async () => {
      mocked.getUser().mockResolvedValue(userDetail({instanceRole: "ADMIN"}));
      renderUsersData(detailPath(MAX_ID));

      await screen.findByRole("heading", {level: 1, name: "Max M."});
      const deleteControl = actionNamed(TEXT.deleteUser);
      expectUnavailable(deleteControl);
      expect(deleteControl).toHaveAccessibleDescription(TEXT.adminReason);
      expect(within(screen.getByRole("main")).getByRole("link", {name: /administrators/i})).toHaveAttribute("href", "/admin/administrators");

      await userEvent.click(deleteControl);
      expect(currentPath()).toBe(detailPath(MAX_ID));
    });
  });

  describe("loading", () => {
    it("shows a loading indicator while the person is loading", async () => {
      const pending = deferred<ReturnType<typeof userDetail>>();
      mocked.getUser().mockReturnValue(pending.promise);
      renderUsersData(detailPath(MAX_ID));

      expect(await screen.findByRole("status", {name: /loading/i})).toBeInTheDocument();
      pending.resolve(userDetail());
      expect(await screen.findByRole("heading", {level: 1, name: "Max M."})).toBeInTheDocument();
    });

    it("explains that there is no account with the id and offers the way back to the search", async () => {
      mocked.getUser().mockRejectedValue(apiError(404, "USER_NOT_FOUND"));
      renderUsersData(detailPath(MAX_ID));

      expect(await screen.findByText(TEXT.notFound)).toBeInTheDocument();
      expect(screen.getByRole("link", {name: TEXT.backToSearch})).toHaveAttribute("href", SEARCH_PATH);
      expect(screen.queryByRole("button", {name: TEXT.exportData})).not.toBeInTheDocument();
    });

    it("explains an address with an invalid id like an unknown account", async () => {
      mocked.getUser().mockRejectedValue(apiError(400, "INVALID_ID"));
      renderUsersData(detailPath("not-an-id"));

      expect(await screen.findByText(TEXT.notFound)).toBeInTheDocument();
    });

    it("shows a load error for other errors and loads again on retry", async () => {
      mocked.getUser().mockRejectedValueOnce(apiError(500)).mockResolvedValueOnce(userDetail());
      renderUsersData(detailPath(MAX_ID));

      expect(await screen.findByText(TEXT.loadFailed)).toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await screen.findByRole("heading", {level: 1, name: "Max M."})).toBeInTheDocument();
    });
  });

  describe("export", () => {
    let createObjectURL: ReturnType<typeof vi.fn>;
    let revokeObjectURL: ReturnType<typeof vi.fn>;
    let downloads: {href: string; download: string}[];

    beforeEach(() => {
      createObjectURL = vi.fn().mockReturnValue("blob:export");
      revokeObjectURL = vi.fn();
      Object.defineProperty(URL, "createObjectURL", {value: createObjectURL, configurable: true});
      Object.defineProperty(URL, "revokeObjectURL", {value: revokeObjectURL, configurable: true});
      downloads = [];
      vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
        downloads.push({href: this.href, download: this.download});
      });
      mocked.exportUser().mockResolvedValue({blob: new Blob(["{}"], {type: "application/json"}), fileName: `scrumlr-user-${MAX_ID}-20261204.json`});
    });

    it("opens a dialog that lists the contents and asks to pass the file on securely", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      expect(dialog).toHaveTextContent(/profile/i);
      expect(dialog).toHaveTextContent(/notes/i);
      expect(dialog).toHaveTextContent(/votes/i);
      expect(dialog).toHaveTextContent(/reactions/i);
      expect(dialog).toHaveTextContent(/templates/i);
      expect(dialog).toHaveTextContent(/json/i);
      expect(within(dialog).getByText(TEXT.secureChannel)).toBeInTheDocument();
    });

    it("is the only dialog and moves the focus to its title", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      expect(screen.getAllByRole("dialog")).toHaveLength(1);
      await waitFor(() => expect(within(dialog).getByRole("heading", {name: TEXT.exportDialog})).toHaveFocus());
    });

    it("shows the name of the person in the title as it is, without escaping", async () => {
      mocked.getUser().mockResolvedValue(userDetail({name: "O'Brien & Co/2"}));
      renderUsersData(detailPath(MAX_ID));

      await userEvent.click(await screen.findByRole("button", {name: TEXT.exportData}));

      expect(await screen.findByRole("dialog", {name: "Export data of O'Brien & Co/2"})).toBeInTheDocument();
    });

    it("tells that the export is running", async () => {
      const pending = deferred<{blob: Blob; fileName: string}>();
      mocked.exportUser().mockReturnValue(pending.promise);
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      expect(await within(dialog).findByRole("button", {name: /exporting/i})).toHaveAttribute("aria-busy", "true");
      pending.resolve({blob: new Blob(["{}"]), fileName: "export.json"});
      await waitFor(() => expect(screen.queryByRole("dialog", {name: TEXT.exportDialog})).not.toBeInTheDocument());
    });

    it("explains a ticket reference the server rejects", async () => {
      mocked.exportUser().mockRejectedValue(apiError(400, "INVALID_TICKET_REF"));
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.type(within(dialog).getByRole("textbox", {name: TEXT.ticketRef}), "DSR\\118");
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      expect(await within(dialog).findByText(/ticket number with at most 64 characters, without special characters/i)).toBeInTheDocument();
    });

    it("offers an optional ticket reference with the hint to enter no names", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      const ticketRef = within(dialog).getByRole("textbox", {name: TEXT.ticketRef});
      expect(ticketRef).not.toBeRequired();
      expect(ticketRef).toHaveAccessibleDescription(TEXT.ticketHint);
    });

    it("downloads the file with the name from the server", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      await waitFor(() => expect(downloads).toHaveLength(1));
      expect(mocked.exportUser()).toHaveBeenCalledWith(MAX_ID, undefined);
      expect(createObjectURL).toHaveBeenCalledWith(expect.any(Blob));
      expect(downloads[0]).toEqual({href: "blob:export", download: `scrumlr-user-${MAX_ID}-20261204.json`});
      await waitFor(() => expect(revokeObjectURL).toHaveBeenCalledWith("blob:export"));
    });

    it("sends the ticket reference without surrounding spaces", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.type(within(dialog).getByRole("textbox", {name: TEXT.ticketRef}), "  DSR-118 ");
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      await waitFor(() => expect(mocked.exportUser()).toHaveBeenCalledWith(MAX_ID, "DSR-118"));
    });

    it("closes the dialog and announces the download", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: TEXT.exportDialog})).not.toBeInTheDocument());
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.exported));
    });

    it("explains a ticket reference longer than 64 characters in the dialog and doesn't export", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.type(within(dialog).getByRole("textbox", {name: TEXT.ticketRef}), "x".repeat(65));
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      expect(await within(dialog).findByText(TEXT.tooLong)).toBeInTheDocument();
      expect(mocked.exportUser()).not.toHaveBeenCalled();
    });

    it("shows a failed export in the dialog and keeps it open", async () => {
      mocked.exportUser().mockRejectedValue(apiError(500));
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.download}));

      expect(await within(dialog).findByText(TEXT.exportFailed)).toBeInTheDocument();
      expect(screen.getByRole("dialog", {name: TEXT.exportDialog})).toBeInTheDocument();
      expect(downloads).toHaveLength(0);
    });

    it("exports only once when 'Download export' is clicked twice", async () => {
      const pending = deferred<{blob: Blob; fileName: string}>();
      mocked.exportUser().mockReturnValue(pending.promise);
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      const download = within(dialog).getByRole("button", {name: TEXT.download});
      await userEvent.click(download);
      await userEvent.click(download);
      pending.resolve({blob: new Blob(["{}"]), fileName: "export.json"});

      await waitFor(() => expect(downloads).toHaveLength(1));
      expect(mocked.exportUser()).toHaveBeenCalledOnce();
    });

    it("closes without exporting on cancel", async () => {
      renderUsersData(detailPath(MAX_ID));

      const dialog = await openExportDialog();
      await userEvent.click(within(dialog).getByRole("button", {name: TEXT.cancel}));

      await waitFor(() => expect(screen.queryByRole("dialog", {name: TEXT.exportDialog})).not.toBeInTheDocument());
      expect(mocked.exportUser()).not.toHaveBeenCalled();
    });
  });
});
