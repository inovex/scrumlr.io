import {render, screen} from "@testing-library/react";
import {Mock} from "vitest";
import {Provider} from "react-redux";
import {I18nextProvider} from "react-i18next";
import {MemoryRouter, Route, Routes, useLocation, useNavigate} from "react-router";
import {API} from "api";
import {AdminUsersAPI} from "api/adminUsers";
import {ApiError} from "api/apiError";
import i18n from "i18nTest";
import getTestStore from "utils/test/getTestStore";
import {AdminUserDetail, DeletionPlan, DeletionReceipt, UserBoard, UserBoardsPage, UserSearchHit, UserSearchResult} from "types/adminUsers";
import {Admin} from "../../../Admin";

// Shared fixtures and helpers of the tests of the section "Users & data". The modules `api` and `api/adminUsers`
// are mocked by every test file (vi.mock is hoisted per file).

export const SEARCH_PATH = "/admin/users";
export const detailPath = (id: string) => `${SEARCH_PATH}/${id}`;
export const deletePath = (id: string) => `${SEARCH_PATH}/${id}/delete`;

export const ADMIN_ID = "7b3e1f0a-1111-4c2d-9e8f-000000000001";
export const MAX_ID = "9b1e5d2c-3333-4a4b-9c8d-0000000044aa";
export const MAX_TWIN_ID = "1c2d3e4f-6666-4a5b-8c9d-00000000d00d";
export const GUEST_ID = "0d9c8b7a-5555-4e6f-a0b1-00000000c0de";
export const LENA_ID = "5c4d3e2f-4444-4d5e-8f90-0000000000b3";
export const OMAR_ID = "3f2a9c1e-2222-4b3c-8d9e-000000000e81";
export const BOARD_ID = "2e3f4a5b-8888-4c6d-9e0f-0000000077bb";
export const OLD_BOARD_ID = "4f5a6b7c-9999-4d8e-af01-00000000cc11";
export const NEW_BOARD_ID = "6a1d2c3b-7777-4e8f-9a0b-0000000000a1";
export const SPRINT_BOARD_ID = "8c7b6a5d-1234-4e8f-9a0b-0000000000b2";

export const hit = (overwrite: Partial<UserSearchHit> = {}): UserSearchHit => ({
  id: MAX_ID,
  name: "Max M.",
  accountType: "OIDC",
  providerName: "company-sso",
  createdAt: "2025-03-12T09:00:00Z",
  boardCount: 9,
  instanceRole: "USER",
  matchedBy: "name",
  ...overwrite,
});

export const result = (users: UserSearchHit[], overwrite: Partial<UserSearchResult> = {}): UserSearchResult => ({users, boardMatch: null, truncated: false, ...overwrite});

export const userDetail = (overwrite: Partial<AdminUserDetail> = {}): AdminUserDetail => ({
  id: MAX_ID,
  name: "Max M.",
  accountType: "OIDC",
  instanceRole: "USER",
  boardCount: 9,
  createdAt: "2025-03-12T09:00:00Z",
  current: false,
  identities: [{providerType: "OIDC", providerName: "company-sso", subjectHint: "…a1f3"}],
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, soleOwnerBoards: 2},
  ...overwrite,
});

export const userBoard = (overwrite: Partial<UserBoard> = {}): UserBoard => ({
  id: BOARD_ID,
  name: "Team Retro Q3",
  role: "OWNER",
  joinedAt: "2026-01-02T10:00:00Z",
  soleOwner: true,
  participantCount: 12,
  ...overwrite,
});

export const boardsPage = (boards: UserBoard[], nextCursor: string | null = null): UserBoardsPage => ({boards, nextCursor});

export const LENA = {id: LENA_ID, name: "Lena", role: "MODERATOR" as const, accountType: "GOOGLE"};
export const OMAR = {id: OMAR_ID, name: "Omar", role: "PARTICIPANT" as const, accountType: "GITHUB"};

export const plan = (overwrite: Partial<DeletionPlan> = {}): DeletionPlan => ({
  planVersion: "plan-v1",
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, boards: 9, foreignVotesOnNotes: 41, foreignReactionsOnNotes: 9},
  soleOwnerBoards: [
    {id: BOARD_ID, name: "Team Retro Q3", participantCount: 12, candidates: [LENA, OMAR]},
    {id: OLD_BOARD_ID, name: "Old Retro", participantCount: 1, candidates: []},
  ],
  backupNotice: {key: "Admin.UsersData.backupNotice.withDays", days: 30},
  ...overwrite,
});

