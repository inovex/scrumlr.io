import {fireEvent, screen, waitFor, within} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {DeletionReceipt} from "types/adminUsers";
import {
  BOARD_ID,
  LENA,
  LENA_ID,
  MAX_ID,
  MAX_TWIN_ID,
  NEW_BOARD_ID,
  OLD_BOARD_ID,
  OMAR,
  OMAR_ID,
  apiError,
  currentPath,
  deferred,
  deletePath,
  detailPath,
  expectAvailable,
  expectUnavailable,
  findShownText,
  hit,
  liveRegionText,
  mocked,
  plan,
  receipt,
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
  title: /^delete max m\.$/i,
  alsoRemoved: /also removed: 41 votes and 9 reactions by others/i,
  deleteBoard: /^delete board$/i,
  transfer: /^transfer/i,
  newOwner: /new owner/i,
  noOtherMember: /no other member/i,
  reason: /^reason$/i,
  ticketRef: /ticket reference/i,
  ticketHint: /ticket number only, no names/i,
  tooLong: /at most 64 characters/i,
  confirm: /type the user.s name to confirm/i,
  confirmWithId: /last 4 characters of the (user )?id/i,
  submit: /^delete user$/i,
  cancel: /^cancel$/i,
  audit: /recorded in the audit log/i,
  backupWithDays: /30 days/i,
  backupGeneral: /removed when backups expire/i,
  anonymize: /anonymi|keep notes|deleted user"/i,
  outdated: /something changed since you opened this preview/i,
  changedBoard: /new|changed/i,
  alreadyDeleted: /already deleted on .*by anna k\./i,
  receipt: /deletion completed/i,
  copy: /^copy text$/i,
  copied: /copied/i,
  selfDeletion: /you can.t delete your own account/i,
  isAdmin: /remove administrator rights first/i,
  decisionMissing: /choose what happens to every board/i,
  invalidNewOwner: /can.t become (the )?owner/i,
  deleteFailed: /couldn.t delete/i,
  previewFailed: /couldn.t load/i,
  retry: /try again/i,
};

const REASONS = {request: /deletion request/i, abuse: /reported content/i, other: /^other$/i, abandoned: /abandoned/i};

const boardGroup = (name: string) => screen.findByRole("radiogroup", {name: new RegExp(name, "i")});
const submitButton = () => screen.getByRole("button", {name: TEXT.submit});
const reasonSelect = () => screen.getByRole("combobox", {name: TEXT.reason});
const confirmField = () => screen.getByRole("textbox", {name: TEXT.confirm});
const ticketField = () => screen.getByRole("textbox", {name: TEXT.ticketRef});

const chooseReason = (reason: RegExp) => {
  const option = within(reasonSelect())
    .getAllByRole("option")
    .find((candidate) => reason.test(candidate.textContent ?? ""))!;
  fireEvent.change(reasonSelect(), {target: {value: (option as HTMLOptionElement).value}});
};

const decide = async (board: string, action: RegExp) => userEvent.click(within(await boardGroup(board)).getByRole("radio", {name: action}));

const fillEverything = async () => {
  await decide("Team Retro Q3", TEXT.transfer);
  await decide("Old Retro", TEXT.deleteBoard);
  chooseReason(REASONS.request);
  await userEvent.type(confirmField(), "Max M.");
};

// opened from the search, which found nobody else with the name, so the name alone confirms
const openPage = async () => {
  renderUsersData(deletePath(MAX_ID), {sharedName: false});
  return screen.findByRole("heading", {level: 1, name: TEXT.title});
};

