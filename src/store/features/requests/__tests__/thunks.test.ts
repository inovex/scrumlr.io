import {Mock} from "vitest";
import {API} from "api";
import getTestStore from "utils/test/getTestStore";
import {joinBoard, pendingBoardAccessConfirmation} from "../thunks";

vi.mock("api", () => ({
  API: {
    joinBoard: vi.fn(),
  },
}));

// every connection opened while waiting for the approval of a join request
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

describe("joinBoard", () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  it("marks the board as closed to anonymous users when the server forbids anonymous joins", async () => {
    (API.joinBoard as Mock).mockResolvedValue({status: "ANONYMOUS_JOIN_DISABLED"});
    const store = getTestStore({board: {status: "pending"}});

    await store.dispatch(joinBoard({boardId: "board-id"}));

    expect(store.getState().board.status).toBe("anonymous_join_disabled");
  });

  it("still marks the user as banned for a plain ban", async () => {
    (API.joinBoard as Mock).mockResolvedValue({status: "BANNED"});
    const store = getTestStore({board: {status: "pending"}});

    await store.dispatch(joinBoard({boardId: "board-id"}));

    expect(store.getState().board.status).toBe("banned");
  });
});

describe("connection while waiting for the approval of a join request", () => {
  const waitForApproval = async () => {
    const store = getTestStore({board: {status: "pending"}});
    await store.dispatch(pendingBoardAccessConfirmation({board: "board-id", requestReference: "https://scrumlr.example.com/api/boards/board-id/requests/user-id"}));
    expect(openedSockets).toHaveLength(1);
    return openedSockets[0];
  };

  let replace: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    openedSockets.length = 0;
    replace = vi.spyOn(window.location, "replace").mockImplementation(() => undefined);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  it("sends the person to the homepage with the hint and closes the connection for good when the account was deleted", async () => {
    const socket = await waitForApproval();

    socket.options.onclose?.(new CloseEvent("close", {code: 4401, reason: "account deleted"}));

    expect(replace).toHaveBeenCalledOnce();
    expect(replace).toHaveBeenCalledWith("/?accountDeleted=true");
    // closing cancels the reconnect that the connection schedules for unexpected close codes
    expect(socket.close).toHaveBeenCalled();
    expect(socket.reconnect).not.toHaveBeenCalled();
    expect(openedSockets).toHaveLength(1);
  });

  it.each([
    ["a normal close", 1000],
    ["a lost connection", 1006],
    ["another application code", 4000],
  ])("keeps waiting on %s", async (_name, code) => {
    const socket = await waitForApproval();

    socket.options.onclose?.(new CloseEvent("close", {code}));

    expect(replace).not.toHaveBeenCalled();
    expect(socket.close).not.toHaveBeenCalled();
  });
});