export const receipt = (overwrite: Partial<DeletionReceipt> = {}): DeletionReceipt => ({
  auditId: "6a1d2c3b-7777-4e8f-9a0b-0000000000ff",
  userId: MAX_ID,
  accountType: "OIDC",
  providerName: "company-sso",
  deletedAt: "2026-12-04T14:32:00Z",
  actorLabel: "Anna K.",
  reasonCode: "DATA_SUBJECT_REQUEST",
  ticketRef: "DSR-118",
  counts: {notes: 212, votes: 340, reactions: 57, templates: 2, foreignVotesOnNotes: 41, foreignReactionsOnNotes: 9},
  boardsDeleted: [OLD_BOARD_ID],
  boardsTransferred: [{id: BOARD_ID, newOwner: LENA_ID}],
  boardsLeft: 7,
  backupNotice: {key: "Admin.UsersData.backupNotice.withDays", days: 30},
  ...overwrite,
});

/** An error as thrown by the API client, with the additional fields of the error body (`currentPlan`, `receipt`). */
export const apiError = (status: number, code?: string, extra: Record<string, unknown> = {}) =>
  Object.assign(new ApiError(`request resulted in status ${status}`, status, code), extra);

export const deferred = <T,>() => {
  let resolve!: (value: T) => void;
  let reject!: (reason: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return {promise, resolve, reject};
};

// shows the current address
const LocationProbe = () => {
  const location = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <p data-testid="location">{location.pathname}</p>
      <button type="button" onClick={() => navigate(-1)}>
        browser back
      </button>
    </>
  );
};

export const currentPath = () => screen.getByTestId("location").textContent;

/**
 * Renders the administration at the address. `state` is the state of the navigation to the address, e.g. the
 * information of the search whether other people share the name of a person (`{sharedName}`).
 */
export const renderUsersData = (path = SEARCH_PATH, state?: {sharedName?: boolean}) => {
  const store = getTestStore({auth: {user: {id: ADMIN_ID, name: "Anna K.", isAnonymous: false, instanceRole: "ADMIN"}, initializationSucceeded: true}});
  render(
    <I18nextProvider i18n={i18n}>
      <Provider store={store}>
        <MemoryRouter initialEntries={[{pathname: path, state}]}>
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
  return store;
};

export const mocked = {
  searchUsers: () => AdminUsersAPI.searchUsers as Mock,
  getUser: () => AdminUsersAPI.getUser as Mock,
  getUserBoards: () => AdminUsersAPI.getUserBoards as Mock,
  exportUser: () => AdminUsersAPI.exportUser as Mock,
  getDeletionPreview: () => AdminUsersAPI.getDeletionPreview as Mock,
  deleteUser: () => AdminUsersAPI.deleteUser as Mock,
};

/** Data of the other sections, which the page may load, and a portal for dialogs. */
export const setUpAdministration = () => {
  const portal = document.createElement("div");
  portal.setAttribute("id", "portal");
  document.body.appendChild(portal);
  (API.getSettings as Mock).mockResolvedValue({settings: {}});
  (API.getInstanceTemplates as Mock).mockResolvedValue([]);
  (API.getInstanceAdmins as Mock).mockResolvedValue({admins: []});
  (API.getProviders as Mock).mockResolvedValue({customProvidersAvailable: true, redirectUriBase: "https://scrumlr.example.com/api/login/", providers: []});
};

export const tearDownAdministration = () => {
  document.getElementById("portal")?.remove();
  vi.resetAllMocks();
};

/** Finds text shown on the page, not the same text announced in the live region. */
export const findShownText = (text: RegExp | string) => screen.findByText(text, {ignore: "script, style, [aria-live] *"});

// the one live region of the page
export const liveRegionText = () =>
  Array.from(document.querySelectorAll('[aria-live="polite"]'))
    .map((region) => region.textContent ?? "")
    .join(" ");

// a control that can't be used, either natively disabled or locked with aria-disabled
export const expectUnavailable = (element: HTMLElement) => {
  const disabled = element.hasAttribute("disabled") || element.getAttribute("aria-disabled") === "true";
  expect(disabled).toBe(true);
};

export const expectAvailable = (element: HTMLElement) => {
  expect(element).not.toHaveAttribute("disabled");
  expect(element).not.toHaveAttribute("aria-disabled", "true");
};

/** A control that may be a link or a button, e.g. an action that leads to another page. */
export const actionNamed = (name: RegExp) => screen.queryByRole("link", {name}) ?? screen.getByRole("button", {name});

export const escapeRegExp = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
