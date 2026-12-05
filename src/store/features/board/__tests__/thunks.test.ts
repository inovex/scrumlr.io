import {Mock} from "vitest";
import {API} from "api";
import {ApiError} from "api/apiError";
import {Toast} from "utils/Toast";
import getTestStore from "utils/test/getTestStore";
import {createBoardFromTemplate, editBoard, leaveBoard, permittedBoardAccess, sendWebSocketMessage} from "store/features/board/thunks";
import {TemplateWithColumns, TemplateType} from "store/features/templates/types";
import {LEAN_COFFEE, loadTemplateTranslations, SPRINT_RETRO, TEAM_RETRO} from "store/features/templates/__tests__/instanceTemplateFixtures";

vi.mock("api", () => ({
  API: {
    createBoard: vi.fn(),
    editBoard: vi.fn(),
  },
}));
vi.mock("utils/Toast", () => ({Toast: {error: vi.fn(), success: vi.fn(), info: vi.fn()}}));

// every board connection opened by the page, with the options it was opened with
type FakeSocket = {url: string; options: {onclose?: (event: CloseEvent) => void}; close: Mock; reconnect: Mock; json: Mock; open: Mock};
const openedSockets = vi.hoisted(() => [] as FakeSocket[]);
vi.mock("sockette", () => ({
  default: class {
    constructor(url: string, options: FakeSocket["options"]) {
      const socket = {url, options, close: vi.fn(), reconnect: vi.fn(), json: vi.fn(), open: vi.fn()};
      openedSockets.push(socket);
      return socket;
    }
  },
}));

const POLICY_NOT_ALLOWED = /access setting is not allowed on this instance/i;

const withType = (templateWithColumns: TemplateWithColumns, type: TemplateType): TemplateWithColumns => ({
  ...templateWithColumns,
  template: {...templateWithColumns.template, type},
});

// arguments of the single API.createBoard call: name, description, access policy, columns
const createdBoard = () => {
  expect(API.createBoard).toHaveBeenCalledTimes(1);
  const [name, description, accessPolicy, columns] = (API.createBoard as Mock).mock.calls[0];
  return {name, description, accessPolicy, columnNames: (columns as {name: string}[]).map((column) => column.name)};
};

describe("createBoardFromTemplate", () => {
  beforeAll(() => {
    loadTemplateTranslations();
  });

  beforeEach(() => {
    (API.createBoard as Mock).mockResolvedValue("new-board-id");
  });

  afterEach(() => {
    vi.clearAllMocks();
  });

  it("creates a board from a seeded recommended template with translated name, description and column names", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(LEAN_COFFEE, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    const board = createdBoard();
    expect(board.name).toBe("Lean Coffee");
    expect(board.description).toBe("A flexible discussion method without a fixed agenda. Ideal for identifying & discussing important topics.");
    expect(board.columnNames).toEqual(["Lean Coffee", "Actions"]);
    expect(board.accessPolicy).toEqual({policy: "PUBLIC"});
  });

  it("creates a board from a recommended template with plain-text names using these names", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "BY_INVITE"}}));

    const board = createdBoard();
    expect(board.name).toBe("Team Retro");
    expect(board.description).toBe("Our own format");
    expect(board.columnNames).toEqual(["Went well", "To improve"]);
  });

  it("keeps plain-text names containing colons and dots unchanged", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(SPRINT_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    const board = createdBoard();
    expect(board.name).toBe("Retro: Sprint 4.2");
    expect(board.description).toBe("Status: done. Really.");
    expect(board.columnNames).toEqual(["Q&A: open points.", "Next steps"]);
  });

  it("uses the texts of custom templates as they are, even if they look like translation keys", async () => {
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(LEAN_COFFEE, "CUSTOM"), accessPolicy: {policy: "PUBLIC"}}));

    expect(createdBoard().name).toBe("template.lean_coffee.name");
  });

  it("explains that the chosen access setting is not allowed when the server rejects it", async () => {
    (API.createBoard as Mock).mockRejectedValue(new ApiError("unable to create board", 400, "ACCESS_POLICY_NOT_ALLOWED"));
    const store = getTestStore();

    const result = await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    expect(result.meta.requestStatus).toBe("rejected");
    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(POLICY_NOT_ALLOWED)}));
  });

  it("keeps the general error message for other failures", async () => {
    (API.createBoard as Mock).mockRejectedValue(new ApiError("unable to create board", 500));
    const store = getTestStore();

    await store.dispatch(createBoardFromTemplate({templateWithColumns: withType(TEAM_RETRO, "RECOMMENDED"), accessPolicy: {policy: "PUBLIC"}}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(/trouble creating the board/i)}));
  });
});