describe("Users & data deletion", () => {
  beforeEach(() => {
    setUpAdministration();
    mocked.getUser().mockResolvedValue(userDetail());
    mocked.getDeletionPreview().mockResolvedValue(plan());
    mocked.searchUsers().mockResolvedValue(result([hit()]));
    mocked.getUserBoards().mockResolvedValue({boards: [], nextCursor: null});
    mocked.deleteUser().mockResolvedValue(receipt());
  });

  afterEach(() => {
    tearDownAdministration();
  });

  describe("preview", () => {
    it("is a page of its own with the name in the only top level heading", async () => {
      await openPage();

      expect(screen.getAllByRole("heading", {level: 1})).toHaveLength(1);
      expect(mocked.getDeletionPreview()).toHaveBeenCalledWith(MAX_ID);
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    });

    it("shows what will be deleted, including the votes and reactions of others on the notes", async () => {
      await openPage();

      const main = screen.getByRole("main");
      expect(main).toHaveTextContent(/212 notes/i);
      expect(main).toHaveTextContent(/340 votes/i);
      expect(main).toHaveTextContent(/57 reactions/i);
      expect(main).toHaveTextContent(/2 templates/i);
      expect(screen.getByText(TEXT.alsoRemoved)).toBeInTheDocument();
    });

    it("tells that the deletion is recorded in the audit log and when copies in backups disappear", async () => {
      await openPage();

      expect(screen.getByText(TEXT.audit)).toBeInTheDocument();
      expect(screen.getByRole("main")).toHaveTextContent(TEXT.backupWithDays);
    });

    it("shows the general backup notice when the server knows no retention", async () => {
      mocked.getDeletionPreview().mockResolvedValue(plan({backupNotice: {key: "Admin.UsersData.backupNotice.general", days: null}}));
      await openPage();

      expect(screen.getByRole("main")).toHaveTextContent(TEXT.backupGeneral);
    });

    it("offers no option to anonymize instead of deleting", async () => {
      await openPage();

      expect(screen.queryByText(TEXT.anonymize)).not.toBeInTheDocument();
      expect(screen.queryByRole("radio", {name: TEXT.anonymize})).not.toBeInTheDocument();
    });

    it("leads back to the person on cancel without deleting", async () => {
      await openPage();

      await userEvent.click(screen.queryByRole("link", {name: TEXT.cancel}) ?? screen.getByRole("button", {name: TEXT.cancel}));

      await waitFor(() => expect(currentPath()).toBe(detailPath(MAX_ID)));
      expect(mocked.deleteUser()).not.toHaveBeenCalled();
    });

    it("shows a load error when the preview can't be loaded and loads again on retry", async () => {
      mocked.getDeletionPreview().mockRejectedValueOnce(apiError(500)).mockResolvedValueOnce(plan());
      renderUsersData(deletePath(MAX_ID));

      expect(await screen.findByText(TEXT.previewFailed)).toBeInTheDocument();
      await userEvent.click(screen.getByRole("button", {name: TEXT.retry}));

      expect(await boardGroup("Team Retro Q3")).toBeInTheDocument();
    });

    it("explains that an administrator can't be deleted and links to the administrators instead of offering the form", async () => {
      mocked.getUser().mockResolvedValue(userDetail({instanceRole: "ADMIN"}));
      mocked.getDeletionPreview().mockRejectedValue(apiError(422, "USER_IS_ADMIN"));
      renderUsersData(deletePath(MAX_ID));

      expect(await screen.findByText(TEXT.isAdmin)).toBeInTheDocument();
      expect(within(screen.getByRole("main")).getByRole("link", {name: /administrators/i})).toHaveAttribute("href", "/admin/administrators");
      expect(screen.queryByRole("button", {name: TEXT.submit})).not.toBeInTheDocument();
    });

    it("explains that the own account can't be deleted here instead of offering the form", async () => {
      mocked.getUser().mockResolvedValue(userDetail({current: true}));
      mocked.getDeletionPreview().mockRejectedValue(apiError(422, "SELF_DELETION"));
      renderUsersData(deletePath(MAX_ID));

      expect(await screen.findByText(TEXT.selfDeletion)).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.submit})).not.toBeInTheDocument();
    });
  });

  describe("boards where the person is the only owner", () => {
    it("asks for a decision per board without choosing one", async () => {
      await openPage();

      for (const name of ["Team Retro Q3", "Old Retro"]) {
        const group = await boardGroup(name);
        within(group)
          .getAllByRole("radio")
          .forEach((radio) => expect(radio).not.toBeChecked());
      }
    });

    it("shows the number of participants of each board", async () => {
      await openPage();

      expect(await boardGroup("Team Retro Q3")).toHaveTextContent(/12 participants/i);
      expect(await boardGroup("Old Retro")).toHaveTextContent(/1 participant\b/i);
    });

    it("suggests the first candidate as new owner, but only in the selection", async () => {
      await openPage();

      const group = await boardGroup("Team Retro Q3");
      const newOwner = within(group).getByRole("combobox", {name: TEXT.newOwner});
      expect(newOwner).toHaveValue(LENA_ID);
      expect(within(newOwner).getByRole("option", {name: /lena.*moderator/i})).toBeInTheDocument();
      expect(within(newOwner).getByRole("option", {name: /omar.*participant/i})).toBeInTheDocument();
      expect(within(group).getByRole("radio", {name: TEXT.transfer})).not.toBeChecked();
    });

    it("names the board in the selection of the new owner", async () => {
      await openPage();

      expect(within(await boardGroup("Team Retro Q3")).getByRole("combobox", {name: /new owner of team retro q3/i})).toBeInTheDocument();
    });

    it("offers only deleting for a board without other members", async () => {
      await openPage();

      const group = await boardGroup("Old Retro");
      expect(within(group).getByRole("radio", {name: TEXT.deleteBoard})).toBeInTheDocument();
      expect(within(group).queryByRole("radio", {name: TEXT.transfer})).not.toBeInTheDocument();
      expect(within(group).queryByRole("combobox", {name: TEXT.newOwner})).not.toBeInTheDocument();
      expect(group).toHaveTextContent(TEXT.noOtherMember);
    });

    it("asks for no board decision when the person owns no board alone", async () => {
      mocked.getDeletionPreview().mockResolvedValue(plan({soleOwnerBoards: []}));
      await openPage();

      expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
      chooseReason(REASONS.request);
      await userEvent.type(confirmField(), "Max M.");
      expectAvailable(submitButton());
    });
  });

  describe("reason, reference and confirmation", () => {
    it("requires a reason without choosing one and offers no 'abandoned' for people", async () => {
      await openPage();

      const options = within(reasonSelect()).getAllByRole("option");
      expect(options.some((option) => REASONS.request.test(option.textContent ?? ""))).toBe(true);
      expect(options.some((option) => REASONS.abuse.test(option.textContent ?? ""))).toBe(true);
      expect(options.some((option) => REASONS.other.test(option.textContent ?? ""))).toBe(true);
      expect(options.some((option) => REASONS.abandoned.test(option.textContent ?? ""))).toBe(false);
      expect(reasonSelect()).toHaveValue("");
      expect(reasonSelect()).toBeRequired();
    });

    it("offers an optional ticket reference with the hint to enter no names", async () => {
      await openPage();

      expect(ticketField()).not.toBeRequired();
      expect(ticketField()).toHaveAccessibleDescription(TEXT.ticketHint);
    });

    it("explains a ticket reference the server rejects and keeps the entries", async () => {
      mocked.deleteUser().mockRejectedValue(apiError(400, "INVALID_TICKET_REF"));
      await openPage();

      await fillEverything();
      await userEvent.type(ticketField(), "DSR\\118");
      await userEvent.click(submitButton());

      expect(await screen.findByText(/ticket number with at most 64 characters, without special characters/i)).toBeInTheDocument();
      expect(confirmField()).toHaveValue("Max M.");
    });

    it("explains a ticket reference longer than 64 characters and doesn't delete", async () => {
      await openPage();

      await fillEverything();
      await userEvent.type(ticketField(), "x".repeat(65));
      await userEvent.click(submitButton());

      expect(await screen.findByText(TEXT.tooLong)).toBeInTheDocument();
      expect(mocked.deleteUser()).not.toHaveBeenCalled();
    });

    it("enables 'Delete user' only when every board is decided, a reason is chosen and the name is typed", async () => {
      await openPage();

      expectUnavailable(submitButton());
      await decide("Team Retro Q3", TEXT.transfer);
      expectUnavailable(submitButton());
      await decide("Old Retro", TEXT.deleteBoard);
      expectUnavailable(submitButton());
      chooseReason(REASONS.request);
      expectUnavailable(submitButton());
      await userEvent.type(confirmField(), "Max M.");
      expectAvailable(submitButton());
    });

    it("keeps 'Delete user' unavailable for a wrong name", async () => {
      await openPage();

      await decide("Team Retro Q3", TEXT.deleteBoard);
      await decide("Old Retro", TEXT.deleteBoard);
      chooseReason(REASONS.other);
      await userEvent.type(confirmField(), "Max");

      expectUnavailable(submitButton());
      await userEvent.click(submitButton());
      expect(mocked.deleteUser()).not.toHaveBeenCalled();
    });

    const expectConfirmationWithIdEnd = async () => {
      expect(await screen.findByText(TEXT.confirmWithId)).toBeInTheDocument();
      await decide("Team Retro Q3", TEXT.deleteBoard);
      await decide("Old Retro", TEXT.deleteBoard);
      chooseReason(REASONS.request);
      await userEvent.type(confirmField(), "Max M.");
      expectUnavailable(submitButton());

      await userEvent.clear(confirmField());
      await userEvent.type(confirmField(), `Max M. ${MAX_ID.slice(-4)}`);
      expectAvailable(submitButton());
    };

    it("asks for the last 4 characters of the id as well when several people share the name", async () => {
      renderUsersData(deletePath(MAX_ID), {sharedName: true});
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it("asks for the last 4 characters of the id as well when it's unknown whether the name is shared, e.g. after opening the address directly", async () => {
      renderUsersData(deletePath(MAX_ID));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it("doesn't search for namesakes itself, which would be recorded as another search", async () => {
      renderUsersData(deletePath(MAX_ID));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      expect(mocked.searchUsers()).not.toHaveBeenCalled();
    });

    it("takes over from the search that several people share the name, via the page of the person", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit(), hit({id: MAX_TWIN_ID, providerName: "google", accountType: "GOOGLE"})]));
      renderUsersData();

      await userEvent.type(screen.getByRole("searchbox"), "Max M.{Enter}");
      const [first] = within(await screen.findByRole("list", {name: /matches/i})).getAllByRole("link", {name: /open max m\./i});
      await userEvent.click(first);
      await userEvent.click(await screen.findByRole("link", {name: /^delete user/i}));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it.each([
      ["the account id of the sign-in provider", "sub:10987654321", "providerSubject" as const],
      ["a board", "https://scrumlr.example.com/board/2e3f4a5b-8888-4c6d-9e0f-0000000077bb", "board" as const],
    ])("asks for the end of the id after a person was found by %s, which says nothing about namesakes", async (_name, term, matchedBy) => {
      mocked.searchUsers().mockResolvedValue(result([hit({matchedBy})]));
      renderUsersData();

      await userEvent.type(screen.getByRole("searchbox"), `${term}{Enter}`);
      await userEvent.click(within(await screen.findByRole("list", {name: /matches/i})).getByRole("link", {name: /open max m\./i}));
      await userEvent.click(await screen.findByRole("link", {name: /^delete user/i}));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it("asks for the end of the id after the user id opened the person right away", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit({matchedBy: "id"})]));
      renderUsersData();

      await userEvent.type(screen.getByRole("searchbox"), `${MAX_ID}{Enter}`);
      await userEvent.click(await screen.findByRole("link", {name: /^delete user/i}));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it("asks for the end of the id when the search left out further people", async () => {
      mocked.searchUsers().mockResolvedValue(result([hit()], {truncated: true}));
      renderUsersData();

      await userEvent.type(screen.getByRole("searchbox"), "Max M.{Enter}");
      await userEvent.click(within(await screen.findByRole("list", {name: /matches/i})).getByRole("link", {name: /open max m\./i}));
      await userEvent.click(await screen.findByRole("link", {name: /^delete user/i}));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      await expectConfirmationWithIdEnd();
    });

    it("shows names with special characters as they are and accepts them typed", async () => {
      const special = "O'Brien & Co/2";
      mocked.getUser().mockResolvedValue(userDetail({name: special}));
      mocked.getDeletionPreview().mockResolvedValue(plan({soleOwnerBoards: [{id: BOARD_ID, name: "Team Retro Q3", participantCount: 12, candidates: [{...LENA, name: special}]}]}));
      renderUsersData(deletePath(MAX_ID), {sharedName: false});

      expect(await screen.findByRole("heading", {level: 1, name: `Delete ${special}`})).toBeInTheDocument();
      expect(screen.getByText(`Type “${special}”.`)).toBeInTheDocument();
      expect(within(await boardGroup("Team Retro Q3")).getByRole("option", {name: `${special} (Moderator)`})).toBeInTheDocument();
      await decide("Team Retro Q3", TEXT.deleteBoard);
      chooseReason(REASONS.request);
      await userEvent.type(confirmField(), special);
      expectAvailable(submitButton());
    });

    it("takes over from the search that nobody else has the name, via the page of the person", async () => {
      renderUsersData();

      await userEvent.type(screen.getByRole("searchbox"), "Max M.{Enter}");
      await userEvent.click(within(await screen.findByRole("list", {name: /matches/i})).getByRole("link", {name: /open max m\./i}));
      await userEvent.click(await screen.findByRole("link", {name: /^delete user/i}));
      await screen.findByRole("heading", {level: 1, name: TEXT.title});

      expect(screen.queryByText(TEXT.confirmWithId)).not.toBeInTheDocument();
      await decide("Team Retro Q3", TEXT.deleteBoard);
      await decide("Old Retro", TEXT.deleteBoard);
      chooseReason(REASONS.request);
      await userEvent.type(confirmField(), "Max M.");
      expectAvailable(submitButton());
    });
  });

  describe("deleting", () => {
    it("deletes with the plan version, the board decisions, the reason and the reference", async () => {
      await openPage();

      await fillEverything();
      fireEvent.change(within(await boardGroup("Team Retro Q3")).getByRole("combobox", {name: TEXT.newOwner}), {target: {value: OMAR_ID}});
      await userEvent.type(ticketField(), " DSR-118 ");
      await userEvent.click(submitButton());

      await waitFor(() => expect(mocked.deleteUser()).toHaveBeenCalledOnce());
      const [id, request] = mocked.deleteUser().mock.calls[0];
      expect(id).toBe(MAX_ID);
      expect(request).toEqual({
        planVersion: "plan-v1",
        boards: expect.arrayContaining([
          {id: BOARD_ID, action: "TRANSFER", newOwner: OMAR_ID},
          {id: OLD_BOARD_ID, action: "DELETE_BOARD"},
        ]),
        reasonCode: "DATA_SUBJECT_REQUEST",
        ticketRef: "DSR-118",
      });
      expect(request.boards).toHaveLength(2);
    });

    it("transfers to the suggested candidate when the selection is left as it is and sends no empty reference", async () => {
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());

      await waitFor(() => expect(mocked.deleteUser()).toHaveBeenCalledOnce());
      const [, request] = mocked.deleteUser().mock.calls[0];
      expect(request.boards).toContainEqual({id: BOARD_ID, action: "TRANSFER", newOwner: LENA_ID});
      expect(request.ticketRef).toBeUndefined();
    });

    it("deletes only once when 'Delete user' is clicked twice", async () => {
      const pending = deferred<DeletionReceipt>();
      mocked.deleteUser().mockReturnValue(pending.promise);
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());
      await userEvent.click(submitButton());
      pending.resolve(receipt());

      expect(await screen.findByRole("region", {name: TEXT.receipt})).toBeInTheDocument();
      expect(mocked.deleteUser()).toHaveBeenCalledOnce();
    });

    it("keeps the entries and shows an error when deleting fails for another reason", async () => {
      mocked.deleteUser().mockRejectedValue(apiError(500));
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());

      expect(await screen.findByText(TEXT.deleteFailed)).toBeInTheDocument();
      expect(confirmField()).toHaveValue("Max M.");
      expect(within(await boardGroup("Old Retro")).getByRole("radio", {name: TEXT.deleteBoard})).toBeChecked();
    });

    it.each([
      ["SELF_DELETION", TEXT.selfDeletion],
      ["USER_IS_ADMIN", TEXT.isAdmin],
      ["BOARD_DECISION_MISSING", TEXT.decisionMissing],
      ["INVALID_NEW_OWNER", TEXT.invalidNewOwner],
    ])("explains the rejection %s on the page and keeps the entries", async (code, explanation) => {
      mocked.deleteUser().mockRejectedValue(apiError(422, code));
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());

      expect(await screen.findByText(explanation)).toBeInTheDocument();
      expect(confirmField()).toHaveValue("Max M.");
    });
  });

  describe("changed in the meantime", () => {
    const currentPlan = () =>
      plan({
        planVersion: "plan-v2",
        soleOwnerBoards: [
          {id: BOARD_ID, name: "Team Retro Q3", participantCount: 13, candidates: [LENA, OMAR]},
          {id: NEW_BOARD_ID, name: "Fresh Retro", participantCount: 2, candidates: [OMAR]},
        ],
      });

    const submitOutdated = async () => {
      mocked
        .deleteUser()
        .mockRejectedValueOnce(apiError(409, "DELETION_PLAN_OUTDATED", {currentPlan: currentPlan()}))
        .mockResolvedValueOnce(receipt());
      await openPage();
      await fillEverything();
      await userEvent.click(submitButton());
      await screen.findByText(TEXT.outdated);
    };

    it("moves the focus to the warning", async () => {
      await submitOutdated();

      await waitFor(() => expect(screen.getByText(TEXT.outdated).closest("div")).toHaveFocus());
    });

    it("warns that something changed and shows the current boards", async () => {
      await submitOutdated();

      expect(await boardGroup("Fresh Retro")).toBeInTheDocument();
      expect(screen.queryByRole("radiogroup", {name: /old retro/i})).not.toBeInTheDocument();
    });

    it("keeps the decisions for boards that are still in the plan", async () => {
      await submitOutdated();

      const retro = await boardGroup("Team Retro Q3");
      expect(within(retro).getByRole("radio", {name: TEXT.transfer})).toBeChecked();
    });

    it("marks new boards without choosing for them", async () => {
      await submitOutdated();

      const fresh = await boardGroup("Fresh Retro");
      expect(fresh).toHaveTextContent(TEXT.changedBoard);
      within(fresh)
        .getAllByRole("radio")
        .forEach((radio) => expect(radio).not.toBeChecked());
      expect(screen.getByRole("main")).not.toHaveTextContent(/old retro/i);
    });

    it("keeps the typed name and the reason", async () => {
      await submitOutdated();

      expect(confirmField()).toHaveValue("Max M.");
      expect(reasonSelect()).toHaveValue("DATA_SUBJECT_REQUEST");
    });

    it("waits for the new boards to be decided and deletes with the current plan version", async () => {
      await submitOutdated();

      expectUnavailable(submitButton());
      await decide("Fresh Retro", TEXT.deleteBoard);
      expectAvailable(submitButton());
      await userEvent.click(submitButton());

      await waitFor(() => expect(mocked.deleteUser()).toHaveBeenCalledTimes(2));
      const [, request] = mocked.deleteUser().mock.calls[1];
      expect(request.planVersion).toBe("plan-v2");
      expect(request.boards).toHaveLength(2);
      expect(request.boards).toEqual(
        expect.arrayContaining([
          {id: BOARD_ID, action: "TRANSFER", newOwner: LENA_ID},
          {id: NEW_BOARD_ID, action: "DELETE_BOARD"},
        ])
      );
    });
  });

  describe("already deleted", () => {
    it("informs instead of failing when the person was deleted in the meantime and shows the receipt", async () => {
      mocked.deleteUser().mockRejectedValue(apiError(410, "USER_ALREADY_DELETED", {receipt: receipt()}));
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());

      const info = await findShownText(TEXT.alreadyDeleted);
      expect(info.closest('[role="alert"]')).toBeNull();
      expect(screen.getByRole("region", {name: TEXT.receipt})).toHaveTextContent("DSR-118");
      expect(screen.queryByText(TEXT.deleteFailed)).not.toBeInTheDocument();
    });

    it("announces the earlier deletion and moves the focus to the receipt", async () => {
      mocked.deleteUser().mockRejectedValue(apiError(410, "USER_ALREADY_DELETED", {receipt: receipt()}));
      await openPage();

      await fillEverything();
      await userEvent.click(submitButton());

      const region = await screen.findByRole("region", {name: TEXT.receipt});
      await waitFor(() => expect(within(region).getByRole("heading", {name: TEXT.receipt})).toHaveFocus());
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.alreadyDeleted));
    });

    it("shows the receipt when the page of a deleted person is opened", async () => {
      mocked.getUser().mockRejectedValue(apiError(404, "USER_NOT_FOUND"));
      mocked.getDeletionPreview().mockRejectedValue(apiError(410, "USER_ALREADY_DELETED", {receipt: receipt()}));
      renderUsersData(deletePath(MAX_ID));

      expect(await findShownText(TEXT.alreadyDeleted)).toBeInTheDocument();
      expect(screen.getByRole("region", {name: TEXT.receipt})).toBeInTheDocument();
      expect(screen.queryByRole("button", {name: TEXT.submit})).not.toBeInTheDocument();
    });
  });

  describe("receipt", () => {
    const deleteMax = async (shown: DeletionReceipt = receipt()) => {
      mocked.deleteUser().mockResolvedValue(shown);
      await openPage();
      await fillEverything();
      await userEvent.click(submitButton());
      return screen.findByRole("region", {name: TEXT.receipt});
    };

    it("moves the focus to the heading of the receipt and announces the deletion", async () => {
      const region = await deleteMax();

      await waitFor(() => expect(within(region).getByRole("heading", {name: TEXT.receipt})).toHaveFocus());
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.receipt));
    });

    it("replaces the form by the receipt", async () => {
      await deleteMax();

      expect(screen.queryByRole("button", {name: TEXT.submit})).not.toBeInTheDocument();
      expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
    });

    it("shows the time in local time and in UTC, the reference, the shortened id, who deleted and why", async () => {
      const region = await deleteMax();

      expect(region).toHaveTextContent(/2026-12-04 14:32 UTC|04 Dec 2026,? 14:32 UTC|14:32 UTC/i);
      expect(region).toHaveTextContent(/2026/);
      expect(region).toHaveTextContent("DSR-118");
      expect(region).toHaveTextContent(/9b1e…44aa|9b1e5d…44aa/);
      expect(region).toHaveTextContent("Anna K.");
      expect(region).toHaveTextContent(REASONS.request);
      expect(region).toHaveTextContent("company-sso");
    });

    it("shows the scope of the deletion and the backup notice", async () => {
      const region = await deleteMax();

      expect(region).toHaveTextContent(/212 notes/i);
      expect(region).toHaveTextContent(/340 votes/i);
      expect(region).toHaveTextContent(/57 reactions/i);
      expect(region).toHaveTextContent(/2 templates/i);
      expect(region).toHaveTextContent(/boards deleted: 1|1 board deleted/i);
      expect(region).toHaveTextContent(/ownership transferred: 1|1 board transferred|transferred: 1/i);
      expect(region).toHaveTextContent(TEXT.backupWithDays);
    });

    it("doesn't name the deleted person", async () => {
      const region = await deleteMax();

      expect(region).not.toHaveTextContent("Max M.");
    });

    it("shows a receipt without reference", async () => {
      const region = await deleteMax(receipt({ticketRef: null}));

      expect(region).not.toHaveTextContent("DSR-118");
      expect(region).toHaveTextContent("Anna K.");
    });

    it("copies the receipt as text and confirms it in the live region", async () => {
      const user = userEvent.setup();
      mocked.deleteUser().mockResolvedValue(receipt());
      renderUsersData(deletePath(MAX_ID), {sharedName: false});
      await screen.findByRole("heading", {level: 1, name: TEXT.title});
      await fillEverything();
      await user.click(submitButton());
      const region = await screen.findByRole("region", {name: TEXT.receipt});

      await user.click(within(region).getByRole("button", {name: TEXT.copy}));

      const copied = await navigator.clipboard.readText();
      expect(copied).toContain("DSR-118");
      expect(copied).toContain("Anna K.");
      expect(copied).toMatch(/UTC/);
      expect(copied).toMatch(/212/);
      expect(copied).toMatch(REASONS.request);
      expect(copied).not.toContain("Max M.");
      await waitFor(() => expect(liveRegionText()).toMatch(TEXT.copied));
    });
  });
});