describe("editBoard", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("explains that the access setting is not allowed when the server rejects the new policy", async () => {
    (API.editBoard as Mock).mockRejectedValue(new ApiError("unable to update board", 400, "ACCESS_POLICY_NOT_ALLOWED"));
    const store = getTestStore();

    await store.dispatch(editBoard({accessPolicy: "BY_INVITE"}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(POLICY_NOT_ALLOWED)}));
  });

  it("keeps the general error message for other failures", async () => {
    (API.editBoard as Mock).mockRejectedValue(new ApiError("unable to update board", 500));
    const store = getTestStore();

    await store.dispatch(editBoard({accessPolicy: "BY_INVITE"}));

    expect(Toast.error).toHaveBeenCalledWith(expect.objectContaining({title: expect.stringMatching(/trouble updating the board/i)}));
  });
});

describe("board connection", () => {
  const BOARD_ID = "2e3f4a5b-8888-4c6d-9e0f-0000000077bb";

  const openBoardConnection = async () => {
    const store = getTestStore();
    await store.dispatch(permittedBoardAccess(BOARD_ID));
    expect(openedSockets).toHaveLength(1);
    return openedSockets[0];
  };

  const closeByServer = (socket: FakeSocket, code: number, reason = "") => socket.options.onclose?.(new CloseEvent("close", {code, reason}));

  let replace: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    openedSockets.length = 0;
    replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
  });

  afterEach(async () => {
    await getTestStore().dispatch(leaveBoard());
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  describe("closed because the account was deleted", () => {
    it("sends the person to the homepage with the hint that the account was deleted", async () => {
      const socket = await openBoardConnection();

      closeByServer(socket, 4401, "account deleted");

      expect(replace).toHaveBeenCalledOnce();
      expect(replace).toHaveBeenCalledWith("/?accountDeleted=true");
    });

    it("closes the connection, which cancels the reconnect it schedules for unexpected close codes", async () => {
      const socket = await openBoardConnection();

      closeByServer(socket, 4401, "account deleted");

      expect(socket.close).toHaveBeenCalled();
    });

    it("doesn't open the connection again", async () => {
      const socket = await openBoardConnection();

      closeByServer(socket, 4401, "account deleted");
      await Promise.resolve();

      expect(openedSockets).toHaveLength(1);
      expect(socket.reconnect).not.toHaveBeenCalled();
      expect(socket.open).not.toHaveBeenCalled();
    });

    it("doesn't send anything over the closed connection anymore", async () => {
      const socket = await openBoardConnection();

      closeByServer(socket, 4401, "account deleted");
      sendWebSocketMessage({type: "DRAG_LOCK_MESSAGE", data: {action: "ACQUIRE", noteId: "note-id"}});

      expect(socket.json).not.toHaveBeenCalled();
    });
  });

  it.each([
    ["a normal close", 1000],
    ["a lost connection", 1006],
    ["a server error", 1011],
    ["another application code", 4000],
  ])("leaves the person on the board on %s", async (_name, code) => {
    const socket = await openBoardConnection();

    closeByServer(socket, code);

    expect(replace).not.toHaveBeenCalled();
  });
});
